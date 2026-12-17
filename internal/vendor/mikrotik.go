package vendor

import (
	"context"
	"strings"

	"gncnms/internal/snmpx"
)

const (
	oidMtVersion   = ".1.3.6.1.4.1.14988.1.1.4.4.0"
	oidMtSerial    = ".1.3.6.1.4.1.14988.1.1.7.3.0"
	oidMtBoard     = ".1.3.6.1.4.1.14988.1.1.7.9.0"
	oidMtGaugeName = ".1.3.6.1.4.1.14988.1.1.3.100.1.2"
	oidMtGaugeVal  = ".1.3.6.1.4.1.14988.1.1.3.100.1.3"
	oidMtGaugeUnit = ".1.3.6.1.4.1.14988.1.1.3.100.1.4"
	oidMtHlTemp    = ".1.3.6.1.4.1.14988.1.1.3.10.0"
	oidMtHlVoltage = ".1.3.6.1.4.1.14988.1.1.3.8.0"
)

type mikrotik struct{ base }

func (d mikrotik) Identify(ctx context.Context, c snmpx.Client, sys System) Identity {
	v, _ := c.Get(ctx, oidMtVersion, oidMtSerial, oidMtBoard)
	id := Identity{Vendor: d.vendor, OS: d.os, Version: v[oidMtVersion].String(), Serial: v[oidMtSerial].String(), Model: v[oidMtBoard].String()}
	if id.Model == "" {
		id.Model = strings.TrimSpace(strings.TrimPrefix(sys.Descr, "RouterOS"))
	}
	return id
}

func (d mikrotik) Health(ctx context.Context, c snmpx.Client) []Reading {
	out := append(hostCPU(ctx, c), hostMemory(ctx, c)...)
	names, vals, units := column(ctx, c, oidMtGaugeName), column(ctx, c, oidMtGaugeVal), column(ctx, c, oidMtGaugeUnit)
	for _, k := range sortedKeys(vals) {
		v, ok := vals[k].Float()
		u, _ := units[k].Int()
		if !ok {
			continue
		}
		switch u {
		case 1: // celsius
			out = append(out, Reading{Kind: "temperature", Index: k, Descr: names[k].String(), Unit: "°C", Value: v})
		case 3: // deci-volts
			out = append(out, Reading{Kind: "voltage", Index: k, Descr: names[k].String(), Unit: "V", Value: v / 10})
		}
	}
	if len(vals) == 0 { // RouterOS v6 health scalars
		if v, ok := scalar(ctx, c, oidMtHlTemp).Float(); ok {
			out = append(out, Reading{Kind: "temperature", Index: "0", Descr: "Board", Unit: "°C", Value: v / 10})
		}
		if v, ok := scalar(ctx, c, oidMtHlVoltage).Float(); ok {
			out = append(out, Reading{Kind: "voltage", Index: "0", Descr: "Input", Unit: "V", Value: v / 10})
		}
	}
	return out
}
