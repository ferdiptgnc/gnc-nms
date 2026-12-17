package auth_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"gncnms/internal/auth"
	"gncnms/internal/secret"
	"gncnms/internal/store"
	"gncnms/internal/testutil"
)

func TestPasswordHashCheck(t *testing.T) {
	h, err := auth.HashPassword("rahasia-123")
	if err != nil {
		t.Fatal(err)
	}
	if !auth.CheckPassword(h, "rahasia-123") || auth.CheckPassword(h, "salah") {
		t.Fatal("password check wrong")
	}
	if _, err := auth.HashPassword("short"); err == nil {
		t.Fatal("passwords under 8 chars must be rejected")
	}
}

type fixture struct {
	st       *store.Store
	sessions *auth.Sessions
	a, b     store.Tenant
}

func setup(t *testing.T) fixture {
	t.Helper()
	box, _ := secret.New(make([]byte, 32))
	st := store.New(testutil.NewDB(t), box)
	ctx := context.Background()
	a, _ := st.Tenants.Create(ctx, store.Tenant{Name: "A", Slug: "a"})
	b, _ := st.Tenants.Create(ctx, store.Tenant{Name: "B", Slug: "b"})
	return fixture{st: st, sessions: auth.NewSessions(st.Pool()), a: a, b: b}
}

func mkUser(t *testing.T, st *store.Store, email, role string, tenant *int64, assigned ...int64) store.User {
	t.Helper()
	h, _ := auth.HashPassword("password123")
	u, err := st.Users.Create(context.Background(), store.User{Email: email, PasswordHash: h, Role: role, TenantID: tenant, AssignedTenants: assigned})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestSessionLifecycle(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	u := mkUser(t, f.st, "admin@gnc.id", auth.RolePlatformAdmin, nil)
	tok, err := f.sessions.Create(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.sessions.Lookup(ctx, tok)
	if err != nil || got.ID != u.ID {
		t.Fatalf("lookup: %+v %v", got, err)
	}
	if err := f.sessions.Delete(ctx, tok); err != nil {
		t.Fatal(err)
	}
	if _, err := f.sessions.Lookup(ctx, tok); err == nil {
		t.Fatal("deleted session must not resolve")
	}
	if _, err := f.sessions.Lookup(ctx, "garbage"); err == nil {
		t.Fatal("unknown token must not resolve")
	}
}

func TestExpiredSession(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	u := mkUser(t, f.st, "x@gnc.id", auth.RolePlatformAdmin, nil)
	tok, _ := f.sessions.Create(ctx, u.ID)
	if _, err := f.st.Pool().Exec(ctx, "UPDATE sessions SET expires_at = now() - interval '1 minute'"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.sessions.Lookup(ctx, tok); err == nil {
		t.Fatal("expired session must not resolve")
	}
}

func TestScopeByRole(t *testing.T) {
	f := setup(t)
	admin := mkUser(t, f.st, "p@gnc.id", auth.RolePlatformAdmin, nil)
	noc := mkUser(t, f.st, "n@gnc.id", auth.RoleNOC, nil, f.a.ID)
	ta := mkUser(t, f.st, "ta@a.id", auth.RoleTenantAdmin, &f.b.ID)
	tv := mkUser(t, f.st, "tv@a.id", auth.RoleTenantViewer, &f.a.ID)

	if sc := auth.ScopeFor(admin); !sc.All {
		t.Fatal("platform admin must see all")
	}
	if sc := auth.ScopeFor(noc); sc.All || !slices.Equal(sc.TenantIDs, []int64{f.a.ID}) {
		t.Fatalf("noc scope = %+v", sc)
	}
	if sc := auth.ScopeFor(ta); sc.All || !slices.Equal(sc.TenantIDs, []int64{f.b.ID}) {
		t.Fatalf("tenant admin scope = %+v", sc)
	}
	if sc := auth.ScopeFor(tv); !slices.Equal(sc.TenantIDs, []int64{f.a.ID}) {
		t.Fatalf("viewer scope = %+v", sc)
	}
}

func TestCanWrite(t *testing.T) {
	a, b := int64(1), int64(2)
	cases := []struct {
		role   string
		tenant *int64
		target int64
		want   bool
	}{
		{auth.RolePlatformAdmin, nil, a, true},
		{auth.RoleNOC, nil, a, false},
		{auth.RoleTenantAdmin, &a, a, true},
		{auth.RoleTenantAdmin, &a, b, false},
		{auth.RoleTenantViewer, &a, a, false},
	}
	for _, c := range cases {
		p := auth.Principal{User: store.User{Role: c.role, TenantID: c.tenant}}
		p.Scope = auth.ScopeFor(p.User)
		if got := auth.CanWrite(p, c.target); got != c.want {
			t.Errorf("%s on %d: got %v want %v", c.role, c.target, got, c.want)
		}
	}
	noc := auth.Principal{User: store.User{Role: auth.RoleNOC, AssignedTenants: []int64{a}}}
	noc.Scope = auth.ScopeFor(noc.User)
	if !auth.CanAck(noc, a) || auth.CanAck(noc, b) {
		t.Fatal("noc must ack only assigned tenants")
	}
}

func TestRequireMiddleware(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	u := mkUser(t, f.st, "v@a.id", auth.RoleTenantViewer, &f.a.ID)
	tok, _ := f.sessions.Create(ctx, u.ID)
	apiTok, err := f.sessions.CreateAPIToken(ctx, u.ID, "ci")
	if err != nil {
		t.Fatal(err)
	}
	var seen auth.Principal
	h := auth.Require(f.sessions, f.st.Users)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen, _ = auth.FromContext(r.Context())
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/me", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no credentials: code %d", rec.Code)
	}

	req := httptest.NewRequest("GET", "/api/v1/me", nil)
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: tok})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || seen.User.ID != u.ID || !slices.Equal(seen.Scope.TenantIDs, []int64{f.a.ID}) {
		t.Fatalf("cookie auth: code %d principal %+v", rec.Code, seen)
	}

	req = httptest.NewRequest("GET", "/api/v1/me", nil)
	req.Header.Set("Authorization", "Bearer "+apiTok)
	rec = httptest.NewRecorder()
	seen = auth.Principal{}
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || seen.User.ID != u.ID {
		t.Fatalf("bearer auth: code %d", rec.Code)
	}
	_ = time.Second
}
