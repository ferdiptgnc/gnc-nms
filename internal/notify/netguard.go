package notify

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"sync/atomic"
	"syscall"
	"time"
)

// Notification channels are configured by tenant admins, so their targets are
// untrusted: without a guard a customer could point a webhook at services on
// the GNC server's own network (VictoriaMetrics admin API, cloud metadata).
// Every outbound notifier connection is checked against the resolved address
// at dial time, which also covers redirects and DNS rebinding.

var errBlockedAddr = errors.New("alamat tujuan internal tidak diizinkan (operator dapat membukanya lewat GNC_NOTIFY_ALLOW_NETS)")

var allowNets atomic.Pointer[[]netip.Prefix]

// AllowNetworks opens otherwise refused networks (loopback, private,
// link-local, CGNAT) to notifiers, e.g. a WhatsApp gateway on the LAN.
func AllowNetworks(nets []netip.Prefix) {
	cp := append([]netip.Prefix(nil), nets...)
	allowNets.Store(&cp)
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// permitted reports whether notifiers may connect to ip.
func permitted(ip netip.Addr) bool {
	ip = ip.Unmap()
	if p := allowNets.Load(); p != nil {
		for _, n := range *p {
			if n.Contains(ip) {
				return true
			}
		}
	}
	internal := ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() || cgnat.Contains(ip) ||
		(ip.Is4() && ip.As4()[0] == 0)
	return !internal
}

func guardDial(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return err
	}
	if !permitted(ip) {
		return fmt.Errorf("%s: %w", host, errBlockedAddr)
	}
	return nil
}

var dialer = &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second, Control: guardDial}

var client = &http.Client{
	Timeout: 15 * time.Second,
	Transport: &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		DialContext:         dialer.DialContext,
		TLSHandshakeTimeout: 10 * time.Second,
		MaxIdleConns:        20,
		IdleConnTimeout:     90 * time.Second,
	},
}
