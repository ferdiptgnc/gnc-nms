// Package discovery scans a subnet for SNMP-speaking devices and adds the
// new ones to the job's tenant.
package discovery

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"gncnms/internal/snmpx"
	"gncnms/internal/store"
	"gncnms/internal/vendor"
)

// MaxAddresses caps one scan (a /20). Bigger ranges are rejected, never truncated.
const MaxAddresses = 4096

// Concurrency is the number of hosts probed at once.
const Concurrency = 128

// ErrRange is returned for invalid or too-large ranges.
var ErrRange = errors.New("rentang IP tidak valid atau lebih besar dari /20 (4096 alamat)")

// ParseCIDR expands "a.b.c.d/nn" (or a single IP) into host addresses.
// Network and broadcast addresses are skipped for IPv4 prefixes up to /30.
func ParseCIDR(s string) ([]netip.Addr, error) {
	s = strings.TrimSpace(s)
	if !strings.Contains(s, "/") {
		a, err := netip.ParseAddr(s)
		if err != nil {
			return nil, ErrRange
		}
		return []netip.Addr{a.Unmap()}, nil
	}
	p, err := netip.ParsePrefix(s)
	if err != nil {
		return nil, ErrRange
	}
	p = p.Masked()
	hostBits := p.Addr().BitLen() - p.Bits()
	if hostBits > 12 { // more than 4096 addresses
		return nil, ErrRange
	}
	n := 1 << hostBits
	out := make([]netip.Addr, 0, n)
	a := p.Addr()
	for i := 0; i < n; i++ {
		out = append(out, a)
		a = a.Next()
	}
	if p.Addr().Is4() && p.Bits() <= 30 {
		out = out[1 : len(out)-1]
	}
	return out, nil
}

// Found is one responding host.
type Found struct {
	IP                             netip.Addr
	SysName, SysDescr, SysObjectID string
	CredentialIndex                int // index into the credentials passed to Run
}

// ProbeFunc asks one host for its system group using one credential.
type ProbeFunc func(ctx context.Context, ip netip.Addr, a snmpx.Auth) (vendor.System, error)

// SNMPProbe probes over UDP SNMP on port with a per-attempt timeout.
func SNMPProbe(port int, timeout time.Duration) ProbeFunc {
	return func(ctx context.Context, ip netip.Addr, a snmpx.Auth) (vendor.System, error) {
		c, err := snmpx.Dial(net.JoinHostPort(ip.String(), strconv.Itoa(port)), a, timeout)
		if err != nil {
			return vendor.System{}, err
		}
		defer c.Close()
		return vendor.ReadSystem(ctx, c)
	}
}

// Run probes every address of job.CIDR, trying credentials in order, and
// calls onFound (serialized) for each responder. It returns the number found.
func Run(ctx context.Context, job store.DiscoveryJob, creds []snmpx.Auth, probe ProbeFunc, onFound func(Found)) (int, error) {
	addrs, err := ParseCIDR(job.CIDR)
	if err != nil {
		return 0, err
	}
	if len(creds) == 0 {
		return 0, fmt.Errorf("discovery: no SNMP credentials")
	}
	var (
		mu    sync.Mutex
		found int
		wg    sync.WaitGroup
		work  = make(chan netip.Addr)
	)
	for w := 0; w < min(Concurrency, len(addrs)); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ip := range work {
				for i, a := range creds {
					if ctx.Err() != nil {
						break
					}
					sys, err := probe(ctx, ip, a)
					if err != nil || (sys.ObjectID == "" && sys.Descr == "" && sys.Name == "") {
						continue
					}
					mu.Lock()
					found++
					onFound(Found{IP: ip, SysName: sys.Name, SysDescr: sys.Descr, SysObjectID: sys.ObjectID, CredentialIndex: i})
					mu.Unlock()
					break
				}
			}
		}()
	}
feed:
	for _, ip := range addrs {
		select {
		case work <- ip:
		case <-ctx.Done():
			break feed
		}
	}
	close(work)
	wg.Wait()
	return found, ctx.Err()
}

// Runner executes stored jobs: it reveals the job's credentials, scans, and
// creates devices for new IPs in the job's tenant.
type Runner struct {
	Store *store.Store
	Probe ProbeFunc
	Log   *slog.Logger
}

// Execute runs one job to completion and records the outcome on the job.
func (r *Runner) Execute(ctx context.Context, job store.DiscoveryJob) error {
	log := r.Log
	if log == nil {
		log = slog.Default()
	}
	if err := r.Store.Discovery.Start(ctx, job.ID); err != nil {
		return err
	}
	creds := make([]snmpx.Auth, 0, len(job.CredentialIDs))
	for _, id := range job.CredentialIDs {
		a, err := r.Store.Credentials.Reveal(ctx, id)
		if err != nil {
			_ = r.Store.Discovery.Finish(ctx, job.ID, 0, 0, "kredensial tidak dapat dibaca")
			return err
		}
		creds = append(creds, a)
	}
	sc := store.Scope{TenantIDs: []int64{job.TenantID}}
	created := 0
	found, err := Run(ctx, job, creds, r.Probe, func(f Found) {
		ip := f.IP.String()
		if ok, err := r.Store.Devices.ExistsIP(ctx, job.TenantID, ip); err != nil || ok {
			return
		}
		credID := job.CredentialIDs[f.CredentialIndex]
		name := f.SysName
		if name == "" {
			name = ip
		}
		d, err := r.Store.Devices.Create(ctx, sc, store.Device{
			TenantID: job.TenantID, Hostname: name, IP: ip, SNMPCredentialID: &credID,
			SysName: f.SysName, SysDescr: f.SysDescr, SysObjectID: f.SysObjectID,
		}, store.WriteOpts{})
		if err != nil {
			if !errors.Is(err, store.ErrConflict) { // a concurrent job added it first
				log.Warn("discovery: create device", "ip", ip, "err", err)
			}
			return
		}
		created++
		_ = r.Store.Events.Add(ctx, job.TenantID, &d.ID, "discovered",
			fmt.Sprintf("Perangkat baru %s (%s) ditemukan oleh discovery %s", name, ip, job.CIDR))
	})
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	if ferr := r.Store.Discovery.Finish(context.WithoutCancel(ctx), job.ID, found, created, msg); ferr != nil {
		return ferr
	}
	return err
}
