package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"gncnms/internal/auth"
	"gncnms/internal/availability"
	"gncnms/internal/store"
)

var wib = time.FixedZone("WIB", 7*3600)

// availabilityEnv fixes the reports' clock at noon on 15 March 2026, WIB. It is
// in the past, so a period closed by the real clock still covers the whole month
// as reported.
func availabilityEnv(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	e.s.Timezone = wib
	e.s.Now = func() time.Time { return march(15, 12) }
	return e
}

func march(day, hour int) time.Time { return time.Date(2026, time.March, day, hour, 0, 0, 0, wib) }

// period records that the device holds status from at.
func (e *env) period(d store.Device, hostname, status string, at time.Time) {
	e.t.Helper()
	if err := e.st.Periods.Transition(context.Background(), d.TenantID, d.ID, hostname, status, "timeout", at); err != nil {
		e.t.Fatal(err)
	}
}

// renamed renames a device: reports show the current name of a device that exists.
func (e *env) renamed(d store.Device, hostname string) store.Device {
	e.t.Helper()
	d.Hostname = hostname
	d, err := e.st.Devices.Update(context.Background(), store.Scope{All: true}, d, store.WriteOpts{})
	if err != nil {
		e.t.Fatal(err)
	}
	return d
}

// getJSON expects a 200 and decodes the body into a T.
func getJSON[T any](e *env, c *http.Client, path string) T {
	e.t.Helper()
	code, body := e.do(c, "GET", path, nil)
	if code != 200 {
		e.t.Fatalf("GET %s: %d %s", path, code, body)
	}
	var out T
	if err := json.Unmarshal(body, &out); err != nil {
		e.t.Fatalf("GET %s: %v in %s", path, err, body)
	}
	return out
}

type availabilityList struct {
	Month    string                     `json:"month"`
	Timezone string                     `json:"timezone"`
	Tenants  []availability.TenantMonth `json:"tenants"`
}

type availabilityDetail struct {
	Month     string                     `json:"month"`
	Timezone  string                     `json:"timezone"`
	Tenant    availability.TenantMonth   `json:"tenant"`
	Devices   []availability.DeviceMonth `json:"devices"`
	Incidents []availability.Incident    `json:"incidents"`
}

func tenantIDs(l availabilityList) []int64 {
	ids := []int64{}
	for _, t := range l.Tenants {
		ids = append(ids, t.TenantID)
	}
	return ids
}

// csvLines fetches the export and returns its lines and Content-Disposition.
func (e *env) csvLines(c *http.Client, query string) ([]string, string) {
	e.t.Helper()
	resp, err := c.Get(e.srv.URL + "/api/v1/availability.csv" + query)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/csv") {
		e.t.Fatalf("csv %s: %d %s %s", query, resp.StatusCode, resp.Header.Get("Content-Type"), body)
	}
	return strings.Split(strings.TrimSuffix(string(body), "\n"), "\n"), resp.Header.Get("Content-Disposition")
}

func TestAvailabilityScope(t *testing.T) {
	e := availabilityEnv(t)
	dA, dB := e.device(e.tA.ID, "10.1.0.1"), e.device(e.tB.ID, "10.2.0.1")
	e.period(dA, dA.Hostname, "up", march(15, 0))
	e.period(dB, dB.Hostname, "down", march(15, 0))
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)

	l := getJSON[availabilityList](e, va, "/api/v1/availability")
	if !slices.Equal(tenantIDs(l), []int64{e.tA.ID}) || l.Timezone != "WIB" {
		t.Fatalf("viewer list = %+v", l)
	}
	if l := getJSON[availabilityList](e, va, fmt.Sprintf("/api/v1/availability?tenant=%d", e.tB.ID)); l.Tenants == nil || len(l.Tenants) != 0 {
		t.Fatalf("viewer list of B = %+v", l.Tenants)
	}
	d := getJSON[availabilityDetail](e, va, fmt.Sprintf("/api/v1/availability/%d", e.tA.ID))
	if d.Tenant.TenantID != e.tA.ID || len(d.Devices) != 1 || d.Devices[0].Hostname != dA.Hostname || d.Incidents == nil || len(d.Incidents) != 0 {
		t.Fatalf("viewer detail = %+v", d)
	}
	for _, path := range []string{
		fmt.Sprintf("/api/v1/availability/%d", e.tB.ID),
		"/api/v1/availability/999999",
		"/api/v1/availability/abc",
		fmt.Sprintf("/api/v1/availability.csv?tenant=%d", e.tB.ID),
		"/api/v1/availability.csv?tenant=abc",
	} {
		if code, body := e.do(va, "GET", path, nil); code != 404 || !strings.Contains(string(body), "pelanggan tidak ditemukan") {
			t.Errorf("%s: %d %s, want 404", path, code, body)
		}
	}
	lines, _ := e.csvLines(va, "")
	if len(lines) != 2 || !strings.Contains(lines[1], "PT Alpha") {
		t.Fatalf("viewer csv = %q", lines)
	}
}

func TestAvailabilityStaffTenantFilter(t *testing.T) {
	e := availabilityEnv(t)
	_, admin := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)
	_, noc := e.user("noc@gnc.example", auth.RoleNOC, nil, e.tB.ID)

	if got := tenantIDs(getJSON[availabilityList](e, admin, "/api/v1/availability")); !slices.Equal(got, []int64{e.tA.ID, e.tB.ID}) {
		t.Fatalf("admin list = %v", got)
	}
	if got := tenantIDs(getJSON[availabilityList](e, admin, fmt.Sprintf("/api/v1/availability?tenant=%d", e.tB.ID))); !slices.Equal(got, []int64{e.tB.ID}) {
		t.Fatalf("admin narrowed list = %v", got)
	}
	if got := tenantIDs(getJSON[availabilityList](e, noc, "/api/v1/availability")); !slices.Equal(got, []int64{e.tB.ID}) {
		t.Fatalf("noc list = %v", got)
	}
}

func TestAvailabilityMonthValidation(t *testing.T) {
	e := availabilityEnv(t)
	_, c := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)
	paths := []string{"/api/v1/availability", fmt.Sprintf("/api/v1/availability/%d", e.tA.ID), "/api/v1/availability.csv"}
	for _, path := range paths {
		// 2024-02 is 25 months back, 2026-04 is next month.
		for _, m := range []string{"2026-13", "2026-3", "maret", "2024-02", "2026-04"} {
			if code, body := e.do(c, "GET", path+"?month="+m, nil); code != 400 {
				t.Errorf("%s month %s: %d %s, want 400", path, m, code, body)
			}
		}
		for _, m := range []string{"", "2024-03", "2026-03"} {
			if code, body := e.do(c, "GET", path+"?month="+m, nil); code != 200 {
				t.Errorf("%s month %q: %d %s, want 200", path, m, code, body)
			}
		}
	}
	l := getJSON[availabilityList](e, c, "/api/v1/availability")
	if l.Month != "2026-03" || len(l.Tenants) != 2 || len(l.Tenants[0].Days) != 31 {
		t.Fatalf("default month = %+v", l)
	}

	// The current month is that of the server timezone, UTC when unset.
	e.s.Now = func() time.Time { return time.Date(2026, time.April, 1, 1, 0, 0, 0, wib) }
	e.s.Timezone = nil
	l = getJSON[availabilityList](e, c, "/api/v1/availability")
	d := getJSON[availabilityDetail](e, c, fmt.Sprintf("/api/v1/availability/%d", e.tA.ID))
	if d.Month != "2026-03" || d.Timezone != "UTC" {
		t.Fatalf("detail month = %q, timezone = %q", d.Month, d.Timezone)
	}
	if l.Month != "2026-03" || l.Timezone != "UTC" {
		t.Fatalf("UTC default = %s %s", l.Month, l.Timezone)
	}
}

func TestAvailabilityCSV(t *testing.T) {
	e := availabilityEnv(t)
	_, c := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)
	d1, d2 := e.renamed(e.device(e.tA.ID, "10.1.0.1"), "sw,core"), e.renamed(e.device(e.tA.ID, "10.1.0.2"), "ap-1")
	dB := e.renamed(e.device(e.tB.ID, "10.2.0.1"), "=1+1")
	e.period(d1, d1.Hostname, "up", march(14, 0))
	e.period(d2, d2.Hostname, "down", march(15, 0))
	e.period(d2, d2.Hostname, "unreachable", march(15, 3))
	e.period(d2, d2.Hostname, "up", march(15, 4))
	e.period(dB, dB.Hostname, "up", march(15, 0))

	const header = "tanggal,pelanggan,perangkat,menit_up,menit_down,menit_tak_terjangkau,persen"
	lines, disp := e.csvLines(c, fmt.Sprintf("?month=2026-03&tenant=%d", e.tA.ID))
	want := []string{
		header,
		`2026-03-14,PT Alpha,"sw,core",1440.00,0.00,0.00,100.000`,
		"2026-03-15,PT Alpha,ap-1,480.00,180.00,60.00,66.667",
		`2026-03-15,PT Alpha,"sw,core",720.00,0.00,0.00,100.000`,
	}
	if !slices.Equal(lines, want) {
		t.Fatalf("csv =\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	if disp != `attachment; filename="ketersediaan-alpha-2026-03.csv"` {
		t.Fatalf("disposition = %s", disp)
	}

	// Every tenant: ordered by date, customer, device; a name that a spreadsheet
	// would run as a formula is quoted out.
	lines, disp = e.csvLines(c, "")
	want = append(want, "2026-03-15,PT Beta,'=1+1,720.00,0.00,0.00,100.000")
	if !slices.Equal(lines, want) {
		t.Fatalf("csv =\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	if disp != `attachment; filename="ketersediaan-semua-pelanggan-2026-03.csv"` {
		t.Fatalf("disposition = %s", disp)
	}
}

func TestDeleteMidMonthKeepsFigure(t *testing.T) {
	e := availabilityEnv(t)
	_, c := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	good, bad := e.device(e.tA.ID, "10.1.0.1"), e.device(e.tA.ID, "10.1.0.2")
	e.period(good, good.Hostname, "up", march(1, 0))
	e.period(bad, bad.Hostname, "up", march(1, 0))
	e.period(bad, bad.Hostname, "down", march(10, 0))
	path := fmt.Sprintf("/api/v1/availability/%d", e.tA.ID)

	before := getJSON[availabilityDetail](e, c, path)
	if before.Tenant.DownS != (5*24+12)*3600 || before.Tenant.Achieved == nil || *before.Tenant.Achieved >= 100 {
		t.Fatalf("before = %+v", before.Tenant)
	}
	if code, body := e.do(c, "DELETE", fmt.Sprintf("/api/v1/devices/%d", bad.ID), nil); code != 200 {
		t.Fatalf("delete: %d %s", code, body)
	}
	after := getJSON[availabilityDetail](e, c, path)
	if after.Tenant.DownS != before.Tenant.DownS || after.Tenant.Achieved == nil || *after.Tenant.Achieved != *before.Tenant.Achieved {
		t.Fatalf("after = %+v, before = %+v", after.Tenant, before.Tenant)
	}
	i := slices.IndexFunc(after.Devices, func(d availability.DeviceMonth) bool { return d.Hostname == bad.Hostname })
	if i < 0 || after.Devices[i].DeviceID != nil || after.Devices[i].DownS != before.Tenant.DownS {
		t.Fatalf("deleted device = %+v", after.Devices)
	}
}

func TestAvailabilityDetailFiveLongestIncidents(t *testing.T) {
	e := availabilityEnv(t)
	_, c := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)
	d := e.device(e.tA.ID, "10.1.0.1")
	for day := 1; day <= 6; day++ { // outages of 1 to 6 hours
		e.period(d, d.Hostname, "down", march(day, 0))
		e.period(d, d.Hostname, "up", march(day, day))
	}
	got := getJSON[availabilityDetail](e, c, fmt.Sprintf("/api/v1/availability/%d", e.tA.ID)).Incidents
	if len(got) != 5 || got[0].DurationS != 6*3600 || got[4].DurationS != 2*3600 {
		t.Fatalf("incidents = %+v", got)
	}
}

func TestNocMaySetSLATargetOnly(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	_, noc := e.user("noc@gnc.example", auth.RoleNOC, nil, e.tA.ID)
	_, adm := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	_, viewer := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	path := fmt.Sprintf("/api/v1/tenants/%d", e.tA.ID)

	code, body := e.do(noc, "PATCH", path, map[string]any{"sla_target": 99.9, "name": "X", "down_after": 9})
	if code != 200 {
		t.Fatalf("noc patch: %d %s", code, body)
	}
	got, err := e.st.Tenants.Get(ctx, store.Scope{All: true}, e.tA.ID)
	if err != nil || got.SLATarget != 99.9 || got.Name != e.tA.Name || got.DownAfter != e.tA.DownAfter {
		t.Fatalf("after noc patch: %+v %v", got, err)
	}
	var audits int
	entries, err := e.st.Audit.List(ctx, store.Scope{All: true}, 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range entries {
		if a.Action == "tenant.update" {
			audits++
		}
	}
	if audits != 1 {
		t.Fatalf("tenant.update audit entries = %d", audits)
	}
	if code, body := e.do(noc, "PATCH", path, map[string]any{"sla_target": 101}); code != 400 {
		t.Fatalf("noc 101: %d %s", code, body)
	}
	if code, body := e.do(noc, "PATCH", fmt.Sprintf("/api/v1/tenants/%d", e.tB.ID), map[string]any{"sla_target": 99}); code != 404 {
		t.Fatalf("noc out of scope: %d %s", code, body)
	}
	for _, c := range []*http.Client{adm, viewer} {
		if code, body := e.do(c, "PATCH", path, map[string]any{"sla_target": 95}); code != 403 {
			t.Fatalf("tenant user patch: %d %s", code, body)
		}
	}
}

func TestDashboardAvailabilityBelow(t *testing.T) {
	e := availabilityEnv(t)
	_, c := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	type dash struct {
		Availability *struct {
			Month    string   `json:"month"`
			Achieved *float64 `json:"achieved"`
			Target   *float64 `json:"target"`
			Below    int      `json:"below"`
		} `json:"availability"`
	}

	// Nothing monitored: no figure and nobody below target.
	a := getJSON[dash](e, c, "/api/v1/dashboard").Availability
	if a == nil || a.Month != "2026-03" || a.Achieved != nil || a.Target != nil || a.Below != 0 {
		t.Fatalf("no data: %+v", a)
	}

	dA, dB := e.device(e.tA.ID, "10.1.0.1"), e.device(e.tB.ID, "10.2.0.1")
	e.period(dA, dA.Hostname, "up", march(1, 0))
	e.period(dB, dB.Hostname, "down", march(1, 0))
	a = getJSON[dash](e, c, "/api/v1/dashboard").Availability
	if a == nil || a.Below != 1 || a.Target != nil || a.Achieved == nil || *a.Achieved != 50 {
		t.Fatalf("two tenants: %+v", a)
	}
	a = getJSON[dash](e, va, "/api/v1/dashboard").Availability
	if a == nil || a.Below != 0 || a.Target == nil || *a.Target != 99.5 || a.Achieved == nil || *a.Achieved != 100 {
		t.Fatalf("one tenant: %+v", a)
	}
	_, body := e.do(va, "GET", fmt.Sprintf("/api/v1/dashboard?tenant=%d", e.tB.ID), nil)
	if strings.Contains(string(body), `"availability"`) {
		t.Fatalf("empty scope: %s", body)
	}
}
