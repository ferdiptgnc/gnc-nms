package api

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"gncnms/internal/auth"
	"gncnms/internal/store"
)

// loginLimiter blocks an e-mail+IP pair after 10 failures in 15 minutes.
type loginLimiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

const (
	loginMaxFails = 10
	loginWindow   = 15 * time.Minute
)

func newLoginLimiter() *loginLimiter { return &loginLimiter{hits: map[string][]time.Time{}} }

func (l *loginLimiter) recent(k string, now time.Time) []time.Time {
	var keep []time.Time
	for _, t := range l.hits[k] {
		if now.Sub(t) < loginWindow {
			keep = append(keep, t)
		}
	}
	if len(keep) == 0 {
		delete(l.hits, k)
	} else {
		l.hits[k] = keep
	}
	return keep
}

func (l *loginLimiter) blocked(k string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.recent(k, time.Now())) >= loginMaxFails
}

func (l *loginLimiter) fail(k string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	l.hits[k] = append(l.recent(k, now), now)
}

func (l *loginLimiter) reset(k string) {
	l.mu.Lock()
	delete(l.hits, k)
	l.mu.Unlock()
}

func clientIP(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

func secureRequest(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// dummyHash keeps login timing similar for unknown e-mails.
var dummyHash, _ = auth.HashPassword("tidak-ada-pengguna")

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email, Password string }
	if !decode(w, r, &in) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(in.Email))
	key := email + "|" + clientIP(r)
	if s.limiter.blocked(key) {
		fail(w, http.StatusTooManyRequests, "terlalu banyak percobaan gagal, coba lagi dalam 15 menit")
		return
	}
	u, err := s.Store.Users.ByEmail(r.Context(), email)
	if err != nil {
		auth.CheckPassword(dummyHash, in.Password)
		if !errors.Is(err, store.ErrNotFound) {
			s.storeFail(w, err)
			return
		}
		s.limiter.fail(key)
		fail(w, http.StatusUnauthorized, "e-mail atau kata sandi salah")
		return
	}
	if !auth.CheckPassword(u.PasswordHash, in.Password) {
		s.limiter.fail(key)
		fail(w, http.StatusUnauthorized, "e-mail atau kata sandi salah")
		return
	}
	s.limiter.reset(key)
	tok, err := s.Sessions.Create(r.Context(), u.ID)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: auth.CookieName, Value: tok, Path: "/", HttpOnly: true, Secure: secureRequest(r),
		SameSite: http.SameSiteStrictMode, MaxAge: int(auth.SessionTTL.Seconds()),
	})
	writeJSON(w, http.StatusOK, s.meBody(r.Context(), u))
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(auth.CookieName); err == nil {
		_ = s.Sessions.Delete(r.Context(), c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: auth.CookieName, Value: "", Path: "/", HttpOnly: true, Secure: secureRequest(r),
		SameSite: http.SameSiteStrictMode, MaxAge: -1})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type meResponse struct {
	User    store.User     `json:"user"`
	Tenants []store.Tenant `json:"tenants"`
	CanEdit bool           `json:"can_edit"` // may change configuration somewhere
	CanAck  bool           `json:"can_ack"`
}

func (s *Server) meBody(ctx context.Context, u store.User) meResponse {
	sc := auth.ScopeFor(u)
	ts, _ := s.Store.Tenants.List(ctx, sc)
	if ts == nil {
		ts = []store.Tenant{}
	}
	return meResponse{User: u, Tenants: ts,
		CanEdit: u.Role == auth.RolePlatformAdmin || u.Role == auth.RoleTenantAdmin,
		CanAck:  u.Role != auth.RoleTenantViewer}
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.meBody(r.Context(), principal(r).User))
}

func (s *Server) updateMe(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	var in struct {
		Name, Locale, Password string
		CurrentPassword        string `json:"current_password"`
	}
	if !decode(w, r, &in) {
		return
	}
	u := p.User
	if in.Name != "" {
		u.Name = in.Name
	}
	if in.Locale == "id" || in.Locale == "en" {
		u.Locale = in.Locale
	}
	u.PasswordHash = ""
	if in.Password != "" {
		if !auth.CheckPassword(p.User.PasswordHash, in.CurrentPassword) {
			fail(w, http.StatusBadRequest, "kata sandi lama salah")
			return
		}
		h, err := auth.HashPassword(in.Password)
		if err != nil {
			fail(w, http.StatusBadRequest, "kata sandi minimal 8 karakter")
			return
		}
		u.PasswordHash = h
	}
	out, err := s.Store.Users.Update(r.Context(), store.Scope{All: true}, u)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	if u.PasswordHash != "" {
		s.endSessions(r, u.ID)
	}
	s.audit(r, 0, "user.update_self", target("user", u.ID, u.Email))
	writeJSON(w, http.StatusOK, s.meBody(r.Context(), out))
}

// endSessions signs a user out everywhere after a password change, except the
// caller's own session when the user is the caller.
func (s *Server) endSessions(r *http.Request, userID int64) {
	keep := ""
	if c, err := r.Cookie(auth.CookieName); err == nil && principal(r).User.ID == userID {
		keep = c.Value
	}
	if err := s.Sessions.EndAllForUser(r.Context(), userID, keep); err != nil && s.Log != nil {
		s.Log.Warn("end sessions after password change", "user", userID, "err", err)
	}
}

// Bootstrap creates the first platform admin from the environment when the
// database has no users yet.
func Bootstrap(ctx context.Context, st *store.Store, email, password string) error {
	if email == "" || password == "" {
		return nil
	}
	n, err := st.Users.Count(ctx)
	if err != nil || n > 0 {
		return err
	}
	h, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	_, err = st.Users.Create(ctx, store.User{Email: strings.ToLower(strings.TrimSpace(email)), Name: "Administrator",
		PasswordHash: h, Role: auth.RolePlatformAdmin})
	return err
}
