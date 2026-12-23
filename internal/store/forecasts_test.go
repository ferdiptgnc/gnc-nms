package store_test

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"gncnms/internal/store"
)

func TestForecastsReplaceAndScope(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, b := twoTenants(t, s)
	all := store.Scope{All: true}
	mk := func(tenant int64, host, ip string) store.Device {
		t.Helper()
		d, err := s.Devices.Create(ctx, all, store.Device{TenantID: tenant, Hostname: host, IP: ip}, store.WriteOpts{})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	da, db := mk(a.ID, "core-a", "10.0.0.1"), mk(b.ID, "core-b", "10.0.0.2")
	if err := s.Ports.Upsert(ctx, a.ID, da.ID, []store.Port{{IfIndex: 3, Name: "ether3", Alias: "uplink"}}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	item := func(dev int64, kind, subject string, days int) store.Forecast {
		return store.Forecast{DeviceID: dev, Kind: kind, Subject: subject, Current: 70, SlopePerDay: 1.5, Threshold: 80,
			CrossesAt: now.AddDate(0, 0, days), R2: 0.9, Points: store.DayValues{math.NaN(), 68.5, 70}, ComputedAt: now}
	}
	if err := s.Forecasts.Replace(ctx, a.ID, []store.Forecast{item(da.ID, "pool", "lama", 1)}); err != nil {
		t.Fatal(err)
	}
	if err := s.Forecasts.Replace(ctx, a.ID, []store.Forecast{
		item(da.ID, "memory", "", 9), item(da.ID, "port", "ifindex:3", 5), item(da.ID, "port", "ifindex:4", 7),
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Forecasts.Replace(ctx, b.ID, []store.Forecast{item(db.ID, "pool", "tamu", 2)}); err != nil {
		t.Fatal(err)
	}

	got, err := s.Forecasts.List(ctx, only(a.ID), "", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Subject != "ifindex:3" || got[1].Subject != "ifindex:4" || got[2].Kind != "memory" {
		t.Fatalf("A sees %+v", got)
	}
	f := got[0]
	if f.ID == 0 || f.TenantID != a.ID || f.TenantName != "PT Alpha" || f.DeviceID != da.ID || f.Hostname != "core-a" ||
		f.PortName != "ether3" || f.PortAlias != "uplink" || f.Current != 70 || f.SlopePerDay != 1.5 || f.Threshold != 80 ||
		f.R2 != 0.9 || !f.CrossesAt.Equal(now.AddDate(0, 0, 5)) || !f.ComputedAt.Equal(now) {
		t.Fatalf("item %+v", f)
	}
	if len(f.Points) != 3 || !math.IsNaN(f.Points[0]) || f.Points[1] != 68.5 || f.Points[2] != 70 {
		t.Fatalf("points %v", f.Points)
	}
	if got[1].PortName != "" { // the port row is gone
		t.Fatalf("missing port: %+v", got[1])
	}
	js, err := json.Marshal(f)
	if err != nil || !strings.Contains(string(js), `"points":[null,68.5,70]`) {
		t.Fatalf("json %s %v", js, err)
	}
	var raw string
	if err := s.Pool().QueryRow(ctx, "SELECT points::text FROM capacity_forecasts WHERE id=$1", f.ID).Scan(&raw); err != nil || raw != "[null, 68.5, 70]" {
		t.Fatalf("stored points %q %v", raw, err)
	}

	if got, err := s.Forecasts.List(ctx, all, "pool", 100); err != nil || len(got) != 1 || got[0].TenantID != b.ID {
		t.Fatalf("kind filter: %+v %v", got, err)
	}
	if got, err := s.Forecasts.List(ctx, all, "", 2); err != nil || len(got) != 2 || got[0].Subject != "tamu" {
		t.Fatalf("limit: %+v %v", got, err)
	}
	if got, err := s.Forecasts.List(ctx, store.Scope{}, "", 100); err != nil || len(got) != 0 {
		t.Fatalf("empty scope: %+v %v", got, err)
	}
	// An empty set clears the tenant and leaves the other one.
	if err := s.Forecasts.Replace(ctx, a.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Forecasts.List(ctx, all, "", 100); err != nil || len(got) != 1 || got[0].TenantID != b.ID {
		t.Fatalf("after clearing A: %+v %v", got, err)
	}
}

func TestForecastsRunStatus(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, b := twoTenants(t, s)
	all := store.Scope{All: true}
	status := func(sc store.Scope) store.RunStatus {
		t.Helper()
		st, err := s.Forecasts.RunStatus(ctx, sc)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	replace := func(tenant int64) {
		t.Helper()
		if err := s.Forecasts.Replace(ctx, tenant, nil); err != nil {
			t.Fatal(err)
		}
	}
	fail := func(tenant int64) {
		t.Helper()
		if err := s.Forecasts.MarkFailed(ctx, tenant, "vm timeout"); err != nil {
			t.Fatal(err)
		}
	}

	if st := status(all); st.OKAt != nil || st.Failed {
		t.Fatalf("never run: %+v", st)
	}
	replace(a.ID)
	first := status(only(a.ID))
	if first.OKAt == nil || first.Failed || time.Since(*first.OKAt).Abs() > time.Minute {
		t.Fatalf("after a run: %+v", first)
	}
	// One tenant without a run leaves the whole scope without a time.
	if st := status(all); st.OKAt != nil || st.Failed {
		t.Fatalf("b never run: %+v", st)
	}
	if st := status(store.Scope{}); st.OKAt != nil || st.Failed {
		t.Fatalf("empty scope: %+v", st)
	}
	fail(b.ID) // a failure with no success
	if st := status(all); st.OKAt != nil || !st.Failed {
		t.Fatalf("b failed: %+v", st)
	}
	if st := status(only(a.ID)); st.Failed {
		t.Fatalf("a sees b's failure: %+v", st)
	}
	replace(b.ID)
	// The oldest success of the scope counts.
	if st := status(all); st.OKAt == nil || !st.OKAt.Equal(*first.OKAt) || st.Failed {
		t.Fatalf("both run: %+v, want %v", st, first.OKAt)
	}
	fail(a.ID)
	if st := status(only(a.ID)); st.OKAt == nil || !st.OKAt.Equal(*first.OKAt) || !st.Failed {
		t.Fatalf("a failed after a success: %+v", st)
	}
}
