package poller

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"gncnms/internal/metrics"
	"gncnms/internal/snmpx"
	"gncnms/internal/status"
	"gncnms/internal/store"
)

// Writer stores samples (VictoriaMetrics in production).
type Writer interface {
	Write(ctx context.Context, s []metrics.Sample) error
}

// Deps are the scheduler's collaborators.
type Deps struct {
	Store  *store.Store
	Writer Writer
	Dial   DialFunc
	Ping   Pinger
	// Poll overrides PollDevice (tests).
	Poll func(ctx context.Context, d store.Device, a *snmpx.Auth) Result
	Log  *slog.Logger
	// StatusConfig overrides the defaults; DownAfter comes from the tenant.
	StatusConfig status.Config
}

// Outcome is what subscribers (alert engine, live stream) receive per poll.
type Outcome struct {
	Device store.Device
	Result Result
	State  status.State
	Events []status.Event
	Ports  []store.Port
}

type counters struct {
	in, out uint64
	at      time.Time
}

// Scheduler polls every active device each interval with a worker pool.
type Scheduler struct {
	deps     Deps
	interval time.Duration
	workers  int
	// OnResult is called after each device poll is persisted.
	OnResult func(Outcome)
	// OnCycle is called at the end of every poll cycle.
	OnCycle func(at time.Time)

	mu        sync.Mutex
	inflight  map[int64]bool
	lastStart map[int64]time.Time
	prev      map[int64]map[int]counters
}

// NewScheduler builds a scheduler.
func NewScheduler(deps Deps, interval time.Duration, workers int) *Scheduler {
	if deps.Log == nil {
		deps.Log = slog.Default()
	}
	if deps.StatusConfig.DownAfter == 0 {
		deps.StatusConfig = status.DefaultConfig()
	}
	if deps.Poll == nil {
		deps.Poll = func(ctx context.Context, d store.Device, a *snmpx.Auth) Result {
			return PollDevice(ctx, d, a, deps.Dial, deps.Ping)
		}
	}
	return &Scheduler{deps: deps, interval: interval, workers: max(workers, 1),
		inflight: map[int64]bool{}, lastStart: map[int64]time.Time{}, prev: map[int64]map[int]counters{}}
}

// Run polls until ctx ends.
func (s *Scheduler) Run(ctx context.Context) {
	t := time.NewTicker(s.interval)
	defer t.Stop()
	for {
		s.RunCycle(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// RunCycle polls all active devices once and waits for completion.
func (s *Scheduler) RunCycle(ctx context.Context) {
	devs, err := s.deps.Store.Devices.AllActive(ctx)
	if err != nil {
		s.deps.Log.Error("load devices", "err", err)
		return
	}
	jobs := make(chan store.Device)
	var wg sync.WaitGroup
	for i := 0; i < min(s.workers, max(len(devs), 1)); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for d := range jobs {
				if _, err := s.process(ctx, d); err != nil {
					s.deps.Log.Warn("poll", "device", d.ID, "err", err)
				}
			}
		}()
	}
	for _, d := range devs {
		select {
		case jobs <- d:
		case <-ctx.Done():
		}
	}
	close(jobs)
	wg.Wait()
	if s.OnCycle != nil {
		s.OnCycle(time.Now())
	}
}

// PollNow polls one device immediately.
func (s *Scheduler) PollNow(ctx context.Context, deviceID int64) (Outcome, error) {
	d, err := s.deps.Store.Devices.ByID(ctx, deviceID)
	if err != nil {
		return Outcome{}, err
	}
	return s.process(ctx, d)
}

func (s *Scheduler) process(ctx context.Context, d store.Device) (Outcome, error) {
	now := time.Now()
	s.mu.Lock()
	if s.inflight[d.ID] {
		s.mu.Unlock()
		_ = s.deps.Store.Events.Add(ctx, d.TenantID, &d.ID, "poll_late", "Polling sebelumnya belum selesai; siklus ini dilewati")
		return Outcome{}, fmt.Errorf("previous poll still running")
	}
	last, seen := s.lastStart[d.ID]
	s.inflight[d.ID], s.lastStart[d.ID] = true, now
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.inflight, d.ID); s.mu.Unlock() }()
	if seen && now.Sub(last) > s.interval+s.interval/2 && now.Sub(last) < 10*s.interval {
		_ = s.deps.Store.Events.Add(ctx, d.TenantID, &d.ID, "poll_late",
			fmt.Sprintf("Polling terlambat %ds dari jadwal", int(now.Sub(last).Seconds()-s.interval.Seconds())))
	}

	var auth *snmpx.Auth
	if d.SNMPCredentialID != nil {
		a, err := s.deps.Store.Credentials.Reveal(ctx, *d.SNMPCredentialID)
		if err == nil {
			auth = &a
		}
	}
	pctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	r := s.deps.Poll(pctx, d, auth)
	cancel()

	parentDown := false
	if d.ParentID != nil {
		if p, err := s.deps.Store.Devices.ByID(ctx, *d.ParentID); err == nil {
			parentDown = p.Status == status.Down || p.Status == status.Unreachable
		}
	}
	var prev status.State
	_ = json.Unmarshal(d.StatusState, &prev)
	cfg := s.deps.StatusConfig
	if d.TenantDownAfter > 0 {
		cfg.DownAfter = d.TenantDownAfter
	}
	st, evs := status.Next(cfg, prev, status.Observation{
		At: r.At, ICMPOK: r.ICMPOK, SNMPOK: r.SNMPOK, SNMPEnabled: r.SNMPEnabled, Uptime: r.Sys.Uptime, ParentDown: parentDown,
	})
	stJSON, _ := json.Marshal(st)
	upd := store.StatusUpdate{Status: st.Status, Reason: st.Reason, State: stJSON, PolledAt: r.At,
		PollMs: int(r.Duration.Milliseconds()), RTTms: r.RTTms, Loss: r.Loss}
	if r.SNMPOK {
		upd.UptimeS = int64(r.Sys.Uptime / 100)
		upd.Identity = &store.DeviceIdentity{Vendor: r.Identity.Vendor, OS: r.Identity.OS, Model: r.Identity.Model,
			Version: r.Identity.Version, Serial: r.Identity.Serial, SysName: r.Sys.Name, SysDescr: r.Sys.Descr,
			SysObjectID: r.Sys.ObjectID, Location: r.Sys.Location}
	}
	if err := s.deps.Store.Devices.SaveStatus(ctx, d.ID, upd); err != nil {
		return Outcome{}, err
	}
	for _, e := range evs {
		_ = s.deps.Store.Events.Add(ctx, d.TenantID, &d.ID, e.Kind, EventMessage(e))
	}

	var ports []store.Port
	if r.SNMPOK {
		ports = s.portRows(d.ID, r)
		if err := s.deps.Store.Ports.Upsert(ctx, d.TenantID, d.ID, ports); err != nil {
			return Outcome{}, err
		}
		sensors := make([]store.Sensor, 0, len(r.Readings))
		for _, rd := range r.Readings {
			sensors = append(sensors, store.Sensor{Kind: rd.Kind, Idx: rd.Index, Descr: rd.Descr, Unit: rd.Unit, Value: rd.Value})
		}
		if err := s.deps.Store.Sensors.Upsert(ctx, d.TenantID, d.ID, sensors); err != nil {
			return Outcome{}, err
		}
	}
	if s.deps.Writer != nil {
		if err := s.deps.Writer.Write(ctx, Samples(r)); err != nil {
			s.deps.Log.Warn("write samples", "device", d.ID, "err", err)
		}
	}
	d.Status, d.StatusReason = st.Status, st.Reason
	out := Outcome{Device: d, Result: r, State: st, Events: evs, Ports: ports}
	if s.OnResult != nil {
		s.OnResult(out)
	}
	return out, nil
}

// portRows converts interface counters to rows with rates from the previous poll.
func (s *Scheduler) portRows(deviceID int64, r Result) []store.Port {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.prev[deviceID]
	next := make(map[int]counters, len(r.Ifaces))
	rows := make([]store.Port, 0, len(r.Ifaces))
	for _, i := range r.Ifaces {
		p := store.Port{IfIndex: i.Index, Name: i.Name, Alias: i.Alias, Descr: i.Descr, Type: i.Type,
			SpeedBps: int64(i.SpeedBps), AdminStatus: i.Admin, OperStatus: i.Oper, MAC: i.MAC}
		if c, ok := prev[i.Index]; ok {
			if dt := r.At.Sub(c.at).Seconds(); dt > 0 && i.InOctets >= c.in && i.OutOctets >= c.out {
				p.InBps = float64(i.InOctets-c.in) * 8 / dt
				p.OutBps = float64(i.OutOctets-c.out) * 8 / dt
			}
		}
		next[i.Index] = counters{in: i.InOctets, out: i.OutOctets, at: r.At}
		rows = append(rows, p)
	}
	s.prev[deviceID] = next
	return rows
}

// EventMessage renders an Indonesian event log line.
func EventMessage(e status.Event) string {
	switch e.Kind {
	case "became_up":
		return "Perangkat UP"
	case "became_down":
		return "Perangkat DOWN (tidak merespons ping maupun SNMP)"
	case "became_warning":
		return "Perangkat tidak stabil: satu siklus polling gagal"
	case "unreachable":
		return "Perangkat tidak terjangkau karena perangkat induk down"
	case "flapping_start":
		return "Perangkat flapping (naik-turun berulang); notifikasi ditahan"
	case "flapping_end":
		return "Flapping berhenti; status kembali stabil"
	case "rebooted":
		return "Perangkat reboot (sysUpTime ter-reset)"
	}
	return e.Kind
}
