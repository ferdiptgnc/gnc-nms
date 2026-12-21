package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"time"

	"gncnms/internal/auth"
	"gncnms/internal/custompoll"
	"gncnms/internal/store"
)

// Poller definitions belong to GNC: only staff (platform_admin and noc) see
// and change them. Customers see poller names, field names and results of
// their own devices, never a definition, OID or MIB name.

func isStaff(p auth.Principal) bool {
	return p.User.Role == auth.RolePlatformAdmin || p.User.Role == auth.RoleNOC
}

func (s *Server) pollersChanged() {
	if s.PollersChanged != nil {
		s.PollersChanged()
	}
}

// scopeAllowed reports whether p may assign a poller with this scope.
// Cross-customer assignment is platform_admin only; noc assigns through
// device_ids inside its own tenants (spec 6.4).
func (s *Server) scopeAllowed(ctx context.Context, p auth.Principal, sc store.PollerScope) (bool, error) {
	return scopeAllowedBy(p, sc, func(id int64) (bool, error) {
		if _, err := s.Store.Devices.Get(ctx, p.Scope, id); errors.Is(err, store.ErrNotFound) {
			return false, nil
		} else if err != nil {
			return false, err
		}
		return true, nil
	})
}

// scopeAllowedBy is scopeAllowed with the device lookup passed in, so the
// list can answer it for every poller from devices it already loaded.
func scopeAllowedBy(p auth.Principal, sc store.PollerScope, visible func(int64) (bool, error)) (bool, error) {
	if p.User.Role == auth.RolePlatformAdmin {
		return true, nil
	}
	if custompoll.CrossTenant(sc) {
		return false, nil
	}
	for _, id := range sc.DeviceIDs {
		if ok, err := visible(id); err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// checkScope answers 403 (or 500) and returns false when p may not use sc.
func (s *Server) checkScope(w http.ResponseWriter, r *http.Request, sc store.PollerScope) bool {
	ok, err := s.scopeAllowed(r.Context(), principal(r), sc)
	if err != nil {
		s.storeFail(w, err)
		return false
	}
	if !ok {
		fail(w, http.StatusForbidden, "pemasangan lintas pelanggan hanya untuk platform admin; NOC memasang lewat perangkat di tenant yang ditugaskan")
		return false
	}
	return true
}

func invalidPoller(w http.ResponseWriter, errs custompoll.Errors) {
	writeJSON(w, http.StatusBadRequest, map[string]any{"error": "definisi poller belum benar", "fields": errs})
}

func (s *Server) pollerStoreFail(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrConflict) {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "key sudah dipakai poller lain",
			"fields": map[string]string{"key": "key sudah dipakai poller lain"}})
		return
	}
	s.storeFail(w, err)
}

type pollerView struct {
	store.Poller
	Assigned int  `json:"assigned"` // active devices in the caller's scope it runs on
	Errors   int  `json:"errors"`   // of those, devices whose last run failed
	Editable bool `json:"editable"` // the caller may change, switch or delete it (scopeAllowed)
}

func (s *Server) listPollers(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	if !isStaff(p) {
		forbidden(w)
		return
	}
	ctx := r.Context()
	ps, err := s.Store.Pollers.List(ctx)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	devs, err := s.Store.Devices.List(ctx, p.Scope, store.DeviceFilter{})
	if err != nil {
		s.storeFail(w, err)
		return
	}
	visible := make(map[int64]bool, len(devs))
	for _, d := range devs {
		visible[d.ID] = true
	}
	inScope := func(id int64) (bool, error) { return visible[id], nil }
	out := make([]pollerView, 0, len(ps))
	for _, pl := range ps {
		v := pollerView{Poller: pl}
		v.Editable, _ = scopeAllowedBy(p, pl.Scope, inScope)
		assigned := map[int64]bool{}
		for _, d := range devs {
			if !d.Disabled && custompoll.Matches(pl.Scope, d) {
				assigned[d.ID] = true
			}
		}
		v.Assigned = len(assigned)
		states, err := s.Store.Pollers.States(ctx, pl.ID)
		if err != nil {
			s.storeFail(w, err)
			return
		}
		for _, st := range states {
			if st.LastError != "" && assigned[st.DeviceID] {
				v.Errors++
			}
		}
		out = append(out, v)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createPoller(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	if !isStaff(p) {
		forbidden(w)
		return
	}
	var in store.Poller
	if !decode(w, r, &in) {
		return
	}
	in.ID, in.TenantID, in.Builtin, in.PackVersion = 0, nil, false, 0
	in.CreatedBy, in.UpdatedBy = &p.User.ID, &p.User.ID
	custompoll.Defaults(&in)
	if errs := custompoll.Validate(in); errs != nil {
		invalidPoller(w, errs)
		return
	}
	if !s.checkScope(w, r, in.Scope) {
		return
	}
	out, err := s.Store.Pollers.Create(r.Context(), in)
	if err != nil {
		s.pollerStoreFail(w, err)
		return
	}
	s.pollersChanged()
	s.audit(r, 0, "poller.create", target("poller", out.ID, out.Key))
	writeJSON(w, http.StatusCreated, out)
}

// pollerPatch is a PATCH body: each present key replaces that field whole.
// Pointers make every decoded value fresh, so nothing is merged into the
// stored definition's slices or maps.
type pollerPatch struct {
	Key             *string                 `json:"key"`
	Name            *string                 `json:"name"`
	Kind            *string                 `json:"kind"`
	Definition      *store.PollerDefinition `json:"definition"`
	Scope           *store.PollerScope      `json:"scope"`
	IntervalSeconds *int                    `json:"interval_seconds"`
	Enabled         *bool                   `json:"enabled"`
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// changesDefinition reports whether the patch changes anything but enabled.
func (pp pollerPatch) changesDefinition(cur store.Poller) bool {
	return (pp.Key != nil && *pp.Key != cur.Key) ||
		(pp.Name != nil && *pp.Name != cur.Name) ||
		(pp.Kind != nil && *pp.Kind != cur.Kind) ||
		(pp.IntervalSeconds != nil && *pp.IntervalSeconds != cur.IntervalSeconds) ||
		(pp.Definition != nil && !jsonEqual(*pp.Definition, cur.Definition)) ||
		(pp.Scope != nil && !jsonEqual(*pp.Scope, cur.Scope))
}

func (pp pollerPatch) apply(p *store.Poller) {
	if pp.Key != nil {
		p.Key = *pp.Key
	}
	if pp.Name != nil {
		p.Name = *pp.Name
	}
	if pp.Kind != nil {
		p.Kind = *pp.Kind
	}
	if pp.Definition != nil {
		p.Definition = *pp.Definition
	}
	if pp.Scope != nil {
		p.Scope = *pp.Scope
	}
	if pp.IntervalSeconds != nil {
		p.IntervalSeconds = *pp.IntervalSeconds
	}
	if pp.Enabled != nil {
		p.Enabled = *pp.Enabled
	}
}

func (s *Server) updatePoller(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	if !isStaff(p) {
		forbidden(w)
		return
	}
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	cur, err := s.Store.Pollers.Get(r.Context(), id)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	if !s.checkScope(w, r, cur.Scope) {
		return
	}
	var pp pollerPatch
	if !decode(w, r, &pp) {
		return
	}
	if cur.Builtin {
		if pp.changesDefinition(cur) {
			fail(w, http.StatusConflict, "poller bawaan tidak bisa diubah; pakai Salin dan ubah")
			return
		}
		out := cur
		if pp.Enabled != nil && *pp.Enabled != cur.Enabled {
			if out, err = s.Store.Pollers.SetEnabled(r.Context(), id, *pp.Enabled); err != nil {
				s.storeFail(w, err)
				return
			}
			s.pollersChanged()
			s.audit(r, 0, "poller.update", target("poller", out.ID, out.Key))
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	if pp.Key != nil && *pp.Key != cur.Key {
		used, err := s.Store.Pollers.InUse(r.Context(), cur.ID, cur.Key)
		if err != nil {
			s.storeFail(w, err)
			return
		}
		if used {
			// Graph history and alert rules are keyed by the key.
			msg := "key tidak bisa diganti: poller sudah berjalan atau dipakai aturan alert"
			writeJSON(w, http.StatusConflict, map[string]any{"error": msg, "fields": map[string]string{"key": msg}})
			return
		}
	}
	in := cur
	pp.apply(&in)
	in.UpdatedBy = &p.User.ID
	custompoll.Defaults(&in)
	if errs := custompoll.Validate(in); errs != nil {
		invalidPoller(w, errs)
		return
	}
	if !s.checkScope(w, r, in.Scope) {
		return
	}
	out, err := s.Store.Pollers.Update(r.Context(), in)
	if err != nil {
		s.pollerStoreFail(w, err)
		return
	}
	s.pollersChanged()
	s.audit(r, 0, "poller.update", target("poller", out.ID, out.Key))
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) deletePoller(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	if !isStaff(p) {
		forbidden(w)
		return
	}
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	cur, err := s.Store.Pollers.Get(r.Context(), id)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	if !s.checkScope(w, r, cur.Scope) {
		return
	}
	if cur.Builtin {
		fail(w, http.StatusConflict, "poller bawaan tidak bisa dihapus; nonaktifkan saja")
		return
	}
	if err := s.Store.Pollers.Delete(r.Context(), id); err != nil {
		s.storeFail(w, err)
		return
	}
	s.pollersChanged()
	s.audit(r, 0, "poller.delete", target("poller", cur.ID, cur.Key))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// copyKey returns key-salinan, then key-salinan-2, -3, ... skipping taken
// keys and trimming key so the result stays within 64 characters.
func copyKey(key string, taken map[string]bool) string {
	for n := 1; ; n++ {
		suffix := "-salinan"
		if n > 1 {
			suffix += "-" + strconv.Itoa(n)
		}
		k := key
		if len(k)+len(suffix) > 64 {
			k = k[:64-len(suffix)]
		}
		if c := k + suffix; !taken[c] {
			return c
		}
	}
}

func (s *Server) copyPoller(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	if !isStaff(p) {
		forbidden(w)
		return
	}
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	cur, err := s.Store.Pollers.Get(ctx, id)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	all, err := s.Store.Pollers.List(ctx)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	taken := map[string]bool{}
	for _, pl := range all {
		taken[pl.Key] = true
	}
	cp := cur
	cp.ID, cp.Builtin, cp.PackVersion, cp.Enabled = 0, false, 0, false
	cp.Key, cp.Name = copyKey(cur.Key, taken), cur.Name+" (salinan)"
	cp.CreatedBy, cp.UpdatedBy = &p.User.ID, &p.User.ID
	// A noc copy of a cross-customer poller starts assigned nowhere; the
	// copier then picks devices in its own tenants.
	if ok, err := s.scopeAllowed(ctx, p, cp.Scope); err != nil {
		s.storeFail(w, err)
		return
	} else if !ok {
		cp.Scope = store.PollerScope{}
	}
	out, err := s.Store.Pollers.Create(ctx, cp)
	if err != nil {
		s.pollerStoreFail(w, err)
		return
	}
	s.pollersChanged()
	s.audit(r, 0, "poller.copy", target("poller", out.ID, out.Key)+" dari "+cur.Key)
	writeJSON(w, http.StatusCreated, out)
}

// DeviceField is what a customer may know about a poller field.
type DeviceField struct {
	Name       string   `json:"name"`
	Type       string   `json:"type"`
	Unit       string   `json:"unit"`
	Graph      bool     `json:"graph"`
	EnumLabels []string `json:"enum_labels,omitempty"`
}

// DevicePoller is a poller as a device page (or rule form) shows it.
type DevicePoller struct {
	Key    string        `json:"key"`
	Name   string        `json:"name"`
	Kind   string        `json:"kind"`
	Label  string        `json:"label"` // field naming table rows, "" if none
	Count  bool          `json:"count"` // the row count is graphed (kind poller_rows)
	Fields []DeviceField `json:"fields"`
}

func enumLabels(m map[string]string) []string {
	raws := make([]string, 0, len(m))
	for k := range m {
		raws = append(raws, k)
	}
	sort.Slice(raws, func(i, j int) bool {
		a, errA := strconv.Atoi(raws[i])
		b, errB := strconv.Atoi(raws[j])
		if errA == nil && errB == nil {
			return a < b
		}
		return raws[i] < raws[j]
	})
	var out []string
	for _, k := range raws {
		if !slices.Contains(out, m[k]) {
			out = append(out, m[k])
		}
	}
	return out
}

func deviceFields(p store.Poller) []DeviceField {
	out := []DeviceField{}
	for _, f := range p.Definition.Fields {
		if f.Hidden {
			continue
		}
		out = append(out, DeviceField{Name: f.Name, Type: f.Type, Unit: f.Unit,
			Graph: slices.Contains(p.Definition.Graph, f.Name), EnumLabels: enumLabels(f.Enum)})
	}
	return out
}

func devicePoller(p store.Poller) DevicePoller {
	return DevicePoller{Key: p.Key, Name: p.Name, Kind: p.Kind, Label: p.Definition.Label, Count: p.Definition.Count, Fields: deviceFields(p)}
}

func (s *Server) devicePollers(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	d, err := s.Store.Devices.Get(r.Context(), principal(r).Scope, id)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	ps, err := s.Store.Pollers.Enabled(r.Context())
	if err != nil {
		s.storeFail(w, err)
		return
	}
	has, err := s.Store.Pollers.WithRows(r.Context(), []int64{d.ID})
	if err != nil {
		s.storeFail(w, err)
		return
	}
	out := []DevicePoller{}
	for _, p := range ps { // only pollers that returned data here
		if custompoll.Matches(p.Scope, d) && has[d.ID][p.ID] {
			out = append(out, devicePoller(p))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

type pollerRowsView struct {
	DevicePoller
	Rows      []store.PollerRow `json:"rows"`
	UpdatedAt *time.Time        `json:"updated_at"`
	Limited   bool              `json:"limited"`
	Error     string            `json:"error"` // last run error, staff only
}

func (s *Server) devicePollerRows(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	d, err := s.Store.Devices.Get(r.Context(), p.Scope, id)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	snaps, err := s.Store.Pollers.DeviceSnapshot(r.Context(), p.Scope, id)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	ps, err := s.Store.Pollers.List(r.Context())
	if err != nil {
		s.storeFail(w, err)
		return
	}
	has, err := s.Store.Pollers.WithRows(r.Context(), []int64{d.ID})
	if err != nil {
		s.storeFail(w, err)
		return
	}
	byID := map[int64]store.Poller{}
	for _, pl := range ps {
		byID[pl.ID] = pl
	}
	out := []pollerRowsView{}
	for _, sn := range snaps {
		pl, ok := byID[sn.PollerID]
		if !ok || !pl.Enabled || !custompoll.Matches(pl.Scope, d) {
			continue // rows left from before the poller stopped running here
		}
		if !has[d.ID][sn.PollerID] && !(isStaff(p) && sn.State != nil && sn.State.LastError != "") {
			continue // never had data here; staff still see a poller that is failing
		}
		v := pollerRowsView{DevicePoller: devicePoller(pl), Rows: make([]store.PollerRow, 0, len(sn.Rows))}
		for _, row := range sn.Rows { // only the fields a viewer may see
			vals := map[string]any{}
			for _, f := range v.Fields {
				if x, ok := row.Values[f.Name]; ok {
					vals[f.Name] = x
				}
			}
			v.Rows = append(v.Rows, store.PollerRow{Index: row.Index, Values: vals})
		}
		at := sn.UpdatedAt
		if sn.State != nil {
			v.Limited = sn.State.Limited
			if isStaff(p) {
				v.Error = sn.State.LastError
			}
			if at.IsZero() {
				at = sn.State.LastRunAt
			}
		}
		if !at.IsZero() {
			v.UpdatedAt = &at
		}
		out = append(out, v)
	}
	writeJSON(w, http.StatusOK, out)
}

// pollersFor lists the enabled pollers that run on at least one
// non-disabled device in scope.
func (s *Server) pollersFor(ctx context.Context, scope store.Scope) ([]store.Poller, error) {
	devs, err := s.Store.Devices.List(ctx, scope, store.DeviceFilter{})
	if err != nil {
		return nil, err
	}
	ps, err := s.Store.Pollers.Enabled(ctx)
	if err != nil {
		return nil, err
	}
	var out []store.Poller
	for _, p := range ps {
		for _, d := range devs {
			if !d.Disabled && custompoll.Matches(p.Scope, d) {
				out = append(out, p)
				break
			}
		}
	}
	return out, nil
}

// pollersWithData lists the enabled pollers that have stored rows on at
// least one non-disabled device in scope that they run on.
func (s *Server) pollersWithData(ctx context.Context, scope store.Scope) ([]store.Poller, error) {
	devs, err := s.Store.Devices.List(ctx, scope, store.DeviceFilter{})
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(devs))
	for _, d := range devs {
		ids = append(ids, d.ID)
	}
	has, err := s.Store.Pollers.WithRows(ctx, ids)
	if err != nil {
		return nil, err
	}
	ps, err := s.Store.Pollers.Enabled(ctx)
	if err != nil {
		return nil, err
	}
	var out []store.Poller
	for _, p := range ps {
		for _, d := range devs {
			if !d.Disabled && has[d.ID][p.ID] && custompoll.Matches(p.Scope, d) {
				out = append(out, p)
				break
			}
		}
	}
	return out, nil
}

// availablePollers lists the enabled pollers that returned data on at least
// one device of the tenant picked with ?tenant=N (inside the caller's
// scope), for the alert rule form.
func (s *Server) availablePollers(w http.ResponseWriter, r *http.Request) {
	ps, err := s.pollersWithData(r.Context(), viewScope(r))
	if err != nil {
		s.storeFail(w, err)
		return
	}
	out := []DevicePoller{}
	for _, p := range ps {
		out = append(out, devicePoller(p))
	}
	writeJSON(w, http.StatusOK, out)
}

// errPollerRuleField is returned when a poller_value rule names a poller
// that does not run for the rule's customer, or a field the customer
// cannot see or alert on.
var errPollerRuleField = errors.New("pilih poller dan field yang tersedia untuk perangkat pelanggan ini")

// checkPollerRule reports whether a poller_value rule of tenant tid names
// an enabled poller running on one of the tenant's devices and a visible
// field that is graphed or an enum.
func (s *Server) checkPollerRule(ctx context.Context, tid int64, rp store.RuleParams) error {
	return s.checkRuleOn(ctx, tid, rp, false)
}

// checkRuleOn is checkPollerRule; with builtinOnly the poller must also be
// a pack poller (ready-made rules), not a GNC-made one holding its key.
func (s *Server) checkRuleOn(ctx context.Context, tid int64, rp store.RuleParams, builtinOnly bool) error {
	ps, err := s.pollersFor(ctx, store.Scope{TenantIDs: []int64{tid}})
	if err != nil {
		return err
	}
	for _, p := range ps {
		if p.Key != rp.Poller || (builtinOnly && !p.Builtin) {
			continue
		}
		for _, f := range deviceFields(p) {
			if f.Name == rp.Field && (f.Graph || f.Type == "enum") {
				return nil
			}
		}
	}
	return errPollerRuleField
}
