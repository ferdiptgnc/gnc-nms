// Package neighbors reads the neighbour tables of devices (LLDP, CDP and
// MikroTik) to learn who is cabled to whom.
package neighbors

import (
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"gncnms/internal/snmpx"
)

// Protocols a neighbour can be learned from.
const (
	protoLLDP = "lldp"
	protoCDP  = "cdp"
	protoMNDP = "mndp"
)

// Neighbor is one device seen on a local port. Every Remote field is what the
// reporting device sent.
type Neighbor struct {
	Protocol      string // "lldp" | "cdp" | "mndp"
	LocalIfIndex  int    // 0 when unknown
	LocalPortName string

	RemoteChassisID, RemoteSysName, RemotePort, RemotePortDescr, RemoteMgmtIP, RemotePlatform string
}

// identified reports whether the entry says anything about who the remote is.
// Entries that do not are dropped.
func (n Neighbor) identified() bool {
	return n.RemoteChassisID != "" || n.RemoteSysName != "" || n.RemoteMgmtIP != ""
}

// LocalPort is a port of the reporting device, as in store.Port.
type LocalPort struct {
	IfIndex                 int
	Name, Descr, Alias, MAC string
}

func (p LocalPort) label() string {
	if p.Name != "" {
		return p.Name
	}
	return p.Descr
}

func byName(p LocalPort) string  { return p.Name }
func byDescr(p LocalPort) string { return p.Descr }
func byAlias(p LocalPort) string { return p.Alias }

// findPort returns the port whose key equals value, trying the keys in order.
// An empty value matches nothing, and a key shared by several ports is skipped.
func findPort(ports []LocalPort, value string, keys ...func(LocalPort) string) (LocalPort, bool) {
	if value == "" {
		return LocalPort{}, false
	}
	for _, key := range keys {
		var found LocalPort
		n := 0
		for _, p := range ports {
			if key(p) == value {
				found, n = p, n+1
			}
		}
		if n == 1 {
			return found, true
		}
	}
	return LocalPort{}, false
}

func portByIndex(ports []LocalPort, ifIndex int) (LocalPort, bool) {
	i := slices.IndexFunc(ports, func(p LocalPort) bool { return p.IfIndex == ifIndex })
	if ifIndex <= 0 || i < 0 {
		return LocalPort{}, false
	}
	return ports[i], true
}

// ifIndexName names the local port at ifIndex. A port that is unknown or has no
// name is called by its number, so that rows of different ports stay apart; it
// is "" when there is no ifIndex.
func ifIndexName(ports []LocalPort, ifIndex int) string {
	if ifIndex <= 0 {
		return ""
	}
	if p, ok := portByIndex(ports, ifIndex); ok && p.label() != "" {
		return p.label()
	}
	return "ifIndex " + strconv.Itoa(ifIndex)
}

// FormatMAC renders six octets as "aa:bb:cc:dd:ee:ff"; any other length is "".
func FormatMAC(b []byte) string {
	if len(b) != 6 {
		return ""
	}
	return net.HardwareAddr(b).String()
}

// clean makes device-supplied text safe to store: valid UTF-8 without control
// characters or surrounding space.
func clean(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, snmpx.Sanitize([]byte(s))))
}

// text is the cleaned content of an OCTET STRING; other value types are "".
func text(v snmpx.Value) string { return clean(string(v.Raw())) }

func integer(v snmpx.Value) int {
	n, _ := v.Int()
	return int(n)
}

// mgmtAddr returns ip if it can be used to reach a device.
func mgmtAddr(ip netip.Addr) string {
	ip = ip.Unmap().WithZone("")
	if !ip.IsValid() || ip.IsUnspecified() {
		return ""
	}
	return ip.String()
}

// bytesAddr reads a 4- or 16-octet address.
func bytesAddr(b []byte) string {
	ip, _ := netip.AddrFromSlice(b)
	return mgmtAddr(ip)
}

type row struct {
	index []int
	cols  map[int]snmpx.Value
}

// tableRows groups the walk of the table entry at root into rows. keep is how
// many trailing index parts identify a row (0: all of them); size is the number
// of parts a valid index has. Rows come back ordered by index.
func tableRows(pdus []snmpx.PDU, root string, size, keep int) []row {
	byKey := map[string]*row{}
	for _, p := range pdus {
		col, index, ok := splitOID(p.OID, root)
		if !ok || len(index) != size {
			continue
		}
		if keep > 0 {
			index = index[size-keep:]
		}
		key := ""
		for _, n := range index {
			key += "." + strconv.Itoa(n)
		}
		r := byKey[key]
		if r == nil {
			r = &row{index: index, cols: map[int]snmpx.Value{}}
			byKey[key] = r
		}
		r.cols[col] = p.Value
	}
	out := make([]row, 0, len(byKey))
	for _, r := range byKey {
		out = append(out, *r)
	}
	slices.SortFunc(out, func(a, b row) int { return slices.Compare(a.index, b.index) })
	return out
}

// splitOID splits an OID under root into its column and index.
func splitOID(oid, root string) (col int, index []int, ok bool) {
	rest := snmpx.Index(oid, root)
	var parts []int
	for s := range strings.SplitSeq(rest, ".") {
		n, err := strconv.ParseUint(s, 10, 32)
		if err != nil {
			return 0, nil, false
		}
		parts = append(parts, int(n))
	}
	if len(parts) < 2 {
		return 0, nil, false
	}
	return parts[0], parts[1:], true
}
