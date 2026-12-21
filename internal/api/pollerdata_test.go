package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"gncnms/internal/auth"
	"gncnms/internal/store"
)

// twoPollersOneWithRows creates demo.optical and demo.other on device d;
// only demo.optical has stored rows.
func twoPollersOneWithRows(t *testing.T, e *env, adm *http.Client, d store.Device) {
	t.Helper()
	var ids []int64
	for _, key := range []string{"demo.optical", "demo.other"} {
		code, b := e.do(adm, "POST", "/api/v1/pollers", pollerBody(key, map[string]any{"device_ids": []int64{d.ID}}))
		if code != 201 {
			t.Fatalf("create %s: %d %s", key, code, b)
		}
		ids = append(ids, decodeID(t, b))
	}
	rows := []store.PollerRow{{Index: "1", Values: map[string]any{"name": "sfp1", "rx_dbm": -7.4, "status": "up"}}}
	if err := e.st.Pollers.ReplaceRows(context.Background(), d.TenantID, d.ID, ids[0], rows, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func TestDevicePollersOnlyWithRows(t *testing.T) {
	e := newEnv(t)
	d := e.device(e.tA.ID, "10.1.0.1")
	_, adm := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	_, tv := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	twoPollersOneWithRows(t, e, adm, d)
	code, b := e.do(tv, "GET", fmt.Sprintf("/api/v1/devices/%d/pollers", d.ID), nil)
	if code != 200 || !strings.Contains(string(b), `"key":"demo.optical"`) || strings.Contains(string(b), "demo.other") {
		t.Fatalf("device pollers: %d %s", code, b)
	}
}

func TestAvailablePollersOnlyWithRows(t *testing.T) {
	e := newEnv(t)
	d := e.device(e.tA.ID, "10.1.0.1")
	_, adm := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	_, ta := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	twoPollersOneWithRows(t, e, adm, d)
	code, b := e.do(ta, "GET", fmt.Sprintf("/api/v1/pollers/available?tenant=%d", e.tA.ID), nil)
	if code != 200 || !strings.Contains(string(b), `"key":"demo.optical"`) || strings.Contains(string(b), "demo.other") {
		t.Fatalf("available: %d %s", code, b)
	}
	// A rule on the poller without data is still accepted: it runs there.
	if code, b := e.do(ta, "POST", "/api/v1/rules", pollerRuleFor(e.tA.ID, "demo.other")); code != 201 {
		t.Fatalf("rule on assigned poller without rows: %d %s", code, b)
	}
}

func TestDevicePollerRowsHidesEmpty(t *testing.T) {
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
	if err := e.st.Pollers.ReplaceRows(ctx, e.tA.ID, d.ID, id, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := e.st.Pollers.SaveState(ctx, store.PollerState{DeviceID: d.ID, PollerID: id, LastRunAt: time.Now(), LastError: "timeout 10.1.0.1"}); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/v1/devices/%d/poller-rows", d.ID)
	if _, b := e.do(tv, "GET", path, nil); strings.Contains(string(b), "demo.optical") {
		t.Fatalf("viewer sees an empty poller: %s", b)
	}
	if _, b := e.do(adm, "GET", path, nil); !strings.Contains(string(b), `"error":"timeout 10.1.0.1"`) {
		t.Fatalf("staff misses the failing poller: %s", b)
	}
}

func pollerRuleFor(tid int64, poller string) map[string]any {
	r := pollerRule(tid, "rx_dbm", "<", -25, "")
	r["params"].(map[string]any)["poller"] = poller
	return r
}

// A poller whose table emptied after storing rows stays on the device page
// (graphs and Tabel) and in the rule form.
func TestEmptiedTableStaysListed(t *testing.T) {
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
	for _, rows := range [][]store.PollerRow{{{Index: "1", Values: map[string]any{"name": "sfp1", "rx_dbm": -7.4, "status": "up"}}}, nil} {
		at := time.Now()
		if err := e.st.Pollers.ReplaceRows(ctx, e.tA.ID, d.ID, id, rows, at); err != nil {
			t.Fatal(err)
		}
		if err := e.st.Pollers.SaveState(ctx, store.PollerState{DeviceID: d.ID, PollerID: id, LastRunAt: at, LastOKAt: &at, Rows: len(rows)}); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{
		fmt.Sprintf("/api/v1/devices/%d/pollers", d.ID),
		fmt.Sprintf("/api/v1/devices/%d/poller-rows", d.ID),
		fmt.Sprintf("/api/v1/pollers/available?tenant=%d", e.tA.ID),
	} {
		if code, b := e.do(tv, "GET", path, nil); code != 200 || !strings.Contains(string(b), `"key":"demo.optical"`) {
			t.Errorf("%s: %d %s", path, code, b)
		}
	}
}
