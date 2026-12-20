package alerting

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"gncnms/internal/custompoll"
	"gncnms/internal/status"
	"gncnms/internal/store"
)

var optical = store.Poller{ID: 1, Key: "demo.optical", Name: "Optik SFP", Kind: "table",
	Definition: store.PollerDefinition{Label: "name", Fields: []store.PollerField{
		{Name: "name", Type: "text"}, {Name: "rx_dbm", Type: "gauge"}, {Name: "status", Type: "enum"}}}}

var weakRule = store.Rule{Name: "Sinyal SFP lemah", Kind: KindPollerValue, Severity: "warning", Enabled: true,
	Params: store.RuleParams{Poller: "demo.optical", Field: "rx_dbm", Op: "<", Threshold: -25}}

func (f *fixture) custom(at time.Duration, rows ...custompoll.Row) custompoll.Outcome {
	return custompoll.Outcome{Device: f.dev, Poller: optical, Result: custompoll.RunResult{Rows: rows}, At: f.t0.Add(at)}
}

func sfp(idx, name string, rx float64) custompoll.Row {
	return custompoll.Row{Index: idx, Values: map[string]any{"name": name, "rx_dbm": rx}}
}

func TestValidatePollerValue(t *testing.T) {
	rule := func(p store.RuleParams) store.Rule { return store.Rule{Kind: KindPollerValue, Params: p} }
	good := []store.RuleParams{
		{Poller: "demo.optical", Field: "rx_dbm", Op: "<", Threshold: -25},
		{Poller: "demo.optical", Field: "rx_dbm", Op: ">", Threshold: 0},
		{Poller: "demo.optical", Field: "rx_dbm", Op: ">=", Threshold: 3},
		{Poller: "demo.optical", Field: "rx_dbm", Op: "<="},
		{Poller: "demo.optical", Field: "status", Op: "==", Value: "up"},
		{Poller: "demo.optical", Field: "status", Op: "!=", Value: "up"},
	}
	for _, p := range good {
		if err := Validate(rule(p)); err != nil {
			t.Fatalf("%+v: %v", p, err)
		}
	}
	bad := []store.RuleParams{
		{Field: "rx_dbm", Op: "<", Threshold: -25},
		{Poller: "Demo Optical", Field: "rx_dbm", Op: "<"},
		{Poller: "demo.optical", Op: "<"},
		{Poller: "demo.optical", Field: "RX", Op: "<"},
		{Poller: "demo.optical", Field: "rx_dbm"},
		{Poller: "demo.optical", Field: "rx_dbm", Op: "=~"},
		{Poller: "demo.optical", Field: "status", Op: ">", Value: "up"},
		{Poller: "demo.optical", Field: "rx_dbm", Op: "<", ForSeconds: -1},
	}
	for _, p := range bad {
		if err := Validate(rule(p)); err == nil {
			t.Fatalf("%+v must be rejected", p)
		}
	}
}

func TestHandleCustomTableRows(t *testing.T) {
	f := setup(t, weakRule)
	ctx := context.Background()
	f.eng.HandleCustom(ctx, f.custom(0, sfp("1", "sfp1", -3), sfp("2", "sfp2", -27.5)))
	as := f.open(t)
	if len(as) != 1 || as[0].Subject != fmt.Sprintf("poller_value:%d:demo.optical:rx_dbm:2", f.dev.ID) {
		t.Fatalf("open alerts %+v", as)
	}
	if f.rec.count() != 1 {
		t.Fatalf("dispatches = %d, want 1", f.rec.count())
	}
	m := f.rec.last()
	if !strings.Contains(m.Title, "NILAI POLLER") || !strings.Contains(m.Title, "Optik SFP sfp2") {
		t.Fatalf("title %q", m.Title)
	}
	if !strings.Contains(m.Body, "nilai rx_dbm = -27.5 (batas < -25)") {
		t.Fatalf("body %q", m.Body)
	}
	f.eng.HandleCustom(ctx, f.custom(5*time.Minute, sfp("1", "sfp1", -3), sfp("2", "sfp2", -10)))
	if as := f.open(t); len(as) != 0 {
		t.Fatalf("still open %+v", as)
	}
	if m := f.rec.last(); f.rec.count() != 2 || !m.Resolved || !strings.Contains(m.Title, "sfp2") {
		t.Fatalf("resolved message %d %+v", f.rec.count(), m)
	}
}

func TestHandleCustomEnumOutsideMap(t *testing.T) {
	f := setup(t, store.Rule{Name: "Status bukan up", Kind: KindPollerValue, Severity: "critical", Enabled: true,
		Params: store.RuleParams{Poller: "demo.optical", Field: "status", Op: "!=", Value: "up"}})
	f.eng.HandleCustom(context.Background(), f.custom(0,
		custompoll.Row{Index: "5", Values: map[string]any{"name": "ke-cabang-a", "status": "3"}},
		custompoll.Row{Index: "6", Values: map[string]any{"name": "ke-cabang-b", "status": "up"}}))
	as := f.open(t)
	if len(as) != 1 || !strings.HasSuffix(as[0].Subject, ":status:5") || !strings.Contains(as[0].Title, "ke-cabang-a") {
		t.Fatalf("open alerts %+v", as)
	}
}

func TestHandleCustomForSeconds(t *testing.T) {
	r := weakRule
	r.Params.ForSeconds = 120
	f := setup(t, r)
	ctx := context.Background()
	f.eng.HandleCustom(ctx, f.custom(0, sfp("2", "sfp2", -30)))
	f.eng.HandleCustom(ctx, f.custom(time.Minute, sfp("2", "sfp2", -30)))
	if as := f.open(t); len(as) != 0 {
		t.Fatalf("fired before for_seconds: %+v", as)
	}
	f.eng.HandleCustom(ctx, f.custom(2*time.Minute, sfp("2", "sfp2", -30)))
	if as := f.open(t); len(as) != 1 {
		t.Fatalf("not fired after for_seconds: %+v", as)
	}
}

func TestHandleCustomVanishedRowClosesSilently(t *testing.T) {
	f := setup(t, weakRule)
	ctx := context.Background()
	f.eng.HandleCustom(ctx, f.custom(0, sfp("1", "sfp1", -3), sfp("2", "sfp2", -27.5)))
	f.eng.HandleCustom(ctx, f.custom(time.Minute, sfp("1", "sfp1", -3)))
	if as := f.open(t); len(as) != 0 {
		t.Fatalf("still open %+v", as)
	}
	if f.rec.count() != 1 {
		t.Fatalf("dispatches = %d, want 1 (no resolve notice)", f.rec.count())
	}
}

func TestHandleCustomRunErrorIsUnknown(t *testing.T) {
	f := setup(t, weakRule)
	ctx := context.Background()
	f.eng.HandleCustom(ctx, f.custom(0, sfp("2", "sfp2", -27.5)))
	o := f.custom(time.Minute)
	o.Result.Err = errors.New("timeout")
	f.eng.HandleCustom(ctx, o)
	if as := f.open(t); len(as) != 1 || f.rec.count() != 1 {
		t.Fatalf("run error changed state: %+v, %d dispatches", as, f.rec.count())
	}
}

func TestHandleCustomOtherPollerIgnored(t *testing.T) {
	f := setup(t, weakRule)
	ctx := context.Background()
	f.eng.HandleCustom(ctx, f.custom(0, sfp("2", "sfp2", -27.5)))
	o := f.custom(time.Minute)
	o.Poller.Key = "demo.other"
	f.eng.HandleCustom(ctx, o)
	if as := f.open(t); len(as) != 1 {
		t.Fatalf("another poller's run closed the alert: %+v", as)
	}
}

func TestHandleOutcomeLeavesPollerAlerts(t *testing.T) {
	f := setup(t, weakRule, downRule)
	ctx := context.Background()
	f.eng.HandleCustom(ctx, f.custom(0, sfp("2", "sfp2", -27.5)))
	f.eng.HandleOutcome(ctx, f.outcome(time.Minute, status.Up))
	if as := f.open(t); len(as) != 1 {
		t.Fatalf("health poll closed the poller alert: %+v", as)
	}
}

func TestReconcilePollersClosesAlertsOfDroppedPollers(t *testing.T) {
	f := setup(t, weakRule, downRule)
	ctx := context.Background()
	f.eng.HandleCustom(ctx, f.custom(0, sfp("2", "sfp2", -27.5)))
	f.eng.HandleOutcome(ctx, f.outcome(0, status.Down))
	f.eng.HandleOutcome(ctx, f.outcome(10*time.Minute, status.Down))
	before := f.open(t)
	if len(before) != 2 {
		t.Fatalf("setup: open %+v", before)
	}
	sent := f.rec.count()
	// still assigned: nothing changes
	f.eng.ReconcilePollers(ctx, map[int64]map[string]bool{f.dev.ID: {"demo.optical": true}}, f.t0.Add(11*time.Minute))
	if as := f.open(t); len(as) != 2 {
		t.Fatalf("assigned poller's alert closed: %+v", as)
	}
	// the poller no longer runs on the device: its alert closes silently,
	// the device_down alert stays
	f.eng.ReconcilePollers(ctx, map[int64]map[string]bool{}, f.t0.Add(12*time.Minute))
	as := f.open(t)
	if len(as) != 1 || strings.HasPrefix(as[0].Subject, "poller_value:") {
		t.Fatalf("open after drop %+v", as)
	}
	if f.rec.count() != sent {
		t.Fatalf("dispatches = %d, want %d (no resolve notice)", f.rec.count(), sent)
	}
}
