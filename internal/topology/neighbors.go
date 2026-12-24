package topology

import (
	"cmp"
	"encoding/hex"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"gncnms/internal/status"
	"gncnms/internal/store"
)

// protocolRank breaks ties between rows seen at the same time.
var protocolRank = map[string]int{"lldp": 3, "cdp": 2, "mndp": 1}

// end is one device's port as neighbour rows name it: "id:<port id>" when the
// port is known, else "name:<port name>".
type end struct {
	device int64
	port   string
}

// ports resolves the port ends of the rows. It holds only ports inside the
// viewer's scope, so nothing of any other port reaches the graph.
type ports struct {
	byEnd  map[end]store.Port
	byName map[end]int64 // the only port of the device with that name, or 0
}

func newPorts(all map[int64]store.Port, sc store.Scope) ports {
	ps := ports{byEnd: map[end]store.Port{}, byName: map[end]int64{}}
	for id, p := range all {
		if !sc.Allows(p.TenantID) {
			continue
		}
		ps.byEnd[end{p.DeviceID, idKey(id)}] = p
		if name := portName(p.Name); name != "" {
			e := end{p.DeviceID, name}
			if _, dup := ps.byName[e]; dup {
				ps.byName[e] = 0
			} else {
				ps.byName[e] = id
			}
		}
	}
	return ps
}

func idKey(id int64) string { return "id:" + strconv.FormatInt(id, 10) }

// portName is the name key of a port, or "".
func portName(s string) string {
	if s = strings.ToLower(strings.TrimSpace(s)); s != "" {
		return "name:" + s
	}
	return ""
}

// end returns the end a row means, or "" when it names no port. A name that
// is a known port's current name counts as that port.
func (ps ports) end(device int64, id *int64, name string) string {
	if id != nil {
		return idKey(*id)
	}
	key := portName(name)
	if p := ps.byName[end{device, key}]; p != 0 {
		return idKey(p)
	}
	return key
}

// side is one end of a link.
type side struct {
	node   string
	device int64    // 0 unless the node is a monitored device
	keys   []string // the port ends of the rows
	own    []string // port names the side itself reported
	seen   []string // port names its neighbour reported for it
}

// key is the side's port in edge IDs: an ID key if there is one, as those
// sort before name keys.
func (s side) key() string {
	if len(s.keys) == 0 {
		return ""
	}
	return slices.Min(s.keys)
}

func (s side) label(ps ports) string {
	if p, ok := ps.byEnd[end{s.device, s.key()}]; ok && p.Name != "" {
		return p.Name
	}
	for _, name := range slices.Concat(s.own, s.seen) {
		if name != "" {
			return name
		}
	}
	return ""
}

// link is one edge in the making: the rows that describe one cable.
type link struct {
	id    string  // empty for a link between two devices until all rows are in
	sides [2]side // the nodes, and the ports of the rows that are not missing
	gone  [2]side // the ports of the missing rows
	rows  []store.Neighbor
}

// current returns the sides to draw the link by. A missing row can name the
// port a cable has since been moved from, so a side takes its port from the
// missing rows only when no other row names one.
func (l *link) current() [2]side {
	sides := l.sides
	for i := range sides {
		if !sides[i].named() {
			sides[i].keys, sides[i].own, sides[i].seen = l.gone[i].keys, l.gone[i].own, l.gone[i].seen
		}
	}
	return sides
}

// named reports whether any row says which port the side uses.
func (s side) named() bool {
	isName := func(name string) bool { return name != "" }
	return len(s.keys) > 0 || slices.ContainsFunc(s.own, isName) || slices.ContainsFunc(s.seen, isName)
}

// add records a row reported by side i. localKey and remoteKey are the port
// ends of the reporter and of the neighbour.
func (l *link) add(i int, n store.Neighbor, localKey, remoteKey string) {
	l.rows = append(l.rows, n)
	sides := &l.sides
	if n.Missing {
		sides = &l.gone
	}
	local, remote := &sides[i], &sides[1-i]
	if localKey != "" {
		local.keys = append(local.keys, localKey)
	}
	local.own = append(local.own, n.LocalPortName)
	if remoteKey != "" {
		remote.keys = append(remote.keys, remoteKey)
	}
	remote.seen = append(remote.seen, n.RemotePort)
}

// edge draws the link. The ports of a device in dead say nothing about the link
// now, as they keep the figures of its last poll.
func (l *link) edge(ps ports, dead map[int64]bool) Edge {
	sides := l.current()
	from, to := sides[0], sides[1]
	newest := slices.MaxFunc(l.rows, func(a, b store.Neighbor) int {
		return cmp.Or(a.LastSeen.Compare(b.LastSeen), cmp.Compare(protocolRank[a.Protocol], protocolRank[b.Protocol]))
	})
	e := Edge{ID: l.id, From: from.node, To: to.node, Kind: newest.Protocol,
		FromPort: from.label(ps), ToPort: to.label(ps), Status: "up"}
	if !slices.ContainsFunc(l.rows, func(n store.Neighbor) bool { return !n.Missing }) {
		e.Status = "stale"
	}
	for _, s := range sides {
		if dead[s.device] {
			e.Status = "down"
			continue
		}
		for _, key := range s.keys {
			p, ok := ps.byEnd[end{s.device, key}]
			if !ok {
				continue
			}
			if p.OperStatus != 1 {
				e.Status = "down"
			}
			if p.SpeedBps > 0 {
				util := max(p.InBps, p.OutBps) / float64(p.SpeedBps) * 100
				if e.Util == nil || util > *e.Util {
					e.Util = &util
				}
			}
		}
	}
	for _, s := range sides {
		if p, ok := ps.byEnd[end{s.device, s.key()}]; ok && !dead[s.device] {
			e.SpeedBps, e.InBps, e.OutBps = p.SpeedBps, p.InBps, p.OutBps
			break
		}
	}
	return e
}

// AddNeighbors draws the physical links that the neighbour rows describe. Only
// rows reported by a device on the map are drawn. A neighbour outside sc goes
// to the external node, with nothing but what the reporter's own port shows. A
// parent edge between the two nodes of a physical link is replaced by it, and
// the link keeps its direction: From is the parent. A link
// to a device that is down or unreachable is down.
func AddNeighbors(g *Graph, ns []store.Neighbor, all map[int64]store.Port, sc store.Scope) {
	onMap := map[int64]Node{}
	dead := map[int64]bool{} // the statuses that take a parent edge down
	for _, n := range g.Nodes {
		if n.DeviceID != 0 {
			onMap[n.DeviceID] = n
			dead[n.DeviceID] = n.Status == status.Down || n.Status == status.Unreachable
		}
	}
	rows := slices.Clone(ns)
	slices.SortStableFunc(rows, func(a, b store.Neighbor) int {
		return cmp.Or(cmp.Compare(a.DeviceID, b.DeviceID), cmp.Compare(a.ID, b.ID))
	})
	ps := newPorts(all, sc)

	var direct, outside, unmatched []store.Neighbor
	for _, n := range rows {
		if _, ok := onMap[n.DeviceID]; !ok {
			continue
		}
		switch {
		case n.RemoteDeviceID == nil:
			unmatched = append(unmatched, n)
		case !sc.Allows(n.RemoteTenantID):
			outside = append(outside, n)
		default:
			if _, ok := onMap[*n.RemoteDeviceID]; ok {
				direct = append(direct, n)
			}
		}
	}

	unmatched = joinMatched(unmatched, onMap, ps, &direct, &outside)
	links := directLinks(direct, ps)
	byID := map[string]*link{}
	// oneEnded adds a row to the link of its reporter port and the far node.
	oneEnded := func(n store.Neighbor, node, idPart, remotePort string) {
		key := ps.end(n.DeviceID, n.LocalPortID, n.LocalPortName)
		id := fmt.Sprintf("n:%d:%s:%s", n.DeviceID, idPart, key)
		l := byID[id]
		if l == nil {
			l = &link{id: id, sides: [2]side{{node: nodeID(n.DeviceID), device: n.DeviceID}, {node: node}}}
			byID[id] = l
			links = append(links, l)
		}
		n.RemotePort = remotePort
		l.add(0, n, key, "")
	}
	for _, n := range outside {
		oneEnded(n, externalID, "ext", "")
	}
	if len(outside) > 0 && !slices.ContainsFunc(g.Nodes, func(n Node) bool { return n.ID == externalID }) {
		g.Nodes = append(g.Nodes, Node{ID: externalID, Name: externalName, External: true})
	}
	keys := unmonitoredKeys(unmatched, onMap, ps)
	g.Nodes = append(g.Nodes, unmonitoredNodes(unmatched, keys, onMap)...)
	for i, n := range unmatched {
		if keys[i] != "" {
			oneEnded(n, "u:"+keys[i], "u:"+keys[i], n.RemotePort)
		}
	}

	pair := func(a, b string) [2]string { return [2]string{min(a, b), max(a, b)} }
	physical := map[[2]string]bool{}
	for _, l := range links {
		physical[pair(l.sides[0].node, l.sides[1].node)] = true
	}
	replaced := map[[2]string]string{} // the parent's node, by pair
	g.Edges = slices.DeleteFunc(g.Edges, func(e Edge) bool {
		p := pair(e.From, e.To)
		if e.Kind != "parent" || !physical[p] {
			return false
		}
		replaced[p] = e.From
		return true
	})
	for _, l := range links {
		parent, ok := replaced[pair(l.sides[0].node, l.sides[1].node)]
		// The layout ranks From above To. The ID is already set and stays.
		if ok && l.sides[0].node != parent {
			l.sides[0], l.sides[1] = l.sides[1], l.sides[0]
			l.gone[0], l.gone[1] = l.gone[1], l.gone[0]
		}
		e := l.edge(ps, dead)
		e.Parent = ok
		g.Edges = append(g.Edges, e)
	}
	slices.SortFunc(g.Nodes, func(a, b Node) int { return cmp.Compare(a.ID, b.ID) })
	slices.SortFunc(g.Edges, func(a, b Edge) int { return cmp.Compare(a.ID, b.ID) })
}

// unmonitoredKeys returns the node key of each unmatched row, "" when the row
// identifies nothing. Only a MAC chassis ID is the same box wherever it is
// reported: other chassis IDs, addresses and names repeat across customers, so
// their keys carry the reporter's tenant. Rows of one reporter port that share a chassis ID,
// management IP or name describe one box, so that LLDP and CDP give one node
// even when only one of them carries the chassis ID.
func unmonitoredKeys(rows []store.Neighbor, onMap map[int64]Node, ps ports) []string {
	type box struct {
		tenant            int64
		chassis, ip, name string
		ips, names        []string
		rows              []int
	}
	boxes := map[end][]*box{}
	var all []*box
	for _, withChassis := range []bool{true, false} {
		for i, n := range rows {
			chassis, _ := chassisID(n.RemoteChassisID)
			if (chassis != "") != withChassis {
				continue
			}
			at := end{n.DeviceID, ps.end(n.DeviceID, n.LocalPortID, n.LocalPortName)}
			name := normalizeName(n.RemoteSysName)
			j := slices.IndexFunc(boxes[at], func(b *box) bool {
				if withChassis {
					return b.chassis == chassis
				}
				return n.RemoteMgmtIP != "" && slices.Contains(b.ips, n.RemoteMgmtIP) ||
					name != "" && slices.Contains(b.names, name)
			})
			var b *box
			if j >= 0 {
				b = boxes[at][j]
			} else {
				b = &box{tenant: onMap[n.DeviceID].TenantID, chassis: chassis}
				boxes[at] = append(boxes[at], b)
				all = append(all, b)
			}
			b.rows = append(b.rows, i)
			if n.RemoteMgmtIP != "" {
				b.ips, b.ip = append(b.ips, n.RemoteMgmtIP), cmp.Or(b.ip, n.RemoteMgmtIP)
			}
			if name != "" {
				b.names, b.name = append(b.names, name), cmp.Or(b.name, name)
			}
		}
	}
	keys := make([]string, len(rows))
	for _, b := range all {
		var key string
		_, isMAC := chassisID(b.chassis)
		switch t := fmt.Sprintf("t%d:", b.tenant); {
		case isMAC:
			key = b.chassis
		case b.chassis != "":
			key = t + "c:" + b.chassis
		case b.ip != "":
			key = t + "ip:" + b.ip
		case b.name != "":
			key = t + "n:" + b.name
		}
		for _, i := range b.rows {
			keys[i] = key
		}
	}
	return keys
}

// unmonitoredNodes makes one node per key, placed at the site of its first
// reporter. It is named by its sysName, else chassis ID, else address.
func unmonitoredNodes(rows []store.Neighbor, keys []string, onMap map[int64]Node) []Node {
	var nodes []Node
	var chassis []string // by node
	index := map[string]int{}
	for i, n := range rows {
		if keys[i] == "" {
			continue
		}
		j, ok := index[keys[i]]
		if !ok {
			j = len(nodes)
			index[keys[i]] = j
			nodes = append(nodes, Node{ID: "u:" + keys[i], Site: onMap[n.DeviceID].Site, Unmonitored: true})
			chassis = append(chassis, "")
		}
		nodes[j].Name = cmp.Or(nodes[j].Name, n.RemoteSysName)
		nodes[j].IP = cmp.Or(nodes[j].IP, n.RemoteMgmtIP)
		if id, _ := chassisID(n.RemoteChassisID); id != "" {
			chassis[j] = cmp.Or(chassis[j], n.RemoteChassisID)
		}
	}
	for i := range nodes {
		// A node with neither has a name, as its key came from one.
		nodes[i].Name = cmp.Or(nodes[i].Name, chassis[i], nodes[i].IP)
	}
	return nodes
}

// chassisID is a chassis ID as an identity: a MAC-48 address in lowercase
// colon form, with isMAC set, and any other ID as it is. The all-zero and
// broadcast addresses identify nothing, so they are "". It follows the
// matcher's rule, without depending on the collector.
func chassisID(s string) (id string, isMAC bool) {
	b, err := hex.DecodeString(strings.NewReplacer(":", "", "-", "", ".", "").Replace(strings.TrimSpace(s)))
	if err != nil || len(b) != 6 {
		return s, false
	}
	if mac := net.HardwareAddr(b).String(); mac != "00:00:00:00:00:00" && mac != "ff:ff:ff:ff:ff:ff" {
		return mac, true
	}
	return "", false
}

// normalizeName is neighbors.NormalizeName, copied so that the map does not
// depend on the collector: the lowercase host part of a name, or the whole of
// an IP address.
func normalizeName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if _, err := netip.ParseAddr(s); err == nil {
		return s
	}
	host, _, _ := strings.Cut(s, ".")
	return host
}
