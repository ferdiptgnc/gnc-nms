package neighbors

import "gncnms/internal/snmpx"

const (
	cdpCache = ".1.3.6.1.4.1.9.9.23.1.2.1.1" // index ifIndex.deviceIndex
	cdpIP    = 1                             // cdpCacheAddressType
)

// ParseCDP reads cdpCacheTable.
func ParseCDP(cache []snmpx.PDU, ports []LocalPort) []Neighbor {
	var out []Neighbor
	for _, r := range tableRows(cache, cdpCache, 2, 0) {
		n := Neighbor{
			Protocol:       protoCDP,
			LocalIfIndex:   r.index[0],
			RemoteSysName:  text(r.cols[6]),
			RemotePort:     text(r.cols[7]),
			RemotePlatform: text(r.cols[8]),
		}
		if b := r.cols[4].Raw(); integer(r.cols[3]) == cdpIP && len(b) == 4 {
			n.RemoteMgmtIP = bytesAddr(b)
		}
		if !n.identified() {
			continue
		}
		if p, ok := portByIndex(ports, n.LocalIfIndex); ok {
			n.LocalPortName = p.label()
		}
		out = append(out, n)
	}
	return out
}
