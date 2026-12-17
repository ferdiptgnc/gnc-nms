package vendor

import (
	"context"
	"regexp"

	"gncnms/internal/snmpx"
)

const (
	oidRjCPUName   = ".1.3.6.1.4.1.4881.1.1.10.2.36.1.2.1.2"
	oidRjCPU5min   = ".1.3.6.1.4.1.4881.1.1.10.2.36.1.2.1.5"
	oidRjMemName   = ".1.3.6.1.4.1.4881.1.1.10.2.35.1.1.1.2"
	oidRjMemSize   = ".1.3.6.1.4.1.4881.1.1.10.2.35.1.1.1.6"
	oidRjMemUsed   = ".1.3.6.1.4.1.4881.1.1.10.2.35.1.1.1.7"
	oidRjTempName  = ".1.3.6.1.4.1.4881.1.1.10.2.1.1.44.1.4"
	oidRjTempValue = ".1.3.6.1.4.1.4881.1.1.10.2.1.1.44.1.5"
	oidRjSWVersion = ".1.3.6.1.4.1.4881.1.1.10.2.21.1.2.1.8.1"
	oidRjSerial    = ".1.3.6.1.4.1.4881.1.1.10.2.21.1.2.1.10.1"
)

type ruijie struct{ base }

// Ruijie sysDescr carries the model in parentheses: "... Switch (S5750C-28GT4XS-H) By Ruijie ...".
var reRuijieModel = regexp.MustCompile(`\(([A-Z0-9][A-Za-z0-9-]+)\)`)

func (d ruijie) Identify(ctx context.Context, c snmpx.Client, sys System) Identity {
	id := d.identifyEntity(ctx, c, sys)
	v, _ := c.Get(ctx, oidRjSWVersion, oidRjSerial)
	if s := v[oidRjSWVersion].String(); s != "" {
		id.Version = s
	}
	if s := v[oidRjSerial].String(); s != "" {
		id.Serial = s
	}
	if m := reRuijieModel.FindStringSubmatch(sys.Descr); m != nil && id.Model == "" {
		id.Model = m[1]
	}
	return id
}

func (d ruijie) Health(ctx context.Context, c snmpx.Client) []Reading {
	var out []Reading
	cn, cv := column(ctx, c, oidRjCPUName), column(ctx, c, oidRjCPU5min)
	for _, k := range sortedKeys(cv) {
		if f, ok := cv[k].Float(); ok {
			out = append(out, Reading{Kind: "cpu", Index: k, Descr: cn[k].String(), Unit: "%", Value: f})
		}
	}
	mn, ms, mu := column(ctx, c, oidRjMemName), column(ctx, c, oidRjMemSize), column(ctx, c, oidRjMemUsed)
	for _, k := range sortedKeys(ms) {
		s, _ := ms[k].Float()
		u, ok := mu[k].Float()
		if p, ok2 := percent(u, s); ok && ok2 {
			out = append(out, Reading{Kind: "memory", Index: k, Descr: mn[k].String(), Unit: "%", Value: p})
		}
	}
	tn, tv := column(ctx, c, oidRjTempName), column(ctx, c, oidRjTempValue)
	for _, k := range sortedKeys(tv) {
		if f, ok := tv[k].Float(); ok {
			out = append(out, Reading{Kind: "temperature", Index: k, Descr: tn[k].String(), Unit: "°C", Value: f})
		}
	}
	return out
}
