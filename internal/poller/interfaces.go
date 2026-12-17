// Package poller collects data from devices on a schedule.
package poller

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"gncnms/internal/snmpx"
)

// IfStat is one interface reading.
type IfStat struct {
	Index                   int
	Name, Alias, Descr, MAC string
	Type                    int
	SpeedBps                uint64
	Admin, Oper             int
	InOctets, OutOctets     uint64
	InErrors, OutErrors     uint64
	InDiscards, OutDiscards uint64
	HC                      bool // 64-bit counters available
}

const (
	ifTable  = ".1.3.6.1.2.1.2.2.1"
	ifXTable = ".1.3.6.1.2.1.31.1.1.1"
)

// ReadInterfaces walks IF-MIB ifTable and ifXTable. Devices without ifXTable
// (old or SNMPv1-only gear) fall back to 32-bit counters and ifDescr names.
func ReadInterfaces(ctx context.Context, c snmpx.Client) ([]IfStat, error) {
	base, err := c.Walk(ctx, ifTable)
	if err != nil {
		return nil, err
	}
	ext, _ := c.Walk(ctx, ifXTable) // optional
	m := map[int]*IfStat{}
	get := func(idx int) *IfStat {
		if s, ok := m[idx]; ok {
			return s
		}
		s := &IfStat{Index: idx}
		m[idx] = s
		return s
	}
	split := func(oid, root string) (col, idx int, ok bool) {
		rest := snmpx.Index(oid, root)
		a, b, found := strings.Cut(rest, ".")
		if !found {
			return 0, 0, false
		}
		col, e1 := strconv.Atoi(a)
		idx, e2 := strconv.Atoi(b)
		return col, idx, e1 == nil && e2 == nil
	}
	u := func(v snmpx.Value) uint64 { n, _ := v.Uint(); return n }
	i := func(v snmpx.Value) int { n, _ := v.Int(); return int(n) }
	var ifSpeed = map[int]uint64{}
	for _, p := range base {
		col, idx, ok := split(p.OID, ifTable)
		if !ok {
			continue
		}
		s := get(idx)
		switch col {
		case 2:
			s.Descr = p.Value.String()
		case 3:
			s.Type = i(p.Value)
		case 5:
			ifSpeed[idx] = u(p.Value)
		case 6:
			s.MAC = mac(p.Value.Raw())
		case 7:
			s.Admin = i(p.Value)
		case 8:
			s.Oper = i(p.Value)
		case 10:
			if !s.HC {
				s.InOctets = u(p.Value)
			}
		case 13:
			s.InDiscards = u(p.Value)
		case 14:
			s.InErrors = u(p.Value)
		case 16:
			if !s.HC {
				s.OutOctets = u(p.Value)
			}
		case 19:
			s.OutDiscards = u(p.Value)
		case 20:
			s.OutErrors = u(p.Value)
		}
	}
	high := map[int]uint64{}
	for _, p := range ext {
		col, idx, ok := split(p.OID, ifXTable)
		if !ok {
			continue
		}
		s := get(idx)
		switch col {
		case 1:
			s.Name = p.Value.String()
		case 6:
			s.InOctets, s.HC = u(p.Value), true
		case 10:
			s.OutOctets, s.HC = u(p.Value), true
		case 15:
			high[idx] = u(p.Value)
		case 18:
			s.Alias = p.Value.String()
		}
	}
	out := make([]IfStat, 0, len(m))
	for idx, s := range m {
		if s.Name == "" {
			s.Name = s.Descr
		}
		if s.Name == "" {
			s.Name = fmt.Sprintf("if%d", idx)
		}
		sp, hs := ifSpeed[idx], high[idx]
		switch {
		case sp == 4294967295 && hs > 0, sp == 0 && hs > 0:
			s.SpeedBps = hs * 1_000_000
		default:
			s.SpeedBps = sp
		}
		out = append(out, *s)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Index < out[b].Index })
	return out, nil
}

func mac(b []byte) string {
	if len(b) != 6 {
		return ""
	}
	parts := make([]string, 6)
	for i, x := range b {
		parts[i] = fmt.Sprintf("%02x", x)
	}
	return strings.Join(parts, ":")
}
