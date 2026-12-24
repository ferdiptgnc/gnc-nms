package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"gncnms/internal/auth"
	"gncnms/internal/store"
	"gncnms/internal/topology"
)

const (
	allLayoutKey       = "all"
	tenantLayoutPrefix = "tenant:"
	maxPositions       = 2000
)

type topologyResponse struct {
	topology.Graph
	Positions     map[string][2]float64 `json:"positions"`
	LayoutKey     string                `json:"layout_key"`
	CanEditLayout bool                  `json:"can_edit_layout"`
}

// buildTopology draws the devices in sc and the links their neighbours show.
// Parents outside sc and the ports of neighbour rows are loaded unscoped;
// topology shows nothing of what is outside sc.
func (s *Server) buildTopology(ctx context.Context, sc store.Scope, multiTenant bool) (topology.Graph, error) {
	devices, err := s.Store.Devices.List(ctx, sc, store.DeviceFilter{})
	if err != nil {
		return topology.Graph{}, err
	}
	listed := map[int64]bool{}
	for _, d := range devices {
		listed[d.ID] = true
	}
	parents := map[int64]store.Device{}
	for _, d := range devices {
		if d.ParentID == nil || listed[*d.ParentID] {
			continue
		}
		if _, ok := parents[*d.ParentID]; ok {
			continue
		}
		p, err := s.Store.Devices.ByID(ctx, *d.ParentID)
		if errors.Is(err, store.ErrNotFound) {
			continue // deleted since the list
		}
		if err != nil {
			return topology.Graph{}, err
		}
		parents[p.ID] = p
	}
	g := topology.Build(devices, parents, sc, multiTenant)
	ns, err := s.Store.Neighbors.ForScope(ctx, sc)
	if err != nil {
		return topology.Graph{}, err
	}
	var portIDs []int64
	for _, n := range ns {
		for _, id := range []*int64{n.LocalPortID, n.RemotePortID} {
			if id != nil {
				portIDs = append(portIDs, *id)
			}
		}
	}
	ports := map[int64]store.Port{}
	if len(portIDs) > 0 {
		list, err := s.Store.Ports.ByIDs(ctx, portIDs)
		if err != nil {
			return topology.Graph{}, err
		}
		for _, p := range list {
			ports[p.ID] = p
		}
	}
	topology.AddNeighbors(&g, ns, ports, sc)
	return g, nil
}

// positionKeys lists the keys a layout may hold for what g shows.
func positionKeys(g topology.Graph) map[string]bool {
	keys := map[string]bool{}
	for _, n := range g.Nodes {
		keys[n.ID] = true
	}
	for _, s := range g.Sites {
		keys["s:"+s.Key] = true
	}
	return keys
}

// layoutKeyFor names the saved layout of a view: one customer's, or "all".
func layoutKeyFor(r *http.Request, view store.Scope) string {
	if tid, err := strconv.ParseInt(r.URL.Query().Get("tenant"), 10, 64); err == nil && tid > 0 {
		return tenantLayoutPrefix + strconv.FormatInt(tid, 10)
	}
	if !view.All && len(view.TenantIDs) == 1 {
		return tenantLayoutPrefix + strconv.FormatInt(view.TenantIDs[0], 10)
	}
	return allLayoutKey
}

// canEditLayout: staff arrange "all" and the customers in their scope, a
// tenant_admin only their own.
func canEditLayout(p auth.Principal, key string) bool {
	if key == allLayoutKey {
		return isStaff(p)
	}
	tid, err := strconv.ParseInt(strings.TrimPrefix(key, tenantLayoutPrefix), 10, 64)
	if err != nil {
		return false
	}
	if isStaff(p) {
		return p.Scope.Allows(tid)
	}
	return p.User.Role == auth.RoleTenantAdmin && p.User.TenantID != nil && *p.User.TenantID == tid
}

func validLayoutKey(key string) bool {
	if key == allLayoutKey {
		return true
	}
	tid, err := strconv.ParseInt(strings.TrimPrefix(key, tenantLayoutPrefix), 10, 64)
	// Compared as text so that one tenant has one key.
	return err == nil && tid > 0 && key == fmt.Sprintf("%s%d", tenantLayoutPrefix, tid)
}

// topology is the network map: the graph of the caller's view and the saved
// positions of what it shows.
func (s *Server) topology(w http.ResponseWriter, r *http.Request) {
	ctx, view := r.Context(), viewScope(r)
	g, err := s.buildTopology(ctx, view, view.All || len(view.TenantIDs) > 1)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	key := layoutKeyFor(r, view)
	saved, err := s.Store.MapLayouts.Get(ctx, key)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	// A layout is shared, so it can hold keys of devices and sites this caller
	// does not see.
	shown, positions := positionKeys(g), map[string][2]float64{}
	for k, v := range saved {
		if shown[k] {
			positions[k] = v
		}
	}
	writeJSON(w, http.StatusOK, topologyResponse{Graph: g, Positions: positions, LayoutKey: key,
		CanEditLayout: canEditLayout(principal(r), key)})
}

// positionsFrom checks the positions of a request. JSON has no infinity or
// NaN, and decoding rejects numbers too large for float64, so what is left to
// check is that each position is exactly two numbers.
func positionsFrom(in map[string][]*float64) (map[string][2]float64, bool) {
	if in == nil || len(in) > maxPositions {
		return nil, false
	}
	out := make(map[string][2]float64, len(in))
	for k, v := range in {
		// PostgreSQL cannot store a NUL in JSONB.
		if k == "" || strings.ContainsRune(k, 0) || len(v) != 2 || v[0] == nil || v[1] == nil {
			return nil, false
		}
		out[k] = [2]float64{*v[0], *v[1]}
	}
	return out, true
}

func (s *Server) saveTopologyLayout(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	var in struct {
		LayoutKey string                `json:"layout_key"`
		Positions map[string][]*float64 `json:"positions"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !isStaff(p) && p.User.Role != auth.RoleTenantAdmin {
		forbidden(w)
		return
	}
	if !validLayoutKey(in.LayoutKey) {
		fail(w, http.StatusBadRequest, "kunci tata letak tidak valid")
		return
	}
	if !canEditLayout(p, in.LayoutKey) {
		forbidden(w)
		return
	}
	pos, ok := positionsFrom(in.Positions)
	if !ok {
		fail(w, http.StatusBadRequest, "posisi tidak valid")
		return
	}
	ctx := r.Context()
	// Staff who do not see every tenant must not erase the others' positions
	// from the shared "all" layout, nor change them.
	if in.LayoutKey == allLayoutKey && !p.Scope.All {
		g, err := s.buildTopology(ctx, p.Scope, false)
		if err != nil {
			s.storeFail(w, err)
			return
		}
		saved, err := s.Store.MapLayouts.Get(ctx, in.LayoutKey)
		if err != nil {
			s.storeFail(w, err)
			return
		}
		shown := positionKeys(g)
		for k := range pos {
			if !shown[k] {
				delete(pos, k)
			}
		}
		for k, v := range saved {
			if !shown[k] {
				pos[k] = v
			}
		}
	}
	if err := s.Store.MapLayouts.Put(ctx, in.LayoutKey, pos, p.User.ID); err != nil {
		s.storeFail(w, err)
		return
	}
	tid, _ := strconv.ParseInt(strings.TrimPrefix(in.LayoutKey, tenantLayoutPrefix), 10, 64) // 0 for "all"
	s.audit(r, tid, "topology.layout_save", in.LayoutKey)
	w.WriteHeader(http.StatusNoContent)
}
