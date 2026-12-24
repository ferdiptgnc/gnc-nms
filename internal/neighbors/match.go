package neighbors

import (
	"net/netip"
	"slices"
	"strings"

	"gncnms/internal/clients"
	"gncnms/internal/store"
)

// Index ties neighbours to monitored devices and ports.
type Index struct {
	byIP, byMAC, byName candidates
	ports               map[int64][]store.Port // by device ID
}

// candidates maps a key to the distinct devices that have it.
type candidates map[string][]int64

// add records id under key; an empty key is never indexed.
func (c candidates) add(key string, id int64) {
	if key != "" && !slices.Contains(c[key], id) {
		c[key] = append(c[key], id)
	}
}

// unique returns the only device under key, not counting exclude.
func (c candidates) unique(key string, exclude int64) (int64, bool) {
	var found int64
	n := 0
	for _, id := range c[key] {
		if id != exclude {
			found, n = id, n+1
		}
	}
	return found, n == 1
}

// NewIndex indexes devices and their ports. Ports of other devices are ignored.
func NewIndex(devices []store.Device, ports []store.Port) *Index {
	ix := &Index{byIP: candidates{}, byMAC: candidates{}, byName: candidates{}, ports: map[int64][]store.Port{}}
	known := map[int64]bool{}
	for _, d := range devices {
		known[d.ID] = true
		ix.byIP.add(ipKey(d.IP), d.ID)
		ix.byMAC.add(MACKey(d.LLDPChassisID), d.ID)
		ix.byName.add(NormalizeName(d.SysName), d.ID)
		ix.byName.add(NormalizeName(d.Hostname), d.ID)
	}
	for _, p := range ports {
		if !known[p.DeviceID] {
			continue
		}
		ix.byMAC.add(MACKey(p.MAC), p.DeviceID)
		ix.ports[p.DeviceID] = append(ix.ports[p.DeviceID], p)
	}
	return ix
}

// Match finds the monitored device and port that n describes, as seen by the
// device selfID, which is never the answer. It tries management IP, chassis MAC
// and name; the first key held by exactly one device wins. selfID does not count
// as a holder of an IP or MAC, but it does of a name: default names repeat across
// customers, so sharing one with the reporting device is ambiguous. portID is 0
// when the remote port is unknown.
func (ix *Index) Match(n Neighbor, selfID int64) (deviceID int64, portID int64, ok bool) {
	for _, m := range []struct {
		index   candidates
		key     string
		exclude int64
	}{
		{ix.byIP, ipKey(n.RemoteMgmtIP), selfID},
		{ix.byMAC, MACKey(n.RemoteChassisID), selfID},
		{ix.byName, NormalizeName(n.RemoteSysName), 0},
	} {
		if id, ok := m.index.unique(m.key, m.exclude); ok && id != selfID {
			return id, matchPort(ix.ports[id], n.RemotePort), true
		}
	}
	return 0, 0, false
}

// matchPort returns the ID of the one port that remote names, trying ifName,
// ifDescr, ifAlias and MAC in turn, or 0.
func matchPort(ports []store.Port, remote string) int64 {
	fold := func(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
	for _, m := range []struct {
		norm  func(string) string
		field func(store.Port) string
	}{
		{fold, func(p store.Port) string { return p.Name }},
		{fold, func(p store.Port) string { return p.Descr }},
		{fold, func(p store.Port) string { return p.Alias }},
		{MACKey, func(p store.Port) string { return p.MAC }},
	} {
		key := m.norm(remote)
		if key == "" {
			continue
		}
		found := candidates{}
		for _, p := range ports {
			if m.norm(m.field(p)) == key {
				found.add(key, p.ID)
			}
		}
		if id, ok := found.unique(key, 0); ok {
			return id
		}
	}
	return 0
}

// NormalizeName reduces a device name to its lowercase host part. A name that
// is an IP address is kept whole.
func NormalizeName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if _, err := netip.ParseAddr(s); err == nil {
		return s
	}
	host, _, _ := strings.Cut(s, ".")
	return host
}

// ipKey is the canonical form of an address, or "".
func ipKey(s string) string {
	ip, err := netip.ParseAddr(strings.TrimSpace(s))
	if err != nil {
		return ""
	}
	return mgmtAddr(ip)
}

// MACKey is the canonical form of a MAC-48 address, or "". The all-zero and
// broadcast addresses identify no device, so they are "" too.
func MACKey(s string) string {
	mac, _ := clients.NormalizeMAC(strings.TrimSpace(s))
	if mac == "00:00:00:00:00:00" || mac == "ff:ff:ff:ff:ff:ff" {
		return ""
	}
	return mac
}
