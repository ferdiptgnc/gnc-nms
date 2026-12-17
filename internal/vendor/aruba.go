package vendor

import (
	"context"
	"regexp"

	"gncnms/internal/snmpx"
)

const (
	oidArCPUDescr = ".1.3.6.1.4.1.14823.2.2.1.2.1.13.1.2"
	oidArCPULoad  = ".1.3.6.1.4.1.14823.2.2.1.2.1.13.1.3"
	oidArMemSize  = ".1.3.6.1.4.1.14823.2.2.1.1.1.11.1.2"
	oidArMemUsed  = ".1.3.6.1.4.1.14823.2.2.1.1.1.11.1.3"
	oidArTemp     = ".1.3.6.1.4.1.14823.2.2.1.2.1.10.0"
	oidCXTempName = ".1.3.6.1.4.1.47196.4.1.1.3.11.3.1.1.5"
	oidCXTempVal  = ".1.3.6.1.4.1.47196.4.1.1.3.11.3.1.1.7"
)

var reArubaModel = regexp.MustCompile(`MODEL:\s*([^)\s]+)`)

type aruba struct{ base }

func (d aruba) Identify(ctx context.Context, c snmpx.Client, sys System) Identity {
	id := d.identifyEntity(ctx, c, sys)
	if m := reArubaModel.FindStringSubmatch(sys.Descr); m != nil && id.Model == "" {
		id.Model = m[1]
	}
	return id
}

func (d aruba) Health(ctx context.Context, c snmpx.Client) []Reading {
	var out []Reading
	cd, cl := column(ctx, c, oidArCPUDescr), column(ctx, c, oidArCPULoad)
	for _, k := range sortedKeys(cl) {
		if f, ok := cl[k].Float(); ok {
			out = append(out, Reading{Kind: "cpu", Index: k, Descr: cd[k].String(), Unit: "%", Value: f})
		}
	}
	ms, mu := column(ctx, c, oidArMemSize), column(ctx, c, oidArMemUsed)
	for _, k := range sortedKeys(ms) {
		s, _ := ms[k].Float()
		u, ok := mu[k].Float()
		if p, ok2 := percent(u, s); ok && ok2 {
			out = append(out, Reading{Kind: "memory", Index: k, Descr: "Memory", Unit: "%", Value: p})
		}
	}
	if len(out) == 0 {
		out = append(hostCPU(ctx, c), hostMemory(ctx, c)...)
	}
	if f, ok := scalar(ctx, c, oidArTemp).Float(); ok {
		out = append(out, Reading{Kind: "temperature", Index: "0", Descr: "Internal", Unit: "°C", Value: f})
	}
	return out
}

type arubaCX struct{ base }

func (d arubaCX) Identify(ctx context.Context, c snmpx.Client, sys System) Identity {
	return d.identifyEntity(ctx, c, sys)
}

func (d arubaCX) Health(ctx context.Context, c snmpx.Client) []Reading {
	out := append(hostCPU(ctx, c), hostMemory(ctx, c)...)
	tn, tv := column(ctx, c, oidCXTempName), column(ctx, c, oidCXTempVal)
	for _, k := range sortedKeys(tv) {
		if f, ok := tv[k].Float(); ok {
			out = append(out, Reading{Kind: "temperature", Index: k, Descr: tn[k].String(), Unit: "°C", Value: f / 1000})
		}
	}
	return out
}
