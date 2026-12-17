package vendor

import (
	"context"
	"math"
	"testing"

	"gncnms/internal/snmpx"
)

type V = map[string]snmpx.Value

func find(t *testing.T, rs []Reading, kind, idx string) Reading {
	t.Helper()
	for _, r := range rs {
		if r.Kind == kind && r.Index == idx {
			return r
		}
	}
	t.Fatalf("no %s reading idx %q in %+v", kind, idx, rs)
	return Reading{}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestCiscoHealth(t *testing.T) {
	c := snmpx.NewFake(V{
		".1.3.6.1.4.1.9.9.109.1.1.1.1.8.1": snmpx.Uint(23),
		".1.3.6.1.4.1.9.9.48.1.1.1.2.1":    snmpx.Str("Processor"),
		".1.3.6.1.4.1.9.9.48.1.1.1.5.1":    snmpx.Uint(300),
		".1.3.6.1.4.1.9.9.48.1.1.1.6.1":    snmpx.Uint(700),
		".1.3.6.1.4.1.9.9.13.1.3.1.2.1006": snmpx.Str("Inlet"),
		".1.3.6.1.4.1.9.9.13.1.3.1.3.1006": snmpx.Int(41),
	})
	rs := Detect(".1.3.6.1.4.1.9.1.1745", "Cisco IOS XE Software").Health(context.Background(), c)
	if r := find(t, rs, "cpu", "1"); r.Value != 23 {
		t.Fatalf("cpu %v", r.Value)
	}
	if r := find(t, rs, "memory", "1"); !near(r.Value, 30) || r.Descr != "Processor" {
		t.Fatalf("memory %+v", r)
	}
	if r := find(t, rs, "temperature", "1006"); r.Value != 41 || r.Descr != "Inlet" {
		t.Fatalf("temp %+v", r)
	}
}

func TestMikrotikHealth(t *testing.T) {
	c := snmpx.NewFake(V{
		".1.3.6.1.2.1.25.3.3.1.2.1":           snmpx.Int(10),
		".1.3.6.1.2.1.25.3.3.1.2.2":           snmpx.Int(30),
		".1.3.6.1.2.1.25.2.3.1.2.65536":       snmpx.OID(".1.3.6.1.2.1.25.2.1.2"),
		".1.3.6.1.2.1.25.2.3.1.3.65536":       snmpx.Str("main memory"),
		".1.3.6.1.2.1.25.2.3.1.4.65536":       snmpx.Int(1024),
		".1.3.6.1.2.1.25.2.3.1.5.65536":       snmpx.Int(1000),
		".1.3.6.1.2.1.25.2.3.1.6.65536":       snmpx.Int(250),
		".1.3.6.1.4.1.14988.1.1.3.100.1.2.17": snmpx.Str("cpu-temperature"),
		".1.3.6.1.4.1.14988.1.1.3.100.1.3.17": snmpx.Int(45),
		".1.3.6.1.4.1.14988.1.1.3.100.1.4.17": snmpx.Int(1),
		".1.3.6.1.4.1.14988.1.1.3.100.1.2.13": snmpx.Str("voltage"),
		".1.3.6.1.4.1.14988.1.1.3.100.1.3.13": snmpx.Int(243),
		".1.3.6.1.4.1.14988.1.1.3.100.1.4.13": snmpx.Int(3),
	})
	rs := Detect(".1.3.6.1.4.1.14988.1", "RouterOS").Health(context.Background(), c)
	if find(t, rs, "cpu", "1").Value != 10 || find(t, rs, "cpu", "2").Value != 30 {
		t.Fatal("per-core cpu wrong")
	}
	if r := find(t, rs, "memory", "65536"); !near(r.Value, 25) {
		t.Fatalf("memory %+v", r)
	}
	if r := find(t, rs, "temperature", "17"); r.Value != 45 || r.Descr != "cpu-temperature" {
		t.Fatalf("temp %+v", r)
	}
	if r := find(t, rs, "voltage", "13"); !near(r.Value, 24.3) || r.Unit != "V" {
		t.Fatalf("voltage %+v", r)
	}
}

func TestMikrotikLegacyHealth(t *testing.T) {
	c := snmpx.NewFake(V{
		".1.3.6.1.4.1.14988.1.1.3.10.0": snmpx.Int(385),
		".1.3.6.1.4.1.14988.1.1.3.8.0":  snmpx.Int(240),
	})
	rs := Detect(".1.3.6.1.4.1.14988.1", "RouterOS").Health(context.Background(), c)
	if r := find(t, rs, "temperature", "0"); !near(r.Value, 38.5) {
		t.Fatalf("legacy temp %+v", r)
	}
	if r := find(t, rs, "voltage", "0"); !near(r.Value, 24) {
		t.Fatalf("legacy voltage %+v", r)
	}
}

func TestRuijieHealth(t *testing.T) {
	c := snmpx.NewFake(V{
		".1.3.6.1.4.1.4881.1.1.10.2.36.1.2.1.2.1": snmpx.Str("CPU"),
		".1.3.6.1.4.1.4881.1.1.10.2.36.1.2.1.5.1": snmpx.Int(17),
		".1.3.6.1.4.1.4881.1.1.10.2.35.1.1.1.2.1": snmpx.Str("Memory"),
		".1.3.6.1.4.1.4881.1.1.10.2.35.1.1.1.6.1": snmpx.Uint(1000),
		".1.3.6.1.4.1.4881.1.1.10.2.35.1.1.1.7.1": snmpx.Uint(250),
		".1.3.6.1.4.1.4881.1.1.10.2.1.1.44.1.4.1": snmpx.Str("Board"),
		".1.3.6.1.4.1.4881.1.1.10.2.1.1.44.1.5.1": snmpx.Int(39),
	})
	rs := Detect(".1.3.6.1.4.1.4881.1.1.10.1.1", "Ruijie").Health(context.Background(), c)
	if find(t, rs, "cpu", "1").Value != 17 {
		t.Fatal("cpu")
	}
	if r := find(t, rs, "memory", "1"); !near(r.Value, 25) {
		t.Fatalf("memory %+v", r)
	}
	if r := find(t, rs, "temperature", "1"); r.Value != 39 {
		t.Fatalf("temp %+v", r)
	}
}

func TestFortigateHealth(t *testing.T) {
	c := snmpx.NewFake(V{
		".1.3.6.1.4.1.12356.101.4.1.3.0": snmpx.Uint(12),
		".1.3.6.1.4.1.12356.101.4.1.4.0": snmpx.Uint(40),
		".1.3.6.1.4.1.12356.101.4.1.8.0": snmpx.Uint(1234),
	})
	rs := Detect(".1.3.6.1.4.1.12356.101.1.1", "").Health(context.Background(), c)
	if find(t, rs, "cpu", "0").Value != 12 || find(t, rs, "memory", "0").Value != 40 || find(t, rs, "sessions", "0").Value != 1234 {
		t.Fatalf("fortigate %+v", rs)
	}
}

func TestArubaHealth(t *testing.T) {
	c := snmpx.NewFake(V{
		".1.3.6.1.4.1.14823.2.2.1.2.1.13.1.2.1": snmpx.Str("Network Processor"),
		".1.3.6.1.4.1.14823.2.2.1.2.1.13.1.3.1": snmpx.Int(8),
		".1.3.6.1.4.1.14823.2.2.1.1.1.11.1.2.1": snmpx.Uint(4000),
		".1.3.6.1.4.1.14823.2.2.1.1.1.11.1.3.1": snmpx.Uint(1000),
		".1.3.6.1.4.1.14823.2.2.1.2.1.10.0":     snmpx.Str("47 C"),
	})
	rs := Detect(".1.3.6.1.4.1.14823.1.1.1", "ArubaOS").Health(context.Background(), c)
	if find(t, rs, "cpu", "1").Value != 8 || !near(find(t, rs, "memory", "1").Value, 25) || find(t, rs, "temperature", "0").Value != 47 {
		t.Fatalf("aruba %+v", rs)
	}
}

func TestArubaCXHealth(t *testing.T) {
	c := snmpx.NewFake(V{
		".1.3.6.1.4.1.47196.4.1.1.3.11.3.1.1.5.1.1": snmpx.Str("1/1-PHY-01-08"),
		".1.3.6.1.4.1.47196.4.1.1.3.11.3.1.1.7.1.1": snmpx.Int(38500),
		".1.3.6.1.2.1.25.3.3.1.2.1":                 snmpx.Int(5),
	})
	rs := Detect(".1.3.6.1.4.1.47196.4.1.1.1.1", "Aruba").Health(context.Background(), c)
	if r := find(t, rs, "temperature", "1.1"); !near(r.Value, 38.5) || r.Descr != "1/1-PHY-01-08" {
		t.Fatalf("cx temp %+v", r)
	}
	if find(t, rs, "cpu", "1").Value != 5 {
		t.Fatal("cx cpu via host-resources")
	}
}

func TestIdentify(t *testing.T) {
	ctx := context.Background()
	c := snmpx.NewFake(V{
		".1.3.6.1.4.1.14988.1.1.4.4.0": snmpx.Str("7.16.2"),
		".1.3.6.1.4.1.14988.1.1.7.3.0": snmpx.Str("HEX0123"),
		".1.3.6.1.4.1.14988.1.1.7.9.0": snmpx.Str("RB4011iGS+"),
	})
	id := Detect(".1.3.6.1.4.1.14988.1", "RouterOS RB4011iGS+").Identify(ctx, c, System{Descr: "RouterOS RB4011iGS+"})
	if id.Vendor != "mikrotik" || id.Version != "7.16.2" || id.Serial != "HEX0123" || id.Model != "RB4011iGS+" {
		t.Fatalf("mikrotik identity %+v", id)
	}
	cisco := snmpx.NewFake(V{
		".1.3.6.1.2.1.47.1.1.1.1.13.1": snmpx.Str("C9300-48P"),
		".1.3.6.1.2.1.47.1.1.1.1.11.1": snmpx.Str("FOC1234X"),
	})
	id = Detect(".1.3.6.1.4.1.9.1.1745", "").Identify(ctx, cisco, System{Descr: "Cisco IOS XE Software, Version 17.03.04, RELEASE"})
	if id.Model != "C9300-48P" || id.Serial != "FOC1234X" || id.Version != "17.03.04" || id.OS != "iosxe" {
		t.Fatalf("cisco identity %+v", id)
	}
}

func TestRuijieModelFromDescr(t *testing.T) {
	sys := System{
		Descr:    "Ruijie Full Gigabit Layer 3 Switch (S5750C-28GT4XS-H) By Ruijie Networks, RGOS 11.4(1)B12P20",
		ObjectID: ".1.3.6.1.4.1.4881.1.1.10.1.268",
	}
	id := Detect(sys.ObjectID, sys.Descr).Identify(context.Background(), snmpx.NewFake(nil), sys)
	if id.Model != "S5750C-28GT4XS-H" {
		t.Fatalf("model = %q, want S5750C-28GT4XS-H", id.Model)
	}
}
