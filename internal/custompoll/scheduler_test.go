package custompoll

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"gncnms/internal/metrics"
	"gncnms/internal/secret"
	"gncnms/internal/snmpx"
	"gncnms/internal/store"
	"gncnms/internal/testutil"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type memWriter struct {
	mu      sync.Mutex
	samples []metrics.Sample
}

func (w *memWriter) Write(_ context.Context, s []metrics.Sample) error {
	w.mu.Lock()
	w.samples = append(w.samples, s...)
	w.mu.Unlock()
	return nil
}

type dialer struct {
	mu    sync.Mutex
	hosts []string
	data  map[string]snmpx.Value
	hook  func(host string)
}

func (d *dialer) dial(host string, _ snmpx.Auth, _ time.Duration) (snmpx.Client, error) {
	d.mu.Lock()
	d.hosts = append(d.hosts, host)
	hook := d.hook
	d.mu.Unlock()
	if hook != nil {
		hook(host)
	}
	return snmpx.NewFake(d.data), nil
}

func (d *dialer) count() int { d.mu.Lock(); defer d.mu.Unlock(); return len(d.hosts) }

type env struct {
	t      *testing.T
	st     *store.Store
	tenant store.Tenant
	cred   store.Credential
	clk    *clock
	dial   *dialer
	w      *memWriter
	logs   *bytes.Buffer
	runs   []Outcome
	mu     sync.Mutex
	s      *Scheduler
}

func opticalData(rows int) map[string]snmpx.Value {
	m := map[string]snmpx.Value{}
	for i := 1; i <= rows; i++ {
		m[fmt.Sprintf("%s.2.%d", optEntry, i)] = snmpx.Str(fmt.Sprintf("sfp%d", i))
		m[fmt.Sprintf("%s.10.%d", optEntry, i)] = snmpx.Int(int64(-7000 - i))
	}
	m[".1.3.6.1.4.1.14988.1.1.6.1.0"] = snmpx.Uint(17)
	return m
}

func newEnv(t *testing.T, maxSeries int) *env {
	t.Helper()
	box, _ := secret.New(make([]byte, 32))
	st := store.New(testutil.NewDB(t), box)
	ctx := context.Background()
	ten, err := st.Tenants.Create(ctx, store.Tenant{Name: "PT Alpha", Slug: "alpha"})
	if err != nil {
		t.Fatal(err)
	}
	cred, err := st.Credentials.Create(ctx, store.Scope{All: true}, store.Credential{TenantID: ten.ID, Name: "c",
		Auth: snmpx.Auth{Version: "2c", Community: "public"}})
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, st: st, tenant: ten, cred: cred, clk: &clock{t: time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)},
		dial: &dialer{data: opticalData(3)}, w: &memWriter{}, logs: &bytes.Buffer{}}
	e.s = NewScheduler(Deps{Store: st, Writer: e.w, Dial: e.dial.dial,
		Log: slog.New(slog.NewTextHandler(&lockedBuf{b: e.logs}, nil)), Workers: 4, MaxSeries: maxSeries,
		Now: e.clk.Now, Rand: func() float64 { return 0 },
		OnRun: func(o Outcome) { e.mu.Lock(); e.runs = append(e.runs, o); e.mu.Unlock() }})
	return e
}

type lockedBuf struct {
	mu sync.Mutex
	b  *bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (e *env) device(ip string, edit func(d *store.Device)) store.Device {
	e.t.Helper()
	d := store.Device{TenantID: e.tenant.ID, Hostname: "rb-" + ip, IP: ip, SNMPCredentialID: &e.cred.ID, SNMPPort: 1161}
	if edit != nil {
		edit(&d)
	}
	out, err := e.st.Devices.Create(context.Background(), store.Scope{All: true}, d, store.WriteOpts{})
	if err != nil {
		e.t.Fatal(err)
	}
	return out
}

func (e *env) poller(p store.Poller, scope store.PollerScope) store.Poller {
	e.t.Helper()
	p.Scope, p.Enabled = scope, true
	out, err := e.st.Pollers.Create(context.Background(), p)
	if err != nil {
		e.t.Fatal(err)
	}
	return out
}

func (e *env) tick() {
	e.s.Tick(context.Background())
	e.s.wg.Wait()
}

func TestRunDeviceWrites(t *testing.T) {
	e := newEnv(t, 2000)
	d := e.device("10.0.0.1", nil)
	opt := e.poller(opticalPoller(2000), store.PollerScope{All: true})
	sc := scalarPoller("demo.dhcp_leases", ".1.3.6.1.4.1.14988.1.1.6.1", 0)
	sc.Definition.Fields = []store.PollerField{{Name: "leases", OID: ".1.3.6.1.4.1.14988.1.1.6.1.0", Type: TypeGauge}}
	sc.Definition.Graph = []string{"leases"}
	lease := e.poller(sc, store.PollerScope{DeviceIDs: []int64{d.ID}})

	outs := e.s.RunDevice(context.Background(), d, []store.Poller{opt, lease})
	if len(outs) != 2 || outs[0].Result.Err != nil || outs[1].Result.Err != nil {
		t.Fatalf("outcomes: %+v", outs)
	}
	if e.dial.hosts[0] != "10.0.0.1:1161" {
		t.Errorf("dialled %v, want device IP and SNMP port", e.dial.hosts)
	}
	snaps, err := e.st.Pollers.DeviceSnapshot(context.Background(), store.Scope{All: true}, d.ID)
	if err != nil || len(snaps) != 2 {
		t.Fatalf("snapshots: %+v %v", snaps, err)
	}
	if len(snaps[0].Rows) != 3 || snaps[0].State == nil || snaps[0].State.LastOKAt == nil || snaps[0].State.Rows != 3 {
		t.Errorf("optical snapshot: %+v", snaps[0])
	}
	if snaps[1].Rows[0].Values["leases"] != 17.0 {
		t.Errorf("lease row: %+v", snaps[1].Rows)
	}
	if len(e.w.samples) != 4 { // 3 optical rows + 1 lease
		t.Errorf("samples written: %d, want 4", len(e.w.samples))
	}
	if len(e.runs) != 2 || e.runs[0].Poller.ID != opt.ID || e.runs[1].Device.ID != d.ID {
		t.Errorf("OnRun calls: %+v", e.runs)
	}
}

func TestRunDeviceLimitedEvent(t *testing.T) {
	e := newEnv(t, 100)
	e.dial.data = opticalData(150)
	d := e.device("10.0.0.1", nil)
	opt := e.poller(opticalPoller(2000), store.PollerScope{All: true})
	for i := 0; i < 2; i++ {
		e.s.RunDevice(context.Background(), d, []store.Poller{opt})
	}
	states, _ := e.st.Pollers.States(context.Background(), opt.ID)
	if len(states) != 1 || !states[0].Limited || states[0].Rows != 150 {
		t.Fatalf("state: %+v", states)
	}
	evs, _ := e.st.Events.List(context.Background(), store.Scope{All: true}, d.ID, 50)
	n := 0
	for _, ev := range evs {
		if ev.Kind == "poller_limited" {
			n++
			if ev.Message != "Poller Optik SFP dibatasi di perangkat rb-10.0.0.1" {
				t.Errorf("message = %q", ev.Message)
			}
		}
	}
	if n != 1 {
		t.Errorf("poller_limited events = %d, want 1", n)
	}
	if len(e.w.samples) != 200 { // 100 per run, the budget
		t.Errorf("samples = %d, want 200", len(e.w.samples))
	}
}

func TestTickSkips(t *testing.T) {
	e := newEnv(t, 2000)
	e.device("10.0.0.1", func(d *store.Device) { d.Disabled = true })
	e.device("10.0.0.2", func(d *store.Device) { d.SNMPCredentialID = nil })
	down := e.device("10.0.0.3", nil)
	unreach := e.device("10.0.0.4", nil)
	for id, s := range map[int64]string{down.ID: "down", unreach.ID: "unreachable"} {
		if err := e.st.Devices.SaveStatus(context.Background(), id, store.StatusUpdate{Status: s, State: []byte("{}"), PolledAt: e.clk.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	e.poller(opticalPoller(2000), store.PollerScope{All: true})
	e.tick()
	e.clk.Add(10 * time.Minute)
	e.tick()
	if n := e.dial.count(); n != 0 {
		t.Fatalf("dialled %v", e.dial.hosts)
	}
}

func TestTickOneSessionPerDevice(t *testing.T) {
	e := newEnv(t, 2000)
	e.device("10.0.0.1", nil)
	p := opticalPoller(2000)
	p.IntervalSeconds = 60
	e.poller(p, store.PollerScope{All: true})
	release := make(chan struct{})
	entered := make(chan struct{}, 4)
	e.dial.hook = func(string) { entered <- struct{}{}; <-release }

	e.s.Tick(context.Background())
	<-entered
	e.clk.Add(2 * time.Minute) // overdue while the first run is still in flight
	e.s.Tick(context.Background())
	e.clk.Add(2 * time.Minute)
	e.s.Tick(context.Background())
	if n := e.dial.count(); n != 1 {
		t.Fatalf("dial called %d times while a run was in flight, want 1", n)
	}
	close(release)
	e.s.wg.Wait()
	e.clk.Add(2 * time.Minute)
	e.tick()
	if n := e.dial.count(); n != 2 {
		t.Fatalf("dial called %d times after release, want 2", n)
	}
}

func TestJitterWithinTenPercent(t *testing.T) {
	e := newEnv(t, 2000)
	e.s.d.Rand = func() float64 { return 0.999 }
	d := e.device("10.0.0.1", nil)
	p := e.poller(opticalPoller(2000), store.PollerScope{All: true})
	interval := time.Duration(p.IntervalSeconds) * time.Second
	start := e.clk.Now()
	e.tick()
	j := e.s.jobs[jobKey{d.ID, p.ID}]
	if j == nil || j.next.After(start.Add(interval)) {
		t.Fatalf("first due %v must be within one interval of %v", j, start)
	}
	e.clk.Add(interval)
	e.tick()
	if e.dial.count() != 1 {
		t.Fatalf("not run when due")
	}
	last := e.clk.Now()
	next := e.s.jobs[jobKey{d.ID, p.ID}].next
	if next.After(last.Add(interval*11/10)) || next.Before(last.Add(interval)) {
		t.Errorf("next due %v not within [interval, 1.1 × interval] of %v", next, last)
	}
}

func TestDeviceDeletedMidCycle(t *testing.T) {
	e := newEnv(t, 2000)
	gone := e.device("10.0.0.1", nil)
	other := e.device("10.0.0.2", nil)
	e.poller(opticalPoller(2000), store.PollerScope{All: true})
	e.dial.hook = func(host string) {
		if strings.HasPrefix(host, "10.0.0.1:") {
			_ = e.st.Devices.Delete(context.Background(), store.Scope{All: true}, gone.ID)
		}
	}
	e.tick()
	if !strings.Contains(e.logs.String(), "not found") {
		t.Errorf("deleted device error not logged:\n%s", e.logs.String())
	}
	if _, err := e.st.Pollers.DeviceSnapshot(context.Background(), store.Scope{All: true}, other.ID); err != nil {
		t.Fatal(err)
	}
	e.dial.hook = nil
	before := e.dial.count()
	e.clk.Add(10 * time.Minute)
	e.tick()
	if e.dial.count() != before+1 {
		t.Errorf("next tick dialled %d devices, want only the remaining one", e.dial.count()-before)
	}
	snaps, _ := e.st.Pollers.DeviceSnapshot(context.Background(), store.Scope{All: true}, other.ID)
	if len(snaps) != 1 || len(snaps[0].Rows) != 3 {
		t.Errorf("other device rows: %+v", snaps)
	}
}

func TestInvalidatePicksUpNewPoller(t *testing.T) {
	e := newEnv(t, 2000)
	d := e.device("10.0.0.1", nil)
	e.tick()
	if e.dial.count() != 0 {
		t.Fatal("nothing assigned yet")
	}
	p := e.poller(opticalPoller(2000), store.PollerScope{DeviceIDs: []int64{d.ID}})
	e.s.Invalidate()
	e.tick()
	if e.dial.count() != 1 {
		t.Fatalf("new poller not scheduled after Invalidate")
	}
	if _, err := e.st.Pollers.SetEnabled(context.Background(), p.ID, false); err != nil {
		t.Fatal(err)
	}
	e.s.Invalidate()
	e.clk.Add(10 * time.Minute)
	e.tick()
	if e.dial.count() != 1 {
		t.Errorf("disabled poller still scheduled")
	}
}

func TestRebuildReportsAssignments(t *testing.T) {
	e := newEnv(t, 2000)
	var got []map[int64]map[string]bool
	e.s.d.OnAssign = func(a map[int64]map[string]bool) { got = append(got, a) }
	d := e.device("10.0.0.1", nil)
	e.device("10.0.0.2", func(x *store.Device) { x.Disabled = true })
	p := e.poller(opticalPoller(2000), store.PollerScope{All: true})
	e.tick()
	if len(got) != 1 || len(got[0]) != 1 || !got[0][d.ID][p.Key] {
		t.Fatalf("assignments %v, want only device %d running %s", got, d.ID, p.Key)
	}
	if _, err := e.st.Pollers.SetEnabled(context.Background(), p.ID, false); err != nil {
		t.Fatal(err)
	}
	e.s.Invalidate()
	e.tick()
	if len(got) != 2 || len(got[1]) != 0 {
		t.Fatalf("after disable %v", got)
	}
}
