package custompoll

import (
	"testing"

	"gncnms/internal/store"
)

func validScalar() store.Poller {
	return store.Poller{
		Key: "demo.dhcp_leases", Name: "Lease DHCP", Kind: "scalar", IntervalSeconds: 60, Enabled: true,
		Definition: store.PollerDefinition{
			Fields: []store.PollerField{{Name: "leases", OID: ".1.3.6.1.4.1.14988.1.1.6.1.0", Type: TypeGauge}},
			Graph:  []string{"leases"},
		},
		Scope: store.PollerScope{Vendors: []string{"MikroTik"}},
	}
}

func validTable() store.Poller {
	return store.Poller{
		Key: "demo.optical", Name: "Optik SFP", Kind: "table", IntervalSeconds: 300, Enabled: true,
		Definition: store.PollerDefinition{
			Table: ".1.3.6.1.4.1.14988.1.1.19.1.1",
			Fields: []store.PollerField{
				{Name: "name", OID: ".2", Type: TypeText},
				{Name: "rx", OID: ".10", Type: TypeGauge, Hidden: true},
				{Name: "status", OID: ".3", Type: TypeEnum, Enum: map[string]string{"1": "up", "2": "down"}},
				{Name: "rx_dbm", Formula: "rx/1000", Type: TypeGauge, Unit: "dBm"},
			},
			Label: "name", Graph: []string{"rx_dbm"}, Count: true, MaxRows: 2000,
		},
		Scope: store.PollerScope{DeviceIDs: []int64{4}},
	}
}

func TestValidate(t *testing.T) {
	if errs := Validate(validScalar()); errs != nil {
		t.Errorf("valid scalar: %v", errs)
	}
	if errs := Validate(validTable()); errs != nil {
		t.Errorf("valid table: %v", errs)
	}
	cases := []struct {
		name string
		edit func(p *store.Poller)
		key  string
	}{
		{"bad key", func(p *store.Poller) { p.Key = "Bad Key" }, "key"},
		{"interval too short", func(p *store.Poller) { p.IntervalSeconds = 59 }, "interval_seconds"},
		{"scalar with table", func(p *store.Poller) { *p = validScalar(); p.Definition.Table = ".1.3.6.1.2.1.2.2.1" }, "definition.table"},
		{"absolute oid in table", func(p *store.Poller) { p.Definition.Fields[0].OID = ".1.3.6.1.2.1.1.5.0" }, "definition.fields[0].oid"},
		{"duplicate field", func(p *store.Poller) { p.Definition.Fields[1].Name = "name"; p.Definition.Fields[3].Formula = "1" }, "definition.fields[1].name"},
		{"enum without map", func(p *store.Poller) {
			p.Definition.Fields = []store.PollerField{{Name: "status", OID: ".3", Type: TypeEnum}}
			p.Definition.Label, p.Definition.Graph = "", nil
		}, "definition.fields[0].enum"},
		{"formula on counter", func(p *store.Poller) {
			p.Definition.Fields = []store.PollerField{
				{Name: "name", OID: ".2", Type: TypeText},
				{Name: "octets", OID: ".10", Type: TypeCounter},
				{Name: "bits", Formula: "octets*8", Type: TypeGauge},
			}
			p.Definition.Graph = nil
		}, "definition.fields[2].formula"},
		{"graph on text", func(p *store.Poller) { p.Definition.Graph = []string{"name"} }, "definition.graph"},
		{"count on scalar", func(p *store.Poller) { *p = validScalar(); p.Definition.Count = true }, "definition.count"},
		{"max rows", func(p *store.Poller) { p.Definition.MaxRows = 6000 }, "definition.max_rows"},
		{"feeds clients", func(p *store.Poller) { p.Definition.FeedsClients = "x" }, "definition.feeds_clients"},
		{"blank os", func(p *store.Poller) { p.Scope.OS = []string{" "} }, "scope.os"},
		{"model glob", func(p *store.Poller) { p.Scope.Models = []string{"["} }, "scope.models"},
		{"empty name", func(p *store.Poller) { p.Name = " " }, "name"},
		{"bad kind", func(p *store.Poller) { p.Kind = "list" }, "kind"},
		{"no fields", func(p *store.Poller) { *p = validScalar(); p.Definition.Fields = nil; p.Definition.Graph = nil }, "definition.fields"},
		{"bad field name", func(p *store.Poller) { p.Definition.Fields[0].Name = "Name"; p.Definition.Label = "" }, "definition.fields[0].name"},
		{"bad type", func(p *store.Poller) { p.Definition.Fields[0].Type = "float" }, "definition.fields[0].type"},
		{"scalar oid relative", func(p *store.Poller) { *p = validScalar(); p.Definition.Fields[0].OID = "1" }, "definition.fields[0].oid"},
		{"missing oid", func(p *store.Poller) { p.Definition.Fields[0].OID = "" }, "definition.fields[0].oid"},
		{"formula with oid", func(p *store.Poller) { p.Definition.Fields[3].OID = ".11" }, "definition.fields[3].oid"},
		{"formula not gauge", func(p *store.Poller) { p.Definition.Fields[3].Type = TypeText; p.Definition.Graph = nil }, "definition.fields[3].type"},
		{"table entry missing", func(p *store.Poller) { p.Definition.Table = "" }, "definition.table"},
		{"label unknown", func(p *store.Poller) { p.Definition.Label = "nope" }, "definition.label"},
		{"graph unknown", func(p *store.Poller) { p.Definition.Graph = []string{"nope"} }, "definition.graph"},
		{"interval too long", func(p *store.Poller) { p.IntervalSeconds = 86401 }, "interval_seconds"},
		{"graph on hidden", func(p *store.Poller) { p.Definition.Graph = []string{"rx"} }, "definition.graph"},
		{"label hidden", func(p *store.Poller) { p.Definition.Fields[0].Hidden = true }, "definition.label"},
	}
	for _, c := range cases {
		p := validTable()
		c.edit(&p)
		errs := Validate(p)
		if _, ok := errs[c.key]; !ok || len(errs) != 1 {
			t.Errorf("%s: errors %v, want exactly key %q", c.name, errs, c.key)
		}
	}
	var err error = Validate(store.Poller{})
	if err == nil || err.Error() == "" {
		t.Errorf("Errors must implement error with a message")
	}
}

func TestDefaults(t *testing.T) {
	tb := store.Poller{Kind: "table"}
	Defaults(&tb)
	if tb.IntervalSeconds != 300 || tb.Definition.MaxRows != 2000 {
		t.Errorf("table defaults: interval %d, max_rows %d", tb.IntervalSeconds, tb.Definition.MaxRows)
	}
	sc := store.Poller{Kind: "scalar"}
	Defaults(&sc)
	if sc.IntervalSeconds != 60 || sc.Definition.MaxRows != 0 {
		t.Errorf("scalar defaults: interval %d, max_rows %d", sc.IntervalSeconds, sc.Definition.MaxRows)
	}
	kept := store.Poller{Kind: "table", IntervalSeconds: 120, Definition: store.PollerDefinition{MaxRows: 50}}
	Defaults(&kept)
	if kept.IntervalSeconds != 120 || kept.Definition.MaxRows != 50 {
		t.Errorf("defaults overwrote values: %+v", kept)
	}
}

func TestValidateIndexFields(t *testing.T) {
	macField := store.PollerField{Name: "mac", Type: TypeMAC, Index: "1-6"}
	withField := func(f store.PollerField) store.Poller {
		p := validTable()
		p.Definition.Fields = append(p.Definition.Fields, f)
		return p
	}
	const at = "definition.fields[4].index"
	cases := []struct {
		name string
		p    store.Poller
		key  string
	}{
		{"scalar", func() store.Poller {
			p := validScalar()
			p.Definition.Fields[0].Index = "1"
			p.Definition.Fields[0].OID = ""
			return p
		}(), "definition.fields[0].index"},
		{"with oid", withField(store.PollerField{Name: "x", Type: TypeGauge, Index: "1", OID: ".4"}), at},
		{"with formula", withField(store.PollerField{Name: "x", Type: TypeGauge, Index: "1", Formula: "rx/2"}), at},
		{"zero", withField(store.PollerField{Name: "x", Type: TypeGauge, Index: "0"}), at},
		{"reversed", withField(store.PollerField{Name: "x", Type: TypeText, Index: "6-1"}), at},
		{"too long", withField(store.PollerField{Name: "x", Type: TypeText, Index: "1-200"}), at},
		{"not a number", withField(store.PollerField{Name: "x", Type: TypeText, Index: "x"}), at},
		{"mac width", withField(store.PollerField{Name: "x", Type: TypeMAC, Index: "1-5"}), at},
		{"ip width", withField(store.PollerField{Name: "x", Type: TypeIP, Index: "1-3"}), at},
		{"gauge width", withField(store.PollerField{Name: "x", Type: TypeGauge, Index: "1-2"}), at},
		{"enum", withField(store.PollerField{Name: "x", Type: TypeEnum, Index: "1", Enum: map[string]string{"1": "a"}}), at},
		{"only index fields", func() store.Poller {
			p := validTable()
			p.Definition.Fields = []store.PollerField{macField}
			p.Definition.Label, p.Definition.Graph = "", nil
			return p
		}(), "definition.fields"},
	}
	for _, c := range cases {
		errs := Validate(c.p)
		if _, ok := errs[c.key]; !ok {
			t.Errorf("%s: want error on %s, got %v", c.name, c.key, errs)
		}
	}
	if errs := Validate(func() store.Poller {
		p := withField(macField)
		p.Definition.Label = "mac"
		return p
	}()); errs != nil {
		t.Errorf("mac index field as label: %v", errs)
	}
	if errs := Validate(withField(macField)); errs["definition.fields"] != "" {
		t.Errorf("table with OID fields flagged: %v", errs)
	}
}
