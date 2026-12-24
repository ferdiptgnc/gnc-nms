package store_test

import (
	"context"
	"slices"
	"testing"

	"gncnms/internal/store"
)

func TestPortsBusiestByUtilisation(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, b := twoTenants(t, s)
	for _, tn := range []store.Tenant{a, b} {
		d, err := s.Devices.Create(ctx, only(tn.ID), store.Device{TenantID: tn.ID, IP: "10.0.0.1"}, store.WriteOpts{})
		if err != nil {
			t.Fatal(err)
		}
		ports := []store.Port{
			{IfIndex: 1, Name: tn.Slug + "-10g", SpeedBps: 10e9, OperStatus: 1, InBps: 2e9},
			{IfIndex: 2, Name: tn.Slug + "-1g", SpeedBps: 1e9, OperStatus: 1, OutBps: 500e6},
			{IfIndex: 3, Name: tn.Slug + "-nospeed", OperStatus: 1, InBps: 9e9},
			{IfIndex: 4, Name: tn.Slug + "-down", SpeedBps: 1e9, OperStatus: 2, InBps: 9e8},
		}
		if err := s.Ports.Upsert(ctx, tn.ID, d.ID, ports); err != nil {
			t.Fatal(err)
		}
	}
	names := func(sc store.Scope, limit int) []string {
		ps, err := s.Ports.Busiest(ctx, sc, limit)
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, p := range ps {
			out = append(out, p.Name)
		}
		return out
	}
	if got := names(only(a.ID), 5); !slices.Equal(got, []string{"alpha-1g", "alpha-10g"}) {
		t.Fatalf("busiest = %v", got)
	}
	if got := names(only(a.ID), 1); !slices.Equal(got, []string{"alpha-1g"}) {
		t.Fatalf("limit = %v", got)
	}
}

func TestPortsByIDs(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, b := twoTenants(t, s)
	for _, tn := range []store.Tenant{a, b} {
		d := newDevice(t, s, tn.ID, tn.Slug+"-sw", "10.0.0.1")
		if err := s.Ports.Upsert(ctx, tn.ID, d.ID, []store.Port{{IfIndex: 1, Name: tn.Slug + "-1"}, {IfIndex: 2, Name: tn.Slug + "-2"}}); err != nil {
			t.Fatal(err)
		}
	}
	all, err := s.Ports.All(ctx)
	if err != nil || len(all) != 4 {
		t.Fatalf("all: %d %v", len(all), err)
	}
	// Unscoped, and ids that match nothing are left out.
	got, err := s.Ports.ByIDs(ctx, []int64{all[3].ID, all[0].ID, 999999})
	if err != nil || len(got) != 2 || got[0].ID != min(all[0].ID, all[3].ID) || got[1].ID != max(all[0].ID, all[3].ID) ||
		got[0].TenantID == got[1].TenantID || got[0].DeviceName == "" {
		t.Fatalf("by ids: %+v %v", got, err)
	}
	if got, err := s.Ports.ByIDs(ctx, nil); err != nil || len(got) != 0 {
		t.Fatalf("no ids: %+v %v", got, err)
	}
}
