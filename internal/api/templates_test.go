package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"gncnms/internal/auth"
	"gncnms/internal/pollerpack"
	"gncnms/internal/store"
)

// templateEnv has two hand-made templates on t.optical (a builtin poller
// with rows on a device of tenant A) and one on t.fw (a builtin poller of
// tenant B only).
type templateEnv struct {
	*env
	dA          store.Device
	ta, tv, adm *http.Client
}

// packPoller stores pollerBody(key) as a pack poller, as Sync would.
func packPoller(t *testing.T, e *env, key string, deviceIDs ...int64) int64 {
	t.Helper()
	b, err := json.Marshal(pollerBody(key, map[string]any{"device_ids": deviceIDs}))
	if err != nil {
		t.Fatal(err)
	}
	var p store.Poller
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	p.Builtin, p.PackVersion = true, 1
	out, err := e.st.Pollers.Create(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	return out.ID
}

func newTemplateEnv(t *testing.T) templateEnv {
	t.Helper()
	e := newEnv(t)
	dA := e.device(e.tA.ID, "10.1.0.1")
	dB := e.device(e.tB.ID, "10.2.0.1")
	_, adm := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	_, ta := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	_, tv := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	optical := packPoller(t, e, "t.optical", dA.ID)
	rows := []store.PollerRow{{Index: "1", Values: map[string]any{"name": "sfp1", "rx_dbm": -7.4, "status": "up"}}}
	if err := e.st.Pollers.ReplaceRows(context.Background(), e.tA.ID, dA.ID, optical, rows, time.Now()); err != nil {
		t.Fatal(err)
	}
	packPoller(t, e, "t.fw", dB.ID)
	e.s.Templates = []pollerpack.Template{
		{Key: "t.optical.weak", Name: "Sinyal SFP lemah", Poller: "t.optical", PollerName: "Optik t.optical", Severity: "warning",
			Params: store.RuleParams{Poller: "t.optical", Field: "rx_dbm", Op: "<", Threshold: -25, ForSeconds: 300}},
		{Key: "t.optical.loss", Name: "SFP putus", Poller: "t.optical", PollerName: "Optik t.optical", Severity: "critical",
			Params: store.RuleParams{Poller: "t.optical", Field: "status", Op: "!=", Value: "up"}},
		{Key: "t.fw.down", Name: "Firewall mati", Poller: "t.fw", PollerName: "Optik t.fw", Severity: "critical",
			Params: store.RuleParams{Poller: "t.fw", Field: "status", Op: "==", Value: "down"}},
	}
	return templateEnv{env: e, dA: dA, ta: ta, tv: tv, adm: adm}
}

func (e templateEnv) templates(c *http.Client, tid int64) map[string]templateView {
	e.t.Helper()
	code, b := e.do(c, "GET", fmt.Sprintf("/api/v1/rules/templates?tenant=%d", tid), nil)
	if code != 200 {
		e.t.Fatalf("list templates: %d %s", code, b)
	}
	var vs []templateView
	if err := json.Unmarshal(b, &vs); err != nil {
		e.t.Fatalf("decode %s: %v", b, err)
	}
	out := map[string]templateView{}
	for _, v := range vs {
		out[v.Key] = v
	}
	return out
}

func (e templateEnv) put(c *http.Client, key string, tid int64, enabled bool) (int, templateView, []byte) {
	e.t.Helper()
	code, b := e.do(c, "PUT", "/api/v1/rules/templates/"+key, map[string]any{"tenant_id": tid, "enabled": enabled})
	var v templateView
	if code == 200 {
		if err := json.Unmarshal(b, &v); err != nil {
			e.t.Fatalf("decode %s: %v", b, err)
		}
	}
	return code, v, b
}

func (e templateEnv) rules(tid int64) []store.Rule {
	e.t.Helper()
	rs, err := e.st.Rules.List(context.Background(), store.Scope{TenantIDs: []int64{tid}})
	if err != nil {
		e.t.Fatal(err)
	}
	return rs
}

func TestRuleTemplatesListOnlyWithData(t *testing.T) {
	e := newTemplateEnv(t)
	got := e.templates(e.ta, e.tA.ID)
	if len(got) != 2 {
		t.Fatalf("want t.optical.weak and t.optical.loss, got %+v", got)
	}
	for _, k := range []string{"t.optical.weak", "t.optical.loss"} {
		v, ok := got[k]
		if !ok || v.Enabled || v.RuleID != 0 || v.Poller != "t.optical" || v.PollerName == "" {
			t.Errorf("%s: %+v (present %v)", k, v, ok)
		}
	}
	if w := got["t.optical.weak"]; w.Severity != "warning" || w.Params.Threshold != -25 || w.Params.ForSeconds != 300 {
		t.Errorf("weak view: %+v", w)
	}
}

func TestRuleTemplateEnableCreatesRule(t *testing.T) {
	e := newTemplateEnv(t)
	code, v, b := e.put(e.ta, "t.optical.weak", e.tA.ID, true)
	if code != 200 || v.RuleID == 0 || !v.Enabled {
		t.Fatalf("enable: %d %s", code, b)
	}
	rs := e.rules(e.tA.ID)
	if len(rs) != 1 {
		t.Fatalf("want one rule, got %+v", rs)
	}
	r := rs[0]
	want := store.RuleParams{Poller: "t.optical", Field: "rx_dbm", Op: "<", Threshold: -25, ForSeconds: 300}
	if r.ID != v.RuleID || r.Template != "t.optical.weak" || r.Kind != "poller_value" || r.Severity != "warning" ||
		r.Name != "Sinyal SFP lemah" || !r.Enabled || fmt.Sprint(r.Params) != fmt.Sprint(want) {
		t.Fatalf("rule: %+v", r)
	}
	code, v2, b := e.put(e.ta, "t.optical.weak", e.tA.ID, false)
	if code != 200 || v2.RuleID != v.RuleID || v2.Enabled {
		t.Fatalf("disable: %d %s", code, b)
	}
	if rs := e.rules(e.tA.ID); len(rs) != 1 || rs[0].Enabled {
		t.Fatalf("after disable: %+v", rs)
	}
	if got := e.templates(e.ta, e.tA.ID)["t.optical.weak"]; got.RuleID != v.RuleID || got.Enabled {
		t.Fatalf("listed after disable: %+v", got)
	}
}

func TestRuleTemplateDeleteResets(t *testing.T) {
	e := newTemplateEnv(t)
	_, v, _ := e.put(e.ta, "t.optical.weak", e.tA.ID, true)
	if code, b := e.do(e.ta, "DELETE", fmt.Sprintf("/api/v1/rules/%d", v.RuleID), nil); code != 200 {
		t.Fatalf("delete: %d %s", code, b)
	}
	got, ok := e.templates(e.ta, e.tA.ID)["t.optical.weak"]
	if !ok || got.RuleID != 0 || got.Enabled {
		t.Fatalf("after delete: %+v (present %v)", got, ok)
	}
}

func TestRuleTemplateViewerForbidden(t *testing.T) {
	e := newTemplateEnv(t)
	if code, _, b := e.put(e.tv, "t.optical.weak", e.tA.ID, true); code != 403 {
		t.Fatalf("viewer: %d %s", code, b)
	}
	if rs := e.rules(e.tA.ID); len(rs) != 0 {
		t.Fatalf("viewer created %+v", rs)
	}
	// Viewers can still read the list.
	if got := e.templates(e.tv, e.tA.ID); len(got) != 2 {
		t.Fatalf("viewer list: %+v", got)
	}
}

func TestRuleTemplateUnassignedPoller(t *testing.T) {
	e := newTemplateEnv(t)
	if code, _, b := e.put(e.ta, "t.fw.down", e.tA.ID, true); code != 400 {
		t.Fatalf("unassigned poller: %d %s", code, b)
	}
	if rs := e.rules(e.tA.ID); len(rs) != 0 {
		t.Fatalf("created %+v", rs)
	}
}

func TestRuleTemplateOtherTenant(t *testing.T) {
	e := newTemplateEnv(t)
	// tenantFor answers 404 for a tenant outside the caller's scope, as on
	// every other create endpoint.
	if code, _, b := e.put(e.ta, "t.optical.weak", e.tB.ID, true); code != 404 {
		t.Fatalf("PUT other tenant: %d %s", code, b)
	}
	if code, b := e.do(e.ta, "GET", fmt.Sprintf("/api/v1/rules/templates?tenant=%d", e.tB.ID), nil); code != 404 {
		t.Fatalf("GET other tenant: %d %s", code, b)
	}
	if rs := e.rules(e.tB.ID); len(rs) != 0 {
		t.Fatalf("created %+v", rs)
	}
}

func TestRuleTemplateUnknownKey(t *testing.T) {
	e := newTemplateEnv(t)
	if code, _, b := e.put(e.ta, "nope.x", e.tA.ID, true); code != 404 {
		t.Fatalf("unknown key: %d %s", code, b)
	}
}

func TestRuleTemplateDisableWithoutRule(t *testing.T) {
	e := newTemplateEnv(t)
	code, v, b := e.put(e.ta, "t.optical.loss", e.tA.ID, false)
	if code != 200 || v.Enabled || v.RuleID != 0 || v.Key != "t.optical.loss" {
		t.Fatalf("disable without rule: %d %s", code, b)
	}
	if rs := e.rules(e.tA.ID); len(rs) != 0 {
		t.Fatalf("created %+v", rs)
	}
}

func TestCreateRuleIgnoresTemplate(t *testing.T) {
	e := newTemplateEnv(t)
	body := pollerRuleFor(e.tA.ID, "t.optical")
	body["template"] = "t.optical.weak"
	if code, b := e.do(e.ta, "POST", "/api/v1/rules", body); code != 201 {
		t.Fatalf("create: %d %s", code, b)
	}
	if rs := e.rules(e.tA.ID); len(rs) != 1 || rs[0].Template != "" {
		t.Fatalf("a plain rule took a template key: %+v", rs)
	}
	if got := e.templates(e.ta, e.tA.ID)["t.optical.weak"]; got.RuleID != 0 {
		t.Fatalf("template claims the plain rule: %+v", got)
	}
}

// A GNC-made poller holding a pack key (Sync skipped the pack entry) does
// not get the pack's templates: its fields may mean something else.
func TestRuleTemplateIgnoresCustomPoller(t *testing.T) {
	e := newTemplateEnv(t)
	code, b := e.do(e.adm, "POST", "/api/v1/pollers", pollerBody("t.custom", map[string]any{"device_ids": []int64{e.dA.ID}}))
	if code != 201 {
		t.Fatalf("create t.custom: %d %s", code, b)
	}
	rows := []store.PollerRow{{Index: "1", Values: map[string]any{"name": "sfp1", "rx_dbm": -7.4, "status": "up"}}}
	if err := e.st.Pollers.ReplaceRows(context.Background(), e.tA.ID, e.dA.ID, decodeID(t, b), rows, time.Now()); err != nil {
		t.Fatal(err)
	}
	e.s.Templates = append(e.s.Templates, pollerpack.Template{Key: "t.custom.down", Name: "Status down", Poller: "t.custom",
		PollerName: "Optik t.custom", Severity: "critical", Params: store.RuleParams{Poller: "t.custom", Field: "status", Op: "==", Value: "down"}})
	if got := e.templates(e.ta, e.tA.ID); len(got) != 2 {
		t.Fatalf("template offered on a GNC-made poller: %+v", got)
	}
	if code, _, b := e.put(e.ta, "t.custom.down", e.tA.ID, true); code != 400 {
		t.Fatalf("switch on: %d %s", code, b)
	}
	if rs := e.rules(e.tA.ID); len(rs) != 0 {
		t.Fatalf("created %+v", rs)
	}
}
