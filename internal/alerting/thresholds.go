package alerting

import "gncnms/internal/store"

// Thresholds returns, per graphable rule kind, the lowest threshold of the
// enabled rules that apply to the device. A kind without such a rule is absent.
// An if_util_high rule limited to some ports is not a device-wide value and is
// left out; the other kinds ignore Params.Ports, as the engine does.
func Thresholds(rules []store.Rule, d store.Device) map[string]float64 {
	out := map[string]float64{}
	for _, r := range rules {
		switch r.Kind {
		case KindIfUtilHigh, KindCPUHigh, KindMemHigh, KindTempHigh:
		default:
			continue
		}
		if !r.Enabled || !appliesTo(r, d) {
			continue
		}
		if r.Kind == KindIfUtilHigh && len(r.Params.Ports) > 0 {
			continue
		}
		if cur, ok := out[r.Kind]; !ok || r.Params.Threshold < cur {
			out[r.Kind] = r.Params.Threshold
		}
	}
	return out
}
