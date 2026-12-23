package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"gncnms/internal/auth"
	"gncnms/internal/metrics"
	"gncnms/internal/secret"
	"gncnms/internal/snmpx"
	"gncnms/internal/store"
	"gncnms/internal/testutil"
)

type fakeGraph struct {
	mu   sync.Mutex
	last metrics.Query

	sparkIDs  []int64
	sparkKind string
	sparkStep time.Duration
}

func (g *fakeGraph) Sparklines(_ context.Context, ids []int64, kind string, _, _ time.Time, step time.Duration) (map[int64][][2]float64, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.sparkIDs, g.sparkKind, g.sparkStep = ids, kind, step
	out := map[int64][][2]float64{}
	for _, id := range ids {
		out[id] = [][2]float64{{1, 2}}
	}
	return out, nil
}

func (g *fakeGraph) Range(_ context.Context, q metrics.Query) ([]metrics.Series, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.last = q
	return []metrics.Series{{Label: "cpu", Points: [][2]float64{{1, 2}}}}, nil
}

type env struct {
	t      *testing.T
	st     *store.Store
	s      *Server
	srv    *httptest.Server
	graph  *fakeGraph
	tA, tB store.Tenant
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	box, _ := secret.New(make([]byte, 32))
	pool := testutil.NewDB(t)
	st := store.New(pool, box)
	g := &fakeGraph{}
	s := &Server{
		Store: st, Sessions: auth.NewSessions(pool), Graph: g, Hub: NewHub(),
		Static: fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>GNC NMS</title>")},
			"assets/app.js": {Data: []byte("console.log(1)")}},
	}
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	tA, err := st.Tenants.Create(ctx, store.Tenant{Name: "PT Alpha", Slug: "alpha"})
	if err != nil {
		t.Fatal(err)
	}
	tB, _ := st.Tenants.Create(ctx, store.Tenant{Name: "PT Beta", Slug: "beta"})
	return &env{t: t, st: st, s: s, srv: srv, graph: g, tA: tA, tB: tB}
}

// user creates a user and returns a logged-in client.
func (e *env) user(email, role string, tenant *int64, assigned ...int64) (store.User, *http.Client) {
	e.t.Helper()
	h, _ := auth.HashPassword("rahasia123")
	u, err := e.st.Users.Create(context.Background(), store.User{Email: email, Name: email, PasswordHash: h, Role: role, TenantID: tenant, AssignedTenants: assigned})
	if err != nil {
		e.t.Fatal(err)
	}
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	code, body := e.do(c, "POST", "/api/v1/auth/login", map[string]string{"email": email, "password": "rahasia123"})
	if code != 200 {
		e.t.Fatalf("login %s: %d %s", email, code, body)
	}
	return u, c
}

func (e *env) do(c *http.Client, method, path string, body any) (int, []byte) {
	e.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

func ptr(v int64) *int64 { return &v }

func (e *env) device(tenant int64, ip string) store.Device {
	e.t.Helper()
	d, err := e.st.Devices.Create(context.Background(), store.Scope{All: true}, store.Device{TenantID: tenant, Hostname: "dev-" + ip, IP: ip}, store.WriteOpts{})
	if err != nil {
		e.t.Fatal(err)
	}
	return d
}

func (e *env) alert(tenant int64, dev store.Device, ruleName string) store.Alert {
	e.t.Helper()
	ctx := context.Background()
	r, err := e.st.Rules.Create(ctx, store.Scope{All: true}, store.Rule{TenantID: tenant, Name: ruleName, Kind: "device_down", Severity: "critical", Enabled: true})
	if err != nil {
		e.t.Fatal(err)
	}
	a, _, err := e.st.Alerts.Open(ctx, store.Alert{TenantID: tenant, RuleID: &r.ID, DeviceID: &dev.ID, Subject: "device_down:1", Severity: "critical", Title: "DOWN", StartedAt: time.Now()})
	if err != nil {
		e.t.Fatal(err)
	}
	return a
}

func TestLoginFlow(t *testing.T) {
	e := newEnv(t)
	_, c := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)
	if code, body := e.do(c, "GET", "/api/v1/me", nil); code != 200 || !strings.Contains(string(body), "admin@gnc.example") {
		t.Fatalf("me: %d %s", code, body)
	}
	if code, _ := e.do(c, "POST", "/api/v1/auth/logout", nil); code != 200 {
		t.Fatalf("logout %d", code)
	}
	if code, _ := e.do(c, "GET", "/api/v1/me", nil); code != 401 {
		t.Fatalf("me after logout: %d", code)
	}
	anon := &http.Client{}
	if code, body := e.do(anon, "POST", "/api/v1/auth/login", map[string]string{"email": "admin@gnc.example", "password": "salah-salah"}); code != 401 || strings.Contains(string(body), "rahasia") {
		t.Fatalf("bad password: %d %s", code, body)
	}
	if code, _ := e.do(anon, "POST", "/api/v1/auth/login", map[string]string{"email": "nobody@gnc.example", "password": "rahasia123"}); code != 401 {
		t.Fatalf("unknown user: %d", code)
	}
	if code, body := e.do(anon, "GET", "/api/v1/devices", nil); code != 401 || !strings.Contains(string(body), `"error"`) {
		t.Fatalf("anonymous: %d %s", code, body)
	}
}

func TestLoginThrottled(t *testing.T) {
	e := newEnv(t)
	e.user("ops@gnc.example", auth.RolePlatformAdmin, nil)
	anon := &http.Client{}
	for i := 0; i < 10; i++ {
		e.do(anon, "POST", "/api/v1/auth/login", map[string]string{"email": "ops@gnc.example", "password": "tebak-tebak"})
	}
	if code, _ := e.do(anon, "POST", "/api/v1/auth/login", map[string]string{"email": "ops@gnc.example", "password": "rahasia123"}); code != 429 {
		t.Fatalf("after 10 failures got %d, want 429", code)
	}
}

func TestCrossTenant404(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	_, admA := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	dB := e.device(e.tB.ID, "10.2.0.1")
	if err := e.st.Ports.Upsert(ctx, e.tB.ID, dB.ID, []store.Port{{IfIndex: 1, Name: "ether1"}}); err != nil {
		t.Fatal(err)
	}
	aB := e.alert(e.tB.ID, dB, "down B")
	chB, err := e.st.Channels.Create(ctx, store.Scope{All: true}, store.Channel{TenantID: e.tB.ID, Kind: "webhook", Name: "B", Config: []byte(`{"url":"http://127.0.0.1:1"}`), Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	credB, _ := e.st.Credentials.Create(ctx, store.Scope{All: true}, store.Credential{TenantID: e.tB.ID, Name: "b", Auth: snmpx.Auth{Version: "2c", Community: "x"}})
	rules, _ := e.st.Rules.List(ctx, store.Scope{TenantIDs: []int64{e.tB.ID}})

	for _, c := range []*http.Client{va, admA} {
		for _, rq := range []struct{ method, path string }{
			{"GET", fmt.Sprintf("/api/v1/devices/%d", dB.ID)},
			{"GET", fmt.Sprintf("/api/v1/devices/%d/ports", dB.ID)},
			{"GET", fmt.Sprintf("/api/v1/devices/%d/sensors", dB.ID)},
			{"GET", fmt.Sprintf("/api/v1/devices/%d/events", dB.ID)},
			{"GET", fmt.Sprintf("/api/v1/devices/%d/graph?kind=cpu&range=1h", dB.ID)},
			{"PATCH", fmt.Sprintf("/api/v1/devices/%d", dB.ID)},
			{"DELETE", fmt.Sprintf("/api/v1/devices/%d", dB.ID)},
			{"POST", fmt.Sprintf("/api/v1/devices/%d/poll", dB.ID)},
			{"POST", fmt.Sprintf("/api/v1/alerts/%d/ack", aB.ID)},
			{"PATCH", fmt.Sprintf("/api/v1/rules/%d", rules[0].ID)},
			{"DELETE", fmt.Sprintf("/api/v1/rules/%d", rules[0].ID)},
			{"PATCH", fmt.Sprintf("/api/v1/channels/%d", chB.ID)},
			{"POST", fmt.Sprintf("/api/v1/channels/%d/test", chB.ID)},
			{"DELETE", fmt.Sprintf("/api/v1/credentials/%d", credB.ID)},
			{"PATCH", fmt.Sprintf("/api/v1/tenants/%d", e.tB.ID)},
		} {
			var body any
			if rq.method == "PATCH" {
				body = map[string]any{"name": "x"}
			}
			if code, b := e.do(c, rq.method, rq.path, body); code != 404 && !(rq.path == fmt.Sprintf("/api/v1/tenants/%d", e.tB.ID) && code == 403) {
				t.Errorf("%s %s → %d %s, want 404", rq.method, rq.path, code, b)
			}
		}
		for _, list := range []string{"/api/v1/devices", "/api/v1/alerts?state=all", "/api/v1/rules", "/api/v1/channels", "/api/v1/credentials", "/api/v1/tenants"} {
			_, b := e.do(c, "GET", list, nil)
			if strings.Contains(string(b), `"tenant_id":`+fmt.Sprint(e.tB.ID)) || strings.Contains(string(b), "PT Beta") {
				t.Errorf("%s leaks tenant B: %s", list, b)
			}
		}
	}
}

func TestViewerCannotWrite(t *testing.T) {
	e := newEnv(t)
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	if code, _ := e.do(va, "POST", "/api/v1/devices", map[string]any{"tenant_id": e.tA.ID, "ip": "10.1.0.1"}); code != 403 {
		t.Fatalf("viewer POST /devices = %d, want 403", code)
	}
	d := e.device(e.tA.ID, "10.1.0.2")
	if code, _ := e.do(va, "DELETE", fmt.Sprintf("/api/v1/devices/%d", d.ID), nil); code != 403 {
		t.Fatalf("viewer DELETE = %d", code)
	}
	if code, _ := e.do(va, "GET", fmt.Sprintf("/api/v1/devices/%d", d.ID), nil); code != 200 {
		t.Fatalf("viewer GET own device = %d", code)
	}
}

func TestNOCScope(t *testing.T) {
	e := newEnv(t)
	dA, dB := e.device(e.tA.ID, "10.1.0.1"), e.device(e.tB.ID, "10.2.0.1")
	aA, aB := e.alert(e.tA.ID, dA, "down A"), e.alert(e.tB.ID, dB, "down B")
	_, noc := e.user("noc@gnc.example", auth.RoleNOC, nil, e.tA.ID)
	code, b := e.do(noc, "GET", "/api/v1/devices", nil)
	var devs []store.Device
	_ = json.Unmarshal(b, &devs)
	if code != 200 || len(devs) != 1 || devs[0].ID != dA.ID {
		t.Fatalf("noc devices: %d %s", code, b)
	}
	if code, b := e.do(noc, "POST", fmt.Sprintf("/api/v1/alerts/%d/ack", aA.ID), nil); code != 200 || !strings.Contains(string(b), `"acknowledged"`) {
		t.Fatalf("noc ack A: %d %s", code, b)
	}
	if code, _ := e.do(noc, "POST", fmt.Sprintf("/api/v1/alerts/%d/ack", aB.ID), nil); code != 404 {
		t.Fatalf("noc ack B: %d", code)
	}
	if code, _ := e.do(noc, "POST", "/api/v1/devices", map[string]any{"tenant_id": e.tA.ID, "ip": "10.1.0.9"}); code != 403 {
		t.Fatalf("noc create device: %d", code)
	}
}

func TestCredentialsNeverReturnSecrets(t *testing.T) {
	e := newEnv(t)
	_, adm := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	code, b := e.do(adm, "POST", "/api/v1/credentials", map[string]any{"name": "core", "version": "2c", "community": "s3cr3t-community"})
	if code != 201 || strings.Contains(string(b), "s3cr3t") {
		t.Fatalf("create: %d %s", code, b)
	}
	if _, b := e.do(adm, "GET", "/api/v1/credentials", nil); strings.Contains(string(b), "s3cr3t") || !strings.Contains(string(b), `"core"`) {
		t.Fatalf("list: %s", b)
	}
	code, b = e.do(adm, "POST", "/api/v1/channels", map[string]any{"kind": "telegram", "name": "NOC", "enabled": true,
		"config": map[string]string{"bot_token": "123:SECRETTOKEN", "chat_id": "-1"}})
	if code != 201 || strings.Contains(string(b), "SECRETTOKEN") {
		t.Fatalf("channel create: %d %s", code, b)
	}
	if _, b := e.do(adm, "GET", "/api/v1/channels", nil); strings.Contains(string(b), "SECRETTOKEN") {
		t.Fatalf("channel list leaks: %s", b)
	}
	if code, b := e.do(adm, "POST", "/api/v1/channels", map[string]any{"kind": "telegram", "name": "bad", "config": map[string]string{}}); code != 400 {
		t.Fatalf("invalid channel config: %d %s", code, b)
	}
}

func TestGraphRequiresKnownKind(t *testing.T) {
	e := newEnv(t)
	d := e.device(e.tA.ID, "10.1.0.1")
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	if code, _ := e.do(va, "GET", fmt.Sprintf("/api/v1/devices/%d/graph?kind=bogus", d.ID), nil); code != 400 {
		t.Fatalf("unknown kind: %d", code)
	}
	if code, _ := e.do(va, "GET", fmt.Sprintf("/api/v1/devices/%d/graph?kind=cpu&range=99y", d.ID), nil); code != 400 {
		t.Fatalf("unknown range: %d", code)
	}
	code, b := e.do(va, "GET", fmt.Sprintf("/api/v1/devices/%d/graph?kind=traffic&ifindex=3&range=6h", d.ID), nil)
	if code != 200 || !strings.Contains(string(b), `"points"`) {
		t.Fatalf("graph: %d %s", code, b)
	}
	q := e.graph.last
	if q.TenantID != e.tA.ID || q.DeviceID != d.ID || q.Kind != "traffic" || q.IfIndex != 3 || q.Step != 2*time.Minute {
		t.Fatalf("query %+v", q)
	}
	if code, b := e.do(va, "GET", fmt.Sprintf("/api/v1/devices/%d/graph?kind=discards&ifindex=3&range=24h", d.ID), nil); code != 200 {
		t.Fatalf("discards: %d %s", code, b)
	}
}

func TestGraphPollerKind(t *testing.T) {
	e := newEnv(t)
	d := e.device(e.tA.ID, "10.1.0.1")
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	code, b := e.do(va, "GET", fmt.Sprintf("/api/v1/devices/%d/graph?kind=poller&poller=mikrotik.optical&field=rx_dbm", d.ID), nil)
	if code != 200 {
		t.Fatalf("poller graph: %d %s", code, b)
	}
	if q := e.graph.last; q.Kind != "poller" || q.Poller != "mikrotik.optical" || q.Field != "rx_dbm" {
		t.Fatalf("query %+v", q)
	}
	if code, _ := e.do(va, "GET", fmt.Sprintf("/api/v1/devices/%d/graph?kind=poller&poller=%s&field=rx_dbm", d.ID, url.QueryEscape(`a"}`)), nil); code != 400 {
		t.Fatalf("injected poller key: %d", code)
	}
}

func TestSSEFiltersByTenant(t *testing.T) {
	e := newEnv(t)
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", e.srv.URL+"/api/v1/stream", nil)
	resp, err := va.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("content-type %q", ct)
	}
	for e.s.Hub.Subscribers() == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	e.s.Hub.Publish(Event{Type: "device", TenantID: e.tB.ID, Data: map[string]string{"host": "beta-secret"}})
	e.s.Hub.Publish(Event{Type: "device", TenantID: e.tA.ID, Data: map[string]string{"host": "alpha-core"}})
	sc := bufio.NewScanner(resp.Body)
	var got []string
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "data:") {
			got = append(got, line)
			break
		}
	}
	if len(got) != 1 || !strings.Contains(got[0], "alpha-core") {
		t.Fatalf("first event %v", got)
	}
}

func TestAuditOnWrite(t *testing.T) {
	e := newEnv(t)
	u, adm := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	code, b := e.do(adm, "POST", "/api/v1/devices", map[string]any{"ip": "10.1.0.7", "hostname": "edge-07"})
	if code != 201 {
		t.Fatalf("create device: %d %s", code, b)
	}
	var d store.Device
	_ = json.Unmarshal(b, &d)
	if d.TenantID != e.tA.ID {
		t.Fatalf("tenant defaulted to %d", d.TenantID)
	}
	e.do(adm, "PATCH", fmt.Sprintf("/api/v1/devices/%d", d.ID), map[string]any{"location": "POP Bekasi"})
	e.do(adm, "DELETE", fmt.Sprintf("/api/v1/devices/%d", d.ID), nil)
	log, err := e.st.Audit.List(context.Background(), store.Scope{All: true}, 10)
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, l := range log {
		if l.UserID == nil || *l.UserID != u.ID || l.TenantID == nil || *l.TenantID != e.tA.ID {
			t.Fatalf("audit row %+v", l)
		}
		actions = append(actions, l.Action)
	}
	if strings.Join(actions, ",") != "device.delete,device.update,device.create" {
		t.Fatalf("actions %v", actions)
	}
}

func TestDevicePatchKeepsTenantAndValidatesIP(t *testing.T) {
	e := newEnv(t)
	_, adm := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	d := e.device(e.tA.ID, "10.1.0.1")
	code, b := e.do(adm, "PATCH", fmt.Sprintf("/api/v1/devices/%d", d.ID), map[string]any{"tenant_id": e.tB.ID, "location": "Lt. 3"})
	if code != 200 || !strings.Contains(string(b), `"tenant_id":`+fmt.Sprint(e.tA.ID)) || !strings.Contains(string(b), "Lt. 3") {
		t.Fatalf("patch: %d %s", code, b)
	}
	if code, _ := e.do(adm, "POST", "/api/v1/devices", map[string]any{"ip": "not-an-ip"}); code != 400 {
		t.Fatalf("bad ip: %d", code)
	}
	if code, _ := e.do(adm, "POST", "/api/v1/devices", map[string]any{"ip": "10.1.0.1"}); code != 409 {
		t.Fatalf("duplicate ip: %d", code)
	}
}

func TestTenantCreateAddsDefaultRules(t *testing.T) {
	e := newEnv(t)
	_, pa := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	code, b := e.do(pa, "POST", "/api/v1/tenants", map[string]any{"name": "PT Gamma", "slug": "gamma"})
	if code != 201 {
		t.Fatalf("create tenant: %d %s", code, b)
	}
	var ten store.Tenant
	_ = json.Unmarshal(b, &ten)
	rs, _ := e.st.Rules.List(context.Background(), store.Scope{TenantIDs: []int64{ten.ID}})
	if len(rs) != 3 {
		t.Fatalf("default rules %d", len(rs))
	}
	_, adm := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	if code, _ := e.do(adm, "POST", "/api/v1/tenants", map[string]any{"name": "X", "slug": "x"}); code != 403 {
		t.Fatalf("tenant admin created tenant: %d", code)
	}
}

func TestTenantAdminCannotEscalate(t *testing.T) {
	e := newEnv(t)
	_, adm := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	if code, _ := e.do(adm, "POST", "/api/v1/users", map[string]any{"email": "x@alpha.example", "password": "rahasia123", "role": "platform_admin"}); code != 403 {
		t.Fatalf("escalation: %d", code)
	}
	code, b := e.do(adm, "POST", "/api/v1/users", map[string]any{"email": "staff@alpha.example", "name": "Staff", "password": "rahasia123", "role": "tenant_viewer"})
	if code != 201 || strings.Contains(string(b), "password") {
		t.Fatalf("create viewer: %d %s", code, b)
	}
	if code, _ := e.do(adm, "POST", "/api/v1/users", map[string]any{"email": "b@beta.example", "password": "rahasia123", "role": "tenant_viewer", "tenant_id": e.tB.ID}); code != 403 && code != 404 {
		t.Fatalf("user in other tenant: %d", code)
	}
}

func TestDiscoveryAPI(t *testing.T) {
	e := newEnv(t)
	_, adm := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	if code, b := e.do(adm, "POST", "/api/v1/discovery", map[string]any{"cidr": "10.0.0.0/8"}); code != 400 || !strings.Contains(string(b), "/20") {
		t.Fatalf("large cidr: %d %s", code, b)
	}
	if code, _ := e.do(adm, "POST", "/api/v1/discovery", map[string]any{"cidr": "abc"}); code != 400 {
		t.Fatalf("bad cidr: %d", code)
	}
}

func TestStaticAndSPAFallback(t *testing.T) {
	e := newEnv(t)
	anon := &http.Client{}
	for _, p := range []string{"/", "/devices/12", "/login"} {
		code, b := e.do(anon, "GET", p, nil)
		if code != 200 || !strings.Contains(string(b), "GNC NMS") {
			t.Fatalf("GET %s: %d %s", p, code, b)
		}
	}
	if code, b := e.do(anon, "GET", "/assets/app.js", nil); code != 200 || string(b) != "console.log(1)" {
		t.Fatalf("asset: %d %s", code, b)
	}
	if code, b := e.do(anon, "GET", "/api/v1/nope", nil); code != 404 && code != 401 || !strings.Contains(string(b), `"error"`) {
		t.Fatalf("api 404: %d %s", code, b)
	}
}

func TestDashboard(t *testing.T) {
	e := newEnv(t)
	dA := e.device(e.tA.ID, "10.1.0.1")
	e.alert(e.tA.ID, dA, "down A")
	e.alert(e.tB.ID, e.device(e.tB.ID, "10.2.0.1"), "down B")
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	code, b := e.do(va, "GET", "/api/v1/dashboard", nil)
	var dash struct {
		Devices map[string]int `json:"devices"`
		Alerts  map[string]int `json:"alerts"`
	}
	_ = json.Unmarshal(b, &dash)
	if code != 200 || dash.Devices["unknown"] != 1 || dash.Alerts["critical"] != 1 {
		t.Fatalf("dashboard %d %s", code, b)
	}
}

func TestBootstrapAdmin(t *testing.T) {
	ctx := context.Background()
	box, _ := secret.New(make([]byte, 32))
	st := store.New(testutil.NewDB(t), box)
	if err := Bootstrap(ctx, st, "Root@GNC.example", "rahasia123"); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(ctx, st, "other@gnc.example", "rahasia123"); err != nil { // no-op once users exist
		t.Fatal(err)
	}
	n, _ := st.Users.Count(ctx)
	u, err := st.Users.ByEmail(ctx, "root@gnc.example")
	if n != 1 || err != nil || u.Role != auth.RolePlatformAdmin {
		t.Fatalf("n=%d u=%+v err=%v", n, u, err)
	}
}

// The staff tenant picker narrows lists with ?tenant=N; narrowing never
// widens the caller's scope.
func TestTenantQueryNarrowsLists(t *testing.T) {
	e := newEnv(t)
	dA, dB := e.device(e.tA.ID, "10.1.0.1"), e.device(e.tB.ID, "10.2.0.1")
	e.alert(e.tA.ID, dA, "down A")
	e.alert(e.tB.ID, dB, "down B")
	_, admin := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)

	var alerts []store.Alert
	code, b := e.do(admin, "GET", fmt.Sprintf("/api/v1/alerts?tenant=%d", e.tA.ID), nil)
	_ = json.Unmarshal(b, &alerts)
	if code != 200 || len(alerts) != 1 || alerts[0].TenantID != e.tA.ID {
		t.Fatalf("admin alerts narrowed: %d %s", code, b)
	}
	var dash struct {
		Devices map[string]int `json:"devices"`
	}
	code, b = e.do(admin, "GET", fmt.Sprintf("/api/v1/dashboard?tenant=%d", e.tB.ID), nil)
	_ = json.Unmarshal(b, &dash)
	if code != 200 || dash.Devices["unknown"] != 1 {
		t.Fatalf("admin dashboard narrowed: %d %s", code, b)
	}
	var rules []store.Rule
	code, b = e.do(admin, "GET", fmt.Sprintf("/api/v1/rules?tenant=%d", e.tB.ID), nil)
	_ = json.Unmarshal(b, &rules)
	for _, r := range rules {
		if r.TenantID != e.tB.ID {
			t.Fatalf("rules narrowed leaked tenant %d: %s", r.TenantID, b)
		}
	}
	if code != 200 || len(rules) == 0 {
		t.Fatalf("rules narrowed: %d %s", code, b)
	}

	_, noc := e.user("noc@gnc.example", auth.RoleNOC, nil, e.tA.ID)
	code, b = e.do(noc, "GET", fmt.Sprintf("/api/v1/alerts?tenant=%d", e.tB.ID), nil)
	_ = json.Unmarshal(b, &alerts)
	if code != 200 || len(alerts) != 0 {
		t.Fatalf("noc must not see tenant B via ?tenant: %d %s", code, b)
	}
}

func (e *env) login(email, password string) *http.Client {
	e.t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	if code, body := e.do(c, "POST", "/api/v1/auth/login", map[string]string{"email": email, "password": password}); code != 200 {
		e.t.Fatalf("login %s: %d %s", email, code, body)
	}
	return c
}

func TestPasswordChangeEndsOtherSessions(t *testing.T) {
	e := newEnv(t)
	_, admin := e.user("admin@gnc.id", auth.RolePlatformAdmin, nil)
	viewer, phone := e.user("viewer@alpha.id", auth.RoleTenantViewer, &e.tA.ID)
	laptop := e.login("viewer@alpha.id", "rahasia123")

	// changing your own password keeps this session and ends the others
	if code, body := e.do(phone, "PATCH", "/api/v1/me", map[string]string{"password": "sandi-baru-1", "current_password": "rahasia123"}); code != 200 {
		t.Fatalf("change own password: %d %s", code, body)
	}
	if code, _ := e.do(phone, "GET", "/api/v1/me", nil); code != 200 {
		t.Fatalf("session that changed the password must stay signed in, got %d", code)
	}
	if code, _ := e.do(laptop, "GET", "/api/v1/me", nil); code != 401 {
		t.Fatalf("other session must end after a password change, got %d", code)
	}

	// an admin reset ends every session of that user
	if code, body := e.do(admin, "PATCH", fmt.Sprintf("/api/v1/users/%d", viewer.ID), map[string]string{"password": "sandi-reset-2"}); code != 200 {
		t.Fatalf("admin reset: %d %s", code, body)
	}
	if code, _ := e.do(phone, "GET", "/api/v1/me", nil); code != 401 {
		t.Fatalf("admin password reset must end the user's sessions, got %d", code)
	}
	if code, _ := e.do(admin, "GET", "/api/v1/me", nil); code != 200 {
		t.Fatalf("admin must stay signed in, got %d", code)
	}
	e.login("viewer@alpha.id", "sandi-reset-2")

	// a profile edit without a new password ends nothing
	again := e.login("viewer@alpha.id", "sandi-reset-2")
	other := e.login("viewer@alpha.id", "sandi-reset-2")
	if code, _ := e.do(again, "PATCH", "/api/v1/me", map[string]string{"name": "Viewer"}); code != 200 {
		t.Fatal("rename failed")
	}
	if code, _ := e.do(other, "GET", "/api/v1/me", nil); code != 200 {
		t.Fatalf("name change must not end sessions, got %d", code)
	}
}

func TestParentMasking(t *testing.T) {
	e := newEnv(t)
	_, root := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	_, admA := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	d := e.device(e.tA.ID, "10.1.0.1")
	other := e.device(e.tA.ID, "10.1.0.2")
	core := e.device(e.tB.ID, "10.2.0.1")
	core2 := e.device(e.tB.ID, "10.2.0.2")
	path := fmt.Sprintf("/api/v1/devices/%d", d.ID)

	get := func(c *http.Client) store.Device {
		t.Helper()
		code, body := e.do(c, "GET", path, nil)
		var out store.Device
		if err := json.Unmarshal(body, &out); code != 200 || err != nil {
			t.Fatalf("get: %d %s", code, body)
		}
		return out
	}
	hidden := func(what string, code int, body []byte) {
		t.Helper()
		if code/100 != 2 || !strings.Contains(string(body), `"parent_id":null`) || !strings.Contains(string(body), `"parent_outside_scope":true`) {
			t.Fatalf("%s: %d %s", what, code, body)
		}
	}
	stored := func() {
		t.Helper()
		if got := get(root); got.ParentID == nil || *got.ParentID != core.ID || got.ParentOutsideScope {
			t.Fatalf("stored parent: %+v", got)
		}
	}

	if code, body := e.do(root, "PATCH", path, map[string]any{"parent_id": core.ID}); code != 200 {
		t.Fatalf("staff sets parent: %d %s", code, body)
	}
	stored()
	for _, c := range []*http.Client{va, admA} {
		code, body := e.do(c, "GET", path, nil)
		hidden("get", code, body)
		code, body = e.do(c, "GET", "/api/v1/devices?q=10.1.0.1", nil)
		hidden("list", code, body)
	}

	// the actions that answer with the device mask it too
	e.s.PollNow = func(context.Context, int64) error { return nil }
	for _, action := range []string{"api-pin/reset", "poll"} {
		code, body := e.do(admA, "POST", path+"/"+action, nil)
		hidden(action, code, body)
		stored()
	}

	// keeping it: explicit null, or the field left out
	for _, in := range []map[string]any{{"parent_id": nil, "location": "rack 1"}, {"location": "rack 2"}} {
		code, body := e.do(admA, "PATCH", path, in)
		hidden("patch", code, body)
		stored()
	}

	// replacing it is refused, with another tenant's device or an own one
	for _, id := range []int64{core2.ID, other.ID, core.ID} {
		code, body := e.do(admA, "PATCH", path, map[string]any{"parent_id": id})
		if code != 400 || !strings.Contains(string(body), "Perangkat induk dipasang oleh tim GNC dan tidak bisa diganti") {
			t.Fatalf("replace with %d: %d %s", id, code, body)
		}
		stored()
	}

	// a tenant_admin cannot pick another tenant's device, on create or update
	if code, body := e.do(admA, "PATCH", fmt.Sprintf("/api/v1/devices/%d", other.ID), map[string]any{"parent_id": core.ID}); code != 400 {
		t.Fatalf("tenant cross-tenant update: %d %s", code, body)
	}
	if code, body := e.do(admA, "POST", "/api/v1/devices", map[string]any{"ip": "10.1.0.3", "parent_id": core.ID}); code != 400 {
		t.Fatalf("tenant cross-tenant create: %d %s", code, body)
	}
	if code, body := e.do(root, "POST", "/api/v1/devices", map[string]any{"tenant_id": e.tA.ID, "ip": "10.1.0.4", "parent_id": core.ID}); code != 201 ||
		!strings.Contains(string(body), fmt.Sprintf(`"parent_id":%d`, core.ID)) {
		t.Fatalf("staff cross-tenant create: %d %s", code, body)
	}

	// a cycle gets its own message
	code, body := e.do(root, "PATCH", fmt.Sprintf("/api/v1/devices/%d", core.ID), map[string]any{"parent_id": d.ID})
	if code != 400 || !strings.Contains(string(body), "perangkat induk membentuk lingkaran") {
		t.Fatalf("cycle: %d %s", code, body)
	}
}

// held creates a device under parent with the given poll status.
func (e *env) held(tenant int64, ip, status string, parent *int64) store.Device {
	e.t.Helper()
	ctx := context.Background()
	d, err := e.st.Devices.Create(ctx, store.Scope{All: true}, store.Device{TenantID: tenant, Hostname: "dev-" + ip, IP: ip, ParentID: parent},
		store.WriteOpts{CrossTenantParent: true})
	if err != nil {
		e.t.Fatal(err)
	}
	if err := e.st.Devices.SaveStatus(ctx, d.ID, store.StatusUpdate{Status: status, PolledAt: time.Now()}); err != nil {
		e.t.Fatal(err)
	}
	return d
}

type heldAlert struct {
	ID          int64              `json:"id"`
	HeldDevices []store.HeldDevice `json:"held_devices"`
	HeldHidden  int                `json:"held_hidden"`
	AckedByName *string            `json:"acked_by_name"`
}

func (e *env) alerts(c *http.Client) (map[int64]heldAlert, string) {
	e.t.Helper()
	code, body := e.do(c, "GET", "/api/v1/alerts", nil)
	if code != 200 {
		e.t.Fatalf("alerts: %d %s", code, body)
	}
	var list []heldAlert
	if err := json.Unmarshal(body, &list); err != nil {
		e.t.Fatal(err)
	}
	out := map[int64]heldAlert{}
	for _, a := range list {
		out[a.ID] = a
	}
	return out, string(body)
}

func TestAlertHeldDevicesScoped(t *testing.T) {
	e := newEnv(t)
	_, admin := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)

	rootB := e.held(e.tB.ID, "10.2.0.1", "down", nil)
	bKidA := e.held(e.tA.ID, "10.1.0.1", "unreachable", &rootB.ID)
	bKidB := e.held(e.tB.ID, "10.2.0.2", "unreachable", &rootB.ID)
	rootA := e.held(e.tA.ID, "10.1.0.9", "down", nil)
	aKidA := e.held(e.tA.ID, "10.1.0.10", "unreachable", &rootA.ID)
	aKidB := e.held(e.tB.ID, "10.2.0.10", "unreachable", &rootA.ID)
	alertB := e.alert(e.tB.ID, rootB, "down B")
	alertA := e.alert(e.tA.ID, rootA, "down A")

	ids := func(a heldAlert) []int64 {
		out := []int64{}
		for _, d := range a.HeldDevices {
			out = append(out, d.ID)
		}
		slices.Sort(out)
		return out
	}

	all, _ := e.alerts(admin)
	for _, c := range []struct {
		alert int64
		want  []int64
	}{{alertB.ID, []int64{bKidA.ID, bKidB.ID}}, {alertA.ID, []int64{aKidA.ID, aKidB.ID}}} {
		if a := all[c.alert]; !slices.Equal(ids(a), c.want) || a.HeldHidden != 0 {
			t.Errorf("admin alert %d: %+v, want %v and 0 hidden", c.alert, a, c.want)
		}
	}

	mine, body := e.alerts(va)
	if _, ok := mine[alertB.ID]; ok {
		t.Errorf("viewer A sees the tenant B alert: %s", body)
	}
	if a := mine[alertA.ID]; !slices.Equal(ids(a), []int64{aKidA.ID}) || a.HeldHidden != 1 {
		t.Errorf("viewer A: %+v, want held %d and 1 hidden", a, aKidA.ID)
	}
	if strings.Contains(body, aKidB.Hostname) {
		t.Errorf("viewer A sees the hidden hostname: %s", body)
	}
}

func TestAlertHeldDevicesOnlyOnDeviceDownAndAckedByName(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	u, admin := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)
	root := e.held(e.tA.ID, "10.1.0.1", "down", nil)
	e.held(e.tA.ID, "10.1.0.2", "unreachable", &root.ID)
	r, err := e.st.Rules.Create(ctx, store.Scope{All: true}, store.Rule{TenantID: e.tA.ID, Name: "cpu", Kind: "cpu_high", Severity: "warning", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	cpu, _, err := e.st.Alerts.Open(ctx, store.Alert{TenantID: e.tA.ID, RuleID: &r.ID, DeviceID: &root.ID, Subject: "cpu_high:1", Severity: "warning", Title: "CPU", StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if code, body := e.do(admin, "POST", fmt.Sprintf("/api/v1/alerts/%d/ack", cpu.ID), nil); code != 200 {
		t.Fatalf("ack: %d %s", code, body)
	}
	got, body := e.alerts(admin)
	a := got[cpu.ID]
	if a.HeldDevices == nil || len(a.HeldDevices) != 0 || a.HeldHidden != 0 {
		t.Errorf("cpu alert must hold nothing, as []: %s", body)
	}
	if a.AckedByName == nil || *a.AckedByName != u.Name {
		t.Errorf("acked_by_name: %s", body)
	}
}

func TestThresholdsEndpointScope(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	dA := e.device(e.tA.ID, "10.1.0.1")
	dB := e.device(e.tB.ID, "10.2.0.1")
	if code, body := e.do(va, "GET", fmt.Sprintf("/api/v1/devices/%d/thresholds", dB.ID), nil); code != 404 {
		t.Fatalf("other tenant's device: %d %s, want 404", code, body)
	}
	get := func() string {
		t.Helper()
		code, body := e.do(va, "GET", fmt.Sprintf("/api/v1/devices/%d/thresholds", dA.ID), nil)
		if code != 200 {
			t.Fatalf("own device: %d %s", code, body)
		}
		return strings.TrimSpace(string(body))
	}
	// another tenant's rule never applies
	if _, err := e.st.Rules.Create(ctx, store.Scope{All: true}, store.Rule{TenantID: e.tB.ID, Name: "util B", Kind: "if_util_high",
		Severity: "warning", Enabled: true, Params: store.RuleParams{Threshold: 50}}); err != nil {
		t.Fatal(err)
	}
	if got := get(); got != `{}` {
		t.Fatalf("no rules: %s, want {}", got)
	}
	if _, err := e.st.Rules.Create(ctx, store.Scope{All: true}, store.Rule{TenantID: e.tA.ID, Name: "util A", Kind: "if_util_high",
		Severity: "warning", Enabled: true, Params: store.RuleParams{Threshold: 90}}); err != nil {
		t.Fatal(err)
	}
	if got := get(); got != `{"if_util_high":90}` {
		t.Fatalf("thresholds: %s", got)
	}
}

func TestAlertKindAndTarget(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	_, admin := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)
	d := e.device(e.tA.ID, "10.1.0.1")
	r, err := e.st.Rules.Create(ctx, store.Scope{All: true}, store.Rule{TenantID: e.tA.ID, Name: "port", Kind: "port_down", Severity: "warning", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	open := func(rule *int64, subject, title string) int64 {
		t.Helper()
		a, _, err := e.st.Alerts.Open(ctx, store.Alert{TenantID: e.tA.ID, RuleID: rule, DeviceID: &d.ID, Subject: subject,
			Severity: "warning", Title: title, StartedAt: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
		return a.ID
	}
	port := open(&r.ID, fmt.Sprintf("port_down:%d:2", d.ID), "🟠 PORT DOWN: dev (10.1.0.1) — ether1")
	// a deleted rule leaves the alert without rule_id: the subject names the kind
	down := open(nil, fmt.Sprintf("device_down:%d", d.ID), "🔴 DOWN: dev (10.1.0.1)")

	type row struct {
		ID           int64 `json:"id"`
		Kind, Target string
	}
	code, body := e.do(admin, "GET", "/api/v1/alerts", nil)
	var list []row
	if err := json.Unmarshal(body, &list); code != 200 || err != nil {
		t.Fatalf("alerts: %d %s", code, body)
	}
	got := map[int64]row{}
	for _, a := range list {
		got[a.ID] = a
	}
	if a := got[port]; a.Kind != "port_down" || a.Target != "ether1" {
		t.Errorf("port alert: %+v", a)
	}
	if a := got[down]; a.Kind != "device_down" || a.Target != "" {
		t.Errorf("rule-less alert: %+v", a)
	}
	code, body = e.do(admin, "POST", fmt.Sprintf("/api/v1/alerts/%d/ack", port), nil)
	var acked row
	if err := json.Unmarshal(body, &acked); code != 200 || err != nil || acked.Kind != "port_down" || acked.Target != "ether1" {
		t.Errorf("ack: %d %s", code, body)
	}
}
