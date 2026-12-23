package forecast

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"gncnms/internal/alerting"
	"gncnms/internal/metrics"
	"gncnms/internal/secret"
	"gncnms/internal/store"
	"gncnms/internal/testutil"
)

type call struct {
	expr       string
	start, end time.Time
	step       time.Duration
}

// days is one series of the fake: its labels and one value per day, oldest
// first, today last. NaN days are left out of the answer.
type days struct {
	labels map[string]string
	ys     []float64
}

// fakeVM answers by tenant and metric name.
type fakeVM struct {
	series map[string][]days // "<tenant>/<metric>"
	fail   map[int64]error
	calls  []call
}

var fakeMetrics = []string{"gnc_dhcp_pool_used_percent", "gnc_if_in_octets_total", "gnc_if_out_octets_total", "gnc_mem_used_percent"}

func (f *fakeVM) add(tenant int64, metric string, ys []float64, labels ...string) {
	if f.series == nil {
		f.series = map[string][]days{}
	}
	m := map[string]string{}
	for i := 0; i+1 < len(labels); i += 2 {
		m[labels[i]] = labels[i+1]
	}
	k := fmt.Sprintf("%d/%s", tenant, metric)
	f.series[k] = append(f.series[k], days{m, ys})
}

func (f *fakeVM) QueryRange(_ context.Context, expr string, start, end time.Time, step time.Duration) ([]metrics.LabeledSeries, error) {
	f.calls = append(f.calls, call{expr, start, end, step})
	var tenant int64
	if _, err := fmt.Sscanf(expr[strings.Index(expr, `tenant="`):], `tenant="%d"`, &tenant); err != nil {
		return nil, fmt.Errorf("no tenant in %q", expr)
	}
	if err := f.fail[tenant]; err != nil {
		return nil, err
	}
	var out []metrics.LabeledSeries
	for _, metric := range fakeMetrics {
		if !strings.Contains(expr, metric+"{") {
			continue
		}
		for _, d := range f.series[fmt.Sprintf("%d/%s", tenant, metric)] {
			s := metrics.LabeledSeries{Labels: d.labels, Points: [][2]float64{}}
			if start.Equal(end) { // today's partial day
				if y := d.ys[29]; !math.IsNaN(y) {
					s.Points = append(s.Points, [2]float64{float64(start.Unix()), y})
				}
			} else {
				for i := 0; i < 29 && !start.Add(time.Duration(i)*step).After(end); i++ {
					if y := d.ys[i]; !math.IsNaN(y) {
						s.Points = append(s.Points, [2]float64{float64(start.Add(time.Duration(i) * step).Unix()), y})
					}
				}
			}
			if len(s.Points) > 0 {
				out = append(out, s)
			}
		}
	}
	return out, nil
}

type env struct {
	t    *testing.T
	st   *store.Store
	vm   *fakeVM
	job  *Job
	a, b store.Tenant
	now  time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	box, _ := secret.New(make([]byte, 32))
	e := &env{t: t, st: store.New(testutil.NewDB(t), box), vm: &fakeVM{}}
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatal(err)
	}
	// 20:00 UTC on the 9th is 03:00 on the 10th in Jakarta.
	e.now = time.Date(2026, 3, 9, 20, 0, 0, 0, time.UTC)
	e.job = NewJob(e.st, e.vm, loc, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if e.a, err = e.st.Tenants.Create(context.Background(), store.Tenant{Name: "PT Alpha", Slug: "alpha"}); err != nil {
		t.Fatal(err)
	}
	if e.b, err = e.st.Tenants.Create(context.Background(), store.Tenant{Name: "PT Beta", Slug: "beta"}); err != nil {
		t.Fatal(err)
	}
	return e
}

var all = store.Scope{All: true}

func (e *env) device(tenant int64, ip string, disabled bool) store.Device {
	e.t.Helper()
	d, err := e.st.Devices.Create(context.Background(), all,
		store.Device{TenantID: tenant, IP: ip, Disabled: disabled}, store.WriteOpts{})
	if err != nil {
		e.t.Fatal(err)
	}
	return d
}

func (e *env) ports(d store.Device, ports ...store.Port) {
	e.t.Helper()
	if err := e.st.Ports.Upsert(context.Background(), d.TenantID, d.ID, ports); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) run() {
	e.t.Helper()
	if err := e.job.RunOnce(context.Background(), e.now); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) list() []store.Forecast {
	e.t.Helper()
	got, err := e.st.Forecasts.List(context.Background(), all, "", 100)
	if err != nil {
		e.t.Fatal(err)
	}
	return got
}

func id(d store.Device) string { return strconv.FormatInt(d.ID, 10) }

// rising is 30 days from 40 to 70.
func rising(scale float64) []float64 { return line(30, 40*scale, 30.0/29*scale) }

func up(ifIndex int, speed int64) store.Port {
	return store.Port{IfIndex: ifIndex, Name: fmt.Sprintf("ether%d", ifIndex), SpeedBps: speed, AdminStatus: 1, OperStatus: 1}
}

func (e *env) portSeries(d store.Device, ifIndex int, in, out []float64) {
	ix := strconv.Itoa(ifIndex)
	e.vm.add(d.TenantID, "gnc_if_in_octets_total", in, "device", id(d), "ifindex", ix)
	e.vm.add(d.TenantID, "gnc_if_out_octets_total", out, "device", id(d), "ifindex", ix)
}

func TestJobPortUsesCurrentSpeed(t *testing.T) {
	e := newEnv(t)
	d := e.device(e.a.ID, "10.0.0.1", false)
	e.ports(d, up(1, 100e6))
	e.portSeries(d, 1, rising(1e6), rising(0.5e6))
	e.run()
	got := e.list()
	if len(got) != 1 {
		t.Fatalf("items %+v", got)
	}
	f := got[0]
	if f.Kind != "port" || f.Subject != "ifindex:1" || f.DeviceID != d.ID || f.TenantID != e.a.ID || f.Threshold != 80 ||
		math.Abs(f.Current-70) > 1e-9 || math.Abs(f.SlopePerDay-30.0/29) > 1e-9 || f.R2 < 0.99 ||
		!f.CrossesAt.After(e.now) || !f.ComputedAt.Equal(e.now) || len(f.Points) != 30 || math.Abs(f.Points[0]-40) > 1e-9 {
		t.Fatalf("item %+v", f)
	}
	// fitted today is 70 and rises 30/29 a day: 80 is 10 days ahead.
	if want := time.Date(2026, 3, 20, 0, 0, 0, 0, e.job.loc); !f.CrossesAt.Equal(want) {
		t.Fatalf("crosses %v, want %v", f.CrossesAt.In(e.job.loc), want)
	}

	// The same link upgraded to 1G uses its speed now, for every point.
	e.ports(d, up(1, 1e9))
	e.run()
	if got := e.list(); len(got) != 0 {
		t.Fatalf("after upgrade %+v", got)
	}
}

func TestJobPortTakesBusierDirection(t *testing.T) {
	e := newEnv(t)
	d := e.device(e.a.ID, "10.0.0.1", false)
	e.ports(d, up(1, 100e6))
	in, out := rising(1e6), rising(0.5e6)
	for i := 0; i < 30; i += 2 {
		in[i], out[i] = out[i], in[i] // the busier side alternates
	}
	in[3], out[3] = math.NaN(), math.NaN() // no data either way
	in[5] = math.NaN()                     // one direction is enough
	out[5] = rising(1e6)[5]
	e.portSeries(d, 1, in, out)
	e.run()
	got := e.list()
	if len(got) != 1 || !math.IsNaN(got[0].Points[3]) {
		t.Fatalf("items %+v", got)
	}
	for i, want := range rising(1) {
		if i != 3 && math.Abs(got[0].Points[i]-want) > 1e-9 {
			t.Fatalf("point %d = %v, want %v", i, got[0].Points[i], want)
		}
	}
}

func TestJobSkipsPortsDownOrWithoutSpeed(t *testing.T) {
	e := newEnv(t)
	d := e.device(e.a.ID, "10.0.0.1", false)
	down := up(2, 100e6)
	down.OperStatus = 2
	e.ports(d, up(1, 0), down)
	for _, ix := range []int{1, 2, 3} { // 3 has no port row
		e.portSeries(d, ix, rising(1e6), rising(1e6))
	}
	e.run()
	if got := e.list(); len(got) != 0 {
		t.Fatalf("items %+v", got)
	}
}

func TestJobUsesRuleThreshold(t *testing.T) {
	e := newEnv(t)
	d := e.device(e.a.ID, "10.0.0.1", false)
	rule := func(kind string, th float64, ports ...int) {
		t.Helper()
		if _, err := e.st.Rules.Create(context.Background(), all, store.Rule{TenantID: e.a.ID, Name: kind + strconv.Itoa(int(th)),
			Kind: kind, Severity: "warning", Enabled: true, Params: store.RuleParams{Threshold: th, Ports: ports}}); err != nil {
			t.Fatal(err)
		}
	}
	rule(alerting.KindIfUtilHigh, 75)
	rule(alerting.KindIfUtilHigh, 72, 2) // port 2 only
	rule(alerting.KindMemHigh, 85)
	e.ports(d, up(1, 100e6), up(2, 100e6))
	e.portSeries(d, 1, rising(1e6), rising(1e6))
	e.portSeries(d, 2, rising(1e6), rising(1e6))
	e.vm.add(e.a.ID, "gnc_mem_used_percent", rising(1), "device", id(d))
	e.run()
	got := map[string]float64{}
	for _, f := range e.list() {
		got[f.Kind+"/"+f.Subject] = f.Threshold
	}
	want := map[string]float64{"port/ifindex:1": 75, "port/ifindex:2": 72, "memory/": 85}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("thresholds %v, want %v", got, want)
	}
}

func TestJobMemoryThreshold90(t *testing.T) {
	e := newEnv(t)
	d := e.device(e.a.ID, "10.0.0.1", false)
	e.vm.add(e.a.ID, "gnc_mem_used_percent", rising(1), "device", id(d))
	e.run()
	if got := e.list(); len(got) != 1 || got[0].Kind != "memory" || got[0].Subject != "" || got[0].Threshold != 90 {
		t.Fatalf("items %+v", got)
	}
}

func TestJobPoolThreshold100(t *testing.T) {
	e := newEnv(t)
	d := e.device(e.a.ID, "10.0.0.1", false)
	e.vm.add(e.a.ID, "gnc_dhcp_pool_used_percent", rising(1), "device", id(d), "pool", "tamu")
	e.vm.add(e.a.ID, "gnc_dhcp_pool_used_percent", line(30, 50, 0), "device", id(d), "pool", "datar")
	e.run()
	got := e.list()
	if len(got) != 1 || got[0].Kind != "pool" || got[0].Subject != "tamu" || got[0].Threshold != 100 {
		t.Fatalf("items %+v", got)
	}
}

func TestJobSkipsForeignAndDisabledDevices(t *testing.T) {
	e := newEnv(t)
	off := e.device(e.a.ID, "10.0.0.1", true)
	other := e.device(e.b.ID, "10.0.0.2", false)
	for _, dev := range []string{id(off), id(other), "999999", "x", ""} {
		e.vm.add(e.a.ID, "gnc_dhcp_pool_used_percent", rising(1), "device", dev, "pool", "tamu")
		e.vm.add(e.a.ID, "gnc_mem_used_percent", rising(1), "device", dev)
		e.vm.add(e.a.ID, "gnc_if_in_octets_total", rising(1e6), "device", dev, "ifindex", "1")
	}
	e.run()
	if got := e.list(); len(got) != 0 {
		t.Fatalf("items %+v", got)
	}
}

func TestJobTenantFailureKeepsOldRows(t *testing.T) {
	e := newEnv(t)
	da, db := e.device(e.a.ID, "10.0.0.1", false), e.device(e.b.ID, "10.0.0.2", false)
	old := func(dev store.Device) {
		t.Helper()
		if err := e.st.Forecasts.Replace(context.Background(), dev.TenantID, []store.Forecast{{DeviceID: dev.ID, Kind: "pool",
			Subject: "lama", CrossesAt: e.now.AddDate(0, 0, 1), Points: store.DayValues{1}, ComputedAt: e.now}}); err != nil {
			t.Fatal(err)
		}
	}
	old(da)
	old(db)
	e.vm.add(e.b.ID, "gnc_dhcp_pool_used_percent", rising(1), "device", id(db), "pool", "tamu")
	e.vm.fail = map[int64]error{e.a.ID: errors.New("vm timeout")}
	err := e.job.RunOnce(context.Background(), e.now)
	if err == nil || !strings.Contains(err.Error(), "PT Alpha") || strings.Contains(err.Error(), "PT Beta") || !errors.Is(err, e.vm.fail[e.a.ID]) {
		t.Fatalf("err %v", err)
	}
	got := map[int64]string{}
	for _, f := range e.list() {
		got[f.TenantID] += f.Subject
	}
	if got[e.a.ID] != "lama" || got[e.b.ID] != "tamu" || len(got) != 2 {
		t.Fatalf("rows %v", got)
	}
}

// The 30 slots are 29 complete local days and today, whatever the UTC date is.
func TestJobDayAlignment(t *testing.T) {
	e := newEnv(t)
	loc := e.job.loc
	d := e.device(e.a.ID, "10.0.0.1", false)
	ys := rising(1)
	ys[0], ys[10], ys[29] = math.NaN(), math.NaN(), math.NaN()
	e.vm.add(e.a.ID, "gnc_dhcp_pool_used_percent", ys, "device", id(d), "pool", "tamu")
	e.run()

	start := time.Date(2026, 2, 10, 0, 0, 0, 0, loc) // D-28; D is 10 March
	midnight := time.Date(2026, 3, 10, 0, 0, 0, 0, loc)
	sel := fmt.Sprintf(`tenant="%d"`, e.a.ID)
	exprs := map[string][2]string{}
	want := []string{
		"max_over_time(gnc_dhcp_pool_used_percent{T}[W])",
		"max_over_time((rate(gnc_if_in_octets_total{T}[5m])*8)[W:5m])",
		"max_over_time((rate(gnc_if_out_octets_total{T}[5m])*8)[W:5m])",
		"max_over_time((max by (device) (gnc_mem_used_percent{T}))[W:5m])",
	}
	for _, w := range want {
		w = strings.ReplaceAll(w, "T", sel)
		exprs[strings.ReplaceAll(w, "W", "1d")] = [2]string{"full", w}
		exprs[strings.ReplaceAll(w, "W", "10800s")] = [2]string{"partial", w} // 03:00 local
	}
	seen := map[[2]string]bool{}
	for _, c := range e.vm.calls {
		if !strings.Contains(c.expr, sel) {
			continue
		}
		k, ok := exprs[c.expr]
		if !ok {
			t.Fatalf("unexpected query %q", c.expr)
		}
		seen[k] = true
		if c.step != 24*time.Hour {
			t.Fatalf("step %v", c.step)
		}
		if k[0] == "full" && (!c.start.Equal(start) || !c.end.Equal(midnight)) {
			t.Fatalf("full day query over %v..%v", c.start.In(loc), c.end.In(loc))
		}
		if k[0] == "partial" && (!c.start.Equal(e.now) || !c.end.Equal(e.now)) {
			t.Fatalf("partial day query over %v..%v", c.start, c.end)
		}
	}
	if len(seen) != 8 {
		t.Fatalf("queries seen: %v", seen)
	}

	got := e.list()
	if len(got) != 1 || len(got[0].Points) != 30 {
		t.Fatalf("items %+v", got)
	}
	p := got[0].Points
	for i := range p {
		if gap := i == 0 || i == 10 || i == 29; gap != math.IsNaN(p[i]) || !gap && math.Abs(p[i]-rising(1)[i]) > 1e-9 {
			t.Fatalf("points %v", p)
		}
	}
	// Index 29 is today even without a value: fitted 70 today, 100 is 29 days on.
	if want := time.Date(2026, 4, 8, 0, 0, 0, 0, loc); !got[0].CrossesAt.Equal(want) {
		t.Fatalf("crosses %v, want %v", got[0].CrossesAt.In(loc), want)
	}
}

func TestJobSkipsTodayJustAfterMidnight(t *testing.T) {
	e := newEnv(t)
	e.now = time.Date(2026, 3, 10, 0, 4, 59, 0, e.job.loc)
	d := e.device(e.a.ID, "10.0.0.1", false)
	e.vm.add(e.a.ID, "gnc_dhcp_pool_used_percent", rising(1), "device", id(d), "pool", "tamu")
	e.run()
	for _, c := range e.vm.calls {
		if c.start.Equal(c.end) {
			t.Fatalf("partial query %q", c.expr)
		}
	}
	got := e.list()
	if len(got) != 1 || len(got[0].Points) != 30 || !math.IsNaN(got[0].Points[29]) {
		t.Fatalf("items %+v", got)
	}
}

func TestJobRunAndKick(t *testing.T) {
	e := newEnv(t)
	d := e.device(e.a.ID, "10.0.0.1", false)
	e.vm.add(e.a.ID, "gnc_dhcp_pool_used_percent", rising(1), "device", id(d), "pool", "tamu")
	// Kick never blocks, with or without a consumer.
	e.job.Kick()
	e.job.Kick()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.job.Run(ctx, time.Hour)
	}()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("Run did not stop")
		}
	}()
	deadline := time.Now().Add(10 * time.Second)
	for len(e.list()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("kick did not run the job")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Crossing days often tie, so the rows are written in a fixed order.
func TestJobTiedItemsKeepTheirOrder(t *testing.T) {
	e := newEnv(t)
	d1, d2 := e.device(e.a.ID, "10.0.0.1", false), e.device(e.a.ID, "10.0.0.2", false)
	for _, pool := range []string{"e", "b", "d", "a", "c"} {
		e.vm.add(e.a.ID, "gnc_dhcp_pool_used_percent", rising(1), "device", id(d2), "pool", pool)
		e.vm.add(e.a.ID, "gnc_dhcp_pool_used_percent", rising(1), "device", id(d1), "pool", pool)
	}
	e.run()
	var got []string
	for _, f := range e.list() {
		got = append(got, fmt.Sprintf("%d%s", f.DeviceID, f.Subject))
	}
	var want []string
	for _, d := range []store.Device{d1, d2} {
		for _, pool := range []string{"a", "b", "c", "d", "e"} {
			want = append(want, id(d)+pool)
		}
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("order %v, want %v", got, want)
	}
}

// Today's maximum so far is often a night value: it counts only once it reaches
// the last complete day's peak (of the busier direction, for a port).
func TestJobTodayCountsOnceItReachesTheLastPeak(t *testing.T) {
	last := rising(1)[28]
	for _, c := range []struct {
		name    string
		in, out float64 // today so far, % of speed
		lastGap bool    // yesterday has no data
		want    float64 // slot 29; NaN when today is left out
	}{
		{name: "night value", in: 10, out: 5, want: math.NaN()},
		{name: "just below", in: last - 0.1, out: 5, want: math.NaN()},
		{name: "equal", in: last, out: 5, want: last},
		{name: "above", in: 75, out: 5, want: 75},
		{name: "other direction above", in: 10, out: 75, want: 75},
		{name: "below the day before a gap", in: 10, out: 5, lastGap: true, want: math.NaN()},
		{name: "above the day before a gap", in: 69, out: 5, lastGap: true, want: 69},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			d := e.device(e.a.ID, "10.0.0.1", false)
			e.ports(d, up(1, 100e6))
			in, out := rising(1e6), rising(0.5e6)
			in[29], out[29] = c.in*1e6, c.out*1e6
			current := last
			if c.lastGap {
				in[28], out[28] = math.NaN(), math.NaN()
				current = rising(1)[27]
			}
			if !math.IsNaN(c.want) {
				current = c.want
			}
			e.portSeries(d, 1, in, out)
			e.run()
			got := e.list()
			if len(got) != 1 {
				t.Fatalf("items %+v", got)
			}
			f := got[0]
			if len(f.Points) != 30 || math.IsNaN(f.Points[29]) != math.IsNaN(c.want) || math.Abs(f.Points[29]-c.want) > 1e-9 {
				t.Fatalf("today %v, want %v", f.Points, c.want)
			}
			if math.Abs(f.Current-current) > 1e-9 {
				t.Fatalf("current %v, want %v", f.Current, current)
			}
		})
	}
}

// The same rule holds for pools and memory.
func TestJobLowTodayKeepsPoolAndMemory(t *testing.T) {
	e := newEnv(t)
	d := e.device(e.a.ID, "10.0.0.1", false)
	ys := rising(1)
	ys[29] = 10
	e.vm.add(e.a.ID, "gnc_dhcp_pool_used_percent", ys, "device", id(d), "pool", "tamu")
	e.vm.add(e.a.ID, "gnc_mem_used_percent", ys, "device", id(d))
	e.run()
	got := e.list()
	if len(got) != 2 {
		t.Fatalf("items %+v", got)
	}
	for _, f := range got {
		if !math.IsNaN(f.Points[29]) || math.Abs(f.Current-rising(1)[28]) > 1e-9 {
			t.Fatalf("%s: current %v, points %v", f.Kind, f.Current, f.Points)
		}
	}
}

// step is 30 days at low, then at high from index at.
func step(at int, low, high float64) []float64 {
	ys := line(30, low, 0)
	for i := at; i < 30; i++ {
		ys[i] = high
	}
	return ys
}

// A series that jumped once and then stayed flat is not a trend.
func TestJobSkipsStepChanges(t *testing.T) {
	for _, c := range []struct {
		name, kind string
		ys         []float64
	}{
		{"pool flat for half the window", "pool", step(15, 10, 70)},
		{"link idle then in use", "port", step(20, 0, 50)},
		{"failover plateau of 10 days", "port", step(20, 10, 60)},
		{"memory after an upgrade", "memory", step(15, 40, 70)},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			d := e.device(e.a.ID, "10.0.0.1", false)
			switch c.kind {
			case "pool":
				e.vm.add(e.a.ID, "gnc_dhcp_pool_used_percent", c.ys, "device", id(d), "pool", "tamu")
			case "memory":
				e.vm.add(e.a.ID, "gnc_mem_used_percent", c.ys, "device", id(d))
			case "port":
				e.ports(d, up(1, 100e6))
				bps := make([]float64, len(c.ys))
				for i, y := range c.ys {
					bps[i] = y * 1e6
				}
				e.portSeries(d, 1, bps, bps)
			}
			e.run()
			if got := e.list(); len(got) != 0 {
				t.Fatalf("items %+v", got)
			}
		})
	}
}

// Ordinary weekend dips must not hide a steady rise, whatever day it is.
func TestJobKeepsRiseWithWeekendDips(t *testing.T) {
	for _, weekday := range []time.Weekday{time.Sunday, time.Monday} {
		t.Run(weekday.String(), func(t *testing.T) {
			e := newEnv(t)
			// 8 March 2026 is a Sunday.
			e.now = time.Date(2026, 3, 8+int(weekday), 20, 0, 0, 0, e.job.loc)
			if e.now.Weekday() != weekday {
				t.Fatalf("today is a %v", e.now.Weekday())
			}
			ys := line(30, 55, 0.5)
			for i := range ys {
				if d := e.now.AddDate(0, 0, i-29).Weekday(); d == time.Saturday || d == time.Sunday {
					ys[i] -= 10
				}
			}
			d := e.device(e.a.ID, "10.0.0.1", false)
			e.vm.add(e.a.ID, "gnc_dhcp_pool_used_percent", ys, "device", id(d), "pool", "tamu")
			e.run()
			if got := e.list(); len(got) != 1 {
				t.Fatalf("items %+v", got)
			}
		})
	}
}

// Data that stopped more than 3 days ago is not extrapolated.
func TestJobNeedsRecentData(t *testing.T) {
	for _, c := range []struct {
		name string
		last int // newest slot with data
		want int
	}{
		{"last point 4 days ago", 25, 0},
		{"last point 3 days ago", 26, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			d := e.device(e.a.ID, "10.0.0.1", false)
			ys := rising(1)
			for i := c.last + 1; i < 30; i++ {
				ys[i] = math.NaN()
			}
			e.vm.add(e.a.ID, "gnc_dhcp_pool_used_percent", ys, "device", id(d), "pool", "tamu")
			e.run()
			if got := e.list(); len(got) != c.want {
				t.Fatalf("items %+v, want %d", got, c.want)
			}
		})
	}
}

// A counter glitch far above the port speed is a gap, not a peak.
func TestJobPortImpossibleValueIsAGap(t *testing.T) {
	e := newEnv(t)
	d := e.device(e.a.ID, "10.0.0.1", false)
	e.ports(d, up(1, 100e6))
	in := rising(1e6)
	in[5] = 400e6
	e.portSeries(d, 1, in, rising(0.5e6))
	e.run()
	got := e.list()
	if len(got) != 1 || !math.IsNaN(got[0].Points[5]) {
		t.Fatalf("items %+v", got)
	}
}

func TestJobRecordsRunStatus(t *testing.T) {
	e := newEnv(t)
	status := func(tenant int64) store.RunStatus {
		t.Helper()
		st, err := e.st.Forecasts.RunStatus(context.Background(), store.Scope{TenantIDs: []int64{tenant}})
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	e.device(e.a.ID, "10.0.0.1", false)
	e.vm.fail = map[int64]error{e.a.ID: errors.New(strings.Repeat("é", 2000))}
	if err := e.job.RunOnce(context.Background(), e.now); err == nil {
		t.Fatal("run did not fail")
	}
	if st := status(e.a.ID); st.OKAt != nil || !st.Failed {
		t.Fatalf("failing tenant %+v", st)
	}
	if st := status(e.b.ID); st.OKAt == nil || st.Failed {
		t.Fatalf("other tenant %+v", st)
	}
	var n int
	if err := e.st.Pool().QueryRow(context.Background(), "SELECT octet_length(error) FROM forecast_runs WHERE tenant_id=$1", e.a.ID).Scan(&n); err != nil || n > 500 || n < 400 {
		t.Fatalf("stored error of %d bytes: %v", n, err)
	}
	e.vm.fail = nil
	e.run()
	if st := status(e.a.ID); st.OKAt == nil || st.Failed {
		t.Fatalf("recovered tenant %+v", st)
	}
}
