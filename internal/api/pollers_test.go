package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gncnms/internal/auth"
	"gncnms/internal/store"
)

func pollerBody(key string, scope map[string]any) map[string]any {
	return map[string]any{"key": key, "name": "Optik " + key, "kind": "table", "interval_seconds": 300,
		"definition": map[string]any{"table": ".1.3.6.1.4.1.14988.1.1.19.1.1", "label": "name", "graph": []string{"rx_dbm"}, "count": true,
			"fields": []map[string]any{
				{"name": "name", "oid": ".2", "type": "text", "mib": "MIKROTIK-MIB::mtxrOpticalName"},
				{"name": "rx", "oid": ".10", "type": "gauge", "hidden": true},
				{"name": "rx_dbm", "type": "gauge", "formula": "rx/1000", "unit": "dBm"},
				{"name": "status", "oid": ".3", "type": "enum", "enum": map[string]string{"1": "up", "2": "down"}},
			}},
		"scope": scope, "enabled": true}
}

func decodeID(t *testing.T, b []byte) int64 {
	t.Helper()
	var v struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(b, &v); err != nil || v.ID == 0 {
		t.Fatalf("no id in %s", b)
	}
	return v.ID
}

func TestPollerPermissions(t *testing.T) {
	e := newEnv(t)
	dA := e.device(e.tA.ID, "10.1.0.1")
	dB := e.device(e.tB.ID, "10.2.0.1")
	_, adm := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	_, noc := e.user("noc@gnc.example", auth.RoleNOC, nil, e.tA.ID)
	_, ta := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	_, tv := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)

	code, b := e.do(adm, "POST", "/api/v1/pollers", pollerBody("all.optical", map[string]any{"all": true}))
	if code != 201 {
		t.Fatalf("platform_admin all: %d %s", code, b)
	}
	allID := decodeID(t, b)
	for name, cl := range map[string]*http.Client{"tenant_admin": ta, "tenant_viewer": tv} {
		for _, rq := range []struct{ m, p string }{
			{"GET", "/api/v1/pollers"}, {"POST", "/api/v1/pollers"},
			{"PATCH", fmt.Sprintf("/api/v1/pollers/%d", allID)}, {"DELETE", fmt.Sprintf("/api/v1/pollers/%d", allID)},
			{"POST", fmt.Sprintf("/api/v1/pollers/%d/copy", allID)},
		} {
			if code, _ := e.do(cl, rq.m, rq.p, pollerBody("x", map[string]any{"device_ids": []int64{dA.ID}})); code != 403 {
				t.Fatalf("%s %s %s: %d, want 403", name, rq.m, rq.p, code)
			}
		}
	}
	if code, _ := e.do(noc, "POST", "/api/v1/pollers", pollerBody("noc.vendors", map[string]any{"vendors": []string{"MikroTik"}})); code != 403 {
		t.Fatalf("noc vendors: %d", code)
	}
	if code, _ := e.do(noc, "POST", "/api/v1/pollers", pollerBody("noc.os", map[string]any{"os": []string{"rgos"}})); code != 403 {
		t.Fatalf("noc os: %d", code)
	}
	code, b = e.do(noc, "POST", "/api/v1/pollers", pollerBody("noc.optical", map[string]any{"device_ids": []int64{dA.ID}}))
	if code != 201 {
		t.Fatalf("noc own device: %d %s", code, b)
	}
	nocID := decodeID(t, b)
	if code, _ := e.do(noc, "POST", "/api/v1/pollers", pollerBody("noc.other", map[string]any{"device_ids": []int64{dB.ID}})); code != 403 {
		t.Fatalf("noc other tenant device: %d", code)
	}
	// noc may not touch a cross-tenant poller, nor widen its own
	if code, _ := e.do(noc, "PATCH", fmt.Sprintf("/api/v1/pollers/%d", allID), map[string]any{"name": "ganti"}); code != 403 {
		t.Fatalf("noc patch cross-tenant: %d", code)
	}
	if code, _ := e.do(noc, "DELETE", fmt.Sprintf("/api/v1/pollers/%d", allID), nil); code != 403 {
		t.Fatalf("noc delete cross-tenant: %d", code)
	}
	if code, _ := e.do(noc, "PATCH", fmt.Sprintf("/api/v1/pollers/%d", nocID), map[string]any{"scope": map[string]any{"all": true}}); code != 403 {
		t.Fatalf("noc widen: %d", code)
	}
	if code, b := e.do(noc, "PATCH", fmt.Sprintf("/api/v1/pollers/%d", nocID), map[string]any{"name": "Optik cabang"}); code != 200 {
		t.Fatalf("noc rename own: %d %s", code, b)
	}
	if code, b := e.do(noc, "GET", "/api/v1/pollers", nil); code != 200 || !strings.Contains(string(b), `"assigned":1`) {
		t.Fatalf("noc list: %d %s", code, b)
	}
}

func TestPollerValidationErrors(t *testing.T) {
	e := newEnv(t)
	_, adm := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	body := pollerBody("bad.formula", map[string]any{"all": true})
	fields := body["definition"].(map[string]any)["fields"].([]map[string]any)
	fields[1] = map[string]any{"name": "rx_dbm", "type": "gauge", "formula": "rx/"}
	fields[2] = map[string]any{"name": "rx", "oid": ".10", "type": "gauge"}
	code, b := e.do(adm, "POST", "/api/v1/pollers", body)
	var v struct {
		Error  string            `json:"error"`
		Fields map[string]string `json:"fields"`
	}
	_ = json.Unmarshal(b, &v)
	if code != 400 || v.Error == "" || v.Fields["definition.fields[1].formula"] == "" {
		t.Fatalf("validation: %d %s", code, b)
	}
}

func builtinPoller(t *testing.T, e *env, key string) store.Poller {
	t.Helper()
	p, err := e.st.Pollers.Create(context.Background(), store.Poller{Key: key, Name: "Bawaan " + key, Kind: "scalar",
		IntervalSeconds: 60, Enabled: true, Builtin: true, PackVersion: 1, Scope: store.PollerScope{All: true},
		Definition: store.PollerDefinition{Fields: []store.PollerField{{Name: "leases", OID: ".1.3.6.1.4.1.14988.1.1.6.1.0", Type: "gauge"}}, Graph: []string{"leases"}}})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestBuiltinPollerPatch(t *testing.T) {
	e := newEnv(t)
	d := e.device(e.tA.ID, "10.1.0.1")
	_, adm := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	p := builtinPoller(t, e, "mikrotik.dhcp_leases")
	ctx := context.Background()
	if err := e.st.Pollers.ReplaceRows(ctx, e.tA.ID, d.ID, p.ID, []store.PollerRow{{Index: "0", Values: map[string]any{"leases": 17.0}}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if code, _ := e.do(adm, "PATCH", fmt.Sprintf("/api/v1/pollers/%d", p.ID), map[string]any{"name": "Lease"}); code != 409 {
		t.Fatalf("rename builtin: %d", code)
	}
	if code, _ := e.do(adm, "PATCH", fmt.Sprintf("/api/v1/pollers/%d", p.ID), map[string]any{"interval_seconds": 120, "enabled": false}); code != 409 {
		t.Fatalf("interval with enabled on builtin: %d", code)
	}
	// echoing the stored row back with only enabled changed is fine
	cur, _ := json.Marshal(p)
	var echo map[string]any
	_ = json.Unmarshal(cur, &echo)
	echo["enabled"] = false
	code, b := e.do(adm, "PATCH", fmt.Sprintf("/api/v1/pollers/%d", p.ID), echo)
	if code != 200 || !strings.Contains(string(b), `"enabled":false`) {
		t.Fatalf("disable builtin: %d %s", code, b)
	}
	snap, err := e.st.Pollers.DeviceSnapshot(ctx, store.Scope{All: true}, d.ID)
	if err != nil || len(snap) != 0 {
		t.Fatalf("rows survive disable: %+v %v", snap, err)
	}
	if code, _ := e.do(adm, "DELETE", fmt.Sprintf("/api/v1/pollers/%d", p.ID), nil); code != 409 {
		t.Fatalf("delete builtin: %d", code)
	}
}

func TestPollerCopy(t *testing.T) {
	e := newEnv(t)
	_, adm := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	p := builtinPoller(t, e, "k")
	var got []store.Poller
	for i := 0; i < 2; i++ {
		code, b := e.do(adm, "POST", fmt.Sprintf("/api/v1/pollers/%d/copy", p.ID), nil)
		if code != 201 {
			t.Fatalf("copy %d: %d %s", i, code, b)
		}
		var c store.Poller
		_ = json.Unmarshal(b, &c)
		got = append(got, c)
	}
	if got[0].Key != "k-salinan" || got[1].Key != "k-salinan-2" {
		t.Fatalf("keys %q %q", got[0].Key, got[1].Key)
	}
	c := got[0]
	if c.Name != "Bawaan k (salinan)" || c.Builtin || c.Enabled || c.PackVersion != 0 || len(c.Definition.Fields) != 1 || !c.Scope.All {
		t.Fatalf("copy %+v", c)
	}
}

func TestTenantSeesNoDefinition(t *testing.T) {
	e := newEnv(t)
	d := e.device(e.tA.ID, "10.1.0.1")
	_, adm := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	_, tv := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	code, b := e.do(adm, "POST", "/api/v1/pollers", pollerBody("demo.optical", map[string]any{"device_ids": []int64{d.ID}}))
	if code != 201 {
		t.Fatalf("create: %d %s", code, b)
	}
	id := decodeID(t, b)
	ctx := context.Background()
	rows := []store.PollerRow{{Index: "1", Values: map[string]any{"name": "sfp1", "rx": -7400.0, "rx_dbm": -7.4, "status": "up"}}}
	if err := e.st.Pollers.ReplaceRows(ctx, e.tA.ID, d.ID, id, rows, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := e.st.Pollers.SaveState(ctx, store.PollerState{DeviceID: d.ID, PollerID: id, LastRunAt: time.Now(), LastError: "timeout 10.1.0.1", Rows: 1}); err != nil {
		t.Fatal(err)
	}
	var keys func(v any, out map[string]bool)
	keys = func(v any, out map[string]bool) {
		switch x := v.(type) {
		case map[string]any:
			for k, vv := range x {
				out[k] = true
				keys(vv, out)
			}
		case []any:
			for _, vv := range x {
				keys(vv, out)
			}
		}
	}
	for _, path := range []string{"pollers", "poller-rows"} {
		code, b := e.do(tv, "GET", fmt.Sprintf("/api/v1/devices/%d/%s", d.ID, path), nil)
		if code != 200 {
			t.Fatalf("%s: %d %s", path, code, b)
		}
		var v any
		_ = json.Unmarshal(b, &v)
		seen := map[string]bool{}
		keys(v, seen)
		for _, k := range []string{"oid", "mib", "definition", "table", "formula", "scope"} {
			if seen[k] {
				t.Fatalf("%s leaks %q: %s", path, k, b)
			}
		}
		if !strings.Contains(string(b), "Optik demo.optical") {
			t.Fatalf("%s missing poller: %s", path, b)
		}
		if strings.Contains(string(b), `"rx"`) {
			t.Fatalf("%s shows a hidden field: %s", path, b)
		}
	}
	_, b = e.do(tv, "GET", fmt.Sprintf("/api/v1/devices/%d/pollers", d.ID), nil)
	if !strings.Contains(string(b), `"enum_labels":["up","down"]`) || !strings.Contains(string(b), `"graph":true`) || !strings.Contains(string(b), `"count":true`) {
		t.Fatalf("device pollers: %s", b)
	}
	_, b = e.do(tv, "GET", fmt.Sprintf("/api/v1/devices/%d/poller-rows", d.ID), nil)
	if !strings.Contains(string(b), `"error":""`) || strings.Contains(string(b), "timeout") || !strings.Contains(string(b), `"sfp1"`) {
		t.Fatalf("tenant poller-rows: %s", b)
	}
	_, b = e.do(adm, "GET", fmt.Sprintf("/api/v1/devices/%d/poller-rows", d.ID), nil)
	if !strings.Contains(string(b), `"error":"timeout 10.1.0.1"`) {
		t.Fatalf("staff poller-rows: %s", b)
	}
	code, b = e.do(tv, "GET", fmt.Sprintf("/api/v1/pollers/available?tenant=%d", e.tA.ID), nil)
	if code != 200 || !strings.Contains(string(b), `"key":"demo.optical"`) || strings.Contains(string(b), "definition") {
		t.Fatalf("available: %d %s", code, b)
	}
	if code, b := e.do(tv, "GET", fmt.Sprintf("/api/v1/pollers/available?tenant=%d", e.tB.ID), nil); code != 200 || strings.Contains(string(b), "demo.optical") {
		t.Fatalf("available other tenant: %d %s", code, b)
	}
}

func TestPollerAudit(t *testing.T) {
	e := newEnv(t)
	_, adm := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	_, b := e.do(adm, "POST", "/api/v1/pollers", pollerBody("a.b", map[string]any{"all": true}))
	id := decodeID(t, b)
	e.do(adm, "PATCH", fmt.Sprintf("/api/v1/pollers/%d", id), map[string]any{"name": "Baru"})
	_, b = e.do(adm, "POST", fmt.Sprintf("/api/v1/pollers/%d/copy", id), nil)
	cp := decodeID(t, b)
	e.do(adm, "DELETE", fmt.Sprintf("/api/v1/pollers/%d", cp), nil)
	as, err := e.st.Audit.List(context.Background(), store.Scope{All: true}, 50)
	if err != nil {
		t.Fatal(err)
	}
	n := map[string]int{}
	for _, a := range as {
		n[a.Action]++
	}
	for _, act := range []string{"poller.create", "poller.update", "poller.copy", "poller.delete"} {
		if n[act] != 1 {
			t.Fatalf("audit %s = %d (%v)", act, n[act], n)
		}
	}
}

func TestPollersChangedHook(t *testing.T) {
	e := newEnv(t)
	var calls atomic.Int32
	e.s.PollersChanged = func() { calls.Add(1) }
	_, adm := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	_, b := e.do(adm, "POST", "/api/v1/pollers", pollerBody("a.b", map[string]any{"all": true}))
	id := decodeID(t, b)
	e.do(adm, "PATCH", fmt.Sprintf("/api/v1/pollers/%d", id), map[string]any{"name": "Baru"})
	_, b = e.do(adm, "POST", fmt.Sprintf("/api/v1/pollers/%d/copy", id), nil)
	e.do(adm, "DELETE", fmt.Sprintf("/api/v1/pollers/%d", decodeID(t, b)), nil)
	if calls.Load() != 4 {
		t.Fatalf("PollersChanged calls = %d, want 4", calls.Load())
	}
}

// The list says which pollers the caller may change, by the same rule the
// PATCH and DELETE handlers apply, so the page can hide buttons that would
// only answer 403.
func TestPollerListEditableFollowsScope(t *testing.T) {
	e := newEnv(t)
	dA := e.device(e.tA.ID, "10.1.0.1")
	dB := e.device(e.tB.ID, "10.2.0.1")
	_, adm := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	_, noc := e.user("noc@gnc.example", auth.RoleNOC, nil, e.tA.ID)
	ids := map[string]int64{}
	for key, c := range map[string]struct {
		cl    *http.Client
		scope map[string]any
	}{
		"all.optical":   {adm, map[string]any{"all": true}},
		"other.optical": {adm, map[string]any{"device_ids": []int64{dB.ID}}},
		"noc.optical":   {noc, map[string]any{"device_ids": []int64{dA.ID}}},
	} {
		code, b := e.do(c.cl, "POST", "/api/v1/pollers", pollerBody(key, c.scope))
		if code != 201 {
			t.Fatalf("create %s: %d %s", key, code, b)
		}
		ids[key] = decodeID(t, b)
	}
	builtinPoller(t, e, "mikrotik.dhcp_leases")
	list := func(cl *http.Client) map[string]bool {
		code, b := e.do(cl, "GET", "/api/v1/pollers", nil)
		var vs []struct {
			Key      string `json:"key"`
			Editable *bool  `json:"editable"`
		}
		if err := json.Unmarshal(b, &vs); code != 200 || err != nil {
			t.Fatalf("list: %d %s", code, b)
		}
		out := map[string]bool{}
		for _, v := range vs {
			if v.Editable == nil {
				t.Fatalf("%s has no editable flag: %s", v.Key, b)
			}
			out[v.Key] = *v.Editable
		}
		return out
	}
	want := map[string]bool{"all.optical": false, "other.optical": false, "noc.optical": true, "mikrotik.dhcp_leases": false}
	got := list(noc)
	for key, w := range want {
		if got[key] != w {
			t.Fatalf("noc editable %s = %v, want %v (all: %v)", key, got[key], w, got)
		}
	}
	for key, id := range ids {
		code, _ := e.do(noc, "PATCH", fmt.Sprintf("/api/v1/pollers/%d", id), map[string]any{"name": "Optik ganti"})
		if (code == 200) != want[key] {
			t.Fatalf("noc PATCH %s answered %d but list says editable=%v", key, code, want[key])
		}
	}
	for key, ed := range list(adm) {
		if !ed {
			t.Fatalf("platform_admin sees %s as not editable", key)
		}
	}
}
