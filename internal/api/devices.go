package api

import (
	"context"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"gncnms/internal/auth"
	"gncnms/internal/metrics"
	"gncnms/internal/store"
)

func (s *Server) listDevices(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	tenant, _ := strconv.ParseInt(q.Get("tenant"), 10, 64)
	ds, err := s.Store.Devices.List(r.Context(), principal(r).Scope, store.DeviceFilter{Status: q.Get("status"), Query: q.Get("q"), TenantID: tenant})
	if err != nil {
		s.storeFail(w, err)
		return
	}
	for i := range ds {
		maskParent(principal(r), &ds[i])
	}
	writeJSON(w, http.StatusOK, nonNil(ds))
}

// parentHidden reports whether d's parent belongs to a tenant outside p's scope.
func parentHidden(p auth.Principal, d store.Device) bool {
	return d.ParentTenantID != nil && !p.Scope.Allows(*d.ParentTenantID)
}

// maskParent hides a parent the caller may not see. Every device that leaves
// the API goes through it.
func maskParent(p auth.Principal, d *store.Device) {
	d.ParentOutsideScope = parentHidden(p, *d)
	if d.ParentOutsideScope {
		d.ParentID = nil
	}
}

func writeOpts(p auth.Principal) store.WriteOpts {
	return store.WriteOpts{CrossTenantParent: p.User.Role == auth.RolePlatformAdmin}
}

// validDevice normalises and checks user-editable device fields.
func validDevice(w http.ResponseWriter, d *store.Device) bool {
	d.IP, d.Hostname, d.Location = strings.TrimSpace(d.IP), strings.TrimSpace(d.Hostname), strings.TrimSpace(d.Location)
	a, err := netip.ParseAddr(d.IP)
	if err != nil {
		fail(w, http.StatusBadRequest, "alamat IP tidak valid")
		return false
	}
	d.IP = a.Unmap().String()
	if len(d.Hostname) > 255 || len(d.Location) > 255 || len(d.Tags) > 20 {
		fail(w, http.StatusBadRequest, "nama, lokasi atau tag terlalu panjang")
		return false
	}
	if d.SNMPPort < 0 || d.SNMPPort > 65535 {
		fail(w, http.StatusBadRequest, "port SNMP tidak valid")
		return false
	}
	for i, t := range d.Tags {
		d.Tags[i] = strings.TrimSpace(t)
		if d.Tags[i] == "" || len(d.Tags[i]) > 40 {
			fail(w, http.StatusBadRequest, "tag tidak valid")
			return false
		}
	}
	return true
}

func (s *Server) createDevice(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	var in store.Device
	if !decode(w, r, &in) {
		return
	}
	tid, ok := tenantFor(w, p, in.TenantID)
	if !ok {
		return
	}
	if !auth.CanWrite(p, tid) {
		forbidden(w)
		return
	}
	d := store.Device{TenantID: tid, Hostname: in.Hostname, IP: in.IP, SNMPCredentialID: in.SNMPCredentialID, SNMPPort: in.SNMPPort,
		ParentID: in.ParentID, Location: in.Location, Disabled: in.Disabled, Tags: in.Tags, APICredentialID: in.APICredentialID}
	if !validDevice(w, &d) {
		return
	}
	out, err := s.Store.Devices.Create(r.Context(), p.Scope, d, writeOpts(p))
	if err != nil {
		s.storeFail(w, err)
		return
	}
	s.audit(r, tid, "device.create", target("device", out.ID, out.IP))
	if s.PollNow != nil {
		go func() { _ = s.PollNow(context.Background(), out.ID) }()
	}
	s.collect(out)
	maskParent(p, &out)
	writeJSON(w, http.StatusCreated, out)
}

// device loads a device in the caller's scope or answers 404.
func (s *Server) device(w http.ResponseWriter, r *http.Request) (store.Device, bool) {
	id, ok := idParam(w, r)
	if !ok {
		return store.Device{}, false
	}
	d, err := s.Store.Devices.Get(r.Context(), principal(r).Scope, id)
	if err != nil {
		s.storeFail(w, err)
		return store.Device{}, false
	}
	return d, true
}

func (s *Server) getDevice(w http.ResponseWriter, r *http.Request) {
	if d, ok := s.device(w, r); ok {
		maskParent(principal(r), &d)
		writeJSON(w, http.StatusOK, d)
	}
}

func (s *Server) updateDevice(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	cur, ok := s.device(w, r)
	if !ok {
		return
	}
	if !auth.CanWrite(p, cur.TenantID) {
		forbidden(w)
		return
	}
	// decode writes through in's pointers, which cur shares.
	oldIP, oldCred := cur.IP, idOf(cur.APICredentialID)
	in := cur
	// A hidden parent was set by staff: the caller may only leave it out or
	// send null, and both keep it.
	hidden := parentHidden(p, cur)
	if hidden {
		in.ParentID = nil
	} else if cur.ParentID != nil {
		id := *cur.ParentID
		in.ParentID = &id
	}
	if !decode(w, r, &in) {
		return
	}
	if hidden {
		if in.ParentID != nil {
			fail(w, http.StatusBadRequest, "Perangkat induk dipasang oleh tim GNC dan tidak bisa diganti")
			return
		}
		in.ParentID = cur.ParentID
	}
	in.ID, in.TenantID = cur.ID, cur.TenantID
	if !validDevice(w, &in) {
		return
	}
	out, err := s.Store.Devices.Update(r.Context(), p.Scope, in, writeOpts(p))
	if err != nil {
		s.storeFail(w, err)
		return
	}
	s.audit(r, out.TenantID, "device.update", target("device", out.ID, out.IP))
	if out.Disabled && !cur.Disabled {
		s.removed(r, out.ID)
	}
	// Only a new way to reach the router is worth a collection now; other
	// edits wait for the next pass.
	if out.IP != oldIP || idOf(out.APICredentialID) != oldCred {
		s.collect(out)
	}
	maskParent(p, &out)
	writeJSON(w, http.StatusOK, out)
}

// removed runs the DeviceRemoved hook, even when the client has gone away.
func (s *Server) removed(r *http.Request, id int64) {
	if s.DeviceRemoved != nil {
		s.DeviceRemoved(context.WithoutCancel(r.Context()), id)
	}
}

// idOf is *id, or 0 for none.
func idOf(id *int64) int64 {
	if id == nil {
		return 0
	}
	return *id
}

// collect starts a RouterOS API collection of d in the background, when d
// has a credential to collect with.
func (s *Server) collect(d store.Device) {
	if s.CollectNow != nil && d.APICredentialID != nil {
		go func() { _ = s.CollectNow(context.Background(), d.ID) }()
	}
}

// resetAPIPin forgets the pinned API certificate; the next connection pins anew.
func (s *Server) resetAPIPin(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	d, ok := s.device(w, r)
	if !ok {
		return
	}
	if !auth.CanWrite(p, d.TenantID) {
		forbidden(w)
		return
	}
	if err := s.Store.Devices.ResetAPIPin(r.Context(), p.Scope, d.ID); err != nil {
		s.storeFail(w, err)
		return
	}
	s.audit(r, d.TenantID, "device.api_pin_reset", target("device", d.ID, d.Hostname))
	out, err := s.Store.Devices.Get(r.Context(), p.Scope, d.ID)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	s.collect(out)
	maskParent(p, &out)
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) deleteDevice(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	cur, ok := s.device(w, r)
	if !ok {
		return
	}
	if !auth.CanWrite(p, cur.TenantID) {
		forbidden(w)
		return
	}
	// The store closes the period with the delete; the hook closes it early and
	// drops the recorder's cached status.
	s.removed(r, cur.ID)
	if err := s.Store.Devices.Delete(r.Context(), p.Scope, cur.ID); err != nil {
		s.storeFail(w, err)
		return
	}
	s.audit(r, cur.TenantID, "device.delete", target("device", cur.ID, cur.IP))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) pollDevice(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	d, ok := s.device(w, r)
	if !ok {
		return
	}
	if !auth.CanAck(p, d.TenantID) {
		forbidden(w)
		return
	}
	if s.PollNow == nil {
		fail(w, http.StatusServiceUnavailable, "poller tidak aktif")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := s.PollNow(ctx, d.ID); err != nil {
		fail(w, http.StatusBadGateway, "polling gagal: "+err.Error())
		return
	}
	out, err := s.Store.Devices.Get(r.Context(), p.Scope, d.ID)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	maskParent(p, &out)
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) devicePorts(w http.ResponseWriter, r *http.Request) {
	d, ok := s.device(w, r)
	if !ok {
		return
	}
	ps, err := s.Store.Ports.ListByDevice(r.Context(), principal(r).Scope, d.ID)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(ps))
}

func (s *Server) deviceSensors(w http.ResponseWriter, r *http.Request) {
	d, ok := s.device(w, r)
	if !ok {
		return
	}
	ss, err := s.Store.Sensors.ListByDevice(r.Context(), principal(r).Scope, d.ID)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(ss))
}

func (s *Server) deviceEvents(w http.ResponseWriter, r *http.Request) {
	d, ok := s.device(w, r)
	if !ok {
		return
	}
	es, err := s.Store.Events.List(r.Context(), principal(r).Scope, d.ID, min(max(queryInt(r, "limit", 50), 1), 500))
	if err != nil {
		s.storeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(es))
}

func (s *Server) listEvents(w http.ResponseWriter, r *http.Request) {
	es, err := s.Store.Events.List(r.Context(), viewScope(r), 0, min(max(queryInt(r, "limit", 100), 1), 500))
	if err != nil {
		s.storeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(es))
}

// deviceGraph returns chart series. The client names a chart kind; the
// server builds the query and always pins it to the device's tenant.
func (s *Server) deviceGraph(w http.ResponseWriter, r *http.Request) {
	d, ok := s.device(w, r)
	if !ok {
		return
	}
	qv := r.URL.Query()
	preset := qv.Get("range")
	if preset == "" {
		preset = "24h"
	}
	start, end, step, err := metrics.RangeFor(preset, time.Now())
	if err != nil {
		fail(w, http.StatusBadRequest, "rentang waktu tidak dikenal")
		return
	}
	q := metrics.Query{TenantID: d.TenantID, DeviceID: d.ID, Kind: qv.Get("kind"), IfIndex: queryInt(r, "ifindex", 0),
		Poller: qv.Get("poller"), Field: qv.Get("field"),
		Start: start, End: end, Step: step}
	if _, err := metrics.BuildPromQL(q); err != nil {
		fail(w, http.StatusBadRequest, "jenis grafik tidak dikenal")
		return
	}
	if s.Graph == nil {
		fail(w, http.StatusServiceUnavailable, "penyimpanan metrik tidak aktif")
		return
	}
	series, err := s.Graph.Range(r.Context(), q)
	if err != nil {
		s.log().Warn("graph", "device", d.ID, "kind", q.Kind, "err", err)
		fail(w, http.StatusBadGateway, "gagal mengambil data grafik")
		return
	}
	writeJSON(w, http.StatusOK, nonNil(series))
}

const maxSparklines = 100 // devices of one sparklines request

// sparklines returns one chart kind for many devices in a single metrics
// query. Ids outside the caller's scope are left out without saying so.
func (s *Server) sparklines(w http.ResponseWriter, r *http.Request) {
	qv := r.URL.Query()
	var asked []string
	if v := qv.Get("ids"); v != "" {
		asked = strings.Split(v, ",")
	}
	if len(asked) > maxSparklines {
		fail(w, http.StatusBadRequest, "terlalu banyak perangkat")
		return
	}
	want := map[int64]bool{}
	for _, a := range asked {
		id, err := strconv.ParseInt(a, 10, 64)
		if err != nil || id <= 0 {
			fail(w, http.StatusBadRequest, "daftar perangkat tidak valid")
			return
		}
		want[id] = true
	}
	kind := qv.Get("kind")
	if !slices.Contains(metrics.SparklineKinds, kind) {
		fail(w, http.StatusBadRequest, "jenis grafik tidak dikenal")
		return
	}
	preset := qv.Get("range")
	if preset == "" {
		preset = "24h"
	}
	start, end, step, err := metrics.RangeFor(preset, time.Now())
	if err != nil {
		fail(w, http.StatusBadRequest, "rentang waktu tidak dikenal")
		return
	}
	ds, err := s.Store.Devices.List(r.Context(), principal(r).Scope, store.DeviceFilter{})
	if err != nil {
		s.storeFail(w, err)
		return
	}
	var ids []int64
	for _, d := range ds {
		if want[d.ID] {
			ids = append(ids, d.ID)
		}
	}
	if len(ids) == 0 {
		writeJSON(w, http.StatusOK, map[int64][][2]float64{})
		return
	}
	slices.Sort(ids)
	if s.Graph == nil {
		fail(w, http.StatusServiceUnavailable, "penyimpanan metrik tidak aktif")
		return
	}
	out, err := s.Graph.Sparklines(r.Context(), ids, kind, start, end, step)
	if err != nil {
		s.log().Warn("sparklines", "kind", kind, "err", err)
		fail(w, http.StatusBadGateway, "gagal mengambil data grafik")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type dashboardResponse struct {
	Devices  map[string]int `json:"devices"`
	Alerts   map[string]int `json:"alerts"`
	TopPorts []store.Port   `json:"top_ports"`
	// BusiestPorts ranks by share of port speed, TopPorts by bits per second.
	BusiestPorts []store.Port  `json:"busiest_ports"`
	Events       []store.Event `json:"events"`
	// Availability is absent when no tenant is in scope.
	Availability *dashboardAvailability `json:"availability,omitempty"`
}

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request) {
	ctx, sc := r.Context(), viewScope(r)
	var out dashboardResponse
	var err error
	if out.Devices, err = s.Store.Devices.StatusCounts(ctx, sc); err != nil {
		s.storeFail(w, err)
		return
	}
	if out.Alerts, err = s.Store.Alerts.OpenBySeverity(ctx, sc); err != nil {
		s.storeFail(w, err)
		return
	}
	if out.TopPorts, err = s.Store.Ports.Top(ctx, sc, 10); err != nil {
		s.storeFail(w, err)
		return
	}
	if out.BusiestPorts, err = s.Store.Ports.Busiest(ctx, sc, 5); err != nil {
		s.storeFail(w, err)
		return
	}
	if out.Events, err = s.Store.Events.List(ctx, sc, 0, 15); err != nil {
		s.storeFail(w, err)
		return
	}
	if out.Availability, err = s.availabilitySummary(ctx, sc); err != nil {
		s.storeFail(w, err)
		return
	}
	out.TopPorts, out.BusiestPorts, out.Events = nonNil(out.TopPorts), nonNil(out.BusiestPorts), nonNil(out.Events)
	writeJSON(w, http.StatusOK, out)
}
