package auth_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gncnms/internal/auth"
)

func (f fixture) setExpiry(t *testing.T, in time.Duration) time.Time {
	t.Helper()
	var at time.Time
	if err := f.st.Pool().QueryRow(context.Background(), "UPDATE sessions SET expires_at = $1 RETURNING expires_at",
		time.Now().Add(in)).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

func (f fixture) expiry(t *testing.T) time.Time {
	t.Helper()
	var at time.Time
	if err := f.st.Pool().QueryRow(context.Background(), "SELECT expires_at FROM sessions").Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

func TestSessionLookupSlides(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	u := mkUser(t, f.st, "tv@gnc.id", auth.RolePlatformAdmin, nil)
	tok, err := f.sessions.Create(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}

	f.setExpiry(t, 24*time.Hour)
	if _, err := f.sessions.Lookup(ctx, tok); err != nil {
		t.Fatal(err)
	}
	got := f.expiry(t)
	if got.Before(time.Now().Add(auth.SessionTTL-time.Minute)) || got.After(time.Now().Add(auth.SessionTTL+time.Minute)) {
		t.Fatalf("expiry not renewed: %v", got)
	}

	// renewed at most once per hour
	want := f.setExpiry(t, auth.SessionTTL-30*time.Minute)
	if _, err := f.sessions.Lookup(ctx, tok); err != nil {
		t.Fatal(err)
	}
	if got := f.expiry(t); !got.Equal(want) {
		t.Fatalf("expiry changed within the hour: %v, want %v", got, want)
	}
}

// The browser drops the cookie at its own MaxAge, so a renewed session must
// renew the cookie too.
func TestRenewedSessionRenewsCookie(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	u := mkUser(t, f.st, "tv@gnc.id", auth.RolePlatformAdmin, nil)
	tok, err := f.sessions.Create(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	h := auth.Require(f.sessions, f.st.Users)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	get := func() []*http.Cookie {
		req := httptest.NewRequest("GET", "/api/v1/me", nil)
		req.Header.Set("X-Forwarded-Proto", "https")
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: tok})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("code %d", rec.Code)
		}
		return rec.Result().Cookies()
	}

	f.setExpiry(t, 24*time.Hour)
	cs := get()
	if len(cs) != 1 || cs[0].Name != auth.CookieName || cs[0].Value != tok || cs[0].MaxAge != int(auth.SessionTTL.Seconds()) ||
		cs[0].Path != "/" || !cs[0].HttpOnly || !cs[0].Secure || cs[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("renewed cookie: %+v", cs)
	}
	if cs := get(); len(cs) != 0 {
		t.Fatalf("no cookie expected without renewal: %+v", cs)
	}
}

// Most requests fall within the hour after a renewal; they must not write.
func TestSessionLookupWritesOnlyWhenRenewing(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	u := mkUser(t, f.st, "tv@gnc.id", auth.RolePlatformAdmin, nil)
	tok, err := f.sessions.Create(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	// A statement trigger fires even for an UPDATE that matches no row.
	for _, q := range []string{
		"CREATE TABLE session_writes(n int)",
		`CREATE FUNCTION count_session_write() RETURNS trigger LANGUAGE plpgsql AS
			$$ BEGIN INSERT INTO session_writes VALUES (1); RETURN NULL; END $$`,
		"CREATE TRIGGER count_writes AFTER UPDATE ON sessions FOR EACH STATEMENT EXECUTE FUNCTION count_session_write()",
	} {
		if _, err := f.st.Pool().Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	writes := func() (n int) {
		t.Helper()
		if err := f.st.Pool().QueryRow(ctx, "SELECT count(*) FROM session_writes").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	lookup := func() {
		t.Helper()
		if _, err := f.sessions.Lookup(ctx, tok); err != nil {
			t.Fatal(err)
		}
	}
	lookup()
	lookup()
	if n := writes(); n != 0 {
		t.Fatalf("%d writes within the hour, want none", n)
	}
	f.setExpiry(t, 24*time.Hour) // one write of the test's own
	lookup()
	lookup()
	if n := writes(); n != 2 {
		t.Fatalf("%d writes, want the test's own and one renewal", n)
	}
}
