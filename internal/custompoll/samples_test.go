package custompoll

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"gncnms/internal/metrics"
	"gncnms/internal/store"
)

var sampleAt = time.UnixMilli(1700000000000)

func sampleDevice() store.Device { return store.Device{ID: 5, TenantID: 2, Hostname: "rb-a"} }

func byName(ss []metrics.Sample, name string) []metrics.Sample {
	var out []metrics.Sample
	for _, s := range ss {
		if s.Name == name {
			out = append(out, s)
		}
	}
	return out
}

func tableResult(n int, label func(i int) any) RunResult {
	var rows []Row
	for i := 1; i <= n; i++ {
		rows = append(rows, Row{Index: fmt.Sprint(i), Values: map[string]any{"name": label(i), "rx_dbm": -7.5, "octets": 1000.0}})
	}
	return RunResult{Rows: rows}
}

func countedTable() store.Poller {
	p := opticalPoller(2000)
	p.Definition.Fields = append(p.Definition.Fields, store.PollerField{Name: "octets", OID: ".11", Type: TypeCounter})
	p.Definition.Graph = []string{"rx_dbm", "octets"}
	p.Definition.Count = true
	return p
}

func TestSamplesNames(t *testing.T) {
	r := tableResult(2, func(i int) any { return fmt.Sprintf("sfp%d", i) })
	out, limited := Samples(sampleDevice(), countedTable(), r, sampleAt, NewBudget(100))
	if limited {
		t.Error("not limited expected")
	}
	gauges, counters, counts := byName(out, "gnc_poller_value"), byName(out, "gnc_poller_counter"), byName(out, "gnc_poller_rows")
	if len(gauges) != 2 || len(counters) != 2 || len(counts) != 1 || len(out) != 5 {
		t.Fatalf("samples: %+v", out)
	}
	g := gauges[0]
	want := map[string]string{"tenant": "2", "device": "5", "poller": "demo.optical", "field": "rx_dbm", "row": "1", "label": "sfp1"}
	if fmt.Sprint(g.Labels) != fmt.Sprint(want) || g.Value != -7.5 || !g.TS.Equal(sampleAt) {
		t.Errorf("gauge sample = %+v, want labels %v", g, want)
	}
	if counters[1].Labels["field"] != "octets" || counters[1].Labels["row"] != "2" {
		t.Errorf("counter sample = %+v", counters[1])
	}
	c := counts[0]
	if c.Value != 2 || fmt.Sprint(c.Labels) != fmt.Sprint(map[string]string{"tenant": "2", "device": "5", "poller": "demo.optical"}) {
		t.Errorf("count sample = %+v", c)
	}

	sc := scalarPoller("demo.dhcp_leases", ".1.3.6.1.4.1.14988.1.1.6.1", 1)
	sc.Definition.Graph = []string{"f1"}
	out, _ = Samples(sampleDevice(), sc, RunResult{Rows: []Row{{Index: "0", Values: map[string]any{"f1": 17.0}}}}, sampleAt, NewBudget(100))
	if len(out) != 1 || out[0].Labels["row"] != "0" || out[0].Value != 17 {
		t.Fatalf("scalar samples: %+v", out)
	}
	if _, ok := out[0].Labels["label"]; ok {
		t.Errorf("scalar sample must not carry a label label: %v", out[0].Labels)
	}
}

func TestSamplesRowCap(t *testing.T) {
	r := tableResult(250, func(i int) any { return fmt.Sprintf("q%d", i) })
	p := countedTable()
	p.Definition.Graph = []string{"rx_dbm"}
	out, limited := Samples(sampleDevice(), p, r, sampleAt, NewBudget(10000))
	if !limited {
		t.Error("250 rows must be limited")
	}
	if n := len(byName(out, "gnc_poller_value")); n != MaxGraphRows {
		t.Errorf("series = %d, want %d", n, MaxGraphRows)
	}
	if counts := byName(out, "gnc_poller_rows"); len(counts) != 1 || counts[0].Value != 250 {
		t.Errorf("row count = %+v", counts)
	}
}

func TestSamplesRowCapWithoutGraphIsNotLimited(t *testing.T) {
	r := tableResult(250, func(i int) any { return fmt.Sprintf("q%d", i) })
	p := countedTable()
	p.Definition.Graph = nil
	out, limited := Samples(sampleDevice(), p, r, sampleAt, NewBudget(10000))
	if limited {
		t.Error("a table without graph fields drops no series, so it is not limited")
	}
	if len(out) != 1 {
		t.Errorf("samples = %d, want only the row count", len(out))
	}
}

func TestSamplesBudget(t *testing.T) {
	r := tableResult(30, func(i int) any { return "x" })
	p := opticalPoller(2000)
	out, limited := Samples(sampleDevice(), p, r, sampleAt, NewBudget(10))
	if len(out) != 10 || !limited {
		t.Fatalf("samples = %d, limited = %v; want 10, true", len(out), limited)
	}
	out, limited = Samples(sampleDevice(), p, r, sampleAt, NewBudget(0))
	if len(out) != 0 || !limited {
		t.Fatalf("empty budget: %d samples, limited = %v", len(out), limited)
	}
}

func TestSamplesLabelSanitized(t *testing.T) {
	nasty := "a\"}\nb\r\x01\xff" + strings.Repeat("é", 100)
	r := tableResult(1, func(int) any { return nasty })
	out, _ := Samples(sampleDevice(), opticalPoller(2000), r, sampleAt, NewBudget(10))
	if len(out) != 1 {
		t.Fatalf("samples: %+v", out)
	}
	l := out[0].Labels["label"]
	if !utf8.ValidString(l) || strings.ContainsAny(l, "\n\r\x01") || utf8.RuneCountInString(l) > 64 {
		t.Errorf("label not sanitized: %q (%d runes)", l, utf8.RuneCountInString(l))
	}
	if !strings.HasPrefix(l, `a"}`) {
		t.Errorf("label lost its text: %q", l)
	}
}

func TestSamplesSkipNil(t *testing.T) {
	r := RunResult{Rows: []Row{
		{Index: "1", Values: map[string]any{"name": "sfp1", "rx_dbm": nil}},
		{Index: "2", Values: map[string]any{"name": nil, "rx_dbm": -3.0}},
	}}
	out, limited := Samples(sampleDevice(), opticalPoller(2000), r, sampleAt, NewBudget(10))
	if limited || len(out) != 1 || out[0].Labels["row"] != "2" {
		t.Fatalf("samples: %+v", out)
	}
	if _, ok := out[0].Labels["label"]; ok {
		t.Errorf("nil label value must not produce a label: %v", out[0].Labels)
	}
	if out, _ := Samples(sampleDevice(), opticalPoller(2000), RunResult{Err: fmt.Errorf("timeout")}, sampleAt, NewBudget(10)); len(out) != 0 {
		t.Errorf("failed run produced samples: %+v", out)
	}
}
