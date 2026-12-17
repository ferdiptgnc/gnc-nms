package vendor

import (
	"context"

	"gncnms/internal/snmpx"
)

const (
	oidCiscoCPU5min   = ".1.3.6.1.4.1.9.9.109.1.1.1.1.8"
	oidCiscoPoolName  = ".1.3.6.1.4.1.9.9.48.1.1.1.2"
	oidCiscoPoolUsed  = ".1.3.6.1.4.1.9.9.48.1.1.1.5"
	oidCiscoPoolFree  = ".1.3.6.1.4.1.9.9.48.1.1.1.6"
	oidCiscoTempDescr = ".1.3.6.1.4.1.9.9.13.1.3.1.2"
	oidCiscoTempValue = ".1.3.6.1.4.1.9.9.13.1.3.1.3"
)

type cisco struct{ base }

func (d cisco) Identify(ctx context.Context, c snmpx.Client, sys System) Identity {
	id := d.identifyEntity(ctx, c, sys)
	if sys.Descr != "" {
		id.OS = ciscoOS(sys.Descr)
	}
	return id
}

func (d cisco) Health(ctx context.Context, c snmpx.Client) []Reading {
	var out []Reading
	cpu := column(ctx, c, oidCiscoCPU5min)
	for _, k := range sortedKeys(cpu) {
		if f, ok := cpu[k].Float(); ok {
			out = append(out, Reading{Kind: "cpu", Index: k, Descr: "CPU " + k, Unit: "%", Value: f})
		}
	}
	names, used, free := column(ctx, c, oidCiscoPoolName), column(ctx, c, oidCiscoPoolUsed), column(ctx, c, oidCiscoPoolFree)
	for _, k := range sortedKeys(used) {
		u, ok1 := used[k].Float()
		f, ok2 := free[k].Float()
		if p, ok := percent(u, u+f); ok1 && ok2 && ok {
			out = append(out, Reading{Kind: "memory", Index: k, Descr: names[k].String(), Unit: "%", Value: p})
		}
	}
	if len(cpu) == 0 {
		out = append(out, hostCPU(ctx, c)...) // NX-OS also answers HOST-RESOURCES
	}
	tdescr, tval := column(ctx, c, oidCiscoTempDescr), column(ctx, c, oidCiscoTempValue)
	for _, k := range sortedKeys(tval) {
		if f, ok := tval[k].Float(); ok {
			out = append(out, Reading{Kind: "temperature", Index: k, Descr: tdescr[k].String(), Unit: "°C", Value: f})
		}
	}
	return out
}
