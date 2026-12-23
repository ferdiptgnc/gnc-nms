package forecast

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"gncnms/internal/alerting"
	"gncnms/internal/metrics"
	"gncnms/internal/store"
)

const (
	slots      = 30              // 29 complete local days, then today
	firstRun   = 2 * time.Minute // lets the first polls land after a start
	minToday   = 5 * time.Minute // a younger day is left out
	day        = 24 * time.Hour  // query step: one point per day
	portLimit  = 80              // % of speed, without an if_util_high rule
	memLimit   = 90              // %, without a mem_high rule
	poolLimit  = 100             // %: the pool is full
	fresh      = 4               // the newest slots, one of which needs data
	portMax    = 105             // % of speed; above it a port value is a glitch
	errBytes   = 500             // of a run's error text that is stored
	poolExpr   = `max_over_time(gnc_dhcp_pool_used_percent{%s}[%s])`
	portInExpr = `max_over_time((rate(gnc_if_in_octets_total{%s}[5m])*8)[%s:5m])`
	// portOutExpr is the other direction; the busier one counts, day by day.
	portOutExpr = `max_over_time((rate(gnc_if_out_octets_total{%s}[5m])*8)[%s:5m])`
	memExpr     = `max_over_time((max by (device) (gnc_mem_used_percent{%s}))[%s:5m])`
)

// Querier reads time series; *metrics.VM implements it.
type Querier interface {
	QueryRange(ctx context.Context, promql string, start, end time.Time, step time.Duration) ([]metrics.LabeledSeries, error)
}

// Job recomputes every tenant's capacity forecasts.
type Job struct {
	st   *store.Store
	q    Querier
	loc  *time.Location
	log  *slog.Logger
	mu   sync.Mutex // one run at a time
	kick chan struct{}
}

// NewJob returns a job whose days are cut in loc.
func NewJob(st *store.Store, q Querier, loc *time.Location, log *slog.Logger) *Job {
	return &Job{st: st, q: q, loc: loc, log: log, kick: make(chan struct{}, 1)}
}

// Kick asks Run for a run now. It never blocks; kicks during a run queue
// exactly one more.
func (j *Job) Kick() {
	select {
	case j.kick <- struct{}{}:
	default:
	}
}

// Run runs the job 2 minutes after the start, then every interval and on each
// Kick, until ctx ends.
func (j *Job) Run(ctx context.Context, interval time.Duration) {
	t := time.NewTimer(firstRun)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-j.kick:
		}
		if err := j.RunOnce(ctx, time.Now()); err != nil && ctx.Err() == nil {
			j.log.Warn("forecast: run failed", "err", err)
		}
		t.Reset(interval)
	}
}

// RunOnce replaces the forecasts of every tenant. A tenant that fails keeps its
// previous rows and is named in the returned error; the others still run.
func (j *Job) RunOnce(ctx context.Context, now time.Time) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	all := store.Scope{All: true}
	tenants, err := j.st.Tenants.List(ctx, all)
	if err != nil {
		return fmt.Errorf("list tenants: %w", err)
	}
	active, err := j.st.Devices.AllActive(ctx)
	if err != nil {
		return fmt.Errorf("list devices: %w", err)
	}
	devices := map[int64]map[string]store.Device{} // tenant → "device" label
	for _, d := range active {
		if devices[d.TenantID] == nil {
			devices[d.TenantID] = map[string]store.Device{}
		}
		devices[d.TenantID][strconv.FormatInt(d.ID, 10)] = d
	}

	w := newWindow(now.In(j.loc))
	var errs []error
	for _, t := range tenants {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(errs, err)...)
		}
		items, err := j.tenant(ctx, w, t.ID, devices[t.ID])
		if err == nil {
			err = j.st.Forecasts.Replace(ctx, t.ID, items)
		}
		if err != nil {
			j.log.Warn("forecast: tenant keeps its previous rows", "tenant", t.ID, "err", err)
			errs = append(errs, fmt.Errorf("tenant %d (%s): %w", t.ID, t.Name, err))
			// A shutdown is not a failed run.
			if ctx.Err() == nil {
				j.markFailed(ctx, t.ID, err)
			}
		}
	}
	return errors.Join(errs...)
}

// markFailed records a tenant's failed run, so that its old rows are shown as
// stale. It is best effort.
func (j *Job) markFailed(ctx context.Context, tenantID int64, cause error) {
	msg := cause.Error()
	// Cutting may split a character, which PostgreSQL would refuse.
	msg = strings.ToValidUTF8(msg[:min(len(msg), errBytes)], "")
	if err := j.st.Forecasts.MarkFailed(ctx, tenantID, msg); err != nil {
		j.log.Warn("forecast: record failed run", "tenant", tenantID, "err", err)
	}
}

// window is the 30 days of one run.
type window struct {
	now             time.Time // in the job's zone
	start, midnight time.Time // first and last full-day evaluation times
}

func newWindow(now time.Time) window {
	y, m, d := now.Date()
	// A value at a midnight is the maximum of the day before it, so the
	// midnight of D-28 stands for D-29, the oldest of the 30 days.
	return window{now: now,
		start:    time.Date(y, m, d-(slots-2), 0, 0, 0, 0, now.Location()),
		midnight: time.Date(y, m, d, 0, 0, 0, 0, now.Location())}
}

type seriesKey struct {
	device string
	sub    string // pool name, ifindex, or ""
}

// daily returns the 30 daily maxima of an expression per device and label sub
// ("" for none). expr takes the label selector and the window.
func (j *Job) daily(ctx context.Context, w window, expr, sel, sub string) (map[seriesKey][]float64, error) {
	out := map[seriesKey][]float64{}
	query := func(window string, start, end time.Time, slot func(ts float64) int) error {
		res, err := j.q.QueryRange(ctx, fmt.Sprintf(expr, sel, window), start, end, day)
		if err != nil {
			return err
		}
		for _, s := range res {
			k := seriesKey{device: s.Labels["device"]}
			if sub != "" {
				k.sub = s.Labels[sub]
			}
			for _, p := range s.Points {
				i := slot(p[0])
				if i < 0 || i >= slots {
					continue
				}
				if out[k] == nil {
					out[k] = gaps()
				}
				out[k][i] = higher(out[k][i], p[1])
			}
		}
		return nil
	}
	// Rounding absorbs the hour a DST change moves a step off midnight.
	err := query("1d", w.start, w.midnight, func(ts float64) int {
		return int(math.Round((ts - float64(w.start.Unix())) / day.Seconds()))
	})
	if err != nil {
		return nil, err
	}
	if today := w.now.Sub(w.midnight); today >= minToday {
		err = query(fmt.Sprintf("%ds", int(today.Seconds())), w.now, w.now, func(float64) int { return slots - 1 })
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// dropLowToday leaves today out until it reaches the last complete day with
// data. Traffic and leases follow the clock, so a maximum taken early in the
// day would bend the trend down and read as the current value.
func dropLowToday(ys []float64) {
	for i := len(ys) - 2; i >= 0; i-- {
		if !math.IsNaN(ys[i]) {
			if ys[len(ys)-1] < ys[i] {
				ys[len(ys)-1] = math.NaN()
			}
			return
		}
	}
}

// gaps returns 30 days without data.
func gaps() []float64 {
	ys := make([]float64, slots)
	for i := range ys {
		ys[i] = math.NaN()
	}
	return ys
}

// higher is the larger of two values, where NaN means no value.
func higher(a, b float64) float64 {
	if math.IsNaN(a) || b > a {
		return b
	}
	return a
}

// tenant computes one tenant's items. devices holds its active devices by the
// "device" label; series of any other device are skipped.
func (j *Job) tenant(ctx context.Context, w window, tenantID int64, devices map[string]store.Device) ([]store.Forecast, error) {
	if len(devices) == 0 {
		return nil, nil
	}
	rules, err := j.st.Rules.Enabled(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("rules: %w", err)
	}
	sel := fmt.Sprintf(`tenant="%d"`, tenantID)
	pools, err := j.daily(ctx, w, poolExpr, sel, "pool")
	if err != nil {
		return nil, fmt.Errorf("pool query: %w", err)
	}
	in, err := j.daily(ctx, w, portInExpr, sel, "ifindex")
	if err != nil {
		return nil, fmt.Errorf("port in query: %w", err)
	}
	out, err := j.daily(ctx, w, portOutExpr, sel, "ifindex")
	if err != nil {
		return nil, fmt.Errorf("port out query: %w", err)
	}
	memory, err := j.daily(ctx, w, memExpr, sel, "")
	if err != nil {
		return nil, fmt.Errorf("memory query: %w", err)
	}

	var items []store.Forecast
	add := func(d store.Device, kind, subject string, ys []float64, threshold float64) {
		// ys always has all 30 slots: Crossing takes the last one for today.
		// Data that stopped (a deleted pool, an unreachable device) is not
		// extrapolated.
		if !slices.ContainsFunc(ys[slots-fresh:], func(y float64) bool { return !math.IsNaN(y) }) {
			return
		}
		dropLowToday(ys)
		f, ok := LinearFit(ys)
		if !ok || !StillRising(ys, f) {
			return
		}
		at, ok := Crossing(f, threshold, w.now)
		if !ok {
			return
		}
		items = append(items, store.Forecast{DeviceID: d.ID, Kind: kind, Subject: subject, Current: f.Current,
			SlopePerDay: f.Slope, Threshold: threshold, CrossesAt: at, R2: f.R2, Points: ys, ComputedAt: w.now})
	}

	for k, ys := range pools {
		if d, ok := devices[k.device]; ok && k.sub != "" {
			add(d, "pool", k.sub, ys, poolLimit)
		}
	}
	for k, ys := range memory {
		if d, ok := devices[k.device]; ok {
			th, ok := alerting.Thresholds(rules, d)[alerting.KindMemHigh]
			if !ok {
				th = memLimit
			}
			add(d, "memory", "", ys, th)
		}
	}

	bps := in // the busier direction per day
	for k, ys := range out {
		if bps[k] == nil {
			bps[k] = ys
			continue
		}
		for i, y := range ys {
			if !math.IsNaN(y) {
				bps[k][i] = higher(bps[k][i], y)
			}
		}
	}
	ports := map[string]map[string]store.Port{} // device label → ifindex label
	for k, ys := range bps {
		d, ok := devices[k.device]
		if !ok {
			continue
		}
		if ports[k.device] == nil {
			list, err := j.st.Ports.ListByDevice(ctx, store.Scope{TenantIDs: []int64{tenantID}}, d.ID)
			if err != nil {
				return nil, fmt.Errorf("ports of device %d: %w", d.ID, err)
			}
			ports[k.device] = map[string]store.Port{}
			for _, p := range list {
				ports[k.device][strconv.Itoa(p.IfIndex)] = p
			}
		}
		p, ok := ports[k.device][k.sub]
		if !ok || p.SpeedBps <= 0 || p.OperStatus != 1 {
			continue
		}
		// Today's speed for every day: after an upgrade the old traffic is
		// measured against the new link.
		for i := range ys {
			ys[i] = ys[i] / float64(p.SpeedBps) * 100
			if ys[i] > portMax {
				ys[i] = math.NaN()
			}
		}
		th, ok := alerting.PortThreshold(rules, d, p.IfIndex)
		if !ok {
			th = portLimit
		}
		add(d, "port", "ifindex:"+k.sub, ys, th)
	}
	// The maps above give a random order, and rows with the same crossing day
	// are listed as inserted.
	slices.SortFunc(items, func(a, b store.Forecast) int {
		return cmp.Or(cmp.Compare(a.DeviceID, b.DeviceID), cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Subject, b.Subject))
	})
	return items, nil
}
