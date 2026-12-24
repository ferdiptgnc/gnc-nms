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
	tenants             map[int64]int64        // tenant of each device
	macs                map[int64][]string     // known MACs of each device
}

// candidates maps a key to the distinct devices that have it.
type candidates map[string][]int64

// add records id under key; an empty key is never indexed.
func (c candidates) add(key string, id int64) {
	if key != "" && !slices.Contains(c[key], id) {
		c[key] = append(c[key], id)
	}
}

// split divides the devices under key into those of the tenant and the rest.
func (ix *Index) split(c candidates, key string, tenantID int64) (own, other candidates) {
	own, other = candidates{}, candidates{}
	for _, id := range c[key] {
		if ix.tenants[id] == tenantID {
			own.add(key, id)
		} else {
			other.add(key, id)
		}
	}
	return own, other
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
	ix := &Index{byIP: candidates{}, byMAC: candidates{}, byName: candidates{}, ports: map[int64][]store.Port{},
		tenants: map[int64]int64{}, macs: map[int64][]string{}}
	mac := func(s string, id int64) {
		if key := MACKey(s); key != "" {
			ix.byMAC.add(key, id)
			ix.macs[id] = append(ix.macs[id], key)
		}
	}
	for _, d := range devices {
		ix.tenants[d.ID] = d.TenantID
		ix.byIP.add(ipKey(d.IP), d.ID)
		mac(d.LLDPChassisID, d.ID)
		ix.byName.add(NormalizeName(d.SysName), d.ID)
		ix.byName.add(NormalizeName(d.Hostname), d.ID)
	}
	for _, p := range ports {
		if _, known := ix.tenants[p.DeviceID]; !known {
			continue
		}
		mac(p.MAC, p.DeviceID)
		ix.ports[p.DeviceID] = append(ix.ports[p.DeviceID], p)
	}
	return ix
}

// Match finds the monitored device and port that n describes, as seen by the
// device selfID of tenant tenantID; selfID is never the answer. It tries
// management IP, chassis MAC and name; the first key that names one device
// wins. portID is 0 when the remote port is unknown.
//
// Customers reuse private addresses and default names, so an IP or a name is
// looked up among the reporter's own tenant first, and a name never leaves it.
// Only a MAC is matched across all tenants alike.
func (ix *Index) Match(n Neighbor, tenantID, selfID int64) (deviceID int64, portID int64, ok bool) {
	for _, find := range []func() (int64, bool){
		func() (int64, bool) { return ix.matchIP(n, tenantID, selfID) },
		func() (int64, bool) { return ix.byMAC.unique(MACKey(n.RemoteChassisID), selfID) },
		func() (int64, bool) {
			// selfID counts as a holder of a name, unlike of an IP or MAC: one
			// shared with the reporting device is ambiguous.
			key := NormalizeName(n.RemoteSysName)
			own, _ := ix.split(ix.byName, key, tenantID)
			return own.unique(key, 0)
		},
	} {
		if id, ok := find(); ok && id != selfID {
			return id, matchPort(ix.ports[id], n.RemotePort), true
		}
	}
	return 0, 0, false
}

// matchIP finds the device with the row's management IP. Another tenant's
// device is taken only when no device of the reporter's tenant, the reporter
// included, has that address, and the row's chassis MAC is not one the device
// is known not to have.
func (ix *Index) matchIP(n Neighbor, tenantID, selfID int64) (int64, bool) {
	key := ipKey(n.RemoteMgmtIP)
	own, other := ix.split(ix.byIP, key, tenantID)
	if len(own) > 0 {
		return own.unique(key, selfID)
	}
	id, ok := other.unique(key, selfID)
	chassis := MACKey(n.RemoteChassisID)
	if ok && chassis != "" && len(ix.macs[id]) > 0 && !slices.Contains(ix.macs[id], chassis) {
		return 0, false
	}
	return id, ok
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
