package alerting

import (
	"testing"

	"gncnms/internal/store"
)

func TestPortThreshold(t *testing.T) {
	d := store.Device{ID: 7, Tags: []string{"core"}}
	rule := func(kind string, th float64, ports []int, scope store.RuleScope, enabled bool) store.Rule {
		return store.Rule{Kind: kind, Enabled: enabled, Scope: scope, Params: store.RuleParams{Threshold: th, Ports: ports}}
	}
	rules := []store.Rule{
		rule(KindIfUtilHigh, 70, nil, store.RuleScope{}, true),
		rule(KindIfUtilHigh, 60, []int{2}, store.RuleScope{Tags: []string{"core"}}, true),
		rule(KindIfUtilHigh, 10, nil, store.RuleScope{DeviceIDs: []int64{8}}, true), // other device
		rule(KindIfUtilHigh, 20, nil, store.RuleScope{}, false),                     // off
		rule(KindIfErrors, 5, nil, store.RuleScope{}, true),                         // other kind
	}
	for ifIndex, want := range map[int]float64{1: 70, 2: 60} {
		if got, ok := PortThreshold(rules, d, ifIndex); !ok || got != want {
			t.Errorf("port %d: %v %v, want %v", ifIndex, got, ok, want)
		}
	}
	if got, ok := PortThreshold(rules[2:], d, 1); ok {
		t.Errorf("no applicable rule: %v", got)
	}
}
