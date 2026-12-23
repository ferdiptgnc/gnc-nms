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

// PortThreshold returns the lowest threshold of the enabled if_util_high rules
// that apply to the device and cover the port, as the engine reads them. It
// returns false when there is none.
func PortThreshold(rules []store.Rule, d store.Device, ifIndex int) (float64, bool) {
	var th float64
	found := false
	for _, r := range rules {
		if r.Kind != KindIfUtilHigh || !r.Enabled || !appliesTo(r, d) || !wantPort(r, ifIndex) {
			continue
		}
		if !found || r.Params.Threshold < th {
			th, found = r.Params.Threshold, true
		}
	}
	return th, found
}
