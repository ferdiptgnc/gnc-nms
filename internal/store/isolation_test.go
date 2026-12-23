package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gncnms/internal/secret"
	"gncnms/internal/snmpx"
	"gncnms/internal/store"
	"gncnms/internal/testutil"
)

func newStore(t *testing.T) *store.Store {
	t.Helper()
	box, _ := secret.New(make([]byte, 32))
	return store.New(testutil.NewDB(t), box)
}

func twoTenants(t *testing.T, s *store.Store) (store.Tenant, store.Tenant) {
	t.Helper()
	ctx := context.Background()
	a, err := s.Tenants.Create(ctx, store.Tenant{Name: "PT Alpha", Slug: "alpha"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Tenants.Create(ctx, store.Tenant{Name: "PT Beta", Slug: "beta"})
	if err != nil {
		t.Fatal(err)
	}
	return a, b
}

func only(id int64) store.Scope { return store.Scope{TenantIDs: []int64{id}} }

func TestDeviceIsolation(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, b := twoTenants(t, s)
	d, err := s.Devices.Create(ctx, only(a.ID), store.Device{TenantID: a.ID, Hostname: "core-a", IP: "10.0.0.1"}, store.WriteOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Devices.Get(ctx, only(b.ID), d.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get from other tenant: err=%v, want ErrNotFound", err)
	}
	list, err := s.Devices.List(ctx, only(b.ID), store.DeviceFilter{})
	if err != nil || len(list) != 0 {
		t.Fatalf("list from other tenant: %v %v", list, err)
	}
	if err := s.Devices.Delete(ctx, only(b.ID), d.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete from other tenant: err=%v", err)
	}
	if _, err := s.Devices.Get(ctx, only(a.ID), d.ID); err != nil {
		t.Fatalf("device must still exist: %v", err)
	}
	all, err := s.Devices.List(ctx, store.Scope{All: true}, store.DeviceFilter{})
	if err != nil || len(all) != 1 {
		t.Fatalf("scope all: %v %v", all, err)
	}
	// creating a device for tenant B while scoped to A is refused
	if _, err := s.Devices.Create(ctx, only(a.ID), store.Device{TenantID: b.ID, Hostname: "x", IP: "10.0.0.2"}, store.WriteOpts{}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("create in foreign tenant: err=%v", err)
	}
}

func TestDeviceParentMustShareTenant(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, b := twoTenants(t, s)
	pb, _ := s.Devices.Create(ctx, only(b.ID), store.Device{TenantID: b.ID, Hostname: "gw-b", IP: "10.9.0.1"}, store.WriteOpts{})
	_, err := s.Devices.Create(ctx, only(a.ID), store.Device{TenantID: a.ID, Hostname: "sw-a", IP: "10.0.0.5", ParentID: &pb.ID}, store.WriteOpts{})
	if err == nil {
		t.Fatal("parent from another tenant must be rejected")
	}
}

func TestCredentialSecretsEncrypted(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, b := twoTenants(t, s)
	c, err := s.Credentials.Create(ctx, only(a.ID), store.Credential{TenantID: a.ID, Name: "default", Auth: snmpx.Auth{Version: "2c", Community: "public"}})
	if err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := s.Pool().QueryRow(ctx, "SELECT secret_enc FROM snmp_credentials WHERE id=$1", c.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, "public") {
		t.Fatal("community stored in clear text")
	}
	got, err := s.Credentials.Reveal(ctx, c.ID)
	if err != nil || got.Community != "public" || got.Version != "2c" {
		t.Fatalf("reveal = %+v, %v", got, err)
	}
	listed, _ := s.Credentials.List(ctx, only(a.ID))
	if len(listed) != 1 || listed[0].Auth.Community != "" {
		t.Fatalf("list must not expose secrets: %+v", listed)
	}
	if _, err := s.Credentials.Get(ctx, only(b.ID), c.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("foreign get: %v", err)
	}
}

func TestPortsUpsertReplaces(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, b := twoTenants(t, s)
	d, _ := s.Devices.Create(ctx, only(a.ID), store.Device{TenantID: a.ID, Hostname: "sw", IP: "10.0.0.3"}, store.WriteOpts{})
	if err := s.Ports.Upsert(ctx, d.TenantID, d.ID, []store.Port{{IfIndex: 1, Name: "ge1"}, {IfIndex: 2, Name: "ge2"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Ports.Upsert(ctx, d.TenantID, d.ID, []store.Port{{IfIndex: 2, Name: "ge2-new"}, {IfIndex: 3, Name: "ge3"}}); err != nil {
		t.Fatal(err)
	}
	ports, err := s.Ports.ListByDevice(ctx, only(a.ID), d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ports) != 2 || ports[0].IfIndex != 2 || ports[0].Name != "ge2-new" || ports[1].IfIndex != 3 {
		t.Fatalf("ports = %+v", ports)
	}
	if p, _ := s.Ports.ListByDevice(ctx, only(b.ID), d.ID); len(p) != 0 {
		t.Fatalf("foreign tenant sees ports: %+v", p)
	}
}

func TestTenantDeleteCascades(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, _ := twoTenants(t, s)
	_, _ = s.Devices.Create(ctx, only(a.ID), store.Device{TenantID: a.ID, Hostname: "sw", IP: "10.0.0.3"}, store.WriteOpts{})
	if err := s.Tenants.Delete(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	all, _ := s.Devices.List(ctx, store.Scope{All: true}, store.DeviceFilter{})
	if len(all) != 0 {
		t.Fatalf("devices survived tenant delete: %+v", all)
	}
}

func TestDeviceDuplicateIPConflict(t *testing.T) {
	s := newStore(t)
	a, _ := twoTenants(t, s)
	ctx := context.Background()
	sc := store.Scope{TenantIDs: []int64{a.ID}}
	if _, err := s.Devices.Create(ctx, sc, store.Device{TenantID: a.ID, IP: "10.0.0.1"}, store.WriteOpts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Devices.Create(ctx, sc, store.Device{TenantID: a.ID, IP: "10.0.0.1"}, store.WriteOpts{}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate IP: %v, want ErrConflict", err)
	}
}

// A device added without a name shows its IP until SNMP reports a sysName;
// a name the user typed is never overwritten.
func TestSaveStatusAdoptsSysNameForUnnamedDevice(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, _ := twoTenants(t, s)
	unnamed, err := s.Devices.Create(ctx, only(a.ID), store.Device{TenantID: a.ID, IP: "10.1.0.1"}, store.WriteOpts{})
	if err != nil {
		t.Fatal(err)
	}
	named, _ := s.Devices.Create(ctx, only(a.ID), store.Device{TenantID: a.ID, IP: "10.1.0.2", Hostname: "core-bks"}, store.WriteOpts{})
	id := &store.DeviceIdentity{Vendor: "mikrotik", SysName: "rtr-pop1"}
	for _, d := range []store.Device{unnamed, named} {
		if err := s.Devices.SaveStatus(ctx, d.ID, store.StatusUpdate{Status: "up", PolledAt: time.Now(), Identity: id}); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := s.Devices.Get(ctx, only(a.ID), unnamed.ID)
	if got.Hostname != "rtr-pop1" {
		t.Fatalf("unnamed hostname = %q, want sysName", got.Hostname)
	}
	got, _ = s.Devices.Get(ctx, only(a.ID), named.ID)
	if got.Hostname != "core-bks" {
		t.Fatalf("named hostname = %q, want kept", got.Hostname)
	}
}
