package api

import (
	"encoding/json"
	"fmt"
	"testing"

	"gncnms/internal/auth"
	"gncnms/internal/store"
)

// pollerRule is a poller_value rule body for tenant tid.
func pollerRule(tid int64, field, op string, threshold float64, value string) map[string]any {
	params := map[string]any{"threshold": threshold, "for_seconds": 0, "poller": "demo.optical", "field": field, "op": op}
	if value != "" {
		params["value"] = value
	}
	return map[string]any{"tenant_id": tid, "name": "SFP", "kind": "poller_value", "severity": "warning", "enabled": true, "params": params, "scope": map[string]any{}}
}

func TestPollerRuleOnlyVisibleFieldsOfAvailablePollers(t *testing.T) {
	e := newEnv(t)
	dA := e.device(e.tA.ID, "10.1.0.1")
	dB := e.device(e.tB.ID, "10.2.0.1")
	_, adm := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	_, ta := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	if code, b := e.do(adm, "POST", "/api/v1/pollers", pollerBody("demo.optical", map[string]any{"device_ids": []int64{dA.ID}})); code != 201 {
		t.Fatalf("create poller: %d %s", code, b)
	}
	for _, c := range []struct {
		name  string
		body  map[string]any
		admin bool
		want  int
	}{
		{"hidden field", pollerRule(e.tA.ID, "rx", "<", -20000, ""), false, 400},
		{"text field without graph", pollerRule(e.tA.ID, "name", "==", 0, "sfp1"), false, 400},
		{"unknown field", pollerRule(e.tA.ID, "nope", "<", 1, ""), false, 400},
		{"poller not on this customer's devices", pollerRule(e.tB.ID, "rx_dbm", "<", -25, ""), true, 400},
		{"graph field", pollerRule(e.tA.ID, "rx_dbm", "<", -25, ""), false, 201},
		{"enum field", pollerRule(e.tA.ID, "status", "!=", 0, "up"), false, 201},
	} {
		c2 := ta
		if c.admin {
			c2 = adm
		}
		if code, b := e.do(c2, "POST", "/api/v1/rules", c.body); code != c.want {
			t.Errorf("%s: %d %s, want %d", c.name, code, b, c.want)
		}
	}
	_ = dB
}

func TestPollerRulePatchToNumberDropsTextValue(t *testing.T) {
	e := newEnv(t)
	dA := e.device(e.tA.ID, "10.1.0.1")
	_, adm := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	_, ta := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	if code, b := e.do(adm, "POST", "/api/v1/pollers", pollerBody("demo.optical", map[string]any{"device_ids": []int64{dA.ID}})); code != 201 {
		t.Fatalf("create poller: %d %s", code, b)
	}
	code, b := e.do(ta, "POST", "/api/v1/rules", pollerRule(e.tA.ID, "status", "!=", 0, "up"))
	if code != 201 {
		t.Fatalf("create rule: %d %s", code, b)
	}
	id := decodeID(t, b)
	// The form sends the whole rule; the numeric comparison has no value key.
	code, b = e.do(ta, "PATCH", fmt.Sprintf("/api/v1/rules/%d", id), pollerRule(e.tA.ID, "rx_dbm", "<", -25, ""))
	if code != 200 {
		t.Fatalf("patch: %d %s", code, b)
	}
	var r store.Rule
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	if r.Params.Value != "" || r.Params.Field != "rx_dbm" || r.Params.Op != "<" || r.Params.Threshold != -25 {
		t.Fatalf("stored params %+v", r.Params)
	}
}
