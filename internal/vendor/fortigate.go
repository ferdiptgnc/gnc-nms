package vendor

import (
	"context"

	"gncnms/internal/snmpx"
)

const (
	oidFgVersion  = ".1.3.6.1.4.1.12356.101.4.1.1.0"
	oidFgCPU      = ".1.3.6.1.4.1.12356.101.4.1.3.0"
	oidFgMemUsage = ".1.3.6.1.4.1.12356.101.4.1.4.0"
	oidFgSessions = ".1.3.6.1.4.1.12356.101.4.1.8.0"
)

type fortigate struct{ base }

func (d fortigate) Identify(ctx context.Context, c snmpx.Client, sys System) Identity {
	id := d.identifyEntity(ctx, c, sys)
	if v := scalar(ctx, c, oidFgVersion).String(); v != "" {
		id.Version = v
	}
	return id
}

func (d fortigate) Health(ctx context.Context, c snmpx.Client) []Reading {
	v, err := c.Get(ctx, oidFgCPU, oidFgMemUsage, oidFgSessions)
	if err != nil {
		return nil
	}
	var out []Reading
	if f, ok := v[oidFgCPU].Float(); ok {
		out = append(out, Reading{Kind: "cpu", Index: "0", Descr: "System CPU", Unit: "%", Value: f})
	}
	if f, ok := v[oidFgMemUsage].Float(); ok {
		out = append(out, Reading{Kind: "memory", Index: "0", Descr: "Main Memory", Unit: "%", Value: f})
	}
	if f, ok := v[oidFgSessions].Float(); ok {
		out = append(out, Reading{Kind: "sessions", Index: "0", Descr: "Sesi aktif", Unit: "", Value: f})
	}
	return out
}
