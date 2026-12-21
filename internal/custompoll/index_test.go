package custompoll

import (
	"context"
	"testing"

	"gncnms/internal/snmpx"
	"gncnms/internal/store"
)

func TestIndexValue(t *testing.T) {
	const ix = "220.44.110.1.2.3.5"
	cases := []struct {
		name  string
		index string
		f     store.PollerField
		want  any
	}{
		{"mac", ix, store.PollerField{Type: TypeMAC, Index: "1-6"}, "dc:2c:6e:01:02:03"},
		{"gauge", ix, store.PollerField{Type: TypeGauge, Index: "7"}, float64(5)},
		{"text", ix, store.PollerField{Type: TypeText, Index: "2-3"}, "44.110"},
		{"ip", ix, store.PollerField{Type: TypeIP, Index: "4-7"}, "1.2.3.5"},
		{"gauge out of range", ix, store.PollerField{Type: TypeGauge, Index: "8"}, nil},
		{"mac out of range", ix, store.PollerField{Type: TypeMAC, Index: "3-8"}, nil},
		{"mac part over 255", "300.1.2.3.4.5", store.PollerField{Type: TypeMAC, Index: "1-6"}, nil},
		{"non-numeric", "a.b", store.PollerField{Type: TypeGauge, Index: "1"}, nil},
		{"empty index", "", store.PollerField{Type: TypeText, Index: "1"}, nil},
	}
	for _, c := range cases {
		if got := IndexValue(c.f, c.index); got != c.want {
			t.Errorf("%s: IndexValue(%+v, %q) = %#v, want %#v", c.name, c.f, c.index, got, c.want)
		}
	}
}

func TestRunTableIndexFields(t *testing.T) {
	const entry = ".1.3.6.1.4.1.14988.1.1.1.2.1"
	p := store.Poller{Key: "t.wl", Name: "Klien wireless", Kind: "table", IntervalSeconds: 300,
		Definition: store.PollerDefinition{Table: entry, MaxRows: 2000, Label: "mac",
			Fields: []store.PollerField{
				{Name: "strength", OID: ".3", Type: TypeGauge},
				{Name: "mac", Type: TypeMAC, Index: "1-6"},
				{Name: "iface", Type: TypeGauge, Index: "7"},
				{Name: "dbm2", Type: TypeGauge, Formula: "strength*2"},
			}}}
	data := map[string]snmpx.Value{entry + ".3.220.44.110.1.2.3.5": snmpx.Int(-61)}
	res := RunBatch(context.Background(), snmpx.NewFake(data), []store.Poller{p})[0]
	if res.Err != nil || len(res.Rows) != 1 {
		t.Fatalf("result: %+v", res)
	}
	v := res.Rows[0].Values
	if v["mac"] != "dc:2c:6e:01:02:03" || v["iface"] != 5.0 || v["dbm2"] != -122.0 {
		t.Errorf("row = %v", v)
	}
}
