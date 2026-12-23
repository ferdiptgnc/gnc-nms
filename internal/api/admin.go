package api

import (
	"net/http"
	"regexp"
	"strings"

	"gncnms/internal/alerting"
	"gncnms/internal/auth"
	"gncnms/internal/store"
)

var reSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

func isPlatformAdmin(p auth.Principal) bool { return p.User.Role == auth.RolePlatformAdmin }

func (s *Server) listTenants(w http.ResponseWriter, r *http.Request) {
	ts, err := s.Store.Tenants.List(r.Context(), principal(r).Scope)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(ts))
}

func (s *Server) createTenant(w http.ResponseWriter, r *http.Request) {
	if !isPlatformAdmin(principal(r)) {
		forbidden(w)
		return
	}
	var in store.Tenant
	if !decode(w, r, &in) {
		return
	}
	in.Name, in.Slug = strings.TrimSpace(in.Name), strings.ToLower(strings.TrimSpace(in.Slug))
	if in.Name == "" || !reSlug.MatchString(in.Slug) {
		fail(w, http.StatusBadRequest, "nama wajib diisi; slug hanya huruf kecil, angka dan tanda minus")
		return
	}
	t, err := s.Store.Tenants.Create(r.Context(), in)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	for _, ru := range alerting.DefaultRules(t.ID) {
		if _, err := s.Store.Rules.Create(r.Context(), store.Scope{All: true}, ru); err != nil {
			s.log().Warn("default rule", "tenant", t.ID, "err", err)
		}
	}
	s.audit(r, t.ID, "tenant.create", target("tenant", t.ID, t.Name))
	writeJSON(w, http.StatusCreated, t)
}

func (s *Server) updateTenant(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	// NOC may change the SLA target of an assigned tenant, nothing else.
	if !isPlatformAdmin(p) && p.User.Role != auth.RoleNOC {
		forbidden(w)
		return
	}
	cur, err := s.Store.Tenants.Get(r.Context(), p.Scope, id)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	in := cur
	if !decode(w, r, &in) {
		return
	}
	if !isPlatformAdmin(p) {
		sla := in.SLATarget
		in = cur
		in.SLATarget = sla
	}
	in.ID, in.Slug = cur.ID, cur.Slug
	if strings.TrimSpace(in.Name) == "" {
		fail(w, http.StatusBadRequest, "nama wajib diisi")
		return
	}
	t, err := s.Store.Tenants.Update(r.Context(), in)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	s.audit(r, t.ID, "tenant.update", target("tenant", t.ID, t.Name))
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) deleteTenant(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	if !isPlatformAdmin(principal(r)) {
		forbidden(w)
		return
	}
	t, err := s.Store.Tenants.Get(r.Context(), store.Scope{All: true}, id)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	if err := s.Store.Tenants.Delete(r.Context(), id); err != nil {
		s.storeFail(w, err)
		return
	}
	s.audit(r, 0, "tenant.delete", target("tenant", t.ID, t.Name))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// userAdmin reports whether p may manage users, and in which scope.
func userAdmin(p auth.Principal) (store.Scope, bool) {
	switch p.User.Role {
	case auth.RolePlatformAdmin:
		return store.Scope{All: true}, true
	case auth.RoleTenantAdmin:
		return p.Scope, true
	}
	return store.Scope{}, false
}

func tenantRole(role string) bool {
	return role == auth.RoleTenantAdmin || role == auth.RoleTenantViewer
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	sc, ok := userAdmin(principal(r))
	if !ok {
		forbidden(w)
		return
	}
	us, err := s.Store.Users.List(r.Context(), sc)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(us))
}

type userReq struct {
	Email           string  `json:"email"`
	Name            string  `json:"name"`
	Password        string  `json:"password"`
	Role            string  `json:"role"`
	Locale          string  `json:"locale"`
	TenantID        *int64  `json:"tenant_id"`
	AssignedTenants []int64 `json:"assigned_tenants"`
}

// checkUserTarget validates role/tenant choices of p for a user.
func checkUserTarget(w http.ResponseWriter, p auth.Principal, u *store.User) bool {
	if !auth.ValidRole(u.Role) {
		fail(w, http.StatusBadRequest, "peran tidak dikenal")
		return false
	}
	if !isPlatformAdmin(p) {
		if !tenantRole(u.Role) {
			forbidden(w)
			return false
		}
		if u.TenantID == nil {
			u.TenantID = p.User.TenantID
		}
		if u.TenantID == nil || !p.Scope.Allows(*u.TenantID) {
			fail(w, http.StatusNotFound, "pelanggan tidak ditemukan")
			return false
		}
	}
	if tenantRole(u.Role) {
		if u.TenantID == nil {
			fail(w, http.StatusBadRequest, "pengguna pelanggan wajib punya tenant_id")
			return false
		}
		u.AssignedTenants = nil
	} else {
		u.TenantID = nil
		if u.Role != auth.RoleNOC {
			u.AssignedTenants = nil
		}
	}
	if u.Locale != "en" {
		u.Locale = "id"
	}
	return true
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	if _, ok := userAdmin(p); !ok {
		forbidden(w)
		return
	}
	var in userReq
	if !decode(w, r, &in) {
		return
	}
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	if !strings.Contains(in.Email, "@") || len(in.Email) > 254 {
		fail(w, http.StatusBadRequest, "e-mail tidak valid")
		return
	}
	u := store.User{Email: in.Email, Name: strings.TrimSpace(in.Name), Role: in.Role, Locale: in.Locale,
		TenantID: in.TenantID, AssignedTenants: in.AssignedTenants}
	if !checkUserTarget(w, p, &u) {
		return
	}
	h, err := auth.HashPassword(in.Password)
	if err != nil {
		fail(w, http.StatusBadRequest, "kata sandi minimal 8 karakter")
		return
	}
	u.PasswordHash = h
	out, err := s.Store.Users.Create(r.Context(), u)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	s.audit(r, deref(out.TenantID), "user.create", target("user", out.ID, out.Email))
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	sc, ok := userAdmin(p)
	if !ok {
		forbidden(w)
		return
	}
	cur, err := s.Store.Users.Get(r.Context(), sc, id)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	if !isPlatformAdmin(p) && !tenantRole(cur.Role) {
		forbidden(w)
		return
	}
	in := userReq{Name: cur.Name, Role: cur.Role, Locale: cur.Locale, TenantID: cur.TenantID, AssignedTenants: cur.AssignedTenants}
	if !decode(w, r, &in) {
		return
	}
	if cur.ID == p.User.ID && in.Role != cur.Role {
		fail(w, http.StatusBadRequest, "tidak dapat mengubah peran sendiri")
		return
	}
	u := cur
	u.Name, u.Role, u.Locale, u.TenantID, u.AssignedTenants = strings.TrimSpace(in.Name), in.Role, in.Locale, in.TenantID, in.AssignedTenants
	if !checkUserTarget(w, p, &u) {
		return
	}
	u.PasswordHash = ""
	if in.Password != "" {
		h, err := auth.HashPassword(in.Password)
		if err != nil {
			fail(w, http.StatusBadRequest, "kata sandi minimal 8 karakter")
			return
		}
		u.PasswordHash = h
	}
	out, err := s.Store.Users.Update(r.Context(), sc, u)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	if u.PasswordHash != "" {
		s.endSessions(r, out.ID)
	}
	s.audit(r, deref(out.TenantID), "user.update", target("user", out.ID, out.Email))
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	sc, ok := userAdmin(p)
	if !ok {
		forbidden(w)
		return
	}
	cur, err := s.Store.Users.Get(r.Context(), sc, id)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	if cur.ID == p.User.ID {
		fail(w, http.StatusBadRequest, "tidak dapat menghapus akun sendiri")
		return
	}
	if !isPlatformAdmin(p) && !tenantRole(cur.Role) {
		forbidden(w)
		return
	}
	if err := s.Store.Users.Delete(r.Context(), sc, id); err != nil {
		s.storeFail(w, err)
		return
	}
	s.audit(r, deref(cur.TenantID), "user.delete", target("user", cur.ID, cur.Email))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) listAudit(w http.ResponseWriter, r *http.Request) {
	sc, ok := userAdmin(principal(r))
	if !ok {
		forbidden(w)
		return
	}
	es, err := s.Store.Audit.List(r.Context(), sc, min(max(queryInt(r, "limit", 100), 1), 500))
	if err != nil {
		s.storeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(es))
}

func deref(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
