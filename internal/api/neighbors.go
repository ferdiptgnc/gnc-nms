package api

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"gncnms/internal/auth"
	"gncnms/internal/neighbors"
	"gncnms/internal/store"
)

const (
	dirOut = "out" // reported by this device
	dirIn  = "in"  // reported by another device about this one
)

// protocolOrder lists the neighbour protocols from most to least preferred.
var protocolOrder = []string{"lldp", "cdp", "mndp"}

// neighborView is one entry of a device's neighbour list, seen from that device.
type neighborView struct {
	ID                 int64     `json:"id"`
	Protocol           string    `json:"protocol"`
	Protocols          []string  `json:"protocols"`
	LocalPort          string    `json:"local_port"`
	LocalPortID        *int64    `json:"local_port_id"`
	RemoteName         string    `json:"remote_name"`
	RemoteDeviceID     *int64    `json:"remote_device_id"`
	RemoteOutsideScope bool      `json:"remote_outside_scope"`
	RemoteStatus       string    `json:"remote_status"`
	RemotePort         string    `json:"remote_port"`
	RemoteMgmtIP       string    `json:"remote_mgmt_ip"`
	RemotePlatform     string    `json:"remote_platform"`
	RemoteChassisID    string    `json:"remote_chassis_id"`
	LastSeen           time.Time `json:"last_seen"`
	Missing            bool      `json:"missing"`
	Direction          string    `json:"direction"`
	MonitorURL         string    `json:"monitor_url,omitempty"`
}

// link is a stored row placed on a port of the device whose list is built.
type link struct {
	store.Neighbor
	direction string
	portID    *int64
	port      string // current name of portID, else as reported
}

func (s *Server) deviceNeighbors(w http.ResponseWriter, r *http.Request) {
	d, ok := s.device(w, r)
	if !ok {
		return
	}
	out, err := s.neighborViews(r.Context(), principal(r), d)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(out))
}

// neighborViews builds the neighbour list of d, a device in p's scope. Records
// of devices outside that scope are never read.
func (s *Server) neighborViews(ctx context.Context, p auth.Principal, d store.Device) ([]neighborView, error) {
	rows, err := s.Store.Neighbors.ForDevice(ctx, p.Scope, d.ID)
	if err != nil {
		return nil, err
	}
	ports, err := s.Store.Ports.ListByDevice(ctx, p.Scope, d.ID)
	if err != nil {
		return nil, err
	}
	portNames := map[int64]string{}
	for _, port := range ports {
		portNames[port.ID] = port.Name
	}
	// portName is the current name of a port of d, else the stored one.
	portName := func(id *int64, stored string) string {
		if id != nil && portNames[*id] != "" {
			return portNames[*id]
		}
		return stored
	}
	devices := map[int64]store.Device{}
	load := func(id int64) (store.Device, error) {
		if dev, ok := devices[id]; ok {
			return dev, nil
		}
		dev, err := s.Store.Devices.Get(ctx, p.Scope, id)
		if err == nil {
			devices[id] = dev
		}
		return dev, err
	}

	var links []link
	for _, n := range rows {
		switch {
		case n.DeviceID == d.ID:
			links = append(links, link{n, dirOut, n.LocalPortID, portName(n.LocalPortID, n.LocalPortName)})
		case !reportedByUs(rows, d.ID, n):
			links = append(links, link{n, dirIn, n.RemotePortID, portName(n.RemotePortID, n.RemotePort)})
		}
	}

	var views []neighborView
	for _, group := range groupLinks(links) {
		n, protocols := mergeLinks(group)
		v := neighborView{ID: n.ID, Protocol: n.Protocol, Protocols: protocols, LastSeen: n.LastSeen, Missing: n.Missing,
			Direction: n.direction, LocalPortID: n.portID, LocalPort: n.port}
		switch {
		case n.direction == dirIn:
			reporter, err := load(n.DeviceID)
			if err != nil {
				return nil, err
			}
			v.RemoteName, v.RemoteDeviceID, v.RemoteStatus = reporter.Hostname, &reporter.ID, reporter.Status
			v.RemotePort, v.RemoteMgmtIP = n.LocalPortName, reporter.IP
			v.RemotePlatform, v.RemoteChassisID = platformOf(reporter), reporter.LLDPChassisID
		case n.RemoteDeviceID == nil:
			v.RemoteName = cmp.Or(n.RemoteSysName, n.RemoteChassisID, n.RemoteMgmtIP)
			v.RemotePort, v.RemoteMgmtIP = n.RemotePort, n.RemoteMgmtIP
			v.RemotePlatform, v.RemoteChassisID = n.RemotePlatform, n.RemoteChassisID
			if auth.CanWrite(p, d.TenantID) {
				v.MonitorURL = monitorURL(n.Neighbor, d)
			}
		case !p.Scope.Allows(n.RemoteTenantID):
			// Only what d itself reported: nothing from our records.
			v.RemoteName = cmp.Or(n.RemoteSysName, n.RemoteChassisID, n.RemoteMgmtIP)
			v.RemotePort, v.RemoteMgmtIP = n.RemotePort, n.RemoteMgmtIP
			v.RemoteOutsideScope = true
		default:
			remote, err := load(*n.RemoteDeviceID)
			if err != nil {
				return nil, err
			}
			v.RemoteName, v.RemoteDeviceID, v.RemoteStatus = remote.Hostname, &remote.ID, remote.Status
			v.RemotePort, v.RemoteMgmtIP = n.RemotePort, n.RemoteMgmtIP
			v.RemotePlatform = cmp.Or(n.RemotePlatform, platformOf(remote))
			v.RemoteChassisID = cmp.Or(n.RemoteChassisID, remote.LLDPChassisID)
		}
		views = append(views, v)
	}
	slices.SortFunc(views, func(a, b neighborView) int {
		return cmp.Or(
			cmp.Compare(b.Direction, a.Direction), // "out" before "in"
			naturalCompare(a.LocalPort, b.LocalPort),
			naturalCompare(a.RemoteName, b.RemoteName),
			cmp.Compare(a.ID, b.ID))
	})
	return views, nil
}

// reportedByUs reports whether device self has its own row for the link that in,
// a row of another device, describes: to that device, on the same port when
// both ports are known.
func reportedByUs(rows []store.Neighbor, self int64, in store.Neighbor) bool {
	return slices.ContainsFunc(rows, func(own store.Neighbor) bool {
		if own.DeviceID != self || own.RemoteDeviceID == nil || *own.RemoteDeviceID != in.DeviceID {
			return false
		}
		return own.LocalPortID == nil || in.RemotePortID == nil || *own.LocalPortID == *in.RemotePortID
	})
}

// mergeKeys returns what identifies the neighbour of l. A matched neighbour is
// known by its device (for a reverse row, the reporter); an unmatched one by
// any of its chassis MAC, management IP and name.
func (l link) mergeKeys() []string {
	switch {
	case l.direction == dirIn:
		return []string{fmt.Sprintf("device:%d", l.DeviceID)}
	case l.RemoteDeviceID != nil:
		return []string{fmt.Sprintf("device:%d", *l.RemoteDeviceID)}
	}
	var keys []string
	if mac := neighbors.MACKey(l.RemoteChassisID); mac != "" {
		keys = append(keys, "mac:"+mac)
	}
	if l.RemoteMgmtIP != "" {
		keys = append(keys, "ip:"+l.RemoteMgmtIP)
	}
	if name := neighbors.NormalizeName(l.RemoteSysName); name != "" {
		keys = append(keys, "name:"+name)
	}
	return keys
}

// groupLinks groups the rows of one direction and local port that share a
// merge key, directly or through other rows. Each group is ordered newest
// first, then by preferred protocol.
func groupLinks(links []link) [][]link {
	slices.SortFunc(links, func(a, b link) int {
		return cmp.Or(
			b.LastSeen.Compare(a.LastSeen),
			cmp.Compare(slices.Index(protocolOrder, a.Protocol), slices.Index(protocolOrder, b.Protocol)),
			cmp.Compare(a.ID, b.ID))
	})
	// Union-find over the indexes of links.
	parent := make([]int, len(links))
	find := func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	holder := map[string]int{} // scoped key to the first link that has it
	for i, l := range links {
		parent[i] = i
		port := "name:" + strings.ToLower(l.port)
		if l.portID != nil {
			port = fmt.Sprintf("id:%d", *l.portID)
		}
		for _, key := range l.mergeKeys() {
			key = l.direction + "|" + port + "|" + key
			if j, ok := holder[key]; ok {
				parent[find(i)] = find(j)
			} else {
				holder[key] = i
			}
		}
	}
	var groups [][]link
	at := map[int]int{} // root to index in groups
	for i, l := range links {
		root := find(i)
		g, ok := at[root]
		if !ok {
			g = len(groups)
			at[root] = g
			groups = append(groups, nil)
		}
		groups[g] = append(groups[g], l)
	}
	return groups
}

// mergeLinks makes one row of a group: the newest row, with each reported field
// it lacks taken from the newest row that has it. It is missing only when every
// row is. The protocols behind it are listed in preference order.
func mergeLinks(group []link) (link, []string) {
	m := group[0]
	seen := map[string]bool{}
	for _, l := range group {
		seen[l.Protocol] = true
		m.LocalPortName = cmp.Or(m.LocalPortName, l.LocalPortName)
		m.RemoteSysName = cmp.Or(m.RemoteSysName, l.RemoteSysName)
		m.RemoteChassisID = cmp.Or(m.RemoteChassisID, l.RemoteChassisID)
		m.RemotePort = cmp.Or(m.RemotePort, l.RemotePort)
		m.RemoteMgmtIP = cmp.Or(m.RemoteMgmtIP, l.RemoteMgmtIP)
		m.RemotePlatform = cmp.Or(m.RemotePlatform, l.RemotePlatform)
		m.Missing = m.Missing && l.Missing
	}
	var protocols []string
	for _, p := range protocolOrder {
		if seen[p] {
			protocols = append(protocols, p)
		}
	}
	return m, protocols
}

func platformOf(d store.Device) string {
	return strings.TrimSpace(d.Vendor + " " + d.Model)
}

// monitorURL opens the add-device form filled in for an unmatched neighbour of d.
func monitorURL(n store.Neighbor, d store.Device) string {
	var q []string
	add := func(key, value string) {
		if value != "" {
			q = append(q, key+"="+url.QueryEscape(value))
		}
	}
	add("ip", n.RemoteMgmtIP)
	add("hostname", neighbors.NormalizeName(n.RemoteSysName))
	add("tenant", fmt.Sprint(d.TenantID))
	add("parent", fmt.Sprint(d.ID))
	return "/devices/new?" + strings.Join(q, "&")
}

// naturalCompare orders strings with their digit runs compared as numbers, so
// that ether2 comes before ether10.
func naturalCompare(a, b string) int {
	digits := func(s string) int {
		i := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		return i
	}
	x, y := a, b
	for x != "" && y != "" {
		i, j := digits(x), digits(y)
		if i > 0 && j > 0 {
			m, n := strings.TrimLeft(x[:i], "0"), strings.TrimLeft(y[:j], "0")
			if c := cmp.Or(cmp.Compare(len(m), len(n)), cmp.Compare(m, n)); c != 0 {
				return c
			}
			x, y = x[i:], y[j:]
			continue
		}
		if x[0] != y[0] {
			return cmp.Compare(x[0], y[0])
		}
		x, y = x[1:], y[1:]
	}
	return cmp.Or(cmp.Compare(len(x), len(y)), cmp.Compare(a, b))
}
