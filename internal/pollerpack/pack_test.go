package pollerpack

import (
	"math"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"gncnms/internal/custompoll"
	"gncnms/internal/store"
)

const validYAML = `- key: t.a
  name: Tes
  version: 1
  kind: table
  interval: 300
  scope: {all: true}
  definition:
    table: ".1.3.6.1.2.1.105.1.3.1.1"
    graph: [power]
    fields:
      - {name: power, oid: ".2", type: gauge, mib: POWER-ETHERNET-MIB::pethMainPsePower}
      - {name: status, oid: ".3", type: enum, enum: {1: down, 2: up}, mib: POWER-ETHERNET-MIB::pethMainPseOperStatus}
      - {name: raw, oid: ".4", type: gauge, hidden: true, mib: POWER-ETHERNET-MIB::pethMainPseConsumptionPower}
      - {name: note, oid: ".5", type: text, mib: X-MIB::note}
  alerts:
    - {key: down, name: Mati, field: status, op: "==", value: down, severity: critical}
`

func loadOne(t *testing.T, name, body string) ([]Entry, error) {
	t.Helper()
	return LoadFS(fstest.MapFS{name: {Data: []byte(body)}})
}

func TestLoadEmbeddedPacks(t *testing.T) {
	entries, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"mikrotik.dhcp_leases", "mikrotik.hotspot_active", "mikrotik.wireless_clients",
		"mikrotik.capsman_clients", "mikrotik.optical", "mikrotik.poe", "mikrotik.lte", "mikrotik.ipsec_sa",
		"mikrotik.simple_queues", "fortigate.ha_mode", "fortigate.ha", "fortigate.vpn", "fortigate.vdom",
		"fortigate.dhcp", "cisco.env_temperature", "cisco.env_fan", "cisco.env_psu", "cisco.stack",
		"standard.poe", "standard.poe_ports",
		"ruijie.optical", "ruijie.fans", "ruijie.power", "ruijie.temperature",
		"aruba.instant_aps", "aruba.instant_radios", "aruba.instant_ssids"}
	var got []string
	names := map[string]string{}
	for _, e := range entries {
		got = append(got, e.Key)
		names[e.Key] = e.Name
		p := e.Poller()
		if !p.Builtin || p.PackVersion != e.Version {
			t.Errorf("%s: builtin=%v pack_version=%d", e.Key, p.Builtin, p.PackVersion)
		}
		if strings.HasPrefix(e.Key, "ruijie.") {
			if !custompoll.Matches(p.Scope, store.Device{Vendor: "ruijie", OS: "RGOS"}) ||
				custompoll.Matches(p.Scope, store.Device{Vendor: "ruijie"}) ||
				custompoll.Matches(p.Scope, store.Device{Vendor: "mikrotik", OS: "routeros"}) {
				t.Errorf("%s: wrong OS scope match, scope=%+v", e.Key, p.Scope)
			}
		}
		if strings.HasPrefix(e.Key, "aruba.instant_") {
			if !custompoll.Matches(p.Scope, store.Device{Vendor: "aruba", OS: "aruba-instant"}) ||
				custompoll.Matches(p.Scope, store.Device{Vendor: "aruba", OS: "arubaos"}) ||
				custompoll.Matches(p.Scope, store.Device{Vendor: "aruba", OS: "arubaos-cx"}) {
				t.Errorf("%s: wrong OS scope match, scope=%+v", e.Key, p.Scope)
			}
		}
		if e.Key == "mikrotik.simple_queues" {
			// Off by default, and once on only for devices tagged
			// queue-monitor: an ISP can have thousands of queues.
			untagged := store.Device{Vendor: "MikroTik", Model: "CCR2004-1G-12S+2XS"}
			tagged := untagged
			tagged.Tags = []string{"queue-monitor"}
			if p.Enabled || custompoll.Matches(p.Scope, untagged) || !custompoll.Matches(p.Scope, tagged) {
				t.Errorf("simple_queues: enabled=%v scope=%+v", p.Enabled, p.Scope)
			}
		} else if !p.Enabled {
			t.Errorf("%s: disabled", e.Key)
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("keys = %v\nwant %v", got, want)
	}
	if names["mikrotik.dhcp_leases"] != "Lease DHCP" || names["mikrotik.optical"] != "Optik SFP" {
		t.Errorf("names = %v", names)
	}
	tmpl := Templates(entries)
	seen := map[string]bool{}
	seenName := map[string]string{}
	for _, x := range tmpl {
		if seen[x.Key] {
			t.Errorf("duplicate template %s", x.Key)
		}
		seen[x.Key] = true
		// The name is copied into a tenant's rule, so two templates sharing
		// one would show identical rows in the rule list.
		if other, ok := seenName[x.Name]; ok {
			t.Errorf("template name %q used by both %s and %s", x.Name, other, x.Key)
		}
		seenName[x.Name] = x.Key
	}
	if len(tmpl) != 24 {
		t.Errorf("templates = %d, want 24", len(tmpl))
	}
}

func TestLoadFSValid(t *testing.T) {
	entries, err := loadOne(t, "a.yaml", validYAML)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := Templates(entries)
	if len(tmpl) != 1 || tmpl[0].Key != "t.a.down" || tmpl[0].Poller != "t.a" || tmpl[0].PollerName != "Tes" ||
		tmpl[0].Params.Value != "down" || tmpl[0].Params.Op != "==" || tmpl[0].Severity != "critical" {
		t.Errorf("templates = %+v", tmpl)
	}
}

func TestLoadFSScopeOS(t *testing.T) {
	entries, err := loadOne(t, "a.yaml", strings.Replace(validYAML, "scope: {all: true}", "scope: {os: [rgos]}", 1))
	if err != nil {
		t.Fatal(err)
	}
	if got := entries[0].Poller().Scope.OS; !slices.Equal(got, []string{"rgos"}) {
		t.Errorf("scope os = %v", got)
	}
}

func TestLoadFSIntEnumKeys(t *testing.T) {
	entries, err := loadOne(t, "a.yaml", validYAML)
	if err != nil {
		t.Fatal(err)
	}
	if got := entries[0].Definition.Fields[1].Enum["1"]; got != "down" {
		t.Errorf(`Enum["1"] = %q`, got)
	}
}

func TestLoadFSRejectsUnknownField(t *testing.T) {
	_, err := loadOne(t, "x.yaml", strings.Replace(validYAML, "interval: 300", "intervall: 300", 1))
	if err == nil {
		t.Fatal("no error")
	}
	for _, s := range []string{"x.yaml", "t.a", "intervall"} {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("error %q lacks %q", err, s)
		}
	}
}

func TestLoadFSRejectsDuplicateKey(t *testing.T) {
	_, err := LoadFS(fstest.MapFS{"a.yaml": {Data: []byte(validYAML)}, "b.yaml": {Data: []byte(validYAML)}})
	if err == nil || !strings.Contains(err.Error(), "t.a") {
		t.Fatalf("err = %v", err)
	}
}

func TestLoadFSRejectsMissingMIB(t *testing.T) {
	_, err := loadOne(t, "a.yaml", strings.Replace(validYAML, ", mib: X-MIB::note", "", 1))
	if err == nil || !strings.Contains(err.Error(), "note") {
		t.Fatalf("err = %v", err)
	}
}

func TestLoadFSRejectsBadAlert(t *testing.T) {
	const alert = `{key: down, name: Mati, field: status, op: "==", value: down, severity: critical}`
	cases := map[string]string{
		"hidden field":       `{key: x, name: X, field: raw, op: ">", threshold: 1, severity: warning}`,
		"not graphed":        `{key: x, name: X, field: note, op: "==", value: a, severity: warning}`,
		"value not in enum":  `{key: x, name: X, field: status, op: "==", value: mati, severity: warning}`,
		"enum with <":        `{key: x, name: X, field: status, op: "<", threshold: 1, severity: warning}`,
		"unknown severity":   `{key: x, name: X, field: status, op: "==", value: down, severity: fatal}`,
		"bad alert key":      `{key: X-1, name: X, field: status, op: "==", value: down, severity: warning}`,
		"unknown field name": `{key: x, name: X, field: nope, op: ">", threshold: 1, severity: warning}`,
	}
	for name, a := range cases {
		if _, err := loadOne(t, "a.yaml", strings.Replace(validYAML, alert, a, 1)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	dup := strings.Replace(validYAML, alert, alert+"\n    - "+alert, 1)
	if _, err := loadOne(t, "a.yaml", dup); err == nil {
		t.Error("duplicate alert key: no error")
	}
}

func TestLoadFSRejectsInvalidDefinition(t *testing.T) {
	if _, err := loadOne(t, "a.yaml", strings.Replace(validYAML, "version: 1", "version: 0", 1)); err == nil {
		t.Error("version 0: no error")
	}
	_, err := loadOne(t, "a.yaml", strings.Replace(validYAML, "interval: 300", "interval: 5", 1))
	if err == nil || !strings.Contains(err.Error(), "interval") {
		t.Errorf("interval 5: err = %v", err)
	}
}

func TestLoadFSUnquotedOIDHint(t *testing.T) {
	_, err := loadOne(t, "a.yaml", strings.Replace(validYAML, `oid: ".2"`, `oid: .2`, 1))
	if err == nil || !strings.Contains(err.Error(), "quote") {
		t.Fatalf("err = %v", err)
	}
}

// Spec 17.1: the unit of mtxrHotspotActiveUserValidTillTime is to be checked
// on RouterOS v6 and v7 before customers see it; it is stored meanwhile.
func TestHotspotValidUntilHidden(t *testing.T) {
	entries, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Key != "mikrotik.hotspot_active" {
			continue
		}
		for _, f := range e.Definition.Fields {
			if f.Name == "valid_until" {
				if !f.Hidden {
					t.Fatal("valid_until is shown before its unit was checked")
				}
				return
			}
		}
	}
	t.Fatal("mikrotik.hotspot_active.valid_until not found")
}

// evalField parses the named field's formula with every field of the poller
// allowed as a variable, and evaluates it.
func evalField(t *testing.T, entries []Entry, key, field string, vars map[string]float64) (float64, bool) {
	t.Helper()
	for _, e := range entries {
		if e.Key != key {
			continue
		}
		allowed := map[string]bool{}
		for _, f := range e.Definition.Fields {
			allowed[f.Name] = true
		}
		for _, f := range e.Definition.Fields {
			if f.Name != field {
				continue
			}
			expr, err := custompoll.ParseFormula(f.Formula, allowed)
			if err != nil {
				t.Fatalf("%s.%s: %v", key, field, err)
			}
			return expr.Eval(vars)
		}
		t.Fatalf("%s: field %s not found", key, field)
	}
	t.Fatalf("poller %s not found", key)
	return 0, false
}

func TestPackFormulas(t *testing.T) {
	entries, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		key, field string
		vars       map[string]float64
		want       float64
		ok         bool
	}{
		{"ruijie.optical", "rx_dbm", map[string]float64{"rx": -10000}, 0, false},
		{"ruijie.optical", "rx_dbm", map[string]float64{"rx": -612}, -6.12, true},
		{"ruijie.optical", "tx_dbm", map[string]float64{"tx": -10000}, 0, false},
		{"ruijie.optical", "temperature", map[string]float64{"temp_raw": 0}, 0, false},
		{"ruijie.optical", "temperature", map[string]float64{"temp_raw": 38}, 38, true},
		{"aruba.instant_aps", "memory", map[string]float64{"mem_total": 1000, "mem_free": 250}, 75, true},
		{"aruba.instant_aps", "memory", map[string]float64{"mem_total": 0, "mem_free": 0}, 0, false},
		{"aruba.instant_radios", "noise", map[string]float64{"noise_raw": 95}, -95, true},
		{"aruba.instant_radios", "noise", map[string]float64{"noise_raw": -92}, -92, true},
	}
	for _, c := range cases {
		got, ok := evalField(t, entries, c.key, c.field, c.vars)
		if ok != c.ok || (ok && math.Abs(got-c.want) > 1e-9) {
			t.Errorf("%s.%s%v = %v, %v; want %v, %v", c.key, c.field, c.vars, got, ok, c.want, c.ok)
		}
	}
}
