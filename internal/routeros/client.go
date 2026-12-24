// Package routeros reads DHCP leases, pools and neighbours from a MikroTik
// router over the RouterOS API, by TLS with a pinned certificate unless plain is chosen.
package routeros

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/go-routeros/routeros/v3"
)

// The only commands a Conn sends after /login, each with the properties it
// reads: the router sends only those, so an honest reply stays well within
// the reply budget.
const (
	cmdLeases    = "/ip/dhcp-server/lease/print"
	cmdPools     = "/ip/pool/print"
	cmdPoolsUsed = "/ip/pool/used/print"
	cmdNeighbors = "/ip/neighbor/print"

	propsLeases    = "=.proplist=active-address,address,active-mac-address,mac-address,host-name,comment,status,server,expires-after"
	propsPools     = "=.proplist=name,ranges"
	propsPoolsUsed = "=.proplist=pool"
	propsNeighbors = "=.proplist=interface,address,mac-address,identity,platform,interface-name,discovered-by"
)

const defaultTimeout = 15 * time.Second

// ErrCertChanged reports a router certificate that does not match the pin.
var ErrCertChanged = errors.New("Sertifikat router berubah")

// Config says how to reach and log in to a router.
type Config struct {
	Addr           string // host:port
	User, Password string
	Plain          bool          // false: TLS with pin (default); true only when chosen
	Pin            string        // lowercase hex SHA-256; "" trusts the first certificate
	Timeout        time.Duration // bounds dial+login and each command; 0 means 15s
}

// Conn is a logged-in router connection that can only read leases, pools and
// neighbours.
type Conn struct {
	nc      net.Conn
	lc      *limitedConn // nc as the library reads it
	client  *routeros.Client
	timeout time.Duration
	mu      sync.Mutex // one command at a time: they share nc's deadline
}

// Lease is one DHCP server lease.
type Lease struct {
	IP, MAC, Name, Status, Server string        // MAC as the router sent it
	ExpiresAfter                  time.Duration // 0 when absent or "never"
}

// Pool is one IP pool.
type Pool struct {
	Name string
	Size int // from ranges, 0 when unparseable
}

// Dial connects and logs in. Over TLS it returns the router certificate's
// fingerprint; it is "" when Plain.
func Dial(ctx context.Context, cfg Config) (*Conn, string, error) {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// The connection is dialled here rather than by routeros.DialContext
	// or DialTLSContext so that its deadline can be set: the library honours
	// ctx while dialling and during the TLS handshake, but not while waiting
	// for a reply, which includes the reply to /login.
	var fp string
	var nc net.Conn
	var err error
	if cfg.Plain {
		nc, err = new(net.Dialer).DialContext(ctx, "tcp", cfg.Addr)
	} else {
		nc, err = (&tls.Dialer{Config: pinnedTLS(strings.ToLower(cfg.Pin), &fp)}).DialContext(ctx, "tcp", cfg.Addr)
	}
	if errors.Is(err, ErrCertChanged) {
		return nil, "", ErrCertChanged
	}
	if err != nil {
		return nil, "", fmt.Errorf("routeros: connect %s: %w", cfg.Addr, err)
	}
	lc := limitReplies(nc, maxWord, maxReply)
	client, err := routeros.NewClient(lc)
	if err == nil {
		lc.Reset()
		stop := bound(ctx, nc)
		err = client.LoginContext(ctx, cfg.User, cfg.Password)
		stop()
	}
	if err != nil {
		nc.Close()
		return nil, "", fmt.Errorf("routeros: login %s: %w", cfg.Addr, err)
	}
	return &Conn{nc: nc, lc: lc, client: client, timeout: timeout}, fp, nil
}

// bound makes blocking I/O on nc give up when ctx ends: at its deadline, or
// at once when it is cancelled. The returned stop clears both.
func bound(ctx context.Context, nc net.Conn) (stop func()) {
	if d, ok := ctx.Deadline(); ok {
		nc.SetDeadline(d)
	}
	fired := make(chan struct{})
	unhook := context.AfterFunc(ctx, func() {
		defer close(fired)
		nc.SetDeadline(time.Unix(1, 0))
	})
	return func() {
		if !unhook() {
			<-fired
		}
		nc.SetDeadline(time.Time{})
	}
}

// pinnedTLS trusts a certificate by its SHA-256 alone, since RouterOS
// certificates are self-signed. With an empty pin any certificate is
// accepted; the fingerprint seen is stored in *fp.
func pinnedTLS(pin string, fp *string) *tls.Config {
	return &tls.Config{
		InsecureSkipVerify: true, // the pin check below is the trust
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("router sent no certificate")
			}
			sum := sha256.Sum256(cs.PeerCertificates[0].Raw)
			*fp = hex.EncodeToString(sum[:])
			if pin != "" && *fp != pin {
				return ErrCertChanged
			}
			return nil
		},
	}
}

// Leases reads the DHCP server leases.
func (c *Conn) Leases(ctx context.Context) ([]Lease, error) {
	rows, err := c.rows(ctx, cmdLeases, propsLeases)
	if err != nil {
		return nil, err
	}
	leases := make([]Lease, 0, len(rows))
	for _, m := range rows {
		expires, _ := ParseDuration(m["expires-after"])
		leases = append(leases, Lease{
			IP:           firstOf(m["active-address"], m["address"]),
			MAC:          firstOf(m["active-mac-address"], m["mac-address"]),
			Name:         firstOf(m["host-name"], m["comment"]),
			Status:       m["status"],
			Server:       m["server"],
			ExpiresAfter: expires,
		})
	}
	return leases, nil
}

// Pools reads the IP pools and their sizes.
func (c *Conn) Pools(ctx context.Context) ([]Pool, error) {
	rows, err := c.rows(ctx, cmdPools, propsPools)
	if err != nil {
		return nil, err
	}
	pools := make([]Pool, 0, len(rows))
	for _, m := range rows {
		size, _ := PoolSize(m["ranges"]) // 0 when unparseable
		pools = append(pools, Pool{Name: m["name"], Size: size})
	}
	return pools, nil
}

// PoolsUsed counts the used addresses per pool name.
func (c *Conn) PoolsUsed(ctx context.Context) (map[string]int, error) {
	rows, err := c.rows(ctx, cmdPoolsUsed, propsPoolsUsed)
	if err != nil {
		return nil, err
	}
	used := make(map[string]int)
	for _, m := range rows {
		used[m["pool"]]++
	}
	return used, nil
}

// Neighbors reads the neighbours the router discovered, as the properties it
// sent.
func (c *Conn) Neighbors(ctx context.Context) ([]map[string]string, error) {
	return c.rows(ctx, cmdNeighbors, propsNeighbors)
}

// Close ends the connection.
func (c *Conn) Close() error { return c.client.Close() }

// rows runs one print command within the timeout and returns its rows.
// After an I/O error, a timeout or a reply over the limits included, the rest
// of that reply may still arrive, so the connection is closed and later
// commands fail.
func (c *Conn) rows(ctx context.Context, cmd, props string) ([]map[string]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	c.lc.Reset()
	stop := bound(ctx, c.nc)
	reply, err := c.client.RunContext(ctx, cmd, props)
	stop()
	if err != nil {
		if _, fromRouter := errors.AsType[*routeros.DeviceError](err); !fromRouter {
			c.client.Close()
		}
		return nil, fmt.Errorf("routeros: %s: %w", cmd, err)
	}
	rows := make([]map[string]string, 0, len(reply.Re))
	for _, re := range reply.Re {
		rows = append(rows, re.Map)
	}
	return rows, nil
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
