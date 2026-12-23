package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"gncnms/internal/auth"
	"gncnms/internal/store"
)

type searchBody struct {
	Devices []map[string]any `json:"devices"`
	Clients []map[string]any `json:"clients"`
	Tenants []map[string]any `json:"tenants"`
}

func (e *env) search(c *http.Client, q string) (searchBody, string) {
	e.t.Helper()
	code, b := e.do(c, "GET", "/api/v1/search?q="+q, nil)
	var out searchBody
	if err := json.Unmarshal(b, &out); err != nil || code != 200 {
		e.t.Fatalf("search %q: %d %s", q, code, b)
	}
	return out, string(b)
}

func field(rows []map[string]any, key string) []string {
	out := []string{}
	for _, r := range rows {
		out = append(out, fmt.Sprint(r[key]))
	}
	slices.Sort(out)
	return out
}

func (e *env) named(tenant int64, name, ip string) store.Device {
	e.t.Helper()
	d, err := e.st.Devices.Create(e.t.Context(), store.Scope{All: true},
		store.Device{TenantID: tenant, Hostname: name, IP: ip, Location: "rak 1"}, store.WriteOpts{})
	if err != nil {
		e.t.Fatal(err)
	}
	return d
}

func keys(m map[string]any) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func TestSearchScopedGroups(t *testing.T) {
	e := newEnv(t)
	dA := e.named(e.tA.ID, "core-a", "10.1.0.1")
	e.named(e.tB.ID, "core-b", "10.2.0.1")
	e.syncClients(dA, "dhcp", store.ClientSeen{MAC: "3c:22:fb:1a:2b:01", IP: "10.1.0.50", Name: "laptop-a"})
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	_, admin := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)

	got, raw := e.search(va, "core")
	if !slices.Equal(field(got.Devices, "hostname"), []string{"core-a"}) || !strings.Contains(raw, `"tenants":[]`) || strings.Contains(raw, "Beta") {
		t.Fatalf("viewer core: %s", raw)
	}
	if k := keys(got.Devices[0]); !slices.Equal(k, []string{"hostname", "id", "ip", "location", "status", "tenant_name"}) {
		t.Fatalf("device fields: %v", k)
	}

	got, raw = e.search(admin, "core")
	if !slices.Equal(field(got.Devices, "hostname"), []string{"core-a", "core-b"}) || len(got.Tenants) != 0 {
		t.Fatalf("admin core: %s", raw)
	}
	got, raw = e.search(admin, "alph")
	if !slices.Equal(field(got.Tenants, "name"), []string{"PT Alpha"}) || !slices.Equal(keys(got.Tenants[0]), []string{"id", "name"}) {
		t.Fatalf("admin tenants: %s", raw)
	}
	if got, raw = e.search(va, "alph"); len(got.Tenants) != 0 {
		t.Fatalf("viewer tenants: %s", raw)
	}
	got, raw = e.search(admin, fmt.Sprintf("core&tenant=%d", e.tB.ID))
	if !slices.Equal(field(got.Devices, "hostname"), []string{"core-b"}) {
		t.Fatalf("admin tenant picker: %s", raw)
	}

	for _, q := range []string{"a", "", "+a+"} {
		if got, raw = e.search(admin, q); raw != `{"devices":[],"clients":[],"tenants":[]}`+"\n" {
			t.Fatalf("short q %q: %s", q, raw)
		}
	}

	got, raw = e.search(va, "3c:22:fb")
	if !slices.Equal(field(got.Clients, "name"), []string{"laptop-a"}) || got.Clients[0]["device_name"] != "core-a" ||
		!slices.Equal(keys(got.Clients[0]), []string{"device_id", "device_name", "id", "ip", "mac", "name"}) {
		t.Fatalf("mac: %s", raw)
	}

	// wildcards are literal
	if got, raw = e.search(admin, "%25%25"); len(got.Devices)+len(got.Tenants)+len(got.Clients) != 0 {
		t.Fatalf("wildcard: %s", raw)
	}
	if code, b := e.do(admin, "GET", "/api/v1/search?q="+strings.Repeat("a", 101), nil); code != 400 {
		t.Fatalf("long q: %d %s", code, b)
	}
	if code, b := e.do(admin, "GET", "/api/v1/search?q=a%00b", nil); code != 400 {
		t.Fatalf("NUL q: %d %s", code, b)
	}
}

func TestSearchCapsGroups(t *testing.T) {
	e := newEnv(t)
	for i := range 10 {
		e.named(e.tA.ID, fmt.Sprintf("sw-%d", i), fmt.Sprintf("10.1.0.%d", i+1))
	}
	_, admin := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)
	if got, raw := e.search(admin, "sw-"); len(got.Devices) != 8 {
		t.Fatalf("devices = %d: %s", len(got.Devices), raw)
	}
}

func TestSearchAuditsStaffClients(t *testing.T) {
	e, _, _ := clientEnv(t)
	_, admA := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	u, noc := e.user("noc@gnc.example", auth.RoleNOC, nil, e.tA.ID)

	e.search(admA, "laptop")
	e.search(noc, "nothing-here")
	if log := e.auditLog(); len(log) != 0 {
		t.Fatalf("audited without staff seeing clients: %+v", log)
	}
	e.search(noc, "laptop")
	log := e.auditLog()
	if len(log) != 1 || log[0].Action != "clients.search" || log[0].Target != `q="laptop"` || log[0].UserID == nil || *log[0].UserID != u.ID {
		t.Fatalf("audit = %+v", log)
	}
}

func TestSparklinesDropsOutOfScope(t *testing.T) {
	e := newEnv(t)
	dA, dB := e.device(e.tA.ID, "10.1.0.1"), e.device(e.tB.ID, "10.2.0.1")
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)

	code, b := e.do(va, "GET", fmt.Sprintf("/api/v1/devices/sparklines?ids=%d,%d,999999&kind=rtt", dA.ID, dB.ID), nil)
	if code != 200 || strings.TrimSpace(string(b)) != fmt.Sprintf(`{"%d":[[1,2]]}`, dA.ID) {
		t.Fatalf("sparklines: %d %s", code, b)
	}
	if !slices.Equal(e.graph.sparkIDs, []int64{dA.ID}) || e.graph.sparkKind != "rtt" || e.graph.sparkStep.Minutes() != 5 {
		t.Fatalf("asked for %v %s %s", e.graph.sparkIDs, e.graph.sparkKind, e.graph.sparkStep)
	}

	// nothing in scope: no query at all
	e.graph.sparkIDs = nil
	code, b = e.do(va, "GET", fmt.Sprintf("/api/v1/devices/sparklines?ids=%d&kind=cpu", dB.ID), nil)
	if code != 200 || strings.TrimSpace(string(b)) != `{}` || e.graph.sparkIDs != nil {
		t.Fatalf("out of scope only: %d %s %v", code, b, e.graph.sparkIDs)
	}

	many := strings.Repeat(fmt.Sprintf("%d,", dA.ID), 100)
	if code, b := e.do(va, "GET", "/api/v1/devices/sparklines?kind=rtt&ids="+strings.TrimSuffix(many, ","), nil); code != 200 {
		t.Fatalf("100 ids: %d %s", code, b)
	}
	for _, q := range []string{"kind=rtt&ids=" + many + "1", "kind=traffic&ids=1", "ids=1", "kind=rtt&ids=x", "kind=rtt&ids=1&range=2y"} {
		if code, b := e.do(va, "GET", "/api/v1/devices/sparklines?"+q, nil); code != 400 {
			t.Errorf("%.40s: %d %s, want 400", q, code, b)
		}
	}
}

func TestDashboardBusiestPorts(t *testing.T) {
	e := newEnv(t)
	d := e.device(e.tA.ID, "10.1.0.1")
	var ports []store.Port
	for i := range 7 {
		ports = append(ports, store.Port{IfIndex: i + 1, Name: fmt.Sprintf("ether%d", i+1), SpeedBps: 1e9, OperStatus: 1, InBps: 1e6})
	}
	if err := e.st.Ports.Upsert(t.Context(), e.tA.ID, d.ID, ports); err != nil {
		t.Fatal(err)
	}
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	_, vb := e.user("viewer@beta.example", auth.RoleTenantViewer, &e.tB.ID)
	for who, want := range map[*http.Client]int{va: 5, vb: 0} {
		code, b := e.do(who, "GET", "/api/v1/dashboard", nil)
		var out struct {
			BusiestPorts []store.Port `json:"busiest_ports"`
		}
		if err := json.Unmarshal(b, &out); err != nil || code != 200 || out.BusiestPorts == nil || len(out.BusiestPorts) != want {
			t.Fatalf("dashboard want %d: %d %s", want, code, b)
		}
	}
}
