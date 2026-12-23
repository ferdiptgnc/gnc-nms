package alerting

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"gncnms/internal/notify"
	"gncnms/internal/poller"
	"gncnms/internal/secret"
	"gncnms/internal/status"
	"gncnms/internal/store"
	"gncnms/internal/testutil"
	"gncnms/internal/vendor"
)

type sent struct {
	tenant, device int64
	m              notify.Message
}

type recorder struct {
	mu   sync.Mutex
	msgs []sent
}

func (r *recorder) send(_ context.Context, tenantID, deviceID int64, m notify.Message) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.msgs = append(r.msgs, sent{tenantID, deviceID, m})
}

func (r *recorder) count() int { r.mu.Lock(); defer r.mu.Unlock(); return len(r.msgs) }
func (r *recorder) last() notify.Message {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.msgs[len(r.msgs)-1].m
}

type fixture struct {
	st  *store.Store
	ten store.Tenant
	dev store.Device
	sc  store.Scope
	rec *recorder
	eng *Engine
	t0  time.Time
}

func setup(t *testing.T, rules ...store.Rule) *fixture {
	t.Helper()
	ctx := context.Background()
	box, _ := secret.New(make([]byte, 32))
	st := store.New(testutil.NewDB(t), box)
	ten, err := st.Tenants.Create(ctx, store.Tenant{Name: "PT Alpha", Slug: "alpha"})
	if err != nil {
		t.Fatal(err)
	}
	sc := store.Scope{TenantIDs: []int64{ten.ID}}
	dev, err := st.Devices.Create(ctx, sc, store.Device{TenantID: ten.ID, Hostname: "core-01", IP: "10.0.0.1", Tags: []string{"core"}}, store.WriteOpts{})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rules {
		r.TenantID = ten.ID
		if _, err := st.Rules.Create(ctx, sc, r); err != nil {
			t.Fatal(err)
		}
	}
	rec := &recorder{}
	return &fixture{st: st, ten: ten, dev: dev, sc: sc, rec: rec, eng: New(st, rec.send, nil),
		t0: time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC)}
}

func (f *fixture) outcome(at time.Duration, st string, evs ...status.Event) poller.Outcome {
	return poller.Outcome{
		Device: f.dev,
		Result: poller.Result{DeviceID: f.dev.ID, TenantID: f.ten.ID, At: f.t0.Add(at), ICMPOK: st != status.Down, SNMPOK: st != status.Down, SNMPEnabled: true},
		State:  status.State{Status: st},
		Events: evs,
	}
}

func (f *fixture) open(t *testing.T) []store.Alert {
	t.Helper()
	as, err := f.st.Alerts.List(context.Background(), f.sc, store.AlertFilter{Open: true})
	if err != nil {
		t.Fatal(err)
	}
	return as
}

var downRule = store.Rule{Name: "Perangkat down", Kind: KindDeviceDown, Severity: "critical", Enabled: true}

func TestDeviceDownFiresOnce(t *testing.T) {
	f := setup(t, downRule)
	ctx := context.Background()
	f.eng.HandleOutcome(ctx, f.outcome(0, status.Down, status.Event{Kind: "became_down", Reason: status.ReasonNoResponse}))
	f.eng.HandleOutcome(ctx, f.outcome(time.Minute, status.Down))
	f.eng.HandleOutcome(ctx, f.outcome(2*time.Minute, status.Down))
	if f.rec.count() != 1 {
		t.Fatalf("dispatches = %d, want 1", f.rec.count())
	}
	m := f.rec.last()
	if m.Title != "🔴 DOWN: core-01 (10.0.0.1)" || m.Resolved || m.Severity != "critical" {
		t.Fatalf("message %+v", m)
	}
	if !strings.Contains(m.Body, "PT Alpha") || !strings.Contains(m.Body, "10:00 WIB, 17 Dec 2026") {
		t.Fatalf("body %q", m.Body)
	}
	if as := f.open(t); len(as) != 1 || as[0].State != "firing" || as[0].DeviceID == nil || *as[0].DeviceID != f.dev.ID {
		t.Fatalf("open alerts %+v", as)
	}
}

func TestResolveNotifies(t *testing.T) {
	f := setup(t, downRule)
	ctx := context.Background()
	f.eng.HandleOutcome(ctx, f.outcome(0, status.Down, status.Event{Kind: "became_down"}))
	f.eng.HandleOutcome(ctx, f.outcome(12*time.Minute, status.Up, status.Event{Kind: "became_up"}))
	if f.rec.count() != 2 {
		t.Fatalf("dispatches = %d, want 2", f.rec.count())
	}
	m := f.rec.last()
	if m.Title != "✅ PULIH: core-01 (10.0.0.1)" || !m.Resolved || !strings.Contains(m.Body, "12 menit") {
		t.Fatalf("resolved message %+v", m)
	}
	if as := f.open(t); len(as) != 0 {
		t.Fatalf("still open: %+v", as)
	}
	f.eng.HandleOutcome(ctx, f.outcome(13*time.Minute, status.Up))
	if f.rec.count() != 2 {
		t.Fatal("resolved twice")
	}
}

func TestCPUForDuration(t *testing.T) {
	f := setup(t, store.Rule{Name: "CPU tinggi", Kind: KindCPUHigh, Severity: "warning", Enabled: true,
		Params: store.RuleParams{Threshold: 90, ForSeconds: 300}})
	ctx := context.Background()
	cpu := func(at time.Duration, v float64) poller.Outcome {
		o := f.outcome(at, status.Up)
		o.Result.Readings = []vendor.Reading{{Kind: "cpu", Index: "1", Value: v}, {Kind: "cpu", Index: "2", Value: v}}
		return o
	}
	f.eng.HandleOutcome(ctx, cpu(0, 95))
	f.eng.HandleOutcome(ctx, cpu(2*time.Minute, 95))
	if f.rec.count() != 0 || len(f.open(t)) != 0 {
		t.Fatal("fired before ForSeconds")
	}
	f.eng.HandleOutcome(ctx, cpu(5*time.Minute, 95))
	if f.rec.count() != 1 || !strings.HasPrefix(f.rec.last().Title, "🟠 CPU TINGGI: core-01") {
		t.Fatalf("after 300s: %d msgs %+v", f.rec.count(), f.rec.msgs)
	}
	// a dip below the threshold restarts the timer for the next episode
	f.eng.HandleOutcome(ctx, cpu(6*time.Minute, 40))
	f.eng.HandleOutcome(ctx, cpu(7*time.Minute, 95))
	f.eng.HandleOutcome(ctx, cpu(9*time.Minute, 95))
	if f.rec.count() != 2 || !f.rec.last().Resolved {
		t.Fatalf("expected only the resolve, got %d msgs", f.rec.count())
	}
}

func TestFlappingDoesNotFire(t *testing.T) {
	f := setup(t, downRule)
	ctx := context.Background()
	f.eng.HandleOutcome(ctx, f.outcome(0, status.Flapping, status.Event{Kind: "flapping_start"}))
	f.eng.HandleOutcome(ctx, f.outcome(time.Minute, status.Unreachable, status.Event{Kind: "unreachable"}))
	if f.rec.count() != 0 || len(f.open(t)) != 0 {
		t.Fatalf("flapping/unreachable fired: %+v", f.rec.msgs)
	}
	// an outage already open stays open (not resolved) while flapping
	f.eng.HandleOutcome(ctx, f.outcome(2*time.Minute, status.Down, status.Event{Kind: "became_down"}))
	f.eng.HandleOutcome(ctx, f.outcome(3*time.Minute, status.Flapping, status.Event{Kind: "flapping_start"}))
	if f.rec.count() != 1 || len(f.open(t)) != 1 {
		t.Fatalf("flapping resolved/fired: %d msgs, %d open", f.rec.count(), len(f.open(t)))
	}
}

func TestEngineRebuildsOpenAlerts(t *testing.T) {
	f := setup(t, downRule)
	ctx := context.Background()
	f.eng.HandleOutcome(ctx, f.outcome(0, status.Down, status.Event{Kind: "became_down"}))
	restarted := New(f.st, f.rec.send, nil)
	if err := restarted.Load(ctx); err != nil {
		t.Fatal(err)
	}
	restarted.HandleOutcome(ctx, f.outcome(time.Minute, status.Down))
	if f.rec.count() != 1 {
		t.Fatalf("re-fired after restart: %d", f.rec.count())
	}
	restarted.HandleOutcome(ctx, f.outcome(2*time.Minute, status.Up))
	if f.rec.count() != 2 || !f.rec.last().Resolved {
		t.Fatal("restarted engine did not resolve the loaded alert")
	}
}

func TestPortDownOnlyWhenAdminUp(t *testing.T) {
	f := setup(t, store.Rule{Name: "Port down", Kind: KindPortDown, Severity: "warning", Enabled: true})
	ctx := context.Background()
	o := f.outcome(0, status.Up)
	o.Ports = []store.Port{
		{ID: 0, IfIndex: 1, Name: "Gi1/0/1", Alias: "Pelanggan A", AdminStatus: 1, OperStatus: 2},
		{ID: 0, IfIndex: 2, Name: "Gi1/0/2", AdminStatus: 2, OperStatus: 2}, // shut down on purpose
		{ID: 0, IfIndex: 3, Name: "Gi1/0/3", AdminStatus: 1, OperStatus: 1},
	}
	f.eng.HandleOutcome(ctx, o)
	if f.rec.count() != 1 || !strings.Contains(f.rec.last().Title, "Gi1/0/1") {
		t.Fatalf("msgs %+v", f.rec.msgs)
	}
	// SNMP failing: port state unknown → nothing resolves
	o2 := f.outcome(time.Minute, status.Up)
	o2.Result.SNMPOK = false
	f.eng.HandleOutcome(ctx, o2)
	if len(f.open(t)) != 1 {
		t.Fatal("port alert resolved while SNMP was failing")
	}
}

func TestRuleScopeByTag(t *testing.T) {
	f := setup(t, store.Rule{Name: "Down edge saja", Kind: KindDeviceDown, Severity: "critical", Enabled: true,
		Scope: store.RuleScope{Tags: []string{"edge"}}})
	f.eng.HandleOutcome(context.Background(), f.outcome(0, status.Down, status.Event{Kind: "became_down"}))
	if f.rec.count() != 0 {
		t.Fatal("rule scoped to tag 'edge' fired for a 'core' device")
	}
}

func TestIfErrorsUsesPreviousResult(t *testing.T) {
	f := setup(t, store.Rule{Name: "Error port", Kind: KindIfErrors, Severity: "warning", Enabled: true,
		Params: store.RuleParams{Threshold: 10}})
	ctx := context.Background()
	at := func(d time.Duration, errs uint64) poller.Outcome {
		o := f.outcome(d, status.Up)
		o.Result.Ifaces = []poller.IfStat{{Index: 1, Name: "ether1", InErrors: errs}}
		o.Ports = []store.Port{{IfIndex: 1, Name: "ether1", AdminStatus: 1, OperStatus: 1}}
		return o
	}
	f.eng.HandleOutcome(ctx, at(0, 1_000_000)) // first sample: no rate
	if f.rec.count() != 0 {
		t.Fatal("fired on first sample")
	}
	f.eng.HandleOutcome(ctx, at(time.Minute, 1_000_600)) // 600 errors/min
	if f.rec.count() != 1 || !strings.Contains(f.rec.last().Body, "600") {
		t.Fatalf("msgs %+v", f.rec.msgs)
	}
}

func TestDefaultRules(t *testing.T) {
	rs := DefaultRules(7)
	kinds := map[string]bool{}
	for _, r := range rs {
		if r.TenantID != 7 {
			t.Fatal("tenant not set")
		}
		kinds[r.Kind] = r.Enabled
	}
	if !kinds[KindDeviceDown] || kinds[KindPortDown] || !kinds[KindCPUHigh] {
		t.Fatalf("defaults %v", kinds)
	}
}

func TestNotifyFailureRecorded(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if _, err := f.st.Channels.Create(ctx, f.sc, store.Channel{TenantID: f.ten.ID, Kind: "webhook", Name: "NOC hook",
		Config: []byte(`{"url":"http://127.0.0.1:1/hook"}`), Enabled: true}); err != nil {
		t.Fatal(err)
	}
	send := ChannelSender(f.st, nil)
	send(ctx, f.ten.ID, f.dev.ID, notify.Message{Title: "x"})
	evs, err := f.st.Events.List(ctx, f.sc, f.dev.ID, 10)
	if err != nil || len(evs) != 1 || evs[0].Kind != "notify_failed" || !strings.Contains(evs[0].Message, "NOC hook") {
		t.Fatalf("events %+v err %v", evs, err)
	}
}
