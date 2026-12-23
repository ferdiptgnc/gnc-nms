package alerting

import (
	"maps"
	"testing"

	"gncnms/internal/store"
)

func TestThresholdsLowestApplicableWins(t *testing.T) {
	rule := func(kind string, th float64, enabled bool, tags ...string) store.Rule {
		return store.Rule{Kind: kind, Enabled: enabled, Params: store.RuleParams{Threshold: th}, Scope: store.RuleScope{Tags: tags}}
	}
	rules := []store.Rule{
		rule(KindIfUtilHigh, 80, true, "core"),
		rule(KindIfUtilHigh, 90, true),
		rule(KindIfUtilHigh, 10, false), // disabled
		rule(KindCPUHigh, 85, true),
		rule(KindMemHigh, 95, true, "core"),
		rule(KindTempHigh, 70, true, "other"),
		rule(KindPortDown, 1, true),
		rule(KindICMPLoss, 5, true),
	}
	for _, c := range []struct {
		name string
		tags []string
		want map[string]float64
	}{
		{"core", []string{"core"}, map[string]float64{"if_util_high": 80, "cpu_high": 85, "mem_high": 95}},
		{"untagged", nil, map[string]float64{"if_util_high": 90, "cpu_high": 85}},
	} {
		if got := Thresholds(rules, store.Device{ID: 1, Tags: c.tags}); !maps.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
