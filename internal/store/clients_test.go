package store_test

import (
	"context"
	"math"
	"slices"
	"testing"
	"time"

	"gncnms/internal/store"
)

type clientRow struct {
	Source, MAC, IP, Name string
	Connected             bool
	First, Last           time.Time
}

// clientRows reads a device's client rows, keyed by "source/mac".
func clientRows(t *testing.T, s *store.Store, deviceID int64) map[string]clientRow {
	t.Helper()
	rows, err := s.Pool().Query(context.Background(),
		"SELECT source, mac, COALESCE(host(ip),''), name, connected, first_seen, last_seen FROM clients WHERE device_id=$1", deviceID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]clientRow{}
	for rows.Next() {
		var r clientRow
		if err := rows.Scan(&r.Source, &r.MAC, &r.IP, &r.Name, &r.Connected, &r.First, &r.Last); err != nil {
			t.Fatal(err)
		}
		out[r.Source+"/"+r.MAC] = r
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

const mac1, mac2 = "3c:22:fb:1a:2b:01", "3c:22:fb:1a:2b:02"

var (
	t0 = time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	t1 = t0.Add(5 * time.Minute)
	t2 = t0.Add(10 * time.Minute)
)

func clientDevice(t *testing.T) (*store.Store, store.Device) {
	t.Helper()
	s := newStore(t)
	a, _ := twoTenants(t, s)
	d, err := s.Devices.Create(context.Background(), only(a.ID), store.Device{TenantID: a.ID, IP: "10.0.0.254"}, store.WriteOpts{})
	if err != nil {
		t.Fatal(err)
	}
	return s, d
}

func syncClients(t *testing.T, s *store.Store, d store.Device, source string, at time.Time, complete bool, seen ...store.ClientSeen) {
	t.Helper()
	if err := s.Clients.Sync(context.Background(), store.ClientSync{TenantID: d.TenantID, DeviceID: d.ID,
		Source: source, Seen: seen, At: at, Complete: complete}); err != nil {
		t.Fatal(err)
	}
}

func oneSource(t *testing.T, s *store.Store, deviceID int64) store.ClientSource {
	t.Helper()
	src, err := s.Clients.Sources(context.Background(), deviceID)
	if err != nil || len(src) != 1 {
		t.Fatalf("Sources = %+v, %v", src, err)
	}
	return src[0]
}

func TestClientsSyncUpsertsAndDisconnects(t *testing.T) {
	s, d := clientDevice(t)
	syncClients(t, s, d, "dhcp", t0, true,
		store.ClientSeen{MAC: mac1, IP: "10.0.0.1", Name: "laptop"}, store.ClientSeen{MAC: mac2})
	syncClients(t, s, d, "dhcp", t1, true, store.ClientSeen{MAC: mac1, IP: "10.0.0.9"})
	rows := clientRows(t, s, d.ID)
	a, b := rows["dhcp/"+mac1], rows["dhcp/"+mac2]
	if len(rows) != 2 || !a.Connected || a.IP != "10.0.0.9" || !a.First.Equal(t0) || !a.Last.Equal(t1) {
		t.Fatalf("A = %+v (%d rows)", a, len(rows))
	}
	if b.Connected || !b.Last.Equal(t0) || b.IP != "" {
		t.Fatalf("B = %+v", b)
	}
	src := oneSource(t, s, d.ID)
	if src.Source != "dhcp" || src.LastOKAt == nil || !src.LastOKAt.Equal(t1) || !src.LastRunAt.Equal(t1) || src.LastError != "" {
		t.Fatalf("source = %+v", src)
	}
}

func TestClientsSyncEmptyListDisconnectsAll(t *testing.T) {
	s, d := clientDevice(t)
	syncClients(t, s, d, "dhcp", t0, true, store.ClientSeen{MAC: mac1})
	syncClients(t, s, d, "dhcp", t1, true)
	if r := clientRows(t, s, d.ID)["dhcp/"+mac1]; r.Connected {
		t.Fatalf("row still connected: %+v", r)
	}
}

func TestClientsSyncIncompleteKeepsUnseen(t *testing.T) {
	s, d := clientDevice(t)
	syncClients(t, s, d, "dhcp", t0, true, store.ClientSeen{MAC: mac1}, store.ClientSeen{MAC: mac2})
	syncClients(t, s, d, "dhcp", t1, false, store.ClientSeen{MAC: mac1})
	if r := clientRows(t, s, d.ID)["dhcp/"+mac2]; !r.Connected || !r.Last.Equal(t0) {
		t.Fatalf("B = %+v", r)
	}
}

func TestClientsSyncDuplicateMAC(t *testing.T) {
	s, d := clientDevice(t)
	syncClients(t, s, d, "dhcp", t0, true, store.ClientSeen{MAC: mac1, Name: "a"}, store.ClientSeen{MAC: mac1, Name: "b"})
	rows := clientRows(t, s, d.ID)
	if len(rows) != 1 || rows["dhcp/"+mac1].Name != "a" {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestClientsSyncPerSource(t *testing.T) {
	s, d := clientDevice(t)
	syncClients(t, s, d, "dhcp", t0, true, store.ClientSeen{MAC: mac1})
	syncClients(t, s, d, "hotspot", t1, true, store.ClientSeen{MAC: mac2})
	rows := clientRows(t, s, d.ID)
	if len(rows) != 2 || !rows["dhcp/"+mac1].Connected || !rows["hotspot/"+mac2].Connected {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestClientsFailedChangesNothing(t *testing.T) {
	s, d := clientDevice(t)
	syncClients(t, s, d, "dhcp", t1, true, store.ClientSeen{MAC: mac1, IP: "10.0.0.1", Name: "laptop"})
	before := clientRows(t, s, d.ID)["dhcp/"+mac1]
	if err := s.Clients.Failed(context.Background(), d.TenantID, d.ID, "dhcp", "Sertifikat router berubah", t2); err != nil {
		t.Fatal(err)
	}
	rows := clientRows(t, s, d.ID)
	if len(rows) != 1 || rows["dhcp/"+mac1] != before {
		t.Fatalf("rows changed: %+v, was %+v", rows, before)
	}
	src := oneSource(t, s, d.ID)
	if !src.LastRunAt.Equal(t2) || src.LastOKAt == nil || !src.LastOKAt.Equal(t1) || src.LastError != "Sertifikat router berubah" {
		t.Fatalf("source = %+v", src)
	}
}

// found runs a search and returns the matching names in result order.
func found(t *testing.T, s *store.Store, sc store.Scope, q store.ClientQuery) []string {
	t.Helper()
	rows, err := s.Clients.Search(context.Background(), sc, q)
	if err != nil {
		t.Fatalf("Search(%+v): %v", q, err)
	}
	names := []string{}
	for _, r := range rows {
		names = append(names, r.Name)
	}
	return names
}

func TestClientSearchTenantIsolation(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, b := twoTenants(t, s)
	da, err := s.Devices.Create(ctx, only(a.ID), store.Device{TenantID: a.ID, Hostname: "gw-a", IP: "10.0.0.254"}, store.WriteOpts{})
	if err != nil {
		t.Fatal(err)
	}
	db, err := s.Devices.Create(ctx, only(b.ID), store.Device{TenantID: b.ID, IP: "10.0.0.253"}, store.WriteOpts{})
	if err != nil {
		t.Fatal(err)
	}
	syncClients(t, s, da, "dhcp", t0, true, store.ClientSeen{MAC: mac1, IP: "10.0.0.1", Name: "laptop-a", Detail: map[string]any{"server": "lan"}})
	syncClients(t, s, db, "dhcp", t0, true, store.ClientSeen{MAC: mac2, Name: "laptop-b"})

	rows, err := s.Clients.Search(ctx, only(a.ID), store.ClientQuery{Q: "laptop"})
	if err != nil || len(rows) != 1 {
		t.Fatalf("tenant A: %+v, %v", rows, err)
	}
	r := rows[0]
	if r.ID == 0 || r.TenantID != a.ID || r.DeviceID != da.ID || r.Source != "dhcp" || r.MAC != mac1 || r.IP != "10.0.0.1" ||
		r.Name != "laptop-a" || r.Detail["server"] != "lan" || r.ExpiresAt != nil || !r.FirstSeen.Equal(t0) ||
		!r.LastSeen.Equal(t0) || !r.Connected || r.DeviceName != "gw-a" || r.TenantName != "PT Alpha" {
		t.Fatalf("row = %+v", r)
	}
	// a device without hostname is named by its IP; an unknown client IP is ""
	rows, err = s.Clients.Search(ctx, only(b.ID), store.ClientQuery{Q: "laptop"})
	if err != nil || len(rows) != 1 || rows[0].DeviceName != "10.0.0.253" || rows[0].IP != "" {
		t.Fatalf("tenant B: %+v, %v", rows, err)
	}
	if got := found(t, s, store.Scope{All: true}, store.ClientQuery{Q: "laptop"}); len(got) != 2 {
		t.Fatalf("all scope: %v", got)
	}
	if got := found(t, s, store.Scope{}, store.ClientQuery{}); len(got) != 0 {
		t.Fatalf("empty scope: %v", got)
	}
}

func TestClientSearchMatches(t *testing.T) {
	s, d := clientDevice(t)
	syncClients(t, s, d, "dhcp", t0, true, store.ClientSeen{MAC: "3c:22:fb:1a:2b:3c", IP: "10.10.1.23", Name: "Laptop-Keuangan"})
	all := store.Scope{All: true}
	for _, q := range []string{"", "  ", "3C22FB", "3c-22-fb", "1a:2b", "3c22.fb1a", "10.10.1.", "keuangan", " KEUANGAN "} {
		if got := found(t, s, all, store.ClientQuery{Q: q}); len(got) != 1 {
			t.Errorf("Q %q found %v, want the row", q, got)
		}
	}
	for _, q := range []string{"10.10.2.", "zz", "0.10.1.", ":-.", "' OR 1=1 --"} {
		if got := found(t, s, all, store.ClientQuery{Q: q}); len(got) != 0 {
			t.Errorf("Q %q found %v, want nothing", q, got)
		}
	}
}

func TestClientSearchWildcardsLiteral(t *testing.T) {
	s, d := clientDevice(t)
	syncClients(t, s, d, "dhcp", t0, true,
		store.ClientSeen{MAC: mac1, IP: "10.0.0.1", Name: "a_b"}, store.ClientSeen{MAC: mac2, IP: "10.0.0.2", Name: "axb"})
	all := store.Scope{All: true}
	if got := found(t, s, all, store.ClientQuery{Q: "a_b"}); !slices.Equal(got, []string{"a_b"}) {
		t.Fatalf("Q a_b = %v", got)
	}
	for _, q := range []string{"%", `\`, "10._"} {
		if got := found(t, s, all, store.ClientQuery{Q: q}); len(got) != 0 {
			t.Errorf("Q %q = %v, want nothing", q, got)
		}
	}
}

func TestClientSearchFilters(t *testing.T) {
	s, d := clientDevice(t)
	d2, err := s.Devices.Create(context.Background(), only(d.TenantID), store.Device{TenantID: d.TenantID, IP: "10.0.0.253"}, store.WriteOpts{})
	if err != nil {
		t.Fatal(err)
	}
	// "gone" was seen last but is disconnected, so it sorts after connected rows.
	syncClients(t, s, d, "dhcp", t2, true, store.ClientSeen{MAC: mac2, Name: "gone"})
	if _, err := s.Pool().Exec(context.Background(), "UPDATE clients SET connected=false WHERE name='gone'"); err != nil {
		t.Fatal(err)
	}
	syncClients(t, s, d, "hotspot", t0, true, store.ClientSeen{MAC: mac1, Name: "old"})
	syncClients(t, s, d2, "dhcp", t1, true, store.ClientSeen{MAC: mac1, Name: "new"})
	all := store.Scope{All: true}
	no, yes := false, true
	for _, c := range []struct {
		q    store.ClientQuery
		want []string
	}{
		{store.ClientQuery{}, []string{"new", "old", "gone"}},
		{store.ClientQuery{Source: "hotspot"}, []string{"old"}},
		{store.ClientQuery{Connected: &no}, []string{"gone"}},
		{store.ClientQuery{Connected: &yes}, []string{"new", "old"}},
		{store.ClientQuery{DeviceID: d2.ID}, []string{"new"}},
		{store.ClientQuery{Limit: 1}, []string{"new"}},
	} {
		if got := found(t, s, all, c.q); !slices.Equal(got, c.want) {
			t.Errorf("Search(%+v) = %v, want %v", c.q, got, c.want)
		}
	}
}

func TestClientsPurge(t *testing.T) {
	s, d := clientDevice(t)
	now := time.Now()
	day := 24 * time.Hour
	syncClients(t, s, d, "dhcp", now.Add(-31*day), true, store.ClientSeen{MAC: mac1})
	syncClients(t, s, d, "hotspot", now.Add(-29*day), true, store.ClientSeen{MAC: mac2})
	n, err := s.Clients.Purge(context.Background(), now.Add(-720*time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("Purge = %d, %v", n, err)
	}
	rows := clientRows(t, s, d.ID)
	if _, ok := rows["hotspot/"+mac2]; !ok || len(rows) != 1 {
		t.Fatalf("rows = %+v", rows)
	}
}

// SetPools replaces a device's pools as one; Pools reads them back by name.
func TestClientPoolsReplace(t *testing.T) {
	s, d := clientDevice(t)
	ctx := context.Background()
	other, err := s.Devices.Create(ctx, store.Scope{All: true}, store.Device{TenantID: d.TenantID, IP: "10.0.0.253"}, store.WriteOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Clients.SetPools(ctx, other.ID, []store.ClientPool{{Name: "lain", Used: 1, Size: 2}}, t0); err != nil {
		t.Fatal(err)
	}
	if err := s.Clients.SetPools(ctx, d.ID, []store.ClientPool{{Name: "pool-tamu", Used: 10, Size: 11}, {Name: "lama", Used: 1, Size: 4}}, t0); err != nil {
		t.Fatal(err)
	}
	// The next read replaces the list; a name listed twice keeps its first entry.
	if err := s.Clients.SetPools(ctx, d.ID, []store.ClientPool{{Name: "pool-tamu", Used: 10, Size: 11}, {Name: "pool-kantor", Used: 4, Size: 245}, {Name: "pool-tamu", Used: 1, Size: 1}}, t1); err != nil {
		t.Fatal(err)
	}
	got, err := s.Clients.Pools(ctx, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := []store.ClientPool{{Name: "pool-kantor", Used: 4, Size: 245, Percent: 400.0 / 245}, {Name: "pool-tamu", Used: 10, Size: 11, Percent: 1000.0 / 11}}
	if len(got) != len(want) {
		t.Fatalf("pools = %+v", got)
	}
	for i := range want {
		g := got[i]
		if g.Name != want[i].Name || g.Used != want[i].Used || g.Size != want[i].Size || math.Abs(g.Percent-want[i].Percent) > 1e-9 || !g.UpdatedAt.Equal(t1) {
			t.Fatalf("pool %d = %+v, want %+v", i, g, want[i])
		}
	}
	if err := s.Clients.SetPools(ctx, d.ID, nil, t2); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Clients.Pools(ctx, d.ID); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("after an empty read: %+v, %v", got, err)
	}
	if got, _ := s.Clients.Pools(ctx, other.ID); len(got) != 1 || got[0].Name != "lain" {
		t.Fatalf("another device's pools: %+v", got)
	}
	// Sizes past the INT column are kept at its largest value.
	if err := s.Clients.SetPools(ctx, d.ID, []store.ClientPool{{Name: "semua", Used: 1, Size: 1 << 33}}, t2); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Clients.Pools(ctx, d.ID); len(got) != 1 || got[0].Size != math.MaxInt32 {
		t.Fatalf("huge pool: %+v", got)
	}
}
