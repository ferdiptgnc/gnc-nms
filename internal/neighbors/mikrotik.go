package neighbors

import (
	"net/netip"
	"strings"

	"gncnms/internal/snmpx"
)

const mtxrNeighbor = ".1.3.6.1.4.1.14988.1.1.11.1.1" // mtxrNeighborTable entry

// ParseMikroTikSNMP reads MIKROTIK-MIB mtxrNeighborTable. The table does not
// say which protocol found a neighbour, so all are reported as mndp.
func ParseMikroTikSNMP(table []snmpx.PDU, ports []LocalPort) []Neighbor {
	var out []Neighbor
	for _, r := range tableRows(table, mtxrNeighbor, 1, 0) {
		n := Neighbor{
			Protocol:        protoMNDP,
			RemoteMgmtIP:    mikrotikAddr(r.cols[2]),
			RemoteChassisID: FormatMAC(r.cols[3].Raw()),
			RemotePlatform:  text(r.cols[5]),
			RemoteSysName:   text(r.cols[6]),
		}
		if !n.identified() {
			continue
		}
		if i := integer(r.cols[8]); i > 0 {
			n.LocalIfIndex = i
			if p, ok := portByIndex(ports, i); ok {
				n.LocalPortName = p.label()
			}
		}
		out = append(out, n)
	}
	return out
}

// mikrotikAddr reads an IpAddress, which arrives as dotted text or 4 octets.
func mikrotikAddr(v snmpx.Value) string {
	if b := v.Raw(); len(b) == 4 {
		return bytesAddr(b)
	}
	ip, _ := netip.ParseAddr(text(v))
	return mgmtAddr(ip)
}

// ParseRouterOS reads the rows of the RouterOS API's /ip/neighbor/print.
func ParseRouterOS(rows []map[string]string, ports []LocalPort) []Neighbor {
	var out []Neighbor
	for _, r := range rows {
		n := Neighbor{
			Protocol:        routerOSProtocol(r["discovered-by"]),
			RemoteChassisID: strings.ToLower(clean(r["mac-address"])),
			RemoteSysName:   clean(r["identity"]),
			RemotePort:      clean(r["interface-name"]),
			RemoteMgmtIP:    routerOSAddr(r["address"]),
			RemotePlatform:  clean(r["platform"]),
		}
		if !n.identified() {
			continue
		}
		n.LocalIfIndex, n.LocalPortName = routerOSLocalPort(clean(r["interface"]), ports)
		out = append(out, n)
	}
	return out
}

func routerOSProtocol(discoveredBy string) string {
	switch {
	case strings.Contains(discoveredBy, protoLLDP):
		return protoLLDP
	case strings.Contains(discoveredBy, protoCDP):
		return protoCDP
	}
	return protoMNDP
}

// routerOSLocalPort resolves the interface property, which may list the
// physical port together with its bridge ("ether2,bridge1").
func routerOSLocalPort(iface string, ports []LocalPort) (int, string) {
	for _, name := range append([]string{iface}, strings.Split(iface, ",")...) {
		if p, ok := findPort(ports, name, byName, byDescr); ok {
			return p.IfIndex, p.label()
		}
	}
	return 0, iface
}

// routerOSAddr picks from a comma-separated address list: the first IPv4, else
// the first address.
func routerOSAddr(list string) string {
	first := ""
	for s := range strings.SplitSeq(list, ",") {
		ip, err := netip.ParseAddr(strings.TrimSpace(s))
		if err != nil {
			continue
		}
		addr := mgmtAddr(ip)
		if addr != "" && ip.Unmap().Is4() {
			return addr
		}
		if first == "" {
			first = addr
		}
	}
	return first
}
