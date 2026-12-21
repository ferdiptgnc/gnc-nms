package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"gncnms/internal/alerting"
	"gncnms/internal/auth"
	"gncnms/internal/pollerpack"
	"gncnms/internal/store"
)

// templateView is a ready-made alert rule as a tenant sees it: the
// template, and the rule switched on from it when there is one.
type templateView struct {
	Key        string           `json:"key"`
	Name       string           `json:"name"`
	Poller     string           `json:"poller"`
	PollerName string           `json:"poller_name"`
	Params     store.RuleParams `json:"params"`
	Severity   string           `json:"severity"`
	RuleID     int64            `json:"rule_id,omitempty"`
	Enabled    bool             `json:"enabled"`
}

func viewOf(t pollerpack.Template, ru *store.Rule) templateView {
	v := templateView{Key: t.Key, Name: t.Name, Poller: t.Poller, PollerName: t.PollerName, Params: t.Params, Severity: t.Severity}
	if ru != nil {
		v.RuleID, v.Enabled = ru.ID, ru.Enabled
	}
	return v
}

func (s *Server) template(key string) (pollerpack.Template, bool) {
	for _, t := range s.Templates {
		if t.Key == key {
			return t, true
		}
	}
	return pollerpack.Template{}, false
}

// listRuleTemplates lists the templates of a tenant (?tenant=N): those on
// pack pollers that returned data on its devices, plus those it already
// switched on. A GNC-made poller holding a pack key (Sync skipped that
// entry) gets none: its fields may mean something else.
func (s *Server) listRuleTemplates(w http.ResponseWriter, r *http.Request) {
	requested, _ := strconv.ParseInt(r.URL.Query().Get("tenant"), 10, 64)
	tid, ok := tenantFor(w, principal(r), requested)
	if !ok {
		return
	}
	ctx := r.Context()
	ps, err := s.pollersWithData(ctx, store.Scope{TenantIDs: []int64{tid}})
	if err != nil {
		s.storeFail(w, err)
		return
	}
	by, err := s.Store.Rules.ByTemplate(ctx, tid)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	data := map[string]bool{}
	for _, p := range ps {
		if p.Builtin {
			data[p.Key] = true
		}
	}
	out := []templateView{}
	for _, t := range s.Templates {
		ru, has := by[t.Key]
		switch {
		case has:
			out = append(out, viewOf(t, &ru))
		case data[t.Poller]:
			out = append(out, viewOf(t, nil))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// setRuleTemplate switches a template on or off for a tenant. The first
// switch-on creates the rule; later calls only change whether it is
// enabled, so edits made on the Rules page survive.
func (s *Server) setRuleTemplate(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	var in struct {
		TenantID int64 `json:"tenant_id"`
		Enabled  bool  `json:"enabled"`
	}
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
	t, ok := s.template(chi.URLParam(r, "key"))
	if !ok {
		fail(w, http.StatusNotFound, "aturan siap pakai tidak ditemukan")
		return
	}
	ctx := r.Context()
	by, err := s.Store.Rules.ByTemplate(ctx, tid)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	cur, has := by[t.Key]
	if !has {
		if !in.Enabled {
			writeJSON(w, http.StatusOK, viewOf(t, nil))
			return
		}
		if err := s.checkRuleOn(ctx, tid, t.Params, true); err != nil {
			if errors.Is(err, errPollerRuleField) {
				fail(w, http.StatusBadRequest, err.Error())
			} else {
				s.storeFail(w, err)
			}
			return
		}
		ru := store.Rule{TenantID: tid, Name: t.Name, Kind: alerting.KindPollerValue, Params: t.Params,
			Severity: t.Severity, Enabled: true, Template: t.Key}
		out, err := s.Store.Rules.Create(ctx, p.Scope, ru)
		switch {
		case err == nil:
			s.templateChanged(w, r, t, out)
			return
		case !errors.Is(err, store.ErrConflict):
			s.storeFail(w, err)
			return
		}
		// Another request switched it on first: change that rule instead.
		if by, err = s.Store.Rules.ByTemplate(ctx, tid); err != nil {
			s.storeFail(w, err)
			return
		}
		if cur, has = by[t.Key]; !has {
			s.storeFail(w, store.ErrConflict)
			return
		}
	}
	if cur.Enabled == in.Enabled {
		writeJSON(w, http.StatusOK, viewOf(t, &cur))
		return
	}
	cur.Enabled = in.Enabled
	out, err := s.Store.Rules.Update(ctx, p.Scope, cur)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	s.templateChanged(w, r, t, out)
}

func (s *Server) templateChanged(w http.ResponseWriter, r *http.Request, t pollerpack.Template, ru store.Rule) {
	s.rulesChanged(ru.TenantID)
	s.audit(r, ru.TenantID, "rule.template", target("rule", ru.ID, ru.Name))
	writeJSON(w, http.StatusOK, viewOf(t, &ru))
}
