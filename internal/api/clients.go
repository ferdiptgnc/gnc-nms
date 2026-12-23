package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"gncnms/internal/auth"
	"gncnms/internal/store"
)

const (
	searchClientLimit = 500  // rows of a search across devices
	deviceClientLimit = 5000 // rows of one device's view
	maxClientQuery    = 100  // characters of search text
)

// foundClients runs a search for at most limit rows and reports whether more
// rows matched.
func (s *Server) foundClients(w http.ResponseWriter, r *http.Request, sc store.Scope, q store.ClientQuery, limit int) ([]store.Client, bool, bool) {
	q.Limit = limit + 1
	out, err := s.Store.Clients.Search(r.Context(), sc, q)
	if err != nil {
		s.storeFail(w, err)
		return nil, false, false
	}
	if len(out) > limit {
		return out[:limit], true, true
	}
	return nonNil(out), false, true
}

// validSearchText answers 400 to search text that cannot be searched for.
func validSearchText(w http.ResponseWriter, q string) bool {
	if !utf8.ValidString(q) || strings.ContainsRune(q, 0) { // PostgreSQL text cannot hold them
		fail(w, http.StatusBadRequest, "teks pencarian tidak valid")
		return false
	}
	if utf8.RuneCountInString(q) > maxClientQuery {
		fail(w, http.StatusBadRequest, "teks pencarian terlalu panjang")
		return false
	}
	return true
}

// searchClients searches clients across the devices in the caller's view.
// Searches by GNC staff are audited, because they cross customer data.
func (s *Server) searchClients(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query()
	q := store.ClientQuery{Q: strings.TrimSpace(v.Get("q")), Source: v.Get("source")}
	if !validSearchText(w, q.Q) {
		return
	}
	switch q.Source {
	case "", "dhcp", "hotspot", "wireless", "capsman":
	default:
		fail(w, http.StatusBadRequest, "sumber tidak valid")
		return
	}
	connected := v.Get("connected")
	switch connected {
	case "":
	case "true", "false":
		yes := connected == "true"
		q.Connected = &yes
	default:
		fail(w, http.StatusBadRequest, "status terhubung tidak valid")
		return
	}
	if id, err := strconv.ParseInt(v.Get("device_id"), 10, 64); err == nil && id > 0 {
		q.DeviceID = id
	}
	out, truncated, ok := s.foundClients(w, r, viewScope(r), q, searchClientLimit)
	if !ok {
		return
	}
	s.auditSearch(r, q, connected)
	writeJSON(w, http.StatusOK, map[string]any{"clients": out, "truncated": truncated})
}

// auditSearch records what a staff member searched for.
func (s *Server) auditSearch(r *http.Request, q store.ClientQuery, connected string) {
	if role := principal(r).User.Role; role != auth.RolePlatformAdmin && role != auth.RoleNOC {
		return
	}
	var parts []string
	if q.Q != "" {
		parts = append(parts, fmt.Sprintf("q=%q", q.Q))
	}
	if q.Source != "" {
		parts = append(parts, "source="+q.Source)
	}
	if connected != "" {
		parts = append(parts, "connected="+connected)
	}
	if q.DeviceID != 0 {
		parts = append(parts, fmt.Sprintf("device=%d", q.DeviceID))
	}
	tid, err := strconv.ParseInt(r.URL.Query().Get("tenant"), 10, 64)
	if err != nil || tid <= 0 {
		tid = 0
	} else {
		parts = append(parts, fmt.Sprintf("tenant=%d", tid))
	}
	s.audit(r, tid, "clients.search", strings.Join(parts, " "))
}

// deviceClients is one device's client list, the state of its sources and
// the use of its DHCP pools. It is a device view, so it is not audited.
func (s *Server) deviceClients(w http.ResponseWriter, r *http.Request) {
	d, ok := s.device(w, r)
	if !ok {
		return
	}
	out, truncated, ok := s.foundClients(w, r, principal(r).Scope, store.ClientQuery{DeviceID: d.ID}, deviceClientLimit)
	if !ok {
		return
	}
	sources, err := s.Store.Clients.Sources(r.Context(), d.ID)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	pools, err := s.Store.Clients.Pools(r.Context(), d.ID)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"clients": out, "sources": nonNil(sources), "pools": nonNil(pools), "truncated": truncated})
}
