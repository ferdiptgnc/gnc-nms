package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"gncnms/internal/auth"
	"gncnms/internal/store"
)

type forecastList struct {
	Timezone   string           `json:"timezone"`
	ComputedAt *string          `json:"computed_at"`
	Stale      bool             `json:"stale"`
	Items      []map[string]any `json:"items"`
}

// item is a stored forecast crossing days after 1 March 2026. Its points are
// 10 days on the line 40 + 2x, two of them missing.
func item(d store.Device, kind, subject string, days int) store.Forecast {
	ys := make(store.DayValues, 10)
	for i := range ys {
		ys[i] = 40 + 2*float64(i)
	}
	ys[0], ys[3] = math.NaN(), math.NaN()
	return store.Forecast{DeviceID: d.ID, Kind: kind, Subject: subject, Current: 58, SlopePerDay: 2, Threshold: 80,
		CrossesAt: march(1, 0).AddDate(0, 0, days), R2: 1, Points: ys, ComputedAt: march(1, 0)}
}

func (e *env) forecasts(tenant int64, items ...store.Forecast) {
	e.t.Helper()
	if err := e.st.Forecasts.Replace(context.Background(), tenant, items); err != nil {
		e.t.Fatal(err)
	}
}

func subjects(l forecastList) string {
	out := []string{}
	for _, it := range l.Items {
		out = append(out, it["subject"].(string))
	}
	return strings.Join(out, ",")
}

func TestForecastsScope(t *testing.T) {
	e := newEnv(t)
	dA, dB := e.device(e.tA.ID, "10.1.0.1"), e.device(e.tB.ID, "10.2.0.1")
	e.forecasts(e.tA.ID, item(dA, "pool", "a", 2))
	e.forecasts(e.tB.ID, item(dB, "pool", "b", 1))
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	_, noc := e.user("noc@gnc.example", auth.RoleNOC, nil, e.tB.ID)

	if l := getJSON[forecastList](e, va, "/api/v1/forecasts"); subjects(l) != "a" {
		t.Fatalf("viewer list = %+v", l)
	}
	l := getJSON[forecastList](e, va, fmt.Sprintf("/api/v1/forecasts?tenant=%d", e.tB.ID))
	if l.Items == nil || len(l.Items) != 0 {
		t.Fatalf("viewer list of B = %+v", l.Items)
	}
	if l := getJSON[forecastList](e, noc, "/api/v1/forecasts"); subjects(l) != "b" {
		t.Fatalf("noc list = %+v", l)
	}
}

func TestForecastsShape(t *testing.T) {
	e := newEnv(t)
	d := e.device(e.tA.ID, "10.1.0.1")
	_, adm := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)

	if code, body := e.do(adm, "GET", "/api/v1/forecasts", nil); code != 200 ||
		strings.TrimSpace(string(body)) != `{"computed_at":null,"items":[],"stale":true,"timezone":"UTC"}` {
		t.Fatalf("empty list: %d %s", code, body)
	}
	e.s.Timezone = wib
	e.forecasts(e.tA.ID, item(d, "memory", "", 5))
	l := getJSON[forecastList](e, adm, "/api/v1/forecasts")
	if l.Timezone != "WIB" || len(l.Items) != 1 {
		t.Fatalf("list = %+v", l)
	}
	it := l.Items[0]
	for _, k := range []string{"id", "tenant_id", "tenant_name", "device_id", "hostname", "kind", "subject", "label",
		"current", "slope_per_day", "threshold", "crosses_at", "r2", "points", "computed_at", "intercept"} {
		if _, ok := it[k]; !ok {
			t.Errorf("item lacks %q: %+v", k, it)
		}
	}
	if len(it) != 16 {
		t.Errorf("item has %d fields, want 16: %+v", len(it), it)
	}
	if it["tenant_name"] != "PT Alpha" || it["hostname"] != d.Hostname || it["label"] != "" {
		t.Errorf("item = %+v", it)
	}
	if got, ok := it["intercept"].(float64); !ok || math.Abs(got-40) > 1e-9 {
		t.Errorf("intercept = %v, want 40", it["intercept"])
	}
	points, _ := json.Marshal(it["points"])
	if string(points) != `[null,42,44,null,48,50,52,54,56,58]` {
		t.Errorf("points = %s", points)
	}
	if at, err := time.Parse(time.RFC3339, it["crosses_at"].(string)); err != nil || !at.Equal(march(6, 0)) {
		t.Errorf("crosses_at = %v (%v)", it["crosses_at"], err)
	}
}

func TestForecastsKindFilter(t *testing.T) {
	e := newEnv(t)
	d := e.device(e.tA.ID, "10.1.0.1")
	e.forecasts(e.tA.ID, item(d, "pool", "tamu", 1), item(d, "memory", "", 2))
	_, adm := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)

	if l := getJSON[forecastList](e, adm, "/api/v1/forecasts?kind=pool"); subjects(l) != "tamu" {
		t.Fatalf("pool list = %+v", l)
	}
	if l := getJSON[forecastList](e, adm, "/api/v1/forecasts?kind=port"); l.Items == nil || len(l.Items) != 0 {
		t.Fatalf("port list = %+v", l)
	}
	if code, body := e.do(adm, "GET", "/api/v1/forecasts?kind=disk", nil); code != 400 {
		t.Fatalf("unknown kind: %d %s", code, body)
	}
}

func TestForecastsLimit(t *testing.T) {
	e := newEnv(t)
	d := e.device(e.tA.ID, "10.1.0.1")
	items := []store.Forecast{}
	for i := range 1001 {
		items = append(items, item(d, "pool", fmt.Sprintf("p%04d", i), i))
	}
	e.forecasts(e.tA.ID, items...)
	_, adm := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)

	for query, want := range map[string]int{
		"": 200, "?limit=2": 2, "?limit=abc": 200, "?limit=0": 1, "?limit=-5": 1,
		"?limit=1000": 1000, "?limit=5000": 1000,
	} {
		if l := getJSON[forecastList](e, adm, "/api/v1/forecasts"+query); len(l.Items) != want {
			t.Errorf("limit %q: %d items, want %d", query, len(l.Items), want)
		}
	}
}

func TestForecastRunPermissions(t *testing.T) {
	e := newEnv(t)
	runs := 0
	e.s.RunForecast = func(context.Context) error { runs++; return nil }
	uadm, adm := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)
	_, noc := e.user("noc@gnc.example", auth.RoleNOC, nil, e.tA.ID)
	_, tadm := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)

	for name, c := range map[string]*http.Client{"noc": noc, "tenant_admin": tadm, "viewer": va} {
		if code, body := e.do(c, "POST", "/api/v1/forecasts/run", nil); code != 403 {
			t.Errorf("%s: %d %s, want 403", name, code, body)
		}
	}
	if runs != 0 {
		t.Fatalf("refused callers ran the job %d times", runs)
	}
	if code, body := e.do(adm, "POST", "/api/v1/forecasts/run", nil); code != 202 || runs != 1 {
		t.Fatalf("admin: %d %s, runs %d", code, body, runs)
	}
	entries, err := e.st.Audit.List(context.Background(), store.Scope{All: true}, 100)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, a := range entries {
		if a.Action == "forecast.run" {
			n++
			if a.TenantID != nil || a.UserID == nil || *a.UserID != uadm.ID {
				t.Errorf("audit row = %+v", a)
			}
		}
	}
	if n != 1 {
		t.Fatalf("forecast.run audit rows = %d, want 1", n)
	}

	e.s.RunForecast = func(context.Context) error { return errors.New("boom") }
	if code, body := e.do(adm, "POST", "/api/v1/forecasts/run", nil); code != 500 {
		t.Errorf("failing hook: %d %s", code, body)
	}
	e.s.RunForecast = nil
	if code, body := e.do(adm, "POST", "/api/v1/forecasts/run", nil); code != 503 {
		t.Errorf("no hook: %d %s", code, body)
	}
}

func TestForecastLabels(t *testing.T) {
	e := newEnv(t)
	d := e.device(e.tA.ID, "10.1.0.1")
	if err := e.st.Ports.Upsert(context.Background(), e.tA.ID, d.ID, []store.Port{
		{IfIndex: 1, Name: "sfp-sfpplus1", Alias: "uplink"},
		{IfIndex: 2, Name: "ether2"},
		{IfIndex: 3, Name: "ether3", Alias: "ether3"},
	}); err != nil {
		t.Fatal(err)
	}
	e.forecasts(e.tA.ID,
		item(d, "port", "ifindex:1", 1), item(d, "port", "ifindex:2", 2),
		item(d, "port", "ifindex:3", 3), item(d, "port", "ifindex:9", 4),
		item(d, "pool", "dhcp-tamu", 5), item(d, "memory", "", 6))
	_, adm := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)

	got := []string{}
	for _, it := range getJSON[forecastList](e, adm, "/api/v1/forecasts").Items {
		got = append(got, it["label"].(string))
	}
	want := []string{"sfp-sfpplus1 (uplink)", "ether2", "ether3", "ifindex:9", "dhcp-tamu", ""}
	if fmt.Sprintf("%q", got) != fmt.Sprintf("%q", want) {
		t.Fatalf("labels = %q, want %q", got, want)
	}
}

func TestForecastsRunState(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	get := func() forecastList {
		t.Helper()
		return getJSON[forecastList](e, va, "/api/v1/forecasts")
	}
	age := func(d time.Duration) {
		t.Helper()
		if _, err := e.st.Pool().Exec(ctx, "UPDATE forecast_runs SET ok_at = now() - make_interval(secs => $2) WHERE tenant_id=$1",
			e.tA.ID, d.Seconds()); err != nil {
			t.Fatal(err)
		}
	}
	fail := func(tenant int64) {
		t.Helper()
		if err := e.st.Forecasts.MarkFailed(ctx, tenant, "vm timeout"); err != nil {
			t.Fatal(err)
		}
	}

	if l := get(); l.ComputedAt != nil || !l.Stale {
		t.Fatalf("never computed: %+v", l)
	}
	e.forecasts(e.tA.ID)
	l := get()
	if l.ComputedAt == nil || l.Stale {
		t.Fatalf("fresh: %+v", l)
	}
	if at, err := time.Parse(time.RFC3339, *l.ComputedAt); err != nil || time.Since(at).Abs() > time.Minute {
		t.Fatalf("computed_at %q %v", *l.ComputedAt, err)
	}
	// Tenant B failing, or never run, does not touch A's viewer.
	fail(e.tB.ID)
	if l := get(); l.ComputedAt == nil || l.Stale {
		t.Fatalf("B failed: %+v", l)
	}
	// Without a configured interval 3 hours is the limit.
	age(2*time.Hour + 50*time.Minute)
	if l := get(); l.Stale {
		t.Fatalf("2h50m at 1h: %+v", l)
	}
	age(3*time.Hour + 10*time.Minute)
	if l := get(); l.ComputedAt == nil || !l.Stale {
		t.Fatalf("3h10m at 1h: %+v", l)
	}
	e.s.ForecastInterval = 2 * time.Hour
	if l := get(); l.Stale {
		t.Fatalf("3h10m at 2h: %+v", l)
	}
	e.forecasts(e.tA.ID)
	fail(e.tA.ID)
	if l := get(); l.ComputedAt == nil || !l.Stale {
		t.Fatalf("failed after a success: %+v", l)
	}
}
