package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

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
