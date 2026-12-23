package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"gncnms/internal/auth"
	"gncnms/internal/store"
)

func apiCredBody(tenant int64, name string) map[string]any {
	return map[string]any{"tenant_id": tenant, "name": name, "user": "gnc-nms", "password": "rahasia-123"}
}

func TestAPICredentialsNeverReturnSecrets(t *testing.T) {
	e := newEnv(t)
	_, c := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)
	code, created := e.do(c, "POST", "/api/v1/api-credentials", apiCredBody(e.tA.ID, "Router kantor"))
	if code != 201 {
		t.Fatalf("create: %d %s", code, created)
	}
	code, list := e.do(c, "GET", "/api/v1/api-credentials", nil)
	if code != 200 || !strings.Contains(string(list), "Router kantor") {
		t.Fatalf("list: %d %s", code, list)
	}
	for _, body := range [][]byte{created, list} {
		for _, bad := range []string{"rahasia-123", `"password"`, `"user"`, "gnc-nms"} {
			if strings.Contains(string(body), bad) {
				t.Errorf("body leaks %q: %s", bad, body)
			}
		}
	}
	for _, want := range []string{`"tls_mode":"tls_pinned"`, `"port":8729`, `"kind":"routeros"`} {
		if !strings.Contains(string(created), want) {
			t.Errorf("create body lacks %s: %s", want, created)
		}
	}
}

func TestAPICredentialPermissions(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	_, adm := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	_, noc := e.user("noc@gnc.example", auth.RoleNOC, nil, e.tA.ID)
	_, viewer := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	mk := func(tenant int64, name string) store.APICredential {
		cr, err := e.st.APICredentials.Create(ctx, store.Scope{All: true}, store.APICredential{TenantID: tenant, Name: name, User: "u", Password: "p"})
		if err != nil {
			t.Fatal(err)
		}
		return cr
	}
	credA, credB := mk(e.tA.ID, "a"), mk(e.tB.ID, "b")

	for _, rq := range []struct {
		who          string
		c            *http.Client
		method, path string
		body         any
		want         int
	}{
		{"tenant_admin own", adm, "POST", "/api/v1/api-credentials", apiCredBody(e.tA.ID, "new"), 201},
		{"tenant_admin other", adm, "POST", "/api/v1/api-credentials", apiCredBody(e.tB.ID, "new"), 404},
		{"tenant_admin other", adm, "DELETE", fmt.Sprintf("/api/v1/api-credentials/%d", credB.ID), nil, 404},
		{"noc", noc, "POST", "/api/v1/api-credentials", apiCredBody(e.tA.ID, "noc"), 403},
		{"noc", noc, "DELETE", fmt.Sprintf("/api/v1/api-credentials/%d", credA.ID), nil, 403},
		{"viewer", viewer, "POST", "/api/v1/api-credentials", apiCredBody(e.tA.ID, "viewer"), 403},
		{"tenant_admin own", adm, "DELETE", fmt.Sprintf("/api/v1/api-credentials/%d", credA.ID), nil, 204},
	} {
		if code, body := e.do(rq.c, rq.method, rq.path, rq.body); code != rq.want {
			t.Errorf("%s %s %s: %d %s, want %d", rq.who, rq.method, rq.path, code, body, rq.want)
		}
	}

	// Lists stay inside the caller's scope.
	if code, body := e.do(adm, "GET", fmt.Sprintf("/api/v1/api-credentials?tenant=%d", e.tB.ID), nil); code != 200 || strings.TrimSpace(string(body)) != "[]" {
		t.Errorf("list of another tenant: %d %s", code, body)
	}
}

func TestAPICredentialValidation(t *testing.T) {
	e := newEnv(t)
	_, c := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)
	for _, tc := range []struct {
		field string
		value any
		want  string
	}{
		{"password", "", "password wajib diisi"},
		{"user", "", "username wajib diisi"},
		{"tls_mode", "ssl", "mode harus tls_pinned atau plain"},
		{"port", 70000, "port harus 1–65535"},
		{"port", -1, "port harus 1–65535"},
	} {
		in := apiCredBody(e.tA.ID, "x")
		in[tc.field] = tc.value
		code, body := e.do(c, "POST", "/api/v1/api-credentials", in)
		if code != 400 || !strings.Contains(string(body), tc.want) {
			t.Errorf("%s=%v: %d %s, want 400 %q", tc.field, tc.value, code, body, tc.want)
		}
	}
	in := apiCredBody(e.tA.ID, "plain")
	in["tls_mode"], in["port"] = "plain", 0
	if code, body := e.do(c, "POST", "/api/v1/api-credentials", in); code != 201 || !strings.Contains(string(body), `"port":8728`) {
		t.Errorf("port 0: %d %s", code, body)
	}
}

func TestAPICredentialAudited(t *testing.T) {
	e := newEnv(t)
	_, c := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)
	code, body := e.do(c, "POST", "/api/v1/api-credentials", apiCredBody(e.tA.ID, "Router kantor"))
	if code != 201 {
		t.Fatalf("create: %d %s", code, body)
	}
	var cr store.APICredential
	if err := json.Unmarshal(body, &cr); err != nil {
		t.Fatal(err)
	}
	if code, body := e.do(c, "DELETE", fmt.Sprintf("/api/v1/api-credentials/%d", cr.ID), nil); code != 204 {
		t.Fatalf("delete: %d %s", code, body)
	}
	acts := auditActions(t, e)
	for _, a := range []string{"api_credential.create", "api_credential.delete"} {
		if len(acts[a]) != 1 {
			t.Errorf("audit %s: %v", a, acts)
		}
	}
}

// apiCred stores a RouterOS credential in a tenant.
func (e *env) apiCred(tenant int64, name string) store.APICredential {
	e.t.Helper()
	cr, err := e.st.APICredentials.Create(context.Background(), store.Scope{All: true}, store.APICredential{TenantID: tenant, Name: name, User: "u", Password: "p"})
	if err != nil {
		e.t.Fatal(err)
	}
	return cr
}

// pinnedDevice is a device of tenant A with a credential and the pin 64×"a".
func (e *env) pinnedDevice() store.Device {
	e.t.Helper()
	ctx := context.Background()
	d := e.device(e.tA.ID, "10.1.0.1")
	d.APICredentialID = ptr(e.apiCred(e.tA.ID, "a").ID)
	if _, err := e.st.Devices.Update(ctx, store.Scope{All: true}, d, store.WriteOpts{}); err != nil {
		e.t.Fatal(err)
	}
	if err := e.st.Devices.SetAPIPin(ctx, d.ID, strings.Repeat("a", 64)); err != nil {
		e.t.Fatal(err)
	}
	return d
}

func (e *env) storedDevice(id int64) store.Device {
	e.t.Helper()
	d, err := e.st.Devices.ByID(context.Background(), id)
	if err != nil {
		e.t.Fatal(err)
	}
	return d
}

func TestDevicePatchCannotSetPin(t *testing.T) {
	e := newEnv(t)
	_, c := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	d := e.pinnedDevice()
	code, body := e.do(c, "PATCH", fmt.Sprintf("/api/v1/devices/%d", d.ID),
		map[string]any{"api_cert_sha256": strings.Repeat("b", 64), "location": "Rak 2"})
	if code != 200 {
		t.Fatalf("patch: %d %s", code, body)
	}
	got := e.storedDevice(d.ID)
	if got.APICertSHA256 != strings.Repeat("a", 64) || got.Location != "Rak 2" {
		t.Errorf("stored pin %q location %q", got.APICertSHA256, got.Location)
	}
}

func TestDeviceAPICredentialCrossTenant(t *testing.T) {
	e := newEnv(t)
	_, c := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)
	d := e.device(e.tA.ID, "10.1.0.1")
	credB := e.apiCred(e.tB.ID, "b")
	code, body := e.do(c, "PATCH", fmt.Sprintf("/api/v1/devices/%d", d.ID), map[string]any{"api_credential_id": credB.ID})
	if code != 400 {
		t.Errorf("patch: %d %s, want 400", code, body)
	}
	code, body = e.do(c, "POST", "/api/v1/devices", map[string]any{"tenant_id": e.tA.ID, "ip": "10.1.0.2", "api_credential_id": credB.ID})
	if code != 400 {
		t.Errorf("create: %d %s, want 400", code, body)
	}
}

func TestResetAPIPinPermissions(t *testing.T) {
	e := newEnv(t)
	_, admA := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	_, noc := e.user("noc@gnc.example", auth.RoleNOC, nil, e.tA.ID)
	_, viewer := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	_, admB := e.user("admin@beta.example", auth.RoleTenantAdmin, &e.tB.ID)
	d := e.pinnedDevice()
	path := fmt.Sprintf("/api/v1/devices/%d/api-pin/reset", d.ID)
	for _, rq := range []struct {
		who  string
		c    *http.Client
		want int
	}{{"noc", noc, 403}, {"viewer", viewer, 403}, {"tenant_admin B", admB, 404}} {
		if code, body := e.do(rq.c, "POST", path, nil); code != rq.want {
			t.Errorf("%s: %d %s, want %d", rq.who, code, body, rq.want)
		}
	}
	if got := e.storedDevice(d.ID); got.APICertSHA256 == "" {
		t.Fatal("pin cleared by a refused request")
	}
	code, body := e.do(admA, "POST", path, nil)
	if code != 200 || !strings.Contains(string(body), `"api_cert_sha256":""`) {
		t.Fatalf("reset: %d %s", code, body)
	}
	if got := e.storedDevice(d.ID); got.APICertSHA256 != "" {
		t.Errorf("stored pin %q", got.APICertSHA256)
	}
	if acts := auditActions(t, e); len(acts["device.api_pin_reset"]) != 1 {
		t.Errorf("audit: %v", acts)
	}
}

func TestDeviceAPICredentialTriggersCollect(t *testing.T) {
	e := newEnv(t)
	got := make(chan int64, 8)
	e.s.CollectNow = func(_ context.Context, id int64) error { got <- id; return nil }
	_, c := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)
	cr := e.apiCred(e.tA.ID, "a")
	d := e.device(e.tA.ID, "10.1.0.1")
	want := func(step string, id int64) {
		t.Helper()
		select {
		case g := <-got:
			if g != id {
				t.Errorf("%s: collected %d, want %d", step, g, id)
			}
		case <-time.After(2 * time.Second):
			t.Errorf("%s: no collection", step)
		}
	}
	path := fmt.Sprintf("/api/v1/devices/%d", d.ID)
	if code, body := e.do(c, "PATCH", path, map[string]any{"api_credential_id": cr.ID}); code != 200 {
		t.Fatalf("patch: %d %s", code, body)
	}
	want("patch", d.ID)
	if code, body := e.do(c, "POST", path+"/api-pin/reset", nil); code != 200 {
		t.Fatalf("reset: %d %s", code, body)
	}
	want("reset", d.ID)

	code, body := e.do(c, "POST", "/api/v1/devices", map[string]any{"tenant_id": e.tA.ID, "ip": "10.1.0.2", "api_credential_id": cr.ID})
	var created store.Device
	if err := json.Unmarshal(body, &created); code != 201 || err != nil {
		t.Fatalf("create: %d %s", code, body)
	}
	if created.APICredentialID == nil || *created.APICredentialID != cr.ID {
		t.Fatalf("create dropped api_credential_id: %s", body)
	}
	want("create", created.ID)
}

// A collection starts only when an edit changes what the collector uses to
// reach the router: the credential or the IP. A pin reset collects whenever
// there is a credential to collect with.
func TestDeviceEditsCollectOnlyWhenAPIAccessChanges(t *testing.T) {
	e := newEnv(t)
	got := make(chan int64, 16)
	e.s.CollectNow = func(_ context.Context, id int64) error { got <- id; return nil }
	_, c := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)
	cr, other := e.apiCred(e.tA.ID, "a"), e.apiCred(e.tA.ID, "b")
	var bare, withAPI store.Device
	create := func(d *store.Device, body map[string]any) func() int64 {
		return func() int64 {
			code, b := e.do(c, "POST", "/api/v1/devices", body)
			if err := json.Unmarshal(b, d); code != 201 || err != nil {
				t.Fatalf("create: %d %s", code, b)
			}
			return d.ID
		}
	}
	call := func(method string, d *store.Device, path string, body map[string]any) func() int64 {
		return func() int64 {
			if code, b := e.do(c, method, fmt.Sprintf("/api/v1/devices/%d%s", d.ID, path), body); code != 200 {
				t.Fatalf("%s %s: %d %s", method, path, code, b)
			}
			return d.ID
		}
	}
	for _, s := range []struct {
		name string
		do   func() int64
		want bool
	}{
		{"create without credential", create(&bare, map[string]any{"tenant_id": e.tA.ID, "ip": "10.1.0.1"}), false},
		{"create with credential", create(&withAPI, map[string]any{"tenant_id": e.tA.ID, "ip": "10.1.0.2", "api_credential_id": cr.ID}), true},
		{"location, tags, name", call("PATCH", &withAPI, "", map[string]any{"location": "Rak 2", "tags": []string{"inti"}, "hostname": "r-kantor"}), false},
		{"same credential and IP sent again", call("PATCH", &withAPI, "", map[string]any{"api_credential_id": cr.ID, "ip": "10.1.0.2"}), false},
		{"IP", call("PATCH", &withAPI, "", map[string]any{"ip": "10.1.0.3"}), true},
		{"credential", call("PATCH", &withAPI, "", map[string]any{"api_credential_id": other.ID}), true},
		{"credential removed", call("PATCH", &withAPI, "", map[string]any{"api_credential_id": nil}), false},
		{"IP without credential", call("PATCH", &withAPI, "", map[string]any{"ip": "10.1.0.4"}), false},
		{"pin reset without credential", call("POST", &bare, "/api-pin/reset", nil), false},
		{"credential given", call("PATCH", &bare, "", map[string]any{"api_credential_id": cr.ID}), true},
		{"pin reset", call("POST", &bare, "/api-pin/reset", nil), true},
	} {
		dev := s.do()
		select {
		case id := <-got:
			if !s.want || id != dev {
				t.Fatalf("%s: collected device %d, want %v for %d", s.name, id, s.want, dev)
			}
		case <-time.After(300 * time.Millisecond):
			if s.want {
				t.Fatalf("%s: no collection", s.name)
			}
		}
	}
}
