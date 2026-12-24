package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"gncnms/internal/store"
)

var seenAt = time.Date(2026, 12, 23, 8, 0, 0, 123000, time.UTC)

func newDevice(t *testing.T, s *store.Store, tenant int64, host, ip string) store.Device {
	t.Helper()
	d, err := s.Devices.Create(context.Background(), only(tenant), store.Device{TenantID: tenant, Hostname: host, IP: ip}, store.WriteOpts{})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func neighbor(name string) store.NeighborRow {
	return store.NeighborRow{Protocol: "lldp", LocalPortName: "ether1", RemoteChassisID: name, RemoteSysName: name, RemotePort: "p1"}
}

func saveNeighbors(t *testing.T, s *store.Store, d store.Device, at time.Time, complete bool, rows ...store.NeighborRow) {
	t.Helper()
	if err := s.Neighbors.Save(context.Background(), d.ID, d.TenantID, rows, at, complete); err != nil {
		t.Fatal(err)
	}
}

// bySysName reads a device's neighbour view keyed by the remote sysName.
func bySysName(t *testing.T, s *store.Store, sc store.Scope, id int64) map[string]store.Neighbor {
	t.Helper()
	rows, err := s.Neighbors.ForDevice(context.Background(), sc, id)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]store.Neighbor{}
	for _, n := range rows {
		out[n.RemoteSysName] = n
	}
	if len(out) != len(rows) {
		t.Fatalf("duplicate sysNames: %+v", rows)
	}
	return out
}

func neighborsAt(t *testing.T, s *store.Store, id int64) *time.Time {
	t.Helper()
	var at *time.Time
	if err := s.Pool().QueryRow(context.Background(), "SELECT neighbors_at FROM devices WHERE id=$1", id).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

func TestNeighborsSaveUpsert(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, _ := twoTenants(t, s)
	d, remote := newDevice(t, s, a.ID, "core", "10.0.0.1"), newDevice(t, s, a.ID, "sw", "10.0.0.2")
	if err := s.Ports.Upsert(ctx, a.ID, d.ID, []store.Port{{IfIndex: 1, Name: "ether1"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Ports.Upsert(ctx, a.ID, remote.ID, []store.Port{{IfIndex: 4, Name: "p1"}}); err != nil {
		t.Fatal(err)
	}
	ports, err := s.Ports.All(ctx)
	if err != nil || len(ports) != 2 {
		t.Fatalf("all ports: %+v %v", ports, err)
	}

	first := neighbor("sw")
	saveNeighbors(t, s, d, seenAt, true, first)
	second := store.NeighborRow{Protocol: "lldp", LocalPortID: &ports[0].ID, LocalPortName: "ether1", RemoteChassisID: "sw",
		RemoteSysName: "sw-renamed", RemotePort: "p1", RemotePortDescr: "uplink", RemoteMgmtIP: "10.0.0.2",
		RemotePlatform: "CRS", RemoteDeviceID: &remote.ID, RemotePortID: &ports[1].ID}
	saveNeighbors(t, s, d, seenAt.Add(time.Hour), true, second)

	rows, err := s.Neighbors.ForDevice(ctx, only(a.ID), d.ID)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows %+v %v", rows, err)
	}
	n := rows[0]
	if !n.FirstSeen.Equal(seenAt) || !n.LastSeen.Equal(seenAt.Add(time.Hour)) || n.Missing {
		t.Fatalf("times %+v", n)
	}
	if n.ID == 0 || n.DeviceID != d.ID || n.TenantID != a.ID || n.Hostname != "core" ||
		n.RemoteDeviceName != "sw" || n.RemoteTenantID != a.ID {
		t.Fatalf("joined %+v", n)
	}
	got := n.NeighborRow
	if *got.LocalPortID != ports[0].ID || *got.RemoteDeviceID != remote.ID || *got.RemotePortID != ports[1].ID {
		t.Fatalf("links %+v", got)
	}
	got.LocalPortID, got.RemoteDeviceID, got.RemotePortID = second.LocalPortID, second.RemoteDeviceID, second.RemotePortID
	if got != second {
		t.Fatalf("row %+v", got)
	}

	// A device or port removed while the collection ran leaves the link empty.
	gone := int64(999999)
	stale := neighbor("stale")
	stale.LocalPortID, stale.RemoteDeviceID, stale.RemotePortID = &gone, &gone, &gone
	saveNeighbors(t, s, d, seenAt.Add(2*time.Hour), true, stale)
	if x := bySysName(t, s, only(a.ID), d.ID)["stale"]; x.ID == 0 || x.LocalPortID != nil || x.RemoteDeviceID != nil ||
		x.RemotePortID != nil || x.RemoteDeviceName != "" || x.RemoteTenantID != 0 {
		t.Fatalf("stale links %+v", x)
	}
}

func TestNeighborsMissing(t *testing.T) {
	s := newStore(t)
	a, _ := twoTenants(t, s)
	d := newDevice(t, s, a.ID, "core", "10.0.0.1")
	saveNeighbors(t, s, d, seenAt, true, neighbor("a"), neighbor("b"))
	saveNeighbors(t, s, d, seenAt.Add(time.Hour), true, neighbor("a"))
	got := bySysName(t, s, only(a.ID), d.ID)
	if got["a"].Missing || !got["b"].Missing {
		t.Fatalf("after a complete run: %+v", got)
	}
	// A complete run that sees nobody makes every row missing.
	saveNeighbors(t, s, d, seenAt.Add(2*time.Hour), true)
	if got = bySysName(t, s, only(a.ID), d.ID); !got["a"].Missing || !got["b"].Missing {
		t.Fatalf("after an empty run: %+v", got)
	}
}

func TestNeighborsIncompleteSaveKeepsNeighborsAt(t *testing.T) {
	s := newStore(t)
	a, _ := twoTenants(t, s)
	d := newDevice(t, s, a.ID, "core", "10.0.0.1")
	saveNeighbors(t, s, d, seenAt, false, neighbor("a"))
	if at := neighborsAt(t, s, d.ID); at != nil {
		t.Fatalf("neighbors_at %v, want NULL", at)
	}
	if got := bySysName(t, s, only(a.ID), d.ID); got["a"].ID == 0 || got["a"].Missing {
		t.Fatalf("never completed: %+v", got)
	}
	saveNeighbors(t, s, d, seenAt.Add(time.Hour), true, neighbor("a"), neighbor("b"))
	saveNeighbors(t, s, d, seenAt.Add(2*time.Hour), false, neighbor("a"))
	if at := neighborsAt(t, s, d.ID); at == nil || !at.Equal(seenAt.Add(time.Hour)) {
		t.Fatalf("neighbors_at %v", at)
	}
	got := bySysName(t, s, only(a.ID), d.ID)
	if got["a"].Missing || got["b"].Missing || !got["a"].LastSeen.Equal(seenAt.Add(2*time.Hour)) {
		t.Fatalf("after an incomplete run: %+v", got)
	}
}

func TestNeighborsForDeviceIncludesReverse(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, b := twoTenants(t, s)
	core := newDevice(t, s, a.ID, "core", "10.0.0.1")
	mine := newDevice(t, s, a.ID, "sw-a", "10.0.0.2")
	other := newDevice(t, s, b.ID, "sw-b", "10.0.0.3")
	to := func(name string, d store.Device) store.NeighborRow {
		r := neighbor(name)
		r.RemoteDeviceID = &d.ID
		return r
	}
	saveNeighbors(t, s, core, seenAt, true, to("from-core", mine))
	saveNeighbors(t, s, mine, seenAt, true, to("from-mine", core))
	saveNeighbors(t, s, other, seenAt, true, to("from-other", core))
	// Missing follows the reporter's run, not the run of the device asked about.
	saveNeighbors(t, s, mine, seenAt.Add(time.Hour), true)

	all := bySysName(t, s, store.Scope{All: true}, core.ID)
	if len(all) != 3 || !all["from-mine"].Missing || all["from-other"].Missing || all["from-core"].Missing {
		t.Fatalf("all scope: %+v", all)
	}
	if x := all["from-other"]; x.DeviceID != other.ID || x.TenantID != b.ID || x.Hostname != "sw-b" ||
		x.RemoteDeviceName != "core" || x.RemoteTenantID != a.ID {
		t.Fatalf("reverse row: %+v", x)
	}
	// Reverse rows of a reporter outside the scope are absent.
	got := bySysName(t, s, only(a.ID), core.ID)
	if len(got) != 2 || got["from-core"].ID == 0 || got["from-mine"].ID == 0 {
		t.Fatalf("tenant A: %+v", got)
	}
	// Seeing a device from your own does not give access to it.
	if _, err := s.Neighbors.ForDevice(ctx, only(b.ID), core.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("out of scope: %v", err)
	}

	scoped, err := s.Neighbors.ForScope(ctx, only(b.ID))
	if err != nil || len(scoped) != 1 || scoped[0].RemoteSysName != "from-other" || scoped[0].RemoteDeviceName != "core" {
		t.Fatalf("ForScope B: %+v %v", scoped, err)
	}
	if scoped, err = s.Neighbors.ForScope(ctx, only(a.ID)); err != nil || len(scoped) != 2 {
		t.Fatalf("ForScope A: %+v %v", scoped, err)
	}
	if scoped, err = s.Neighbors.ForScope(ctx, store.Scope{}); err != nil || len(scoped) != 0 {
		t.Fatalf("empty scope: %+v %v", scoped, err)
	}
}

func TestNeighborsPurge(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, _ := twoTenants(t, s)
	d := newDevice(t, s, a.ID, "core", "10.0.0.1")
	saveNeighbors(t, s, d, seenAt, true, neighbor("old"))
	saveNeighbors(t, s, d, seenAt.Add(time.Hour), true, neighbor("new"))
	if n, err := s.Neighbors.Purge(ctx, seenAt.Add(time.Hour)); err != nil || n != 1 {
		t.Fatalf("purge: %d %v", n, err)
	}
	if got := bySysName(t, s, only(a.ID), d.ID); len(got) != 1 || got["new"].ID == 0 {
		t.Fatalf("left: %+v", got)
	}
}

func TestNeighborsLocalChassis(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, _ := twoTenants(t, s)
	d := newDevice(t, s, a.ID, "core", "10.0.0.1")
	if err := s.Devices.SetLLDPChassis(ctx, d.ID, "00:1a:2b:3c:4d:5e"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Devices.ByID(ctx, d.ID)
	if err != nil || got.LLDPChassisID != "00:1a:2b:3c:4d:5e" {
		t.Fatalf("chassis %q %v", got.LLDPChassisID, err)
	}
}
