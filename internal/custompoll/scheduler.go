package custompoll

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net"
	"strconv"
	"sync"
	"time"

	"gncnms/internal/poller"
	"gncnms/internal/snmpx"
	"gncnms/internal/status"
	"gncnms/internal/store"
)

// Scheduling constants.
const (
	tickEvery      = 5 * time.Second
	rebuildEvery   = 5 * time.Minute
	runTimeout     = 30 * time.Second
	requestTimeout = 5 * time.Second
	jitterFraction = 0.1
)

// Outcome is one poller's run on one device, for the alert engine.
type Outcome struct {
	Device store.Device
	Poller store.Poller
	Result RunResult
	At     time.Time
}

// Deps are the scheduler's collaborators.
type Deps struct {
	Store              *store.Store
	Writer             poller.Writer
	Dial               poller.DialFunc
	Log                *slog.Logger
	Workers, MaxSeries int
	Now                func() time.Time
	Rand               func() float64 // [0,1)
	OnRun              func(Outcome)
	// OnAssign receives, after every rebuild, the keys of the pollers
	// assigned to each active device.
	OnAssign func(active map[int64]map[string]bool)
}

type jobKey struct{ device, poller int64 }

type job struct {
	device store.Device
	poller store.Poller
	next   time.Time
	last   time.Time
}

// Scheduler runs custom pollers separately from the health poll: each
// (device, poller) pair on its own interval with jitter, one SNMP session
// per device at a time, a bounded worker pool, and a series budget per device.
type Scheduler struct {
	d   Deps
	sem chan struct{}
	wg  sync.WaitGroup

	mu       sync.Mutex
	jobs     map[jobKey]*job
	builtAt  time.Time
	dirty    bool
	inflight map[int64]bool
	series   map[jobKey]int  // series produced on the last run
	limited  map[jobKey]bool // last run hit a cap
}

// NewScheduler builds a scheduler.
func NewScheduler(d Deps) *Scheduler {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Rand == nil {
		d.Rand = rand.Float64
	}
	d.Workers = max(d.Workers, 1)
	if d.MaxSeries <= 0 {
		d.MaxSeries = 2000
	}
	return &Scheduler{d: d, sem: make(chan struct{}, d.Workers), jobs: map[jobKey]*job{}, dirty: true,
		inflight: map[int64]bool{}, series: map[jobKey]int{}, limited: map[jobKey]bool{}}
}

// Run dispatches due pollers every few seconds until ctx ends.
func (s *Scheduler) Run(ctx context.Context) {
	t := time.NewTicker(tickEvery)
	defer t.Stop()
	for {
		s.Tick(ctx)
		select {
		case <-ctx.Done():
			s.wg.Wait()
			return
		case <-t.C:
		}
	}
}

// Invalidate makes the next tick rebuild the assignments (poller changed).
func (s *Scheduler) Invalidate() {
	s.mu.Lock()
	s.dirty = true
	s.mu.Unlock()
}

// Tick rebuilds assignments when stale and starts one run per device that has
// due pollers and no run in flight. It does not wait for the runs.
func (s *Scheduler) Tick(ctx context.Context) {
	now := s.d.Now()
	s.mu.Lock()
	stale := s.dirty || now.Sub(s.builtAt) >= rebuildEvery
	s.mu.Unlock()
	if stale {
		if err := s.rebuild(ctx, now); err != nil {
			s.d.Log.Error("custom poll: load assignments", "err", err)
			return
		}
	}
	s.mu.Lock()
	due := map[int64][]store.Poller{}
	devs := map[int64]store.Device{}
	for k, j := range s.jobs {
		if !j.next.After(now) && !s.inflight[k.device] {
			due[k.device] = append(due[k.device], j.poller)
			devs[k.device] = j.device
		}
	}
	for id := range due {
		s.inflight[id] = true
	}
	s.mu.Unlock()
	for id, ps := range due {
		s.wg.Add(1)
		go s.dispatch(ctx, devs[id], ps)
	}
}

func (s *Scheduler) rebuild(ctx context.Context, now time.Time) error {
	ps, err := s.d.Store.Pollers.Enabled(ctx)
	if err != nil {
		return err
	}
	devs, err := s.d.Store.Devices.AllActive(ctx)
	if err != nil {
		return err
	}
	active := map[int64]map[string]bool{}
	s.mu.Lock()
	next := make(map[jobKey]*job, len(s.jobs))
	for _, d := range devs {
		for _, p := range ps {
			if !Matches(p.Scope, d) {
				continue
			}
			if active[d.ID] == nil {
				active[d.ID] = map[string]bool{}
			}
			active[d.ID][p.Key] = true
			k := jobKey{d.ID, p.ID}
			j, ok := s.jobs[k]
			if !ok || j.poller.IntervalSeconds != p.IntervalSeconds {
				j = &job{next: now.Add(time.Duration(s.d.Rand() * float64(interval(p))))}
			}
			j.device, j.poller = d, p
			next[k] = j
		}
	}
	for k := range s.jobs {
		if _, ok := next[k]; !ok {
			delete(s.series, k)
			delete(s.limited, k)
		}
	}
	s.jobs, s.builtAt, s.dirty = next, now, false
	s.mu.Unlock()
	if s.d.OnAssign != nil {
		s.d.OnAssign(active)
	}
	return nil
}

func interval(p store.Poller) time.Duration { return time.Duration(p.IntervalSeconds) * time.Second }

func (s *Scheduler) dispatch(ctx context.Context, d store.Device, ps []store.Poller) {
	defer s.wg.Done()
	defer func() { s.mu.Lock(); delete(s.inflight, d.ID); s.mu.Unlock() }()
	select {
	case s.sem <- struct{}{}:
	case <-ctx.Done():
		return
	}
	defer func() { <-s.sem }()
	start := s.d.Now()
	fresh, err := s.d.Store.Devices.ByID(ctx, d.ID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		s.dropDevice(d.ID)
		return
	case err != nil:
		s.d.Log.Warn("custom poll: load device", "device", d.ID, "err", err)
	case !runnable(fresh):
		// skipped this interval; checked again when next due
	default:
		s.RunDevice(ctx, fresh, ps)
	}
	s.reschedule(d.ID, ps, start)
}

// runnable reports whether a custom poll should reach the device now.
func runnable(d store.Device) bool {
	return !d.Disabled && d.SNMPCredentialID != nil && d.Status != status.Down && d.Status != status.Unreachable
}

func (s *Scheduler) reschedule(deviceID int64, ps []store.Poller, start time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range ps {
		if j, ok := s.jobs[jobKey{deviceID, p.ID}]; ok {
			j.last = start
			j.next = start.Add(time.Duration(float64(interval(p)) * (1 + jitterFraction*s.d.Rand())))
		}
	}
}

func (s *Scheduler) dropDevice(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.jobs {
		if k.device == id {
			delete(s.jobs, k)
			delete(s.series, k)
			delete(s.limited, k)
		}
	}
}

// RunDevice runs pollers on one device in one SNMP session and stores the
// results: samples, latest rows, run state, a poller_limited event the first
// time a cap is hit, and one OnRun call per poller.
func (s *Scheduler) RunDevice(ctx context.Context, d store.Device, ps []store.Poller) []Outcome {
	at := s.d.Now()
	results := s.collect(ctx, d, ps)

	s.mu.Lock()
	used := 0
	inBatch := map[int64]bool{}
	for _, p := range ps {
		inBatch[p.ID] = true
	}
	for k, n := range s.series {
		if k.device == d.ID && !inBatch[k.poller] {
			used += n
		}
	}
	s.mu.Unlock()
	budget := NewBudget(s.d.MaxSeries - used)

	outs := make([]Outcome, 0, len(ps))
	for i, p := range ps {
		r := results[i]
		samples, limited := Samples(d, p, r, at, budget)
		limited = limited || r.Truncated // max_rows cut the table: also shown as "dibatasi"
		if s.d.Writer != nil && len(samples) > 0 {
			if err := s.d.Writer.Write(ctx, samples); err != nil {
				s.d.Log.Warn("custom poll: write samples", "device", d.ID, "poller", p.Key, "err", err)
			}
		}
		k := jobKey{d.ID, p.ID}
		s.mu.Lock()
		wasLimited := s.limited[k]
		if r.Err == nil {
			s.series[k], s.limited[k] = len(samples), limited
		}
		s.mu.Unlock()
		if err := s.persist(ctx, d, p, r, at, limited); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				s.d.Log.Warn("custom poll: device or poller gone", "device", d.ID, "poller", p.Key, "err", err)
				s.dropDevice(d.ID)
				return outs
			}
			s.d.Log.Warn("custom poll: save", "device", d.ID, "poller", p.Key, "err", err)
		}
		if r.Err == nil && limited && !wasLimited {
			_ = s.d.Store.Events.Add(ctx, d.TenantID, &d.ID, "poller_limited",
				fmt.Sprintf("Poller %s dibatasi di perangkat %s", p.Name, d.Hostname))
		}
		o := Outcome{Device: d, Poller: p, Result: r, At: at}
		outs = append(outs, o)
		if s.d.OnRun != nil {
			s.d.OnRun(o)
		}
	}
	return outs
}

// DialDevice opens an SNMP session to a device with its stored credential,
// on its SNMP port (161 when unset), with the per-request timeout custom
// pollers use. The caller closes the client.
func DialDevice(ctx context.Context, st *store.Store, dial poller.DialFunc, d store.Device) (snmpx.Client, error) {
	if d.SNMPCredentialID == nil {
		return nil, errors.New("perangkat tidak punya kredensial SNMP")
	}
	auth, err := st.Credentials.Reveal(ctx, *d.SNMPCredentialID)
	if err != nil {
		return nil, fmt.Errorf("kredensial SNMP: %w", err)
	}
	port := d.SNMPPort
	if port == 0 {
		port = 161
	}
	return dial(net.JoinHostPort(d.IP, strconv.Itoa(port)), auth, requestTimeout)
}

func (s *Scheduler) collect(ctx context.Context, d store.Device, ps []store.Poller) []RunResult {
	fail := func(err error) []RunResult {
		out := make([]RunResult, len(ps))
		for i := range out {
			out[i] = RunResult{Err: err}
		}
		return out
	}
	c, err := DialDevice(ctx, s.d.Store, s.d.Dial, d)
	if err != nil {
		return fail(err)
	}
	defer c.Close()
	rctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	return RunBatch(rctx, c, ps)
}

func (s *Scheduler) persist(ctx context.Context, d store.Device, p store.Poller, r RunResult, at time.Time, limited bool) error {
	st := store.PollerState{DeviceID: d.ID, PollerID: p.ID, LastRunAt: at, DurationMs: int(r.Duration.Milliseconds())}
	if r.Err != nil {
		st.LastError = r.Err.Error()
		return s.d.Store.Pollers.SaveState(ctx, st)
	}
	rows := make([]store.PollerRow, len(r.Rows))
	for i, row := range r.Rows {
		rows[i] = store.PollerRow{Index: row.Index, Values: row.Values}
	}
	if err := s.d.Store.Pollers.ReplaceRows(ctx, d.TenantID, d.ID, p.ID, rows, at); err != nil {
		return err
	}
	st.LastOKAt, st.Rows, st.Limited = &at, len(r.Rows), limited
	return s.d.Store.Pollers.SaveState(ctx, st)
}
