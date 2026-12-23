package store_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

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

func TestHeldBehindRecursive(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, b := twoTenants(t, s)
	mk := func(tenant int64, ip, status string, parent *int64) store.Device {
		t.Helper()
		d, err := s.Devices.Create(ctx, store.Scope{All: true}, store.Device{TenantID: tenant, IP: ip, ParentID: parent},
			store.WriteOpts{CrossTenantParent: true})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Devices.SaveStatus(ctx, d.ID, store.StatusUpdate{Status: status, PolledAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		return d
	}
	root := mk(a.ID, "10.0.0.1", "down", nil)
	da := mk(a.ID, "10.0.0.2", "unreachable", &root.ID)
	db := mk(b.ID, "10.0.0.3", "unreachable", &da.ID)
	up := mk(a.ID, "10.0.0.4", "up", &root.ID)
	other := mk(a.ID, "10.0.0.5", "down", nil)
	// a disabled device is not monitored, so nothing holds its alert; the
	// devices behind it are still behind the root
	off := mk(a.ID, "10.0.0.6", "unreachable", &other.ID)
	behind := mk(a.ID, "10.0.0.7", "unreachable", &off.ID)
	off.Disabled = true
	if _, err := s.Devices.Update(ctx, store.Scope{All: true}, off, store.WriteOpts{CrossTenantParent: true}); err != nil {
		t.Fatal(err)
	}

	got, err := s.Devices.HeldBehind(ctx, []int64{root.ID, other.ID})
	if err != nil {
		t.Fatal(err)
	}
	want := []store.HeldDevice{{ID: da.ID, Hostname: da.Hostname, TenantID: a.ID}, {ID: db.ID, Hostname: db.Hostname, TenantID: b.ID}}
	if !slices.Equal(got[root.ID], want) || len(got[up.ID]) != 0 {
		t.Fatalf("held = %+v, want only root → %+v", got, want)
	}
	if h := got[other.ID]; len(h) != 1 || h[0].ID != behind.ID {
		t.Fatalf("held behind a disabled device = %+v, want only %d", h, behind.ID)
	}
}
