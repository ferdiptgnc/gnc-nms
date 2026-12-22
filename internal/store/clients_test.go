package store_test

import (
	"context"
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
	d, err := s.Devices.Create(context.Background(), only(a.ID), store.Device{TenantID: a.ID, IP: "10.0.0.254"})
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
