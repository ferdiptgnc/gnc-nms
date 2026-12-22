package alerting

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"gncnms/internal/clients"
	"gncnms/internal/status"
	"gncnms/internal/store"
)

var poolRule = store.Rule{Name: "Pool DHCP", Kind: KindDHCPPool, Severity: "warning", Enabled: true,
	Params: store.RuleParams{Threshold: 90}}

func (f *fixture) pools(at time.Duration, pools ...clients.PoolUsage) clients.PoolOutcome {
	return clients.PoolOutcome{Device: f.dev, Pools: pools, At: f.t0.Add(at)}
}

func pool(name string, used, size int) clients.PoolUsage {
	return clients.PoolUsage{Name: name, Used: used, Size: size, Percent: float64(used) / float64(size) * 100}
}

func TestValidateDHCPPool(t *testing.T) {
	rule := func(th float64) store.Rule {
		return store.Rule{Kind: KindDHCPPool, Params: store.RuleParams{Threshold: th}}
	}
	for _, th := range []float64{0, -1, 101} {
		if err := Validate(rule(th)); err == nil || err.Error() != "threshold harus 1–100 untuk pool DHCP" {
			t.Errorf("threshold %v: %v", th, err)
		}
	}
	for _, th := range []float64{90, 100} {
		if err := Validate(rule(th)); err != nil {
			t.Errorf("threshold %v: %v", th, err)
		}
	}
}

func TestPoolAlertFiresAndResolves(t *testing.T) {
	f := setup(t, poolRule)
	ctx := context.Background()
	f.eng.HandlePools(ctx, f.pools(0, pool("pool-tamu", 10, 11), pool("pool-kantor", 4, 245)))
	as := f.open(t)
	if len(as) != 1 || as[0].Subject != fmt.Sprintf("dhcp_pool_usage:%d:pool-tamu", f.dev.ID) {
		t.Fatalf("open alerts %+v", as)
	}
	if !strings.Contains(as[0].Title, "Pool DHCP penuh") || !strings.Contains(as[0].Title, "pool pool-tamu") {
		t.Fatalf("title %q", as[0].Title)
	}
	if !strings.Contains(as[0].Details, "terpakai 10 dari 11 alamat (90.9%), batas 90%") {
		t.Fatalf("details %q", as[0].Details)
	}
	if m := f.rec.last(); f.rec.count() != 1 || m.Resolved || m.Title != as[0].Title {
		t.Fatalf("fired message %d %+v", f.rec.count(), m)
	}
	f.eng.HandlePools(ctx, f.pools(5*time.Minute, pool("pool-tamu", 5, 11), pool("pool-kantor", 4, 245)))
	if as := f.open(t); len(as) != 0 {
		t.Fatalf("still open %+v", as)
	}
	if m := f.rec.last(); f.rec.count() != 2 || !m.Resolved || !strings.Contains(m.Title, "pool pool-tamu") {
		t.Fatalf("resolved message %d %+v", f.rec.count(), m)
	}
}

func TestPoolAlertWaitsForSeconds(t *testing.T) {
	r := poolRule
	r.Params.ForSeconds = 600
	f := setup(t, r)
	ctx := context.Background()
	full := pool("pool-tamu", 10, 11)
	f.eng.HandlePools(ctx, f.pools(0, full))
	f.eng.HandlePools(ctx, f.pools(5*time.Minute, full))
	if as := f.open(t); len(as) != 0 {
		t.Fatalf("fired before for_seconds: %+v", as)
	}
	f.eng.HandlePools(ctx, f.pools(10*time.Minute, full))
	as := f.open(t)
	if len(as) != 1 || f.rec.count() != 1 {
		t.Fatalf("not fired after for_seconds: %+v", as)
	}
	if !strings.Contains(as[0].Details, "batas 90% selama 10 menit") {
		t.Fatalf("details %q", as[0].Details)
	}
}

func TestPoolAlertVanishedPoolClosesSilently(t *testing.T) {
	f := setup(t, poolRule)
	ctx := context.Background()
	f.eng.HandlePools(ctx, f.pools(0, pool("pool-tamu", 10, 11), pool("pool-kantor", 4, 245)))
	f.eng.HandlePools(ctx, f.pools(time.Minute, pool("pool-kantor", 4, 245)))
	if as := f.open(t); len(as) != 0 {
		t.Fatalf("still open %+v", as)
	}
	if f.rec.count() != 1 {
		t.Fatalf("dispatches = %d, want 1 (no resolve notice)", f.rec.count())
	}
}

// A health poll knows nothing about pools: it must not close their alerts.
func TestHandleOutcomeLeavesPoolAlerts(t *testing.T) {
	f := setup(t, poolRule)
	ctx := context.Background()
	f.eng.HandlePools(ctx, f.pools(0, pool("pool-tamu", 10, 11)))
	f.eng.HandleOutcome(ctx, f.outcome(time.Minute, status.Up))
	if as := f.open(t); len(as) != 1 {
		t.Fatalf("health poll closed the pool alert: %+v", as)
	}
}

func TestReconcilePoolsClosesIneligible(t *testing.T) {
	f := setup(t, poolRule, downRule)
	ctx := context.Background()
	f.eng.HandlePools(ctx, f.pools(0, pool("pool-tamu", 10, 11)))
	f.eng.HandleOutcome(ctx, f.outcome(0, status.Down))
	if as := f.open(t); len(as) != 2 {
		t.Fatalf("setup: open %+v", as)
	}
	sent := f.rec.count()
	f.eng.ReconcilePools(ctx, map[int64]bool{f.dev.ID: true}, f.t0.Add(time.Minute))
	if as := f.open(t); len(as) != 2 {
		t.Fatalf("eligible device's alert closed: %+v", as)
	}
	f.eng.ReconcilePools(ctx, map[int64]bool{}, f.t0.Add(2*time.Minute))
	as := f.open(t)
	if len(as) != 1 || !strings.HasPrefix(as[0].Subject, "device_down:") {
		t.Fatalf("open after reconcile %+v", as)
	}
	if f.rec.count() != sent {
		t.Fatalf("dispatches = %d, want %d (no resolve notice)", f.rec.count(), sent)
	}
}
