package neighbors

import (
	"cmp"
	"net/netip"
	"slices"
	"strconv"

	"gncnms/internal/snmpx"
)

// LLDP-MIB table entries.
const (
	lldpRem     = ".1.0.8802.1.1.2.1.4.1.1" // index timeMark.localPortNum.remIndex
	lldpRemAddr = ".1.0.8802.1.1.2.1.4.2.1" // index timeMark.localPortNum.remIndex.subtype[.len].address
	lldpLocPort = ".1.0.8802.1.1.2.1.3.7.1" // index localPortNum
)

// Subtypes of chassis and port identifiers.
const (
	chassisMAC, chassisNetAddr = 4, 5
	portMAC, portNetAddr       = 3, 4
	portIfName, portLocal      = 5, 7
)

// ParseLLDP reads lldpRemTable, joined with lldpRemManAddrTable for the
// management address and lldpLocPortTable for the local port.
func ParseLLDP(rem, manAddr, locPorts []snmpx.PDU, ports []LocalPort) []Neighbor {
	loc := map[int]row{}
	for _, r := range tableRows(locPorts, lldpLocPort, 1, 0) {
		loc[r.index[0]] = r
	}
	addrs := lldpMgmtAddrs(manAddr)

	var out []Neighbor
	// timeMark only filters the walk: a row is localPortNum.remIndex.
	for _, r := range tableRows(rem, lldpRem, 3, 2) {
		portNum := r.index[0]
		n := Neighbor{
			Protocol:        protoLLDP,
			RemoteChassisID: lldpID(r.cols[5], integer(r.cols[4]), chassisMAC, chassisNetAddr),
			RemotePort:      lldpID(r.cols[7], integer(r.cols[6]), portMAC, portNetAddr),
			RemotePortDescr: text(r.cols[8]),
			RemoteSysName:   text(r.cols[9]),
			RemoteMgmtIP:    addrs[[2]int{portNum, r.index[1]}],
		}
		if !n.identified() {
			continue
		}
		n.LocalIfIndex, n.LocalPortName = lldpLocalPort(portNum, loc[portNum], ports)
		out = append(out, n)
	}
	return out
}

// lldpID renders a chassis or port identifier. A value that does not have the
// form its subtype promises is kept as text.
func lldpID(v snmpx.Value, subtype, macType, netType int) string {
	b := v.Raw()
	switch subtype {
	case macType:
		if s := FormatMAC(b); s != "" {
			return s
		}
	case netType:
		// An IANA address family octet (1 IPv4, 2 IPv6), then the address.
		if len(b) == 5 && b[0] == 1 || len(b) == 17 && b[0] == 2 {
			ip, _ := netip.AddrFromSlice(b[1:])
			return ip.String()
		}
	}
	return text(v)
}

// lldpLocalPort finds the port behind localPortNum, which is not necessarily an
// ifIndex. When none matches, the index is 0. A port without a name is called by
// its raw port id, else its description, else localPortNum: never "".
func lldpLocalPort(portNum int, loc row, ports []LocalPort) (int, string) {
	subtype := integer(loc.cols[2])
	id := lldpID(loc.cols[3], subtype, portMAC, portNetAddr)
	desc := text(loc.cols[4])
	var p LocalPort
	ok := false
	if subtype == portIfName || subtype == portLocal {
		p, ok = findPort(ports, id, byName, byDescr)
	}
	if !ok {
		p, ok = findPort(ports, desc, byDescr, byAlias)
	}
	if !ok {
		p, ok = portByIndex(ports, portNum)
	}
	// p is the zero port when nothing matched.
	return p.IfIndex, cmp.Or(p.label(), id, desc, "port "+strconv.Itoa(portNum))
}

// lldpMgmtAddrs maps (localPortNum, remIndex) to a management address, IPv4
// preferred. The address is only in the index, so any column will do.
func lldpMgmtAddrs(pdus []snmpx.PDU) map[[2]int]string {
	found := map[[2]int][]netip.Addr{}
	for _, p := range pdus {
		_, index, ok := splitOID(p.OID, lldpRemAddr)
		if !ok || len(index) < 5 {
			continue
		}
		ip, ok := indexAddr(index[3], index[4:])
		if ok && mgmtAddr(ip) != "" {
			key := [2]int{index[1], index[2]}
			found[key] = append(found[key], ip)
		}
	}
	out := map[[2]int]string{}
	for key, ips := range found {
		slices.SortFunc(ips, netip.Addr.Compare) // IPv4 sorts before IPv6
		out[key] = mgmtAddr(ips[0])
	}
	return out
}

// indexAddr decodes an address from index parts, with or without the leading
// length. Only IPv4 (family 1) and IPv6 (family 2) are read.
func indexAddr(family int, parts []int) (netip.Addr, bool) {
	size := map[int]int{1: 4, 2: 16}[family]
	if size == 0 {
		return netip.Addr{}, false
	}
	if len(parts) == size+1 && parts[0] == size {
		parts = parts[1:]
	}
	if len(parts) != size {
		return netip.Addr{}, false
	}
	b := make([]byte, size)
	for i, n := range parts {
		if n > 255 {
			return netip.Addr{}, false
		}
		b[i] = byte(n)
	}
	return netip.AddrFromSlice(b)
}
