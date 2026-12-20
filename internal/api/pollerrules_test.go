package api

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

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

func TestPollerRowsOnlyForAssignedPollers(t *testing.T) {
	e := newEnv(t)
	d := e.device(e.tA.ID, "10.1.0.1")
	other := e.device(e.tA.ID, "10.1.0.2")
	_, adm := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	_, tv := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	code, b := e.do(adm, "POST", "/api/v1/pollers", pollerBody("demo.optical", map[string]any{"device_ids": []int64{d.ID}}))
	if code != 201 {
		t.Fatalf("create: %d %s", code, b)
	}
	id := decodeID(t, b)
	rows := []store.PollerRow{{Index: "1", Values: map[string]any{"name": "sfp1", "rx_dbm": -7.4, "status": "up"}}}
	if err := e.st.Pollers.ReplaceRows(context.Background(), e.tA.ID, d.ID, id, rows, time.Now()); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/v1/devices/%d/poller-rows", d.ID)
	if _, b := e.do(tv, "GET", path, nil); !strings.Contains(string(b), `"sfp1"`) {
		t.Fatalf("assigned: %s", b)
	}
	if code, b := e.do(adm, "PATCH", fmt.Sprintf("/api/v1/pollers/%d", id), map[string]any{"scope": map[string]any{"device_ids": []int64{other.ID}}}); code != 200 {
		t.Fatalf("reassign: %d %s", code, b)
	}
	if _, b := e.do(tv, "GET", path, nil); string(b) != "[]\n" && string(b) != "[]" {
		t.Fatalf("unassigned poller still shows its table: %s", b)
	}
}

func TestPollerKeyRenameRefusedWhileInUse(t *testing.T) {
	e := newEnv(t)
	d := e.device(e.tA.ID, "10.1.0.1")
	_, adm := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	create := func(key string) int64 {
		code, b := e.do(adm, "POST", "/api/v1/pollers", pollerBody(key, map[string]any{"device_ids": []int64{d.ID}}))
		if code != 201 {
			t.Fatalf("create %s: %d %s", key, code, b)
		}
		return decodeID(t, b)
	}
	rename := func(id int64, key string) (int, string) {
		code, b := e.do(adm, "PATCH", fmt.Sprintf("/api/v1/pollers/%d", id), map[string]any{"key": key})
		return code, string(b)
	}
	fresh := create("demo.fresh")
	if code, b := rename(fresh, "demo.fresh2"); code != 200 {
		t.Fatalf("a poller nothing uses yet can be renamed: %d %s", code, b)
	}
	ruled := create("demo.optical")
	if code, b := e.do(adm, "POST", "/api/v1/rules", pollerRule(e.tA.ID, "rx_dbm", "<", -25, "")); code != 201 {
		t.Fatalf("rule: %d %s", code, b)
	}
	if code, b := rename(ruled, "demo.optik"); code != 409 || !strings.Contains(b, `"fields":{"key"`) {
		t.Fatalf("rename with a rule: %d %s", code, b)
	}
	ran := create("demo.ran")
	if err := e.st.Pollers.SaveState(context.Background(), store.PollerState{DeviceID: d.ID, PollerID: ran, LastRunAt: time.Now(), Rows: 1}); err != nil {
		t.Fatal(err)
	}
	if code, b := rename(ran, "demo.ran2"); code != 409 {
		t.Fatalf("rename after a run: %d %s", code, b)
	}
	if code, b := e.do(adm, "PATCH", fmt.Sprintf("/api/v1/pollers/%d", ran), map[string]any{"key": "demo.ran", "name": "Baru"}); code != 200 {
		t.Fatalf("same key with other changes: %d %s", code, b)
	}
}
