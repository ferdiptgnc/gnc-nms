package auth

import (
	"context"
	"net/http"
	"strings"

	"gncnms/internal/store"
)

// CookieName is the session cookie.
const CookieName = "gnc_session"

// Principal is the authenticated caller.
type Principal struct {
	User  store.User
	Scope store.Scope
}

type ctxKey struct{}

// WithPrincipal stores p in ctx.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}

// FromContext returns the caller set by Require.
func FromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(ctxKey{}).(Principal)
	return p, ok
}

// ScopeFor derives the tenant scope of a user from its role.
func ScopeFor(u store.User) store.Scope {
	switch u.Role {
	case RolePlatformAdmin:
		return store.Scope{All: true}
	case RoleNOC:
		return store.Scope{TenantIDs: append([]int64{}, u.AssignedTenants...)}
	default:
		if u.TenantID != nil {
			return store.Scope{TenantIDs: []int64{*u.TenantID}}
		}
		return store.Scope{TenantIDs: []int64{}}
	}
}

// CanWrite reports whether p may change configuration of tenantID.
func CanWrite(p Principal, tenantID int64) bool {
	switch p.User.Role {
	case RolePlatformAdmin:
		return true
	case RoleTenantAdmin:
		return p.Scope.Allows(tenantID)
	}
	return false
}

// CanAck reports whether p may acknowledge alerts of tenantID.
func CanAck(p Principal, tenantID int64) bool {
	switch p.User.Role {
	case RolePlatformAdmin:
		return true
	case RoleNOC, RoleTenantAdmin:
		return p.Scope.Allows(tenantID)
	}
	return false
}

// SessionCookie builds the session cookie for r. A negative maxAge deletes it.
func SessionCookie(r *http.Request, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name: CookieName, Value: value, Path: "/", HttpOnly: true,
		Secure:   r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"),
		SameSite: http.SameSiteStrictMode, MaxAge: maxAge,
	}
}

// UserLoader loads a user by id.
type UserLoader interface {
	ByID(ctx context.Context, id int64) (store.User, error)
}

// Require authenticates via session cookie or bearer API token and rejects
// anonymous requests with 401.
func Require(s *Sessions, users UserLoader) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var uid int64
			if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
				id, err := s.LookupAPIToken(r.Context(), strings.TrimPrefix(h, "Bearer "))
				if err == nil {
					uid = id
				}
			} else if c, err := r.Cookie(CookieName); err == nil {
				if u, renewed, err := s.lookup(r.Context(), c.Value); err == nil {
					uid = u.ID
					// The browser keeps its own expiry; renew it too.
					if renewed {
						http.SetCookie(w, SessionCookie(r, c.Value, int(SessionTTL.Seconds())))
					}
				}
			}
			if uid == 0 {
				http.Error(w, `{"error":"unauthenticated"}`, http.StatusUnauthorized)
				return
			}
			u, err := users.ByID(r.Context(), uid)
			if err != nil {
				http.Error(w, `{"error":"unauthenticated"}`, http.StatusUnauthorized)
				return
			}
			p := Principal{User: u, Scope: ScopeFor(u)}
			next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
		})
	}
}
