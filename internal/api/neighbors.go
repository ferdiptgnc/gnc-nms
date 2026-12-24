package api

import (
	"cmp"
	"context"
	"errors"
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

// neighborViews builds the neighbour list of d, a device in p's scope.
func (s *Server) neighborViews(ctx context.Context, p auth.Principal, d store.Device) ([]neighborView, error) {
	rows, err := s.Store.Neighbors.ForDevice(ctx, p.Scope, d.ID)
	if err != nil {
		return nil, err
	}
	return s.viewsOfRows(ctx, p, d, rows)
}

// viewsOfRows turns the rows ForDevice returned for d into its list. Records of
// devices outside p's scope are never read.
func (s *Server) viewsOfRows(ctx context.Context, p auth.Principal, d store.Device, rows []store.Neighbor) ([]neighborView, error) {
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
	// load reads a device in p's scope; found is false when it is not there
	// (any more).
	load := func(id int64) (dev store.Device, found bool, err error) {
		if dev, ok := devices[id]; ok {
			return dev, true, nil
		}
		dev, err = s.Store.Devices.Get(ctx, p.Scope, id)
		if errors.Is(err, store.ErrNotFound) {
			return dev, false, nil
		}
		if err != nil {
			return dev, false, err
		}
		devices[id] = dev
		return dev, true, nil
	}

	rows, err = linkToReporters(rows, d.ID, portName, load)
	if err != nil {
		return nil, err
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
			reporter, found, err := load(n.DeviceID)
			if err != nil {
				return nil, err
			}
			if !found {
				continue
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
		default:
			v.RemotePort, v.RemoteMgmtIP = n.RemotePort, n.RemoteMgmtIP
			var remote store.Device
			found := p.Scope.Allows(n.RemoteTenantID)
			if found {
				if remote, found, err = load(*n.RemoteDeviceID); err != nil {
					return nil, err
				}
			}
			if !found {
				// Only what d itself reported: nothing from our records.
				v.RemoteName = cmp.Or(n.RemoteSysName, n.RemoteChassisID, n.RemoteMgmtIP)
				v.RemoteOutsideScope = true
				break
			}
			v.RemoteName, v.RemoteDeviceID, v.RemoteStatus = remote.Hostname, &remote.ID, remote.Status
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

// linkToReporters returns rows with each unmatched row of device self matched
// to the reporter that sees self on the same port and that the row identifies.
// A row that fits two reporters stays unmatched. load returns only devices in
// the caller's scope.
func linkToReporters(rows []store.Neighbor, self int64, portName func(*int64, string) string,
	load func(int64) (store.Device, bool, error)) ([]store.Neighbor, error) {
	out := slices.Clone(rows)
	for i, own := range rows {
		if own.DeviceID != self || own.RemoteDeviceID != nil {
			continue
		}
		fits := map[int64]store.Device{}
		for _, back := range rows {
			if back.DeviceID == self || !samePort(own.LocalPortID, portName(own.LocalPortID, own.LocalPortName),
				back.RemotePortID, portName(back.RemotePortID, back.RemotePort)) {
				continue
			}
			reporter, found, err := load(back.DeviceID)
			if err != nil {
				return nil, err
			}
			if found && identifies(own, reporter) {
				fits[reporter.ID] = reporter
			}
		}
		if len(fits) != 1 {
			continue
		}
		for id, reporter := range fits {
			out[i].RemoteDeviceID, out[i].RemoteTenantID = &id, reporter.TenantID
		}
	}
	return out, nil
}

// samePort compares two ports of one device by ID when both are known, else by
// name.
func samePort(aID *int64, a string, bID *int64, b string) bool {
	if aID != nil && bID != nil {
		return *aID == *bID
	}
	return strings.EqualFold(a, b)
}

// identifies reports whether what n says about its neighbour points at d: the
// same MAC chassis or management IP, or the same name without two different
// chassis.
func identifies(n store.Neighbor, d store.Device) bool {
	said, stored := neighbors.MACKey(n.RemoteChassisID), neighbors.MACKey(d.LLDPChassisID)
	if said != "" && said == stored || n.RemoteMgmtIP != "" && n.RemoteMgmtIP == d.IP {
		return true
	}
	name := neighbors.NormalizeName(n.RemoteSysName)
	return name != "" && name == neighbors.NormalizeName(d.Hostname) && (said == "" || stored == "")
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

// identity is what a group of rows says about its neighbour.
type identity struct{ macs, ips, names map[string]bool }

func identityOf(group []link) identity {
	id := identity{map[string]bool{}, map[string]bool{}, map[string]bool{}}
	add := func(set map[string]bool, v string) {
		if v != "" {
			set[v] = true
		}
	}
	for _, l := range group {
		add(id.macs, neighbors.MACKey(l.RemoteChassisID))
		add(id.ips, l.RemoteMgmtIP)
		add(id.names, neighbors.NormalizeName(l.RemoteSysName))
	}
	return id
}

func overlaps(a, b map[string]bool) bool {
	for k := range a {
		if b[k] {
			return true
		}
	}
	return false
}

// place is the direction and local port of a link; only links of one place are
// merged.
func (l link) place() string {
	if l.portID != nil {
		return fmt.Sprintf("%s|id:%d", l.direction, *l.portID)
	}
	return l.direction + "|name:" + strings.ToLower(l.port)
}

// matched reports whether the neighbour of l is a monitored device: the matched
// remote, or the reporter of a reverse row.
func (l link) matched() bool { return l.direction == dirIn || l.RemoteDeviceID != nil }

// groupLinks groups the rows that describe one neighbour on one local port.
// Matched rows go by device. Unmatched rows join on a MAC chassis or management
// IP, then on a name unless that would put different chassis together, and
// then fold into the matched group they describe. A group lists its matched
// rows first, newest first, then by preferred protocol.
func groupLinks(links []link) [][]link {
	slices.SortFunc(links, func(a, b link) int {
		return cmp.Or(
			b.LastSeen.Compare(a.LastSeen),
			cmp.Compare(slices.Index(protocolOrder, a.Protocol), slices.Index(protocolOrder, b.Protocol)),
			cmp.Compare(a.ID, b.ID))
	})
	// Union-find over the indexes of links.
	parent := make([]int, len(links))
	for i := range parent {
		parent[i] = i
	}
	find := func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	union := func(i, j int) { parent[find(i)] = find(j) }
	members := func(root int) []link {
		var out []link
		for i, l := range links {
			if find(i) == root {
				out = append(out, l)
			}
		}
		return out
	}

	holder := map[string]int{} // key to the first link that has it
	join := func(i int, key string) {
		if j, ok := holder[key]; ok {
			union(i, j)
		} else {
			holder[key] = i
		}
	}
	for i, l := range links {
		if l.matched() {
			device := l.DeviceID
			if l.direction == dirOut {
				device = *l.RemoteDeviceID
			}
			join(i, fmt.Sprintf("%s|device:%d", l.place(), device))
			continue
		}
		if mac := neighbors.MACKey(l.RemoteChassisID); mac != "" {
			join(i, l.place()+"|mac:"+mac)
		}
		if l.RemoteMgmtIP != "" {
			join(i, l.place()+"|ip:"+l.RemoteMgmtIP)
		}
	}

	var names []string // in order of first appearance, for a stable result
	named := map[string][]int{}
	for i, l := range links {
		if name := neighbors.NormalizeName(l.RemoteSysName); name != "" && !l.matched() {
			key := l.place() + "|" + name
			if named[key] == nil {
				names = append(names, key)
			}
			named[key] = append(named[key], i)
		}
	}
	for _, key := range names {
		var withMAC, without []int // roots
		for _, i := range named[key] {
			root := find(i)
			if slices.Contains(withMAC, root) || slices.Contains(without, root) {
				continue
			}
			if len(identityOf(members(root)).macs) > 0 {
				withMAC = append(withMAC, root)
			} else {
				without = append(without, root)
			}
		}
		// Groups with a chassis that are still apart have different ones, so
		// a row without one could belong to any of them.
		if len(withMAC) == 1 {
			without = append(without, withMAC[0])
		}
		for _, root := range without {
			union(root, without[0])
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
	return foldUnmatched(groups)
}

// foldUnmatched appends each unmatched group to the matched group on its port
// that shares its MAC chassis or management IP, else its name (unless both
// carry different chassis). A group that fits several stays on its own.
func foldUnmatched(groups [][]link) [][]link {
	var matched, unmatched [][]link
	for _, g := range groups {
		if g[0].matched() {
			matched = append(matched, g)
		} else {
			unmatched = append(unmatched, g)
		}
	}
	// Compare with the matched rows only, not with what has been folded in.
	ids := make([]identity, len(matched))
	for i, g := range matched {
		ids[i] = identityOf(g)
	}
	var alone [][]link
	for _, g := range unmatched {
		u := identityOf(g)
		var strong, byName []int
		for i, m := range matched {
			if m[0].place() != g[0].place() {
				continue
			}
			switch {
			case overlaps(u.macs, ids[i].macs) || overlaps(u.ips, ids[i].ips):
				strong = append(strong, i)
			case overlaps(u.names, ids[i].names) && (len(u.macs) == 0 || len(ids[i].macs) == 0):
				byName = append(byName, i)
			}
		}
		if len(strong) == 0 {
			strong = byName
		}
		if len(strong) == 1 {
			matched[strong[0]] = append(matched[strong[0]], g...)
		} else {
			alone = append(alone, g)
		}
	}
	return append(matched, alone...)
}

// mergeLinks makes one row of a group: its first row, with each reported field
// it lacks taken from the first row that has it. It was last seen when the
// newest row was, and is missing only when every row is. The protocols behind
// it are listed in preference order.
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
		if l.LastSeen.After(m.LastSeen) {
			m.LastSeen = l.LastSeen
		}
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
