package store_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"gncnms/internal/store"
)

func samplePoller(key string) store.Poller {
	return store.Poller{
		Key: key, Name: "Optik SFP", Kind: "table", IntervalSeconds: 300, Enabled: true,
		Definition: store.PollerDefinition{
			Table: ".1.3.6.1.4.1.14988.1.1.19.1.1",
			Fields: []store.PollerField{
				{Name: "name", OID: ".2", Type: "text", MIB: "mtxrOpticalName"},
				{Name: "rx", OID: ".10", Type: "gauge", Hidden: true},
				{Name: "status", OID: ".3", Type: "enum", Enum: map[string]string{"1": "up", "2": "down"}},
				{Name: "rx_dbm", Formula: "rx/1000", Type: "gauge", Unit: "dBm"},
			},
			Label: "name", Graph: []string{"rx_dbm"}, Count: true, MaxRows: 2000,
		},
		Scope: store.PollerScope{Vendors: []string{"MikroTik"}, Models: []string{"CCR2004*"}, DeviceIDs: []int64{4}},
	}
}

func TestPollerCRUD(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	in := samplePoller("mikrotik.optical")
	p, err := s.Pollers.Create(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Pollers.Get(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Definition, in.Definition) {
		t.Errorf("definition round-trip:\n got %+v\nwant %+v", got.Definition, in.Definition)
	}
	if !reflect.DeepEqual(got.Scope, in.Scope) {
		t.Errorf("scope round-trip:\n got %+v\nwant %+v", got.Scope, in.Scope)
	}
	if got.Key != in.Key || got.Name != in.Name || got.Kind != "table" || got.IntervalSeconds != 300 || !got.Enabled || got.Builtin {
		t.Errorf("columns: %+v", got)
	}
	if _, err := s.Pollers.Create(ctx, samplePoller("mikrotik.optical")); !errors.Is(err, store.ErrConflict) {
		t.Errorf("duplicate key: err=%v, want ErrConflict", err)
	}
	bad := samplePoller("other")
	bad.Kind = "list"
	if _, err := s.Pollers.Create(ctx, bad); !errors.Is(err, store.ErrInvalid) {
		t.Errorf("bad kind: err=%v, want ErrInvalid", err)
	}
	p.Name = "Optik SFP baru"
	p.IntervalSeconds = 120
	up, err := s.Pollers.Update(ctx, p)
	if err != nil || up.Name != "Optik SFP baru" || up.IntervalSeconds != 120 {
		t.Fatalf("update: %+v %v", up, err)
	}
	list, err := s.Pollers.List(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %v %v", list, err)
	}
	if err := s.Pollers.Delete(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pollers.Get(ctx, p.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("get after delete: err=%v", err)
	}
	if err := s.Pollers.Delete(ctx, p.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("delete twice: err=%v", err)
	}
}

func TestBuiltinPollerImmutable(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	in := samplePoller("mikrotik.optical")
	in.Builtin, in.PackVersion = true, 1
	p, err := s.Pollers.Create(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	p.Name = "diubah"
	if _, err := s.Pollers.Update(ctx, p); !errors.Is(err, store.ErrInvalid) {
		t.Errorf("update builtin: err=%v, want ErrInvalid", err)
	}
	if err := s.Pollers.Delete(ctx, p.ID); !errors.Is(err, store.ErrInvalid) {
		t.Errorf("delete builtin: err=%v, want ErrInvalid", err)
	}
	off, err := s.Pollers.SetEnabled(ctx, p.ID, false)
	if err != nil || off.Enabled {
		t.Fatalf("disable builtin: %+v %v", off, err)
	}
	enabled, err := s.Pollers.Enabled(ctx)
	if err != nil || len(enabled) != 0 {
		t.Errorf("enabled list after disable: %v %v", enabled, err)
	}
}

func pollerDevice(t *testing.T, s *store.Store) (store.Tenant, store.Tenant, store.Device, store.Poller) {
	t.Helper()
	ctx := context.Background()
	a, b := twoTenants(t, s)
	d, err := s.Devices.Create(ctx, only(a.ID), store.Device{TenantID: a.ID, Hostname: "rb-a", IP: "10.0.0.1"}, store.WriteOpts{})
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Pollers.Create(ctx, samplePoller("mikrotik.optical"))
	if err != nil {
		t.Fatal(err)
	}
	return a, b, d, p
}

func rowsOf(idx ...string) []store.PollerRow {
	out := make([]store.PollerRow, 0, len(idx))
	for _, i := range idx {
		out = append(out, store.PollerRow{Index: i, Values: map[string]any{"name": "sfp" + i, "rx_dbm": -7.5}})
	}
	return out
}

func snapshotIdx(t *testing.T, s *store.Store, sc store.Scope, deviceID int64) []string {
	t.Helper()
	snaps, err := s.Pollers.DeviceSnapshot(context.Background(), sc, deviceID)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, sn := range snaps {
		for _, r := range sn.Rows {
			out = append(out, r.Index)
		}
	}
	return out
}

func TestReplaceRows(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, _, d, p := pollerDevice(t, s)
	at := time.Now()
	if err := s.Pollers.ReplaceRows(ctx, a.ID, d.ID, p.ID, rowsOf("1", "2", "3"), at); err != nil {
		t.Fatal(err)
	}
	if err := s.Pollers.ReplaceRows(ctx, a.ID, d.ID, p.ID, rowsOf("4", "2"), at); err != nil {
		t.Fatal(err)
	}
	if got := snapshotIdx(t, s, only(a.ID), d.ID); strings.Join(got, ",") != "2,4" {
		t.Fatalf("indexes = %v, want [2 4]", got)
	}
	if err := s.Pollers.ReplaceRows(ctx, a.ID, d.ID, p.ID, rowsOf("10", "9"), at); err != nil {
		t.Fatal(err)
	}
	if got := snapshotIdx(t, s, only(a.ID), d.ID); strings.Join(got, ",") != "9,10" {
		t.Fatalf("indexes = %v, want OID order [9 10]", got)
	}
	snaps, _ := s.Pollers.DeviceSnapshot(ctx, only(a.ID), d.ID)
	if v := snaps[0].Rows[0].Values["name"]; v != "sfp9" {
		t.Errorf("row values = %v", snaps[0].Rows[0].Values)
	}
	if err := s.Devices.Delete(ctx, only(a.ID), d.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Pollers.ReplaceRows(ctx, a.ID, d.ID, p.ID, rowsOf("1"), at); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("deleted device: err=%v, want ErrNotFound", err)
	}
	if err := s.Pollers.SaveState(ctx, store.PollerState{DeviceID: d.ID, PollerID: p.ID, LastRunAt: at}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("state for deleted device: err=%v, want ErrNotFound", err)
	}
}

func TestSetEnabledFalseClearsRows(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, _, d, p := pollerDevice(t, s)
	at := time.Now()
	if err := s.Pollers.ReplaceRows(ctx, a.ID, d.ID, p.ID, rowsOf("1", "2"), at); err != nil {
		t.Fatal(err)
	}
	if err := s.Pollers.SaveState(ctx, store.PollerState{DeviceID: d.ID, PollerID: p.ID, LastRunAt: at, LastOKAt: &at, Rows: 2, DurationMs: 40}); err != nil {
		t.Fatal(err)
	}
	snaps, err := s.Pollers.DeviceSnapshot(ctx, only(a.ID), d.ID)
	if err != nil || len(snaps) != 1 || snaps[0].State == nil || snaps[0].State.Rows != 2 || len(snaps[0].Rows) != 2 {
		t.Fatalf("snapshot before disable: %+v %v", snaps, err)
	}
	states, err := s.Pollers.States(ctx, p.ID)
	if err != nil || len(states) != 1 || states[0].LastOKAt == nil {
		t.Fatalf("states: %+v %v", states, err)
	}
	if _, err := s.Pollers.SetEnabled(ctx, p.ID, false); err != nil {
		t.Fatal(err)
	}
	snaps, err = s.Pollers.DeviceSnapshot(ctx, only(a.ID), d.ID)
	if err != nil || len(snaps) != 0 {
		t.Fatalf("snapshot after disable: %+v %v", snaps, err)
	}
	if states, _ := s.Pollers.States(ctx, p.ID); len(states) != 0 {
		t.Errorf("state survived disable: %+v", states)
	}
	// a run that finishes after the poller was disabled must not bring rows back
	if err := s.Pollers.ReplaceRows(ctx, a.ID, d.ID, p.ID, rowsOf("1"), at); err != nil {
		t.Fatal(err)
	}
	if got := snapshotIdx(t, s, only(a.ID), d.ID); len(got) != 0 {
		t.Errorf("rows written for disabled poller: %v", got)
	}
}

func TestDeviceSnapshotScope(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, b, d, p := pollerDevice(t, s)
	if err := s.Pollers.ReplaceRows(ctx, a.ID, d.ID, p.ID, rowsOf("1"), time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pollers.DeviceSnapshot(ctx, only(b.ID), d.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("foreign tenant snapshot: err=%v, want ErrNotFound", err)
	}
}

func TestMibs(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	src := "FOO-MIB DEFINITIONS ::= BEGIN\nEND\n"
	m, err := s.Mibs.Add(ctx, store.Mib{Module: "FOO-MIB", Filename: "foo.mib", Source: src})
	if err != nil {
		t.Fatal(err)
	}
	if m.ID == 0 || m.Size != len(src) || m.Module != "FOO-MIB" {
		t.Errorf("added: %+v", m)
	}
	if _, err := s.Mibs.Add(ctx, store.Mib{Module: "FOO-MIB", Filename: "again.mib", Source: src}); !errors.Is(err, store.ErrConflict) {
		t.Errorf("duplicate module: err=%v, want ErrConflict", err)
	}
	if _, err := s.Mibs.Add(ctx, store.Mib{Module: "BIG-MIB", Filename: "big.mib", Source: strings.Repeat("x", 2097153)}); !errors.Is(err, store.ErrInvalid) {
		t.Errorf("oversize: err=%v, want ErrInvalid", err)
	}
	list, err := s.Mibs.List(ctx)
	if err != nil || len(list) != 1 || list[0].Source != "" || list[0].Size != len(src) {
		t.Fatalf("list: %+v %v", list, err)
	}
	srcs, err := s.Mibs.Sources(ctx)
	if err != nil || srcs["FOO-MIB"] != src {
		t.Fatalf("sources: %v %v", srcs, err)
	}
	if err := s.Mibs.Delete(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Mibs.Delete(ctx, m.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("delete twice: err=%v", err)
	}
}

func TestUpgradeBuiltinRefusesCustom(t *testing.T) {
	s := newStore(t)
	p, err := s.Pollers.Create(context.Background(), samplePoller("gnc.custom"))
	if err != nil {
		t.Fatal(err)
	}
	p.Name = "diubah"
	if _, err := s.Pollers.UpgradeBuiltin(context.Background(), p); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestPollersWithRows(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, _, d, p1 := pollerDevice(t, s)
	p2, err := s.Pollers.Create(ctx, samplePoller("mikrotik.poe"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Pollers.ReplaceRows(ctx, a.ID, d.ID, p1.ID, rowsOf("1", "2"), time.Now()); err != nil {
		t.Fatal(err)
	}
	got, err := s.Pollers.WithRows(ctx, []int64{d.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || len(got[d.ID]) != 1 || !got[d.ID][p1.ID] || got[d.ID][p2.ID] {
		t.Errorf("WithRows = %v", got)
	}
	if got, err := s.Pollers.WithRows(ctx, nil); err != nil || len(got) != 0 {
		t.Errorf("empty input: %v %v", got, err)
	}
}

// A table that empties (no hotspot users at night) keeps its poller listed:
// a successful run that once stored rows marks the pair until the poller's
// data is cleared. A poller that never stored a row stays unlisted.
func TestPollersWithRowsSticky(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, _, d, p1 := pollerDevice(t, s)
	p2, err := s.Pollers.Create(ctx, samplePoller("mikrotik.poe"))
	if err != nil {
		t.Fatal(err)
	}
	run := func(p store.Poller, rows []store.PollerRow) {
		t.Helper()
		at := time.Now()
		if err := s.Pollers.ReplaceRows(ctx, a.ID, d.ID, p.ID, rows, at); err != nil {
			t.Fatal(err)
		}
		if err := s.Pollers.SaveState(ctx, store.PollerState{DeviceID: d.ID, PollerID: p.ID, LastRunAt: at, LastOKAt: &at, Rows: len(rows)}); err != nil {
			t.Fatal(err)
		}
	}
	listed := func(p store.Poller) bool {
		t.Helper()
		got, err := s.Pollers.WithRows(ctx, []int64{d.ID})
		if err != nil {
			t.Fatal(err)
		}
		return got[d.ID][p.ID]
	}
	run(p1, rowsOf("1", "2"))
	run(p1, nil) // the table emptied
	if !listed(p1) {
		t.Error("an emptied table dropped its poller")
	}
	run(p2, nil) // never had rows: the device lacks this MIB
	if listed(p2) {
		t.Error("a poller that never stored rows is listed")
	}
	if _, err := s.Pollers.SetEnabled(ctx, p1.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pollers.SetEnabled(ctx, p1.ID, true); err != nil {
		t.Fatal(err)
	}
	if listed(p1) {
		t.Error("switching the poller off and on kept the mark")
	}
}
