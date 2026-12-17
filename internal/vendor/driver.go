// Package vendor detects device vendors and reads vendor-specific health data.
package vendor

import (
	"context"
	"errors"
	"regexp"
	"sort"
	"strings"

	"gncnms/internal/snmpx"
)

// System is the SNMPv2-MIB system group.
type System struct {
	Descr, ObjectID, Name, Location, Contact string
	Uptime                                   uint64 // hundredths of a second
}

// Identity describes a device.
type Identity struct {
	Vendor, OS, Model, Version, Serial string
}

// Reading is one health measurement. Memory values are used-percent.
type Reading struct {
	Kind  string  `json:"kind"` // cpu | memory | temperature | voltage | sessions
	Index string  `json:"index"`
	Descr string  `json:"descr"`
	Unit  string  `json:"unit"`
	Value float64 `json:"value"`
}

// Driver knows one vendor family.
type Driver interface {
	Name() string
	OS() string
	Identify(ctx context.Context, c snmpx.Client, sys System) Identity
	Health(ctx context.Context, c snmpx.Client) []Reading
}

const (
	oidSysDescr    = ".1.3.6.1.2.1.1.1.0"
	oidSysObjectID = ".1.3.6.1.2.1.1.2.0"
	oidSysUpTime   = ".1.3.6.1.2.1.1.3.0"
	oidSysContact  = ".1.3.6.1.2.1.1.4.0"
	oidSysName     = ".1.3.6.1.2.1.1.5.0"
	oidSysLocation = ".1.3.6.1.2.1.1.6.0"

	oidEntModel  = ".1.3.6.1.2.1.47.1.1.1.1.13"
	oidEntSerial = ".1.3.6.1.2.1.47.1.1.1.1.11"
	oidEntSwRev  = ".1.3.6.1.2.1.47.1.1.1.1.10"

	oidHrProcessorLoad = ".1.3.6.1.2.1.25.3.3.1.2"
	oidHrStorageType   = ".1.3.6.1.2.1.25.2.3.1.2"
	oidHrStorageDescr  = ".1.3.6.1.2.1.25.2.3.1.3"
	oidHrStorageSize   = ".1.3.6.1.2.1.25.2.3.1.5"
	oidHrStorageUsed   = ".1.3.6.1.2.1.25.2.3.1.6"
	oidHrStorageRam    = ".1.3.6.1.2.1.25.2.1.2"
)

// ErrNoSystem means the agent did not answer the system group.
var ErrNoSystem = errors.New("no SNMP system information")

// ReadSystem fetches the system group.
func ReadSystem(ctx context.Context, c snmpx.Client) (System, error) {
	v, err := c.Get(ctx, oidSysDescr, oidSysObjectID, oidSysUpTime, oidSysContact, oidSysName, oidSysLocation)
	if err != nil {
		return System{}, err
	}
	if !v[oidSysObjectID].Exists() && !v[oidSysDescr].Exists() {
		return System{}, ErrNoSystem
	}
	up, _ := v[oidSysUpTime].Uint()
	return System{
		Descr: v[oidSysDescr].String(), ObjectID: v[oidSysObjectID].String(), Uptime: up,
		Contact: v[oidSysContact].String(), Name: v[oidSysName].String(), Location: v[oidSysLocation].String(),
	}, nil
}

// column walks one table column and returns index → value.
func column(ctx context.Context, c snmpx.Client, root string) map[string]snmpx.Value {
	pdus, err := c.Walk(ctx, root)
	out := make(map[string]snmpx.Value, len(pdus))
	if err != nil {
		return out
	}
	for _, p := range pdus {
		out[snmpx.Index(p.OID, root)] = p.Value
	}
	return out
}

func sortedKeys(m map[string]snmpx.Value) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return snmpx.CompareOID(keys[i], keys[j]) < 0 })
	return keys
}

func scalar(ctx context.Context, c snmpx.Client, oid string) snmpx.Value {
	v, err := c.Get(ctx, oid)
	if err != nil {
		return snmpx.Value{}
	}
	return v[snmpx.Normalize(oid)]
}

// entity returns the first non-empty ENTITY-MIB model, serial and software revision.
func entity(ctx context.Context, c snmpx.Client) (model, serial, sw string) {
	models, serials, sws := column(ctx, c, oidEntModel), column(ctx, c, oidEntSerial), column(ctx, c, oidEntSwRev)
	for _, k := range sortedKeys(models) {
		if m := models[k].String(); m != "" {
			return m, serials[k].String(), sws[k].String()
		}
	}
	for _, k := range sortedKeys(serials) {
		if s := serials[k].String(); s != "" {
			return "", s, sws[k].String()
		}
	}
	return "", "", ""
}

var reVersion = regexp.MustCompile(`(?i)version\s+([0-9][0-9A-Za-z.()\-_]*)`)

func versionFromDescr(descr string) string {
	m := reVersion.FindStringSubmatch(descr)
	if m == nil {
		return ""
	}
	return strings.TrimRight(m[1], ".,")
}

func hostCPU(ctx context.Context, c snmpx.Client) []Reading {
	loads := column(ctx, c, oidHrProcessorLoad)
	var out []Reading
	for _, k := range sortedKeys(loads) {
		if f, ok := loads[k].Float(); ok {
			out = append(out, Reading{Kind: "cpu", Index: k, Descr: "CPU " + k, Unit: "%", Value: f})
		}
	}
	return out
}

func hostMemory(ctx context.Context, c snmpx.Client) []Reading {
	types := column(ctx, c, oidHrStorageType)
	descr, size, used := column(ctx, c, oidHrStorageDescr), column(ctx, c, oidHrStorageSize), column(ctx, c, oidHrStorageUsed)
	var out []Reading
	for _, k := range sortedKeys(types) {
		if types[k].String() != oidHrStorageRam {
			continue
		}
		s, ok1 := size[k].Float()
		u, ok2 := used[k].Float()
		if ok1 && ok2 && s > 0 {
			out = append(out, Reading{Kind: "memory", Index: k, Descr: descr[k].String(), Unit: "%", Value: u / s * 100})
		}
	}
	return out
}

func percent(used, total float64) (float64, bool) {
	if total <= 0 {
		return 0, false
	}
	return used / total * 100, true
}

// base provides Name/OS and a default Identify.
type base struct{ vendor, os string }

func (b base) Name() string { return b.vendor }
func (b base) OS() string   { return b.os }

func (b base) identifyEntity(ctx context.Context, c snmpx.Client, sys System) Identity {
	model, serial, sw := entity(ctx, c)
	ver := versionFromDescr(sys.Descr)
	if ver == "" {
		ver = sw
	}
	return Identity{Vendor: b.vendor, OS: b.os, Model: model, Serial: serial, Version: ver}
}
