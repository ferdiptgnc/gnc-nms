package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"gncnms/internal/auth"
	"gncnms/internal/store"
)

type clientsBody struct {
	Clients   []store.Client       `json:"clients"`
	Sources   []store.ClientSource `json:"sources"`
	Truncated bool                 `json:"truncated"`
}

func (e *env) syncClients(d store.Device, source string, seen ...store.ClientSeen) {
	e.t.Helper()
	if err := e.st.Clients.Sync(context.Background(), store.ClientSync{TenantID: d.TenantID, DeviceID: d.ID,
		Source: source, Seen: seen, At: time.Now(), Complete: true}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) clients(c *http.Client, path string) (clientsBody, string) {
	e.t.Helper()
	code, b := e.do(c, "GET", path, nil)
	var out clientsBody
	if err := json.Unmarshal(b, &out); err != nil || code != 200 {
		e.t.Fatalf("GET %s: %d %s", path, code, b)
	}
	return out, string(b)
}

func clientNames(b clientsBody) []string {
	names := []string{}
	for _, c := range b.Clients {
		names = append(names, c.Name)
	}
	slices.Sort(names)
	return names
}

func (e *env) auditLog() []store.AuditEntry {
	e.t.Helper()
	log, err := e.st.Audit.List(context.Background(), store.Scope{All: true}, 100)
	if err != nil {
		e.t.Fatal(err)
	}
	return log
}

// clientEnv has one laptop behind a router in each tenant.
func clientEnv(t *testing.T) (*env, store.Device, store.Device) {
	t.Helper()
	e := newEnv(t)
	dA, dB := e.device(e.tA.ID, "10.1.0.1"), e.device(e.tB.ID, "10.2.0.1")
	e.syncClients(dA, "dhcp", store.ClientSeen{MAC: "3c:22:fb:1a:2b:01", IP: "10.1.0.50", Name: "laptop-a"})
	e.syncClients(dB, "dhcp", store.ClientSeen{MAC: "3c:22:fb:1a:2b:02", IP: "10.2.0.50", Name: "laptop-b"})
	return e, dA, dB
}

func TestClientSearchAPIScopes(t *testing.T) {
	e, dA, dB := clientEnv(t)
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	_, noc := e.user("noc@gnc.example", auth.RoleNOC, nil, e.tA.ID)
	_, admin := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)
	for _, c := range []struct {
		who    string
		client *http.Client
		query  string
		want   []string
	}{
		{"viewer A", va, "q=laptop", []string{"laptop-a"}},
		{"viewer A, tenant B", va, fmt.Sprintf("tenant=%d", e.tB.ID), []string{}},
		{"viewer A, device B", va, fmt.Sprintf("device_id=%d", dB.ID), []string{}},
		{"noc", noc, "", []string{"laptop-a"}},
		{"noc, tenant B", noc, fmt.Sprintf("tenant=%d", e.tB.ID), []string{}},
		{"admin", admin, "", []string{"laptop-a", "laptop-b"}},
		{"admin, tenant B", admin, fmt.Sprintf("tenant=%d", e.tB.ID), []string{"laptop-b"}},
		{"admin, device A", admin, fmt.Sprintf("device_id=%d", dA.ID), []string{"laptop-a"}},
		{"admin, filters", admin, "q=laptop&source=hotspot", []string{}},
		{"admin, disconnected", admin, "connected=false", []string{}},
		{"admin, connected", admin, "connected=true&source=dhcp&q=10.2.", []string{"laptop-b"}},
	} {
		got, raw := e.clients(c.client, "/api/v1/clients?"+c.query)
		if !slices.Equal(clientNames(got), c.want) || got.Truncated || !strings.Contains(raw, `"clients":[`) {
			t.Errorf("%s: %s, want %v", c.who, raw, c.want)
		}
	}
}

func TestClientSearchAuditedForStaff(t *testing.T) {
	e, dA, _ := clientEnv(t)
	u, noc := e.user("noc@gnc.example", auth.RoleNOC, nil, e.tA.ID)
	_, admA := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	_, pa := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)

	e.clients(admA, "/api/v1/clients?q=laptop")
	if log := e.auditLog(); len(log) != 0 {
		t.Fatalf("tenant admin search was audited: %+v", log)
	}
	e.clients(noc, "/api/v1/clients?q=laptop")
	log := e.auditLog()
	if len(log) != 1 || log[0].Action != "clients.search" || log[0].Target != `q="laptop"` ||
		log[0].UserID == nil || *log[0].UserID != u.ID || log[0].TenantID != nil {
		t.Fatalf("audit = %+v", log)
	}
	e.clients(pa, fmt.Sprintf("/api/v1/clients?q=laptop&source=dhcp&connected=true&device_id=%d&tenant=%d", dA.ID, e.tA.ID))
	log = e.auditLog()
	want := fmt.Sprintf(`q="laptop" source=dhcp connected=true device=%d tenant=%d`, dA.ID, e.tA.ID)
	if len(log) != 2 || log[0].Target != want || log[0].TenantID == nil || *log[0].TenantID != e.tA.ID {
		t.Fatalf("audit = %+v, want target %s", log, want)
	}
}

func TestClientSearchValidation(t *testing.T) {
	e, _, _ := clientEnv(t)
	_, noc := e.user("noc@gnc.example", auth.RoleNOC, nil, e.tA.ID)
	for _, q := range []string{"source=foo", "connected=maybe", "q=" + strings.Repeat("a", 101)} {
		if code, b := e.do(noc, "GET", "/api/v1/clients?"+q, nil); code != 400 {
			t.Errorf("%s: %d %s, want 400", q, code, b)
		}
	}
	if code, b := e.do(noc, "GET", "/api/v1/clients?q="+strings.Repeat("a", 101), nil); !strings.Contains(string(b), "teks pencarian terlalu panjang") {
		t.Errorf("long q: %d %s", code, b)
	}
	if code, b := e.do(noc, "GET", "/api/v1/clients?q="+strings.Repeat("%C3%A9", 100), nil); code != 200 {
		t.Errorf("100 two-byte characters: %d %s", code, b)
	}
	if code, _ := e.do(&http.Client{}, "GET", "/api/v1/clients", nil); code != 401 {
		t.Errorf("anonymous: %d", code)
	}
}

// manyClients returns n clients with distinct MACs.
func manyClients(n int) []store.ClientSeen {
	seen := make([]store.ClientSeen, n)
	for i := range seen {
		seen[i] = store.ClientSeen{MAC: fmt.Sprintf("02:00:00:00:%02x:%02x", i>>8, i&0xff)}
	}
	return seen
}

func TestClientSearchTruncated(t *testing.T) {
	e := newEnv(t)
	d := e.device(e.tA.ID, "10.1.0.1")
	e.syncClients(d, "dhcp", manyClients(501)...)
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	got, _ := e.clients(va, "/api/v1/clients")
	if len(got.Clients) != 500 || !got.Truncated {
		t.Fatalf("got %d rows, truncated %v", len(got.Clients), got.Truncated)
	}
	// the device view has its own, higher limit
	got, _ = e.clients(va, fmt.Sprintf("/api/v1/devices/%d/clients", d.ID))
	if len(got.Clients) != 501 || got.Truncated {
		t.Fatalf("device: %d rows, truncated %v", len(got.Clients), got.Truncated)
	}
}

func TestDeviceClients(t *testing.T) {
	e, dA, dB := clientEnv(t)
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	_, noc := e.user("noc@gnc.example", auth.RoleNOC, nil, e.tA.ID)
	for _, c := range []*http.Client{va, noc} {
		got, raw := e.clients(c, fmt.Sprintf("/api/v1/devices/%d/clients", dA.ID))
		if !slices.Equal(clientNames(got), []string{"laptop-a"}) || got.Truncated ||
			len(got.Sources) != 1 || got.Sources[0].Source != "dhcp" || got.Sources[0].LastOKAt == nil {
			t.Fatalf("device A: %s", raw)
		}
		if code, b := e.do(c, "GET", fmt.Sprintf("/api/v1/devices/%d/clients", dB.ID), nil); code != 404 {
			t.Fatalf("device B: %d %s", code, b)
		}
	}
	if log := e.auditLog(); len(log) != 0 {
		t.Fatalf("device view was audited: %+v", log)
	}
	empty := e.device(e.tA.ID, "10.1.0.2")
	_, raw := e.clients(va, fmt.Sprintf("/api/v1/devices/%d/clients", empty.ID))
	if !strings.Contains(raw, `"clients":[]`) || !strings.Contains(raw, `"sources":[]`) {
		t.Fatalf("empty device: %s", raw)
	}
}

// A device's pools come with its clients: name, use and share, nothing more.
func TestDeviceClientsPools(t *testing.T) {
	e, dA, dB := clientEnv(t)
	ctx := context.Background()
	if err := e.st.Clients.SetPools(ctx, dA.ID, []store.ClientPool{{Name: "pool-tamu", Used: 10, Size: 11}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := e.st.Clients.SetPools(ctx, dB.ID, []store.ClientPool{{Name: "pool-beta", Used: 1, Size: 2}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	code, b := e.do(va, "GET", fmt.Sprintf("/api/v1/devices/%d/clients", dA.ID), nil)
	var out struct {
		Pools []map[string]any `json:"pools"`
	}
	if err := json.Unmarshal(b, &out); code != 200 || err != nil {
		t.Fatalf("%d %s", code, b)
	}
	if len(out.Pools) != 1 {
		t.Fatalf("pools: %s", b)
	}
	p := out.Pools[0]
	keys := slices.Sorted(maps.Keys(p))
	if !slices.Equal(keys, []string{"name", "percent", "size", "used"}) || p["name"] != "pool-tamu" || p["used"] != 10.0 || p["size"] != 11.0 ||
		math.Abs(p["percent"].(float64)-1000.0/11) > 1e-9 {
		t.Fatalf("pool = %v", p)
	}
	if code, b := e.do(va, "GET", fmt.Sprintf("/api/v1/devices/%d/clients", dB.ID), nil); code != 404 || strings.Contains(string(b), "pool-beta") {
		t.Fatalf("device B: %d %s", code, b)
	}
	empty := e.device(e.tA.ID, "10.1.0.2")
	if _, raw := e.clients(va, fmt.Sprintf("/api/v1/devices/%d/clients", empty.ID)); !strings.Contains(raw, `"pools":[]`) {
		t.Fatalf("empty device: %s", raw)
	}
}

// Search text PostgreSQL cannot hold is the caller's mistake: a 400, with no
// audit row and nothing in the error log.
func TestClientSearchRejectsBadText(t *testing.T) {
	e, _, _ := clientEnv(t)
	var logged strings.Builder
	e.s.Log = slog.New(slog.NewTextHandler(&logged, nil))
	_, noc := e.user("noc@gnc.example", auth.RoleNOC, nil, e.tA.ID)
	for _, q := range []string{"lap%00top", "%FF", "lap%C3"} {
		code, b := e.do(noc, "GET", "/api/v1/clients?q="+q, nil)
		if code != 400 || !strings.Contains(string(b), "teks pencarian tidak valid") {
			t.Errorf("q=%s: %d %s", q, code, b)
		}
	}
	if log := e.auditLog(); len(log) != 0 {
		t.Errorf("audited: %+v", log)
	}
	if logged.Len() != 0 {
		t.Errorf("log = %q", logged.String())
	}
}
