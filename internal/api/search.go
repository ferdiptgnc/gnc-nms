package api

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"gncnms/internal/store"
)

const (
	searchGroupLimit = 8 // results per group of the global search
	minSearchQuery   = 2 // characters before the global search looks
)

type searchDevice struct {
	ID         int64  `json:"id"`
	Hostname   string `json:"hostname"`
	IP         string `json:"ip"`
	Status     string `json:"status"`
	TenantName string `json:"tenant_name"`
	Location   string `json:"location"`
}

type searchClient struct {
	ID         int64  `json:"id"`
	DeviceID   int64  `json:"device_id"`
	MAC        string `json:"mac"`
	IP         string `json:"ip"`
	Name       string `json:"name"`
	DeviceName string `json:"device_name"`
}

type searchTenant struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type searchResponse struct {
	Devices []searchDevice `json:"devices"`
	Clients []searchClient `json:"clients"`
	Tenants []searchTenant `json:"tenants"` // GNC staff only
}

// search is the global search box: devices, clients and, for GNC staff,
// tenants in the caller's view. A staff search that shows clients is audited
// like a client search.
func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if !validSearchText(w, q) {
		return
	}
	out := searchResponse{Devices: []searchDevice{}, Clients: []searchClient{}, Tenants: []searchTenant{}}
	if utf8.RuneCountInString(q) < minSearchQuery {
		writeJSON(w, http.StatusOK, out)
		return
	}
	ctx, sc := r.Context(), viewScope(r)
	devices, err := s.Store.Devices.Search(ctx, sc, q, searchGroupLimit)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	for _, d := range devices {
		out.Devices = append(out.Devices, searchDevice{ID: d.ID, Hostname: d.Hostname, IP: d.IP, Status: d.Status,
			TenantName: d.TenantName, Location: d.Location})
	}
	cq := store.ClientQuery{Q: q, Limit: searchGroupLimit}
	clients, err := s.Store.Clients.Search(ctx, sc, cq)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	for _, c := range clients {
		out.Clients = append(out.Clients, searchClient{ID: c.ID, DeviceID: c.DeviceID, MAC: c.MAC, IP: c.IP, Name: c.Name,
			DeviceName: c.DeviceName})
	}
	if isStaff(principal(r)) {
		tenants, err := s.Store.Tenants.Search(ctx, sc, q, searchGroupLimit)
		if err != nil {
			s.storeFail(w, err)
			return
		}
		for _, t := range tenants {
			out.Tenants = append(out.Tenants, searchTenant{ID: t.ID, Name: t.Name})
		}
	}
	if len(out.Clients) > 0 {
		s.auditSearch(r, cq, "")
	}
	writeJSON(w, http.StatusOK, out)
}
