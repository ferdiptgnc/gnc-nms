package alerting

import (
	"errors"
	"fmt"
	"slices"
	"strconv"

	"gncnms/internal/poller"
	"gncnms/internal/status"
	"gncnms/internal/store"
)

// Rule kinds.
const (
	KindDeviceDown  = "device_down"
	KindPortDown    = "port_down"
	KindCPUHigh     = "cpu_high"
	KindMemHigh     = "mem_high"
	KindTempHigh    = "temp_high"
	KindIfUtilHigh  = "if_util_high"
	KindIfErrors    = "if_errors"
	KindICMPLoss    = "icmp_loss"
	KindICMPRTTHigh = "icmp_rtt_high"
)

// Kinds lists every supported rule kind.
var Kinds = []string{KindDeviceDown, KindPortDown, KindCPUHigh, KindMemHigh, KindTempHigh,
	KindIfUtilHigh, KindIfErrors, KindICMPLoss, KindICMPRTTHigh}

// Params tunes a rule (alias of the stored shape).
type Params = store.RuleParams

// needsThreshold reports kinds whose condition compares against Threshold.
func needsThreshold(kind string) bool { return kind != KindDeviceDown && kind != KindPortDown }

// Validate checks a rule before it is stored.
func Validate(r store.Rule) error {
	if !slices.Contains(Kinds, r.Kind) {
		return fmt.Errorf("jenis aturan tidak dikenal: %q", r.Kind)
	}
	if r.Params.ForSeconds < 0 || r.Params.ForSeconds > 86400 {
		return errors.New("for_seconds harus 0..86400")
	}
	if needsThreshold(r.Kind) && r.Params.Threshold <= 0 {
		return errors.New("threshold harus lebih dari 0")
	}
	return nil
}

// DefaultRules are created for every new tenant.
func DefaultRules(tenantID int64) []store.Rule {
	return []store.Rule{
		{TenantID: tenantID, Name: "Perangkat down", Kind: KindDeviceDown, Severity: "critical", Enabled: true},
		{TenantID: tenantID, Name: "Port down", Kind: KindPortDown, Severity: "warning", Enabled: false},
		{TenantID: tenantID, Name: "CPU tinggi", Kind: KindCPUHigh, Severity: "warning", Enabled: true,
			Params: store.RuleParams{Threshold: 90, ForSeconds: 300}},
	}
}

// appliesTo reports whether a rule's scope covers the device.
func appliesTo(r store.Rule, d store.Device) bool {
	s := r.Scope
	if len(s.DeviceIDs) == 0 && len(s.Tags) == 0 {
		return true
	}
	if slices.Contains(s.DeviceIDs, d.ID) {
		return true
	}
	for _, t := range s.Tags {
		if slices.Contains(d.Tags, t) {
			return true
		}
	}
	return false
}

// check is one evaluated condition for one subject.
type check struct {
	subject string
	known   bool // false: cannot tell this cycle (leave state as is)
	firing  bool
	portID  *int64
	label   string // port or sensor name, "" for device-level
	detail  string // Indonesian description of the value
}

func portLabel(p store.Port) string {
	if p.Alias != "" && p.Alias != p.Name {
		return p.Name + " (" + p.Alias + ")"
	}
	return p.Name
}

func portID(p store.Port) *int64 {
	if p.ID == 0 {
		return nil
	}
	id := p.ID
	return &id
}

func wantPort(r store.Rule, ifIndex int) bool {
	return len(r.Params.Ports) == 0 || slices.Contains(r.Params.Ports, ifIndex)
}

func fmtNum(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func forText(p Params) string {
	if p.ForSeconds <= 0 {
		return ""
	}
	return " selama " + durationText(secondsDur(p.ForSeconds))
}

// evaluate computes the checks of one rule for one poll outcome. skipped
// means the whole rule could not be evaluated this cycle.
func evaluate(r store.Rule, o poller.Outcome, prev *poller.Result) (checks []check, skipped bool) {
	d, res := o.Device, o.Result
	sub := func(parts ...string) string {
		s := r.Kind + ":" + strconv.FormatInt(d.ID, 10)
		for _, p := range parts {
			s += ":" + p
		}
		return s
	}
	th := r.Params.Threshold
	switch r.Kind {
	case KindDeviceDown:
		switch o.State.Status {
		case status.Down:
			return []check{{subject: sub(), known: true, firing: true, detail: reasonText(o.State.Reason)}}, false
		case status.Up:
			return []check{{subject: sub(), known: true}}, false
		}
		return nil, true // warning (not yet confirmed), flapping, unreachable, unknown

	case KindICMPRTTHigh:
		if !res.ICMPOK {
			return nil, true
		}
		return []check{{subject: sub(), known: true, firing: res.RTTms > th,
			detail: fmt.Sprintf("Latensi ICMP %.1f ms (batas %s ms%s)", res.RTTms, fmtNum(th), forText(r.Params))}}, false

	case KindICMPLoss:
		if res.Loss >= 1 { // total loss is device_down's business (or ICMP is filtered)
			return nil, true
		}
		pct := res.Loss * 100
		return []check{{subject: sub(), known: true, firing: pct > th,
			detail: fmt.Sprintf("Packet loss %.0f%% (batas %s%%%s)", pct, fmtNum(th), forText(r.Params))}}, false
	}

	if !res.SNMPOK { // everything below needs fresh SNMP data
		return nil, true
	}
	switch r.Kind {
	case KindCPUHigh, KindMemHigh:
		kind, name := "cpu", "CPU"
		if r.Kind == KindMemHigh {
			kind, name = "memory", "Memori"
		}
		var sum, peak float64
		n := 0
		for _, rd := range res.Readings {
			if rd.Kind == kind {
				sum += rd.Value
				peak = max(peak, rd.Value)
				n++
			}
		}
		if n == 0 {
			return nil, true
		}
		v := sum / float64(n) // CPU: average of cores
		if r.Kind == KindMemHigh {
			v = peak // memory: the fullest pool
		}
		return []check{{subject: sub(), known: true, firing: v > th,
			detail: fmt.Sprintf("%s %.0f%% (batas %s%%%s)", name, v, fmtNum(th), forText(r.Params))}}, false

	case KindTempHigh:
		for _, rd := range res.Readings {
			if rd.Kind != "temperature" {
				continue
			}
			checks = append(checks, check{subject: sub(rd.Index), known: true, firing: rd.Value > th, label: rd.Descr,
				detail: fmt.Sprintf("Suhu %s %.1f °C (batas %s °C%s)", rd.Descr, rd.Value, fmtNum(th), forText(r.Params))})
		}
		return checks, false

	case KindPortDown:
		for _, p := range o.Ports {
			if !wantPort(r, p.IfIndex) {
				continue
			}
			down := p.AdminStatus == 1 && (p.OperStatus == 2 || p.OperStatus == 7) // down, lowerLayerDown
			checks = append(checks, check{subject: sub(strconv.Itoa(p.IfIndex)), known: true, firing: down,
				portID: portID(p), label: portLabel(p), detail: "Port " + portLabel(p) + " down (admin up)"})
		}
		return checks, false

	case KindIfUtilHigh:
		for _, p := range o.Ports {
			if !wantPort(r, p.IfIndex) {
				continue
			}
			c := check{subject: sub(strconv.Itoa(p.IfIndex)), known: true, portID: portID(p), label: portLabel(p)}
			if p.SpeedBps > 0 && p.OperStatus == 1 {
				u := max(p.InBps, p.OutBps) / float64(p.SpeedBps) * 100
				c.firing = u > th
				c.detail = fmt.Sprintf("Utilisasi %s %.0f%% dari %s (batas %s%%%s)", portLabel(p), u, speedText(p.SpeedBps), fmtNum(th), forText(r.Params))
			}
			checks = append(checks, c)
		}
		return checks, false

	case KindIfErrors:
		ports := map[int]store.Port{}
		for _, p := range o.Ports {
			ports[p.IfIndex] = p
		}
		var before map[int]poller.IfStat
		var dt float64
		if prev != nil && prev.SNMPOK {
			dt = res.At.Sub(prev.At).Seconds()
			before = map[int]poller.IfStat{}
			for _, s := range prev.Ifaces {
				before[s.Index] = s
			}
		}
		for _, s := range res.Ifaces {
			if !wantPort(r, s.Index) {
				continue
			}
			p := ports[s.Index]
			if p.Name == "" {
				p.Name = s.Name
			}
			c := check{subject: sub(strconv.Itoa(s.Index)), portID: portID(p), label: portLabel(p)}
			if b, ok := before[s.Index]; ok && dt > 0 && s.InErrors >= b.InErrors && s.OutErrors >= b.OutErrors {
				perMin := float64(s.InErrors-b.InErrors+s.OutErrors-b.OutErrors) / dt * 60
				c.known, c.firing = true, perMin > th
				c.detail = fmt.Sprintf("Error %s %.0f/menit (batas %s%s)", portLabel(p), perMin, fmtNum(th), forText(r.Params))
			}
			checks = append(checks, c)
		}
		return checks, false
	}
	return nil, true
}

func speedText(bps int64) string {
	switch {
	case bps >= 1e9:
		return fmtNum(float64(bps)/1e9) + " Gbps"
	case bps >= 1e6:
		return fmtNum(float64(bps)/1e6) + " Mbps"
	}
	return fmtNum(float64(bps)/1e3) + " Kbps"
}

func reasonText(code string) string {
	switch code {
	case status.ReasonNoResponse:
		return "Perangkat tidak merespons ICMP maupun SNMP."
	case status.ReasonParentDown:
		return "Perangkat induk sedang down."
	}
	return "Perangkat tidak merespons."
}
