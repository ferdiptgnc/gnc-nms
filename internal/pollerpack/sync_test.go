package pollerpack

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"testing"

	"gncnms/internal/secret"
	"gncnms/internal/store"
	"gncnms/internal/testutil"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func syncStore(t *testing.T) *store.Store {
	t.Helper()
	box, _ := secret.New(make([]byte, 32))
	return store.New(testutil.NewDB(t), box)
}

func scalarEntry(version int, name string) Entry {
	return Entry{Key: "t.scalar", Name: name, Version: version, Kind: "scalar", Interval: 60,
		Scope: store.PollerScope{Vendors: []string{"mikrotik"}},
		Definition: store.PollerDefinition{Graph: []string{"leases"}, Fields: []store.PollerField{
			{Name: "leases", OID: ".1.3.6.1.4.1.14988.1.1.6.1.0", Type: "gauge", MIB: "MIKROTIK-MIB::mtxrDHCPLeaseCount"}}}}
}

func tableEntry(version int) Entry {
	off := false
	return Entry{Key: "t.table", Name: "Tabel", Version: version, Kind: "table", Interval: 300, Enabled: &off,
		Scope: store.PollerScope{All: true},
		Definition: store.PollerDefinition{Table: ".1.3.6.1.2.1.105.1.3.1.1", Fields: []store.PollerField{
			{Name: "power", OID: ".2", Type: "gauge", MIB: "POWER-ETHERNET-MIB::pethMainPsePower"}}}}
}

func byKey(t *testing.T, s *store.Store) map[string]store.Poller {
	t.Helper()
	ps, err := s.Pollers.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]store.Poller{}
	for _, p := range ps {
		out[p.Key] = p
	}
	return out
}

func mustSync(t *testing.T, s *store.Store, entries ...Entry) SyncResult {
	t.Helper()
	res, err := Sync(context.Background(), s.Pollers, entries, quiet)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func empty(r SyncResult) bool {
	return len(r.Created) == 0 && len(r.Upgraded) == 0 && len(r.Skipped) == 0
}

func TestSyncCreatesBuiltins(t *testing.T) {
	s := syncStore(t)
	res := mustSync(t, s, scalarEntry(1, "Lease DHCP"), tableEntry(1))
	if !slices.Equal(res.Created, []string{"t.scalar", "t.table"}) || len(res.Upgraded)+len(res.Skipped) != 0 {
		t.Fatalf("result = %+v", res)
	}
	ps := byKey(t, s)
	sc, tb := ps["t.scalar"], ps["t.table"]
	if !sc.Builtin || sc.PackVersion != 1 || !sc.Enabled || sc.Name != "Lease DHCP" {
		t.Errorf("scalar = %+v", sc)
	}
	if !tb.Builtin || tb.PackVersion != 1 || tb.Enabled || tb.Definition.MaxRows != 2000 {
		t.Errorf("table = %+v", tb)
	}
}

func TestSyncUpgradeKeepsEnabled(t *testing.T) {
	s := syncStore(t)
	mustSync(t, s, scalarEntry(1, "Lease DHCP"))
	before := byKey(t, s)["t.scalar"]
	if _, err := s.Pollers.SetEnabled(context.Background(), before.ID, false); err != nil {
		t.Fatal(err)
	}
	res := mustSync(t, s, scalarEntry(2, "Lease DHCP aktif"))
	if !slices.Equal(res.Upgraded, []string{"t.scalar"}) || len(res.Created)+len(res.Skipped) != 0 {
		t.Fatalf("result = %+v", res)
	}
	after := byKey(t, s)["t.scalar"]
	if after.ID != before.ID || after.Name != "Lease DHCP aktif" || after.PackVersion != 2 || after.Enabled {
		t.Errorf("after = %+v", after)
	}
}

func TestSyncSameVersionNoWrite(t *testing.T) {
	s := syncStore(t)
	mustSync(t, s, scalarEntry(1, "Lease DHCP"), tableEntry(1))
	before := byKey(t, s)
	if res := mustSync(t, s, scalarEntry(1, "Lease DHCP"), tableEntry(1)); !empty(res) {
		t.Fatalf("result = %+v", res)
	}
	after := byKey(t, s)
	for k := range before {
		if !after[k].UpdatedAt.Equal(before[k].UpdatedAt) {
			t.Errorf("%s rewritten", k)
		}
	}
}

func TestSyncNoDowngrade(t *testing.T) {
	s := syncStore(t)
	mustSync(t, s, scalarEntry(3, "Versi tiga"))
	if res := mustSync(t, s, scalarEntry(2, "Versi dua")); !empty(res) {
		t.Fatalf("result = %+v", res)
	}
	if p := byKey(t, s)["t.scalar"]; p.Name != "Versi tiga" || p.PackVersion != 3 {
		t.Errorf("poller = %+v", p)
	}
}

func TestSyncSkipsCustomKey(t *testing.T) {
	s := syncStore(t)
	custom := scalarEntry(1, "Punya GNC").Poller()
	custom.Builtin, custom.PackVersion = false, 0
	custom.Definition.Fields[0].Unit = "lease"
	if _, err := s.Pollers.Create(context.Background(), custom); err != nil {
		t.Fatal(err)
	}
	res := mustSync(t, s, scalarEntry(1, "Lease DHCP"), tableEntry(1))
	if !slices.Equal(res.Skipped, []string{"t.scalar"}) || !slices.Equal(res.Created, []string{"t.table"}) {
		t.Fatalf("result = %+v", res)
	}
	p := byKey(t, s)["t.scalar"]
	if p.Builtin || p.Name != "Punya GNC" || p.Definition.Fields[0].Unit != "lease" {
		t.Errorf("custom poller changed: %+v", p)
	}
}

func TestSyncLeavesCopies(t *testing.T) {
	s := syncStore(t)
	mustSync(t, s, tableEntry(1))
	cp := tableEntry(1).Poller()
	cp.Key, cp.Name, cp.Builtin, cp.PackVersion = "gnc.copy", "Salinan", false, 0
	if _, err := s.Pollers.Create(context.Background(), cp); err != nil {
		t.Fatal(err)
	}
	before := byKey(t, s)["gnc.copy"]
	v2 := tableEntry(2)
	v2.Name = "Tabel baru"
	mustSync(t, s, v2)
	after := byKey(t, s)["gnc.copy"]
	if after.Name != "Salinan" || !after.UpdatedAt.Equal(before.UpdatedAt) {
		t.Errorf("copy changed: %+v", after)
	}
}
