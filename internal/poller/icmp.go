package poller

import (
	"context"
	"os"
	"time"

	probing "github.com/prometheus-community/pro-bing"
)

// Pinger measures ICMP reachability.
type Pinger interface {
	// Ping sends count echo requests and returns average RTT (ms) and loss ratio (0..1).
	Ping(ctx context.Context, host string, count int) (rttMs float64, loss float64, err error)
}

type icmpPinger struct{ privileged bool }

// NewICMP returns a Pinger using raw sockets when running as root and
// unprivileged datagram sockets otherwise.
func NewICMP() Pinger { return icmpPinger{privileged: os.Geteuid() == 0} }

func (p icmpPinger) Ping(ctx context.Context, host string, count int) (float64, float64, error) {
	pg, err := probing.NewPinger(host)
	if err != nil {
		return 0, 1, err
	}
	pg.Count = count
	pg.Interval = 200 * time.Millisecond
	pg.Timeout = time.Duration(count)*200*time.Millisecond + 2*time.Second
	pg.SetPrivileged(p.privileged)
	if err := pg.RunWithContext(ctx); err != nil {
		return 0, 1, err
	}
	st := pg.Statistics()
	return float64(st.AvgRtt.Microseconds()) / 1000, st.PacketLoss / 100, nil
}
