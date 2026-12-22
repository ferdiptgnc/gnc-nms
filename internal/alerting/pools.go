package alerting

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"gncnms/internal/clients"
)

// HandlePools evaluates the dhcp_pool_usage rules for the pools read from one
// device. Pools that vanished close their alerts silently. A failed read
// never gets here, so it changes nothing.
func (e *Engine) HandlePools(ctx context.Context, o clients.PoolOutcome) {
	d, at := o.Device, o.At
	if at.IsZero() {
		at = time.Now()
	}
	for _, r := range e.rulesFor(ctx, d.TenantID) {
		if r.Kind != KindDHCPPool || !appliesTo(r, d) {
			continue
		}
		seen := map[string]bool{}
		for _, p := range o.Pools {
			c := check{
				subject: KindDHCPPool + ":" + strconv.FormatInt(d.ID, 10) + ":" + p.Name,
				known:   true,
				firing:  p.Percent >= r.Params.Threshold,
				label:   "pool " + p.Name,
				detail: fmt.Sprintf("terpakai %d dari %d alamat (%s%%), batas %s%%%s",
					p.Used, p.Size, fmtNum(math.Round(p.Percent*10)/10), fmtNum(r.Params.Threshold), forText(r.Params)),
			}
			seen[c.subject] = true
			e.apply(ctx, r, d, c, at)
		}
		for _, oa := range e.openFor(d.ID, func(oa openAlert, subject string) bool { return oa.ruleID == r.ID && !seen[subject] }) {
			e.closeSilently(ctx, oa, at)
		}
	}
}

// ReconcilePools closes, silently, every open pool alert whose device is not
// in eligible (the enabled devices with an API credential): nothing reads its
// pools any more, so the alert would stay open forever.
func (e *Engine) ReconcilePools(ctx context.Context, eligible map[int64]bool, at time.Time) {
	prefix := KindDHCPPool + ":"
	e.mu.Lock()
	var stale []keyed
	for k, oa := range e.open {
		_, subject, _ := cutKey(k)
		if strings.HasPrefix(subject, prefix) && !eligible[oa.deviceID] {
			stale = append(stale, keyed{oa, k})
		}
	}
	e.mu.Unlock()
	for _, oa := range stale {
		e.closeSilently(ctx, oa, at)
	}
}
