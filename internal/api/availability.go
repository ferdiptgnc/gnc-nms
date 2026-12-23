package api

import (
	"cmp"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"gncnms/internal/availability"
	"gncnms/internal/store"
)

const (
	monthLayout = "2006-01"
	// maxMonthsBack is how long periods and monitor gaps are retained.
	maxMonthsBack    = 24
	longestIncidents = 5
)

// reportMonth is one month of the availability reports: [from, to) in loc,
// measured up to now.
type reportMonth struct {
	name          string
	from, to, now time.Time
	loc           *time.Location
}

func (s *Server) currentMonth() reportMonth {
	loc, now := s.Timezone, time.Now()
	if loc == nil {
		loc = time.UTC
	}
	if s.Now != nil {
		now = s.Now()
	}
	y, m, _ := now.In(loc).Date()
	from := time.Date(y, m, 1, 0, 0, 0, 0, loc)
	return reportMonth{name: from.Format(monthLayout), from: from, to: time.Date(y, m+1, 1, 0, 0, 0, 0, loc), now: now, loc: loc}
}

// monthParam reads ?month=YYYY-MM; empty is the current month.
func (s *Server) monthParam(w http.ResponseWriter, r *http.Request) (reportMonth, bool) {
	cur := s.currentMonth()
	name := r.URL.Query().Get("month")
	if name == "" {
		return cur, true
	}
	from, to, _, err := availability.MonthBounds(name, cur.loc)
	if err != nil {
		fail(w, http.StatusBadRequest, "bulan harus berformat YYYY-MM")
		return cur, false
	}
	if from.After(cur.from) || from.Before(cur.from.AddDate(0, -maxMonthsBack, 0)) {
		fail(w, http.StatusBadRequest, "bulan di luar jangkauan: hanya bulan ini dan 24 bulan sebelumnya")
		return cur, false
	}
	return reportMonth{name: name, from: from, to: to, now: cur.now, loc: cur.loc}, true
}

// tenantReport is one tenant's month and what it was computed from.
type tenantReport struct {
	month   availability.TenantMonth
	devices []availability.DeviceMonth
	periods []store.Period
}

// monthReports computes the month of each tenant, sorted by name then id, with
// one query for all periods and one for the monitor gaps. The caller must pass
// only tenants inside the user's scope.
func (s *Server) monthReports(ctx context.Context, tenants []store.Tenant, m reportMonth) ([]tenantReport, [][2]time.Time, error) {
	out := []tenantReport{}
	if len(tenants) == 0 {
		return out, nil, nil
	}
	slices.SortFunc(tenants, func(a, b store.Tenant) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	ids := make([]int64, len(tenants))
	for i, t := range tenants {
		ids[i] = t.ID
	}
	periods, err := s.Store.Periods.Range(ctx, ids, m.from, m.to)
	if err != nil {
		return nil, nil, err
	}
	gaps, err := s.Store.Monitor.Gaps(ctx, m.from, m.to)
	if err != nil {
		return nil, nil, err
	}
	byTenant := map[int64][]store.Period{}
	for _, p := range periods {
		byTenant[p.TenantID] = append(byTenant[p.TenantID], p)
	}
	for _, t := range tenants {
		ps := byTenant[t.ID]
		devs := availability.Devices(ps, gaps, m.from, m.to, m.now, m.loc, t.SLATarget)
		out = append(out, tenantReport{
			month:   availability.Tenant(devs, ps, gaps, m.from, m.to, m.now, m.loc, t.ID, t.Name, t.SLATarget),
			devices: devs,
			periods: ps,
		})
	}
	return out, gaps, nil
}

// reportTenant resolves a tenant named in a report request; one outside the
// caller's scope is not found.
func (s *Server) reportTenant(w http.ResponseWriter, r *http.Request, raw string) (store.Tenant, bool) {
	var t store.Tenant
	id, err := strconv.ParseInt(raw, 10, 64)
	if err == nil {
		t, err = s.Store.Tenants.Get(r.Context(), principal(r).Scope, id)
	} else {
		err = store.ErrNotFound
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, "pelanggan tidak ditemukan")
	case err != nil:
		s.storeFail(w, err)
	default:
		return t, true
	}
	return t, false
}

func (s *Server) listAvailability(w http.ResponseWriter, r *http.Request) {
	m, ok := s.monthParam(w, r)
	if !ok {
		return
	}
	tenants, err := s.Store.Tenants.List(r.Context(), viewScope(r))
	if err != nil {
		s.storeFail(w, err)
		return
	}
	reports, _, err := s.monthReports(r.Context(), tenants, m)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	months := make([]availability.TenantMonth, len(reports))
	for i, rep := range reports {
		months[i] = rep.month
	}
	writeJSON(w, http.StatusOK, map[string]any{"month": m.name, "timezone": m.loc.String(), "tenants": months})
}

func (s *Server) tenantAvailability(w http.ResponseWriter, r *http.Request) {
	t, ok := s.reportTenant(w, r, chi.URLParam(r, "tenantId"))
	if !ok {
		return
	}
	m, ok := s.monthParam(w, r)
	if !ok {
		return
	}
	reports, gaps, err := s.monthReports(r.Context(), []store.Tenant{t}, m)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	rep := reports[0]
	writeJSON(w, http.StatusOK, map[string]any{
		"month":     m.name,
		"timezone":  m.loc.String(),
		"tenant":    rep.month,
		"devices":   rep.devices,
		"incidents": availability.Incidents(rep.periods, gaps, m.from, m.to, m.now, longestIncidents),
	})
}

// availabilityCSV exports one row per device per monitored day, ordered by
// date, customer and device.
func (s *Server) availabilityCSV(w http.ResponseWriter, r *http.Request) {
	m, ok := s.monthParam(w, r)
	if !ok {
		return
	}
	var tenants []store.Tenant
	slug := "semua-pelanggan"
	if raw := r.URL.Query().Get("tenant"); raw != "" {
		t, ok := s.reportTenant(w, r, raw)
		if !ok {
			return
		}
		tenants, slug = []store.Tenant{t}, t.Slug
	} else {
		var err error
		if tenants, err = s.Store.Tenants.List(r.Context(), viewScope(r)); err != nil {
			s.storeFail(w, err)
			return
		}
	}
	reports, _, err := s.monthReports(r.Context(), tenants, m)
	if err != nil {
		s.storeFail(w, err)
		return
	}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="ketersediaan-%s-%s.csv"`, slug, m.name))
	out := csv.NewWriter(w)
	_ = out.Write([]string{"tanggal", "pelanggan", "perangkat", "menit_up", "menit_down", "menit_tak_terjangkau", "persen"})
	minutes := func(seconds int64) string { return strconv.FormatFloat(float64(seconds)/60, 'f', 2, 64) }
	days := 0
	if len(reports) > 0 {
		days = len(reports[0].month.Days)
	}
	for i := range days {
		for _, rep := range reports {
			for _, d := range rep.devices {
				day := d.Days[i]
				if day.Pct == nil {
					continue
				}
				_ = out.Write([]string{day.Date, csvText(rep.month.Name), csvText(d.Hostname),
					minutes(day.Up), minutes(day.Down), minutes(day.Unreach), strconv.FormatFloat(*day.Pct, 'f', 3, 64)})
			}
		}
	}
	out.Flush()
	if err := out.Error(); err != nil {
		s.log().Warn("availability csv", "err", err)
	}
}

// csvText keeps a spreadsheet from running a name as a formula; hostnames can
// come from the network itself.
func csvText(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// dashboardAvailability is the current month over the whole view scope.
type dashboardAvailability = struct {
	Month    string   `json:"month"`
	Achieved *float64 `json:"achieved"`
	Target   *float64 `json:"target"` // only with exactly one tenant in scope
	Below    int      `json:"below"`
}

// availabilitySummary returns nil for a scope without tenants.
func (s *Server) availabilitySummary(ctx context.Context, sc store.Scope) (*dashboardAvailability, error) {
	tenants, err := s.Store.Tenants.List(ctx, sc)
	if err != nil || len(tenants) == 0 {
		return nil, err
	}
	m := s.currentMonth()
	reports, _, err := s.monthReports(ctx, tenants, m)
	if err != nil {
		return nil, err
	}
	out := &dashboardAvailability{Month: m.name}
	var up, total int64
	for _, rep := range reports {
		for _, d := range rep.month.Days {
			up += d.Up
			total += d.Up + d.Down + d.Unreach
		}
		if a := rep.month.Achieved; a != nil && *a < rep.month.Target {
			out.Below++
		}
	}
	if total > 0 {
		achieved := 100 * float64(up) / float64(total)
		out.Achieved = &achieved
	}
	if len(tenants) == 1 {
		out.Target = &tenants[0].SLATarget
	}
	return out, nil
}
