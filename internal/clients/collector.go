// Package clients collects the clients connected to devices, and the use of
// their DHCP pools.
package clients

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

	"gncnms/internal/metrics"
	"gncnms/internal/poller"
	"gncnms/internal/routeros"
	"gncnms/internal/status"
	"gncnms/internal/store"
)

// MetricPoolUsed is the used share of a DHCP pool, labelled tenant, device and pool.
const MetricPoolUsed = "gnc_dhcp_pool_used_percent"

const (
	sourceDHCP     = "dhcp"
	dialTimeout    = 15 * time.Second
	defaultEvery   = 5 * time.Minute
	defaultWorkers = 4
	maxLeases      = 20000 // clients stored from one fetch
	maxPools       = 256   // pools measured per device: bounds series and alert checks
)

// Router is what the collector reads from a router.
type Router interface {
	Leases(ctx context.Context) ([]routeros.Lease, error)
	Pools(ctx context.Context) ([]routeros.Pool, error)
	PoolsUsed(ctx context.Context) (map[string]int, error)
	Neighbors(ctx context.Context) ([]map[string]string, error)
	Close() error
}

// DialFunc logs in to a router and returns its certificate fingerprint.
type DialFunc func(ctx context.Context, cfg routeros.Config) (Router, string, error)

// DialRouterOS is the DialFunc over the RouterOS API.
func DialRouterOS(ctx context.Context, cfg routeros.Config) (Router, string, error) {
	c, fp, err := routeros.Dial(ctx, cfg)
	if err != nil {
		return nil, "", err // not c: a nil *Conn would be a non-nil Router
	}
	return c, fp, nil
}

// PoolUsage is the use of one pool.
type PoolUsage struct {
	Name       string
	Used, Size int
	Percent    float64
}

// PoolOutcome is one device's pools as read at one time, for the alert engine.
type PoolOutcome struct {
	Device store.Device
	Pools  []PoolUsage
	At     time.Time
}

// Collector reads DHCP leases and pools from every device that has an API
// credential. Set its fields before first use.
type Collector struct {
	Store   *store.Store
	Writer  poller.Writer
	Dial    DialFunc
	Log     *slog.Logger
	Every   time.Duration // 0 means 5m
	Workers int           // collections at once, by passes and CollectNow together; 0 means 4
	Now     func() time.Time
	OnPools func(PoolOutcome)
	OnPass  func(eligible map[int64]bool) // after each pass: enabled devices with an API credential

	// busy holds a *sync.Mutex per device ID, so that a pass and CollectNow
	// never read one device at the same time and store an older list last.
	busy sync.Map
	// wanted holds the device IDs that a CollectNow is queued or running for.
	wanted sync.Map

	slotsOnce sync.Once
	slots     chan struct{} // one per collection running
}

// acquire takes a collection slot, waiting while all are taken. It reports
// false when ctx ends first.
func (c *Collector) acquire(ctx context.Context) bool {
	c.slotsOnce.Do(func() { c.slots = make(chan struct{}, c.workers()) })
	select {
	case c.slots <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func (c *Collector) release() { <-c.slots }

func (c *Collector) workers() int {
	if c.Workers <= 0 {
		return defaultWorkers
	}
	return c.Workers
}

// Run makes a pass at start, then every Every, until ctx ends.
func (c *Collector) Run(ctx context.Context) {
	every := c.Every
	if every <= 0 {
		every = defaultEvery
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		c.Pass(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Pass collects every eligible device that answers polls, a few at a time,
// and returns when all are done.
func (c *Collector) Pass(ctx context.Context) {
	devs, ok := c.activeDevices(ctx)
	if !ok {
		return
	}
	todo := make(chan store.Device)
	var wg sync.WaitGroup
	for range c.workers() {
		wg.Go(func() {
			for d := range todo {
				if c.acquire(ctx) { // workers drain quickly once ctx ends
					c.collectAndLog(ctx, d)
					c.release()
				}
			}
		})
	}
	for _, d := range devs {
		if hasAPI(d) && answers(d) {
			todo <- d
		}
	}
	close(todo)
	wg.Wait()
	if c.OnPass == nil || ctx.Err() != nil {
		return
	}
	// Read again: a device given a credential during the pass is eligible
	// now, and one whose credential was removed is not.
	if devs, ok = c.activeDevices(ctx); !ok || ctx.Err() != nil {
		return
	}
	eligible := map[int64]bool{}
	for _, d := range devs {
		if hasAPI(d) {
			eligible[d.ID] = true
		}
	}
	c.OnPass(eligible)
}

func (c *Collector) activeDevices(ctx context.Context) ([]store.Device, bool) {
	devs, err := c.Store.Devices.AllActive(ctx)
	if err != nil {
		if ctx.Err() == nil {
			c.log().Error("clients: load devices", "err", err)
		}
		return nil, false
	}
	return devs, true
}

// CollectNow collects one device as soon as a slot is free; it shares the
// Workers limit with passes. It returns nil without dialling when a pass
// would not collect the device, and at once when a CollectNow for the device
// is already queued or running: a burst of edits makes one collection.
func (c *Collector) CollectNow(ctx context.Context, deviceID int64) error {
	if _, dup := c.wanted.LoadOrStore(deviceID, struct{}{}); dup {
		return nil
	}
	defer c.wanted.Delete(deviceID)
	d, err := c.Store.Devices.ByID(ctx, deviceID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if !hasAPI(d) || !answers(d) {
		return nil
	}
	if !c.acquire(ctx) {
		return ctx.Err()
	}
	defer c.release()
	return c.collectAndLog(ctx, d)
}

func hasAPI(d store.Device) bool { return !d.Disabled && d.APICredentialID != nil }

func answers(d store.Device) bool { return d.Status != status.Down && d.Status != status.Unreachable }

func (c *Collector) collectAndLog(ctx context.Context, d store.Device) error {
	err := c.CollectDevice(ctx, d)
	if _, ours := errors.AsType[storeError](err); err != nil && !ours && ctx.Err() == nil {
		c.log().Warn("clients: collect", "device", d.ID, "err", err)
	}
	return err
}

// storeError is a database failure while storing what a router sent. It is
// ours, not the router's: it is logged, not recorded on the source.
type storeError struct{ err error }

func (e storeError) Error() string { return e.err.Error() }
func (e storeError) Unwrap() error { return e.err }

// CollectDevice reads one device's leases and pools and stores them. A failed
// read is recorded on the source and leaves the stored clients as they were.
// Only d.ID is trusted: the record is read again once the device is free, and
// nothing is done if it is gone or no longer eligible.
func (c *Collector) CollectDevice(ctx context.Context, d store.Device) error {
	m, _ := c.busy.LoadOrStore(d.ID, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()
	// Read only now: while waiting for the lock the pin may have been set or
	// reset, or the IP or credential edited.
	d, err := c.Store.Devices.ByID(ctx, d.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if !hasAPI(d) || !answers(d) {
		return nil
	}

	cred, err := c.Store.APICredentials.Reveal(ctx, *d.APICredentialID)
	if err != nil {
		return fmt.Errorf("kredensial API: %w", err)
	}
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	at := now()
	err = c.read(ctx, d, cred, at)
	if err == nil {
		return nil
	}
	// A cancelled ctx surfaces from routeros as an i/o timeout: a shutdown is
	// not a failure of the router.
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if _, ours := errors.AsType[storeError](err); ours {
		c.log().Error("clients: save", "device", d.ID, "err", err)
		return err
	}
	if ferr := c.Store.Clients.Failed(ctx, d.TenantID, d.ID, sourceDHCP, clean(err.Error()), at); ferr != nil {
		c.log().Warn("clients: save failure", "device", d.ID, "err", ferr)
	}
	return err
}

func (c *Collector) read(ctx context.Context, d store.Device, cred store.APICredential, at time.Time) error {
	r, fp, err := c.Dial(ctx, routeros.Config{
		Addr: net.JoinHostPort(d.IP, strconv.Itoa(cred.Port)),
		User: cred.User, Password: cred.Password,
		Plain: cred.TLSMode == store.TLSPlain,
		Pin:   d.APICertSHA256, Timeout: dialTimeout,
	})
	if err != nil {
		return err
	}
	defer r.Close()
	if d.APICertSHA256 == "" && fp != "" {
		if err := c.Store.Devices.SetAPIPin(ctx, d.ID, fp); err != nil {
			return storeError{fmt.Errorf("simpan pin: %w", err)}
		}
	}

	leases, err := r.Leases(ctx)
	if err != nil {
		return err
	}
	seen := seenLeases(leases, at)
	complete := true
	if len(seen) > maxLeases {
		// Cut short, the list cannot say who left: unseen clients stay as they are.
		c.log().Warn("clients: lease list cut short", "device", d.ID, "leases", len(seen), "kept", maxLeases)
		seen, complete = seen[:maxLeases], false
	}
	if err := c.Store.Clients.Sync(ctx, store.ClientSync{TenantID: d.TenantID, DeviceID: d.ID,
		Source: sourceDHCP, Seen: seen, At: at, Complete: complete}); err != nil {
		return storeError{fmt.Errorf("simpan klien: %w", err)}
	}

	pools, err := r.Pools(ctx)
	if err != nil {
		return err
	}
	used, err := r.PoolsUsed(ctx)
	if err != nil {
		return err
	}
	var usage []PoolUsage
	var samples []metrics.Sample
	for _, p := range pools {
		if p.Size <= 0 {
			continue
		}
		if len(usage) == maxPools {
			c.log().Warn("clients: too many pools", "device", d.ID, "pools", len(pools), "kept", maxPools)
			break
		}
		u := PoolUsage{Name: clean(p.Name), Used: used[p.Name], Size: p.Size}
		u.Percent = float64(u.Used) / float64(u.Size) * 100
		usage = append(usage, u)
		samples = append(samples, metrics.Sample{Name: MetricPoolUsed, Value: u.Percent, TS: at, Labels: map[string]string{
			"tenant": strconv.FormatInt(d.TenantID, 10), "device": strconv.FormatInt(d.ID, 10), "pool": u.Name,
		}})
	}
	// Failures to store pools or samples are ours, not the router's: they
	// are only logged.
	stored := make([]store.ClientPool, len(usage))
	for i, u := range usage {
		stored[i] = store.ClientPool{Name: u.Name, Used: u.Used, Size: u.Size}
	}
	if err := c.Store.Clients.SetPools(ctx, d.ID, stored, at); err != nil && ctx.Err() == nil {
		c.log().Error("clients: save pools", "device", d.ID, "err", err)
	}
	if len(samples) > 0 {
		if err := c.Writer.Write(ctx, samples); err != nil && ctx.Err() == nil {
			c.log().Warn("clients: write samples", "device", d.ID, "err", err)
		}
	}
	if c.OnPools != nil {
		c.OnPools(PoolOutcome{Device: d, Pools: usage, At: at})
	}
	return nil
}

// seenLeases keeps the bound leases that have a usable MAC.
func seenLeases(leases []routeros.Lease, at time.Time) []store.ClientSeen {
	var seen []store.ClientSeen
	for _, l := range leases {
		mac, ok := NormalizeMAC(l.MAC)
		if l.Status != "bound" || !ok {
			continue
		}
		s := store.ClientSeen{MAC: mac, Name: clean(l.Name), Detail: map[string]any{"server": clean(l.Server)}}
		if ip, err := netip.ParseAddr(l.IP); err == nil {
			s.IP = ip.WithZone("").String()
		}
		if l.ExpiresAfter > 0 {
			t := at.Add(l.ExpiresAfter)
			s.ExpiresAt = &t
		}
		seen = append(seen, s)
	}
	return seen
}

// clean drops what PostgreSQL text cannot hold: routers send names in any
// encoding.
func clean(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, ""), "\x00", "")
}

func (c *Collector) log() *slog.Logger {
	if c.Log != nil {
		return c.Log
	}
	return slog.Default()
}
