package store_test

import (
	"context"
	"errors"
	"testing"

	"gncnms/internal/store"
)

func TestDeviceParentCrossTenant(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, b := twoTenants(t, s)
	all := store.Scope{All: true}
	pb, err := s.Devices.Create(ctx, all, store.Device{TenantID: b.ID, IP: "10.9.0.1"}, store.WriteOpts{})
	if err != nil {
		t.Fatal(err)
	}
	in := store.Device{TenantID: a.ID, IP: "10.0.0.5", ParentID: &pb.ID}
	if _, err := s.Devices.Create(ctx, all, in, store.WriteOpts{}); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("cross-tenant parent without the option: err=%v, want ErrInvalid", err)
	}
	d, err := s.Devices.Create(ctx, all, in, store.WriteOpts{CrossTenantParent: true})
	if err != nil || d.ParentID == nil || *d.ParentID != pb.ID {
		t.Fatalf("cross-tenant parent with the option: %+v %v", d, err)
	}
	// an unchanged staff-set parent does not block later edits without the option
	d.Location = "rack 1"
	if _, err := s.Devices.Update(ctx, only(a.ID), d, store.WriteOpts{}); err != nil {
		t.Fatalf("edit keeping the parent: %v", err)
	}
	// but it cannot be set anew without it
	d.ParentID = nil
	if d, err = s.Devices.Update(ctx, only(a.ID), d, store.WriteOpts{}); err != nil {
		t.Fatal(err)
	}
	d.ParentID = &pb.ID
	if _, err := s.Devices.Update(ctx, only(a.ID), d, store.WriteOpts{}); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("update to cross-tenant parent: err=%v, want ErrInvalid", err)
	}
}

func TestDeviceParentCycle(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, b := twoTenants(t, s)
	all := store.Scope{All: true}
	opt := store.WriteOpts{CrossTenantParent: true}
	mk := func(tenant int64, ip string, parent *int64) store.Device {
		t.Helper()
		d, err := s.Devices.Create(ctx, all, store.Device{TenantID: tenant, IP: ip, ParentID: parent}, opt)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	da := mk(a.ID, "10.0.0.1", nil)
	db := mk(b.ID, "10.0.0.2", &da.ID)

	da.ParentID = &db.ID
	if _, err := s.Devices.Update(ctx, all, da, opt); !errors.Is(err, store.ErrParentCycle) || !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("two-step cycle: err=%v", err)
	}
	dc := mk(a.ID, "10.0.0.3", &db.ID)
	da.ParentID = &dc.ID
	if _, err := s.Devices.Update(ctx, all, da, opt); !errors.Is(err, store.ErrParentCycle) {
		t.Fatalf("three-step cycle: err=%v", err)
	}
	da.ParentID = &da.ID
	if _, err := s.Devices.Update(ctx, all, da, opt); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("own parent: err=%v", err)
	}
}
