package metrics

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestWriteFormat(t *testing.T) {
	var body, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body, path = string(b), r.URL.Path
		w.WriteHeader(204)
	}))
	defer srv.Close()
	ts := time.UnixMilli(1700000000000)
	err := NewVM(srv.URL).Write(context.Background(), []Sample{
		{Name: "gnc_cpu_percent", Labels: map[string]string{"tenant": "2", "device": "5", "sensor": "0"}, Value: 23, TS: ts},
		{Name: "gnc_temperature_celsius", Labels: map[string]string{"tenant": "2", "descr": `Inlet "A"\x`}, Value: 41.5, TS: ts},
	})
	if err != nil {
		t.Fatal(err)
	}
	if path != "/api/v1/import/prometheus" {
		t.Fatalf("path %s", path)
	}
	want := "gnc_cpu_percent{device=\"5\",sensor=\"0\",tenant=\"2\"} 23 1700000000000\n" +
		"gnc_temperature_celsius{descr=\"Inlet \\\"A\\\"\\\\x\",tenant=\"2\"} 41.5 1700000000000\n"
	if body != want {
		t.Fatalf("body:\n%s\nwant:\n%s", body, want)
	}
}

func TestWriteEscapesLabelValues(t *testing.T) {
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.WriteHeader(204)
	}))
	defer srv.Close()
	err := NewVM(srv.URL).Write(context.Background(), []Sample{
		{Name: "gnc_poller_value", Labels: map[string]string{"label": "a\"}\nb", "poller": "k"}, Value: 1, TS: time.UnixMilli(1)},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `gnc_poller_value{label="a\"}\nb",poller="k"} 1 1` + "\n"
	if body != want {
		t.Fatalf("body:\n%s\nwant:\n%s", body, want)
	}
}

func TestWriteReportsServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	defer srv.Close()
	err := NewVM(srv.URL).Write(context.Background(), []Sample{{Name: "x", Value: 1, TS: time.Now()}})
	if err == nil {
		t.Fatal("expected error on 500")
	}
}

func TestBuildPromQLInjectsTenant(t *testing.T) {
	for _, kind := range Kinds {
		exprs, err := BuildPromQL(Query{TenantID: 2, DeviceID: 5, Kind: kind, IfIndex: 3, Poller: "p", Field: "f", Step: time.Minute})
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		for _, e := range exprs {
			if !strings.Contains(e.PromQL, `tenant="2"`) || !strings.Contains(e.PromQL, `device="5"`) {
				t.Fatalf("%s: tenant/device filter missing: %s", kind, e.PromQL)
			}
		}
	}
	exprs, _ := BuildPromQL(Query{TenantID: 2, DeviceID: 5, Kind: "traffic", IfIndex: 3, Step: time.Minute})
	if len(exprs) != 2 || !strings.Contains(exprs[0].PromQL, `ifindex="3"`) || exprs[0].Label != "in" || exprs[1].Label != "out" {
		t.Fatalf("traffic exprs %+v", exprs)
	}
	// Discards are read like errors: a per-minute rate of each direction of one port.
	exprs, err := BuildPromQL(Query{TenantID: 2, DeviceID: 5, Kind: "discards", IfIndex: 3, Step: time.Minute})
	want := []Expr{
		{"in", `rate(gnc_if_in_discards_total{tenant="2",device="5",ifindex="3"}[180s]) * 60`},
		{"out", `rate(gnc_if_out_discards_total{tenant="2",device="5",ifindex="3"}[180s]) * 60`},
	}
	if err != nil || !reflect.DeepEqual(exprs, want) {
		t.Fatalf("discards exprs %+v %v", exprs, err)
	}
	if _, err := BuildPromQL(Query{TenantID: 2, DeviceID: 5, Kind: "drop table"}); err == nil {
		t.Fatal("unknown kind must error")
	}
	if _, err := BuildPromQL(Query{DeviceID: 5, Kind: "cpu"}); err == nil {
		t.Fatal("missing tenant must error")
	}
}

func TestRangeParses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/query_range" || r.URL.Query().Get("step") != "60" {
			t.Errorf("bad request %s", r.URL)
		}
		io.WriteString(w, `{"status":"success","data":{"resultType":"matrix","result":[
		 {"metric":{"sensor":"1","descr":"CPU 1"},"values":[[1700000000,"12.5"],[1700000060,"NaN"],[1700000120,"14"]]}]}}`)
	}))
	defer srv.Close()
	now := time.Unix(1700000200, 0)
	series, err := NewVM(srv.URL).Range(context.Background(), Query{TenantID: 1, DeviceID: 1, Kind: "cpu", Start: now.Add(-time.Hour), End: now, Step: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if len(series) != 1 || series[0].Label != "CPU 1" || len(series[0].Points) != 2 || series[0].Points[1] != [2]float64{1700000120, 14} {
		t.Fatalf("series %+v", series)
	}
}

func TestRangeFor(t *testing.T) {
	now := time.Unix(1700000000, 0)
	s, e, step, err := RangeFor("24h", now)
	if err != nil || e != now || s != now.Add(-24*time.Hour) || step != 5*time.Minute {
		t.Fatalf("24h: %v %v %v %v", s, e, step, err)
	}
	if _, _, _, err := RangeFor("99y", now); err == nil {
		t.Fatal("unknown range must error")
	}
}

// VictoriaMetrics rounds start and end down to a multiple of step when its
// rollup cache may be used, which drops the newest partial step: up to 5
// minutes on the 24-hour chart and 2 hours on the 30-day one.
func TestRangeKeepsTheNewestPartialStep(t *testing.T) {
	now := time.Unix(1700000250, 0)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("nocache") != "1" {
			t.Errorf("query without nocache=1: %s", r.URL)
		}
		if q.Get("end") != "1700000250" {
			t.Errorf("end = %s, want the unaligned 1700000250", q.Get("end"))
		}
		io.WriteString(w, `{"status":"success","data":{"resultType":"matrix","result":[]}}`)
	}))
	defer srv.Close()
	if _, err := NewVM(srv.URL).Range(context.Background(), Query{TenantID: 1, DeviceID: 1, Kind: "cpu", Start: now.Add(-24 * time.Hour), End: now, Step: 5 * time.Minute}); err != nil {
		t.Fatal(err)
	}
}

func TestPromQLPoller(t *testing.T) {
	base := Query{TenantID: 1, DeviceID: 2, Poller: "mikrotik.optical", Field: "rx_dbm", Step: time.Minute}
	cases := []struct{ kind, want string }{
		{"poller", `gnc_poller_value{tenant="1",device="2",poller="mikrotik.optical",field="rx_dbm"}`},
		{"poller_counter", `rate(gnc_poller_counter{tenant="1",device="2",poller="mikrotik.optical",field="rx_dbm"}[180s])`},
		{"poller_rows", `gnc_poller_rows{tenant="1",device="2",poller="mikrotik.optical"}`},
	}
	for _, c := range cases {
		q := base
		q.Kind = c.kind
		exprs, err := BuildPromQL(q)
		if err != nil {
			t.Fatalf("%s: %v", c.kind, err)
		}
		if len(exprs) != 1 || exprs[0].PromQL != c.want || exprs[0].Label != "" {
			t.Fatalf("%s: got %+v, want %s", c.kind, exprs, c.want)
		}
	}
	rows := base
	rows.Kind, rows.Field = "poller_rows", ""
	if _, err := BuildPromQL(rows); err != nil {
		t.Fatalf("poller_rows needs no field: %v", err)
	}
	bad := []Query{
		{Poller: `a"}`, Field: "rx_dbm", Kind: "poller"},
		{Poller: "mikrotik.optical", Field: "X", Kind: "poller"},
		{Poller: "mikrotik.optical", Field: `rx"}`, Kind: "poller_counter"},
		{Poller: "", Field: "rx_dbm", Kind: "poller"},
		{Poller: "mikrotik.optical", Field: "", Kind: "poller"},
		{Poller: `a"}`, Kind: "poller_rows"},
	}
	for _, q := range bad {
		q.TenantID, q.DeviceID, q.Step = 1, 2, time.Minute
		if exprs, err := BuildPromQL(q); err == nil {
			t.Fatalf("%+v must error, got %+v", q, exprs)
		}
	}
}

func TestRangePollerLabels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"status":"success","data":{"resultType":"matrix","result":[
		 {"metric":{"row":"7","label":"sfp1"},"values":[[1700000000,"-3.5"]]},
		 {"metric":{"row":"8"},"values":[[1700000000,"-4"]]}]}}`)
	}))
	defer srv.Close()
	got, err := NewVM(srv.URL).Range(context.Background(), Query{TenantID: 1, DeviceID: 2, Kind: "poller", Poller: "mikrotik.optical", Field: "rx_dbm", Step: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Label != "sfp1" || got[1].Label != "8" {
		t.Fatalf("labels %+v", got)
	}
}

func TestBuildSparklineQuery(t *testing.T) {
	for kind, want := range map[string]string{
		"rtt":    `gnc_icmp_rtt_ms{device=~"3|7"}`,
		"cpu":    `avg by (device)(gnc_cpu_percent{device=~"3|7"})`,
		"memory": `gnc_mem_used_percent{device=~"3|7"}`,
	} {
		if got, err := BuildSparklineQuery(kind, []int64{3, 7}); err != nil || got != want {
			t.Errorf("%s: %q %v, want %q", kind, got, err, want)
		}
	}
	for _, c := range []struct {
		kind string
		ids  []int64
	}{{"traffic", []int64{1}}, {"", []int64{1}}, {"rtt", nil}, {"rtt", []int64{0}}} {
		if got, err := BuildSparklineQuery(c.kind, c.ids); err == nil {
			t.Errorf("%q %v: %q, want error", c.kind, c.ids, got)
		}
	}
}

func TestSparklinesGroupsByDevice(t *testing.T) {
	var query, step string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query, step = r.URL.Query().Get("query"), r.URL.Query().Get("step")
		// device 3 has two memory pools: one line, the fuller pool wins
		io.WriteString(w, `{"status":"success","data":{"result":[
			{"metric":{"device":"3","sensor":"1"},"values":[[20,"10"],[30,"80"]]},
			{"metric":{"device":"3","sensor":"2"},"values":[[10,"50"],[20,"40"],[30,"NaN"]]},
			{"metric":{"device":"7"},"values":[[10,"5"]]}]}}`)
	}))
	defer srv.Close()
	got, err := NewVM(srv.URL).Sparklines(context.Background(), []int64{3, 7}, "memory", time.Unix(0, 0), time.Unix(60, 0), 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	want := map[int64][][2]float64{3: {{10, 50}, {20, 40}, {30, 80}}, 7: {{10, 5}}}
	if !reflect.DeepEqual(got, want) || query != `gnc_mem_used_percent{device=~"3|7"}` || step != "300" {
		t.Fatalf("got %v (query %s step %s)", got, query, step)
	}
}
