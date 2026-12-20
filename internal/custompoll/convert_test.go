package custompoll

import (
	"testing"

	"gncnms/internal/snmpx"
	"gncnms/internal/store"
)

func TestConvert(t *testing.T) {
	enum := store.PollerField{Name: "sync", Type: TypeEnum, Enum: map[string]string{"1": "sinkron"}}
	cases := []struct {
		name string
		f    store.PollerField
		v    snmpx.Value
		want any
	}{
		{"timeticks", store.PollerField{Type: TypeTimeticks}, snmpx.Uint(12345), 123.45},
		{"ip from bytes", store.PollerField{Type: TypeIP}, snmpx.Bytes([]byte{10, 0, 0, 1}), "10.0.0.1"},
		{"ip from string", store.PollerField{Type: TypeIP}, snmpx.Str("10.0.0.1"), "10.0.0.1"},
		{"mac from bytes", store.PollerField{Type: TypeMAC}, snmpx.Bytes([]byte{0xaa, 0xbb, 0xcc, 0x00, 0x11, 0x22}), "aa:bb:cc:00:11:22"},
		{"mac from text", store.PollerField{Type: TypeMAC}, snmpx.Str("AA:BB:CC:00:11:22"), "aa:bb:cc:00:11:22"},
		{"enum mapped", enum, snmpx.Int(1), "sinkron"},
		{"enum outside map", enum, snmpx.Int(3), "3"},
		{"gauge from text", store.PollerField{Type: TypeGauge}, snmpx.Str("47 C"), 47.0},
		{"gauge from int", store.PollerField{Type: TypeGauge}, snmpx.Int(-26500), -26500.0},
		{"counter", store.PollerField{Type: TypeCounter}, snmpx.Uint(1 << 40), float64(1 << 40)},
		{"seconds", store.PollerField{Type: TypeSeconds}, snmpx.Int(90), 90.0},
		{"text", store.PollerField{Type: TypeText}, snmpx.Str("sfp-sfpplus1\x00"), "sfp-sfpplus1"},
		{"text from int", store.PollerField{Type: TypeText}, snmpx.Int(5), "5"},
		{"missing", store.PollerField{Type: TypeGauge}, snmpx.Value{}, nil},
		{"missing text", store.PollerField{Type: TypeText}, snmpx.Value{}, nil},
		{"gauge from oid", store.PollerField{Type: TypeGauge}, snmpx.OID(".1.3"), nil},
		{"gauge from words", store.PollerField{Type: TypeGauge}, snmpx.Str("n/a"), nil},
	}
	for _, c := range cases {
		if got := Convert(c.f, c.v); got != c.want {
			t.Errorf("%s: Convert = %#v, want %#v", c.name, got, c.want)
		}
	}
}
