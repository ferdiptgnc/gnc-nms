package topology

import (
	"fmt"
	"slices"
	"strings"

	"gncnms/internal/store"
)

// joinMatched moves the unmatched rows that name a neighbour already matched
// on the same reporter port (CDP often fails to match where LLDP did) to that
// row's list, and returns the rest. A moved row takes the matched remote and
// no remote port, so it adds nothing about the far side.
func joinMatched(unmatched []store.Neighbor, ps ports, matched ...*[]store.Neighbor) []store.Neighbor {
	local := func(n store.Neighbor) end {
		return end{n.DeviceID, ps.end(n.DeviceID, n.LocalPortID, n.LocalPortName)}
	}
	joined := make([][]store.Neighbor, len(matched))
	var rest []store.Neighbor
next:
	for _, u := range unmatched {
		at := local(u)
		for i, list := range matched {
			j := slices.IndexFunc(*list, func(m store.Neighbor) bool {
				return at.port != "" && local(m) == at && sameIdentity(u, m)
			})
			if j < 0 {
				continue
			}
			u.RemoteDeviceID, u.RemoteTenantID = (*list)[j].RemoteDeviceID, (*list)[j].RemoteTenantID
			u.RemotePortID, u.RemotePort = nil, ""
			joined[i] = append(joined[i], u)
			continue next
		}
		rest = append(rest, u)
	}
	for i, list := range matched {
		*list = append(*list, joined[i]...)
	}
	return rest
}

// sameIdentity reports whether two rows name their neighbour by the same
// sysName, chassis ID or management IP.
func sameIdentity(a, b store.Neighbor) bool {
	chassis := func(n store.Neighbor) string {
		if mac := macID(n.RemoteChassisID); mac != "" {
			return mac
		}
		return n.RemoteChassisID
	}
	same := func(x, y string) bool { return x != "" && x == y }
	return same(normalizeName(a.RemoteSysName), normalizeName(b.RemoteSysName)) ||
		same(chassis(a), chassis(b)) || same(a.RemoteMgmtIP, b.RemoteMgmtIP)
}

// point is a port end within one device pair, for union-find.
type point struct {
	low, high int64 // the device pair
	end
}

// directLinks groups the rows between two monitored devices into cables: rows
// of one device pair that share a port end are one link, so both directions
// and every protocol of a cable collapse, and parallel cables stay apart. A
// cable whose remote port neither side resolved has no shared end: see
// pairOneSided.
func directLinks(rows []store.Neighbor, ps ports) []*link {
	parent := map[point]point{}
	var find func(point) point
	find = func(p point) point {
		up, ok := parent[p]
		if !ok || up == p {
			return p
		}
		root := find(up)
		parent[p] = root
		return root
	}
	at := make([]point, len(rows)) // one end of each row
	localKeys, remoteKeys := make([]string, len(rows)), make([]string, len(rows))
	for i, n := range rows {
		remote := *n.RemoteDeviceID
		low, high := min(n.DeviceID, remote), max(n.DeviceID, remote)
		localKeys[i] = ps.end(n.DeviceID, n.LocalPortID, n.LocalPortName)
		remoteKeys[i] = ps.end(remote, n.RemotePortID, n.RemotePort)
		local := point{low, high, end{n.DeviceID, localKeys[i]}}
		far := point{low, high, end{remote, remoteKeys[i]}}
		switch {
		case localKeys[i] != "" && remoteKeys[i] != "":
			parent[find(local)] = find(far)
			at[i] = local
		case localKeys[i] != "":
			at[i] = local
		case remoteKeys[i] != "":
			at[i] = far
		default: // no port at all: a link of its own
			at[i] = point{low, high, end{int64(-i - 1), ""}}
		}
	}
	pairOneSided(rows, at, localKeys, remoteKeys, find, parent)
	var links []*link
	byRoot := map[point]*link{}
	for i, n := range rows {
		root := find(at[i])
		l := byRoot[root]
		if l == nil {
			l = &link{sides: [2]side{{node: nodeID(root.low), device: root.low}, {node: nodeID(root.high), device: root.high}}}
			byRoot[root] = l
			links = append(links, l)
		}
		from := 0
		if n.DeviceID != root.low {
			from = 1
		}
		l.add(from, n, localKeys[i], remoteKeys[i])
	}
	used := map[string]int{}
	for _, l := range links {
		a, b := l.sides[0].key(), l.sides[1].key()
		l.id = fmt.Sprintf("n:%d:%d:%s|%s", l.sides[0].device, l.sides[1].device, min(a, b), max(a, b))
		// Ports known by name only can give two cables the same sorted keys.
		if used[l.id]++; used[l.id] > 1 {
			l.id += fmt.Sprintf("#%d", used[l.id])
		}
	}
	return links
}

// pairOneSided joins the two halves of a cable whose remote port neither side
// resolved: in one device pair, a link only the low device reported with no
// port ID on the high side, and one only the high device reported with none on
// the low side. Their resolved ends cannot conflict. With more than one of
// either, which belongs to which is unknown, and all stay apart.
func pairOneSided(rows []store.Neighbor, at []point, localKeys, remoteKeys []string,
	find func(point) point, parent map[point]point) {
	type seenBy struct{ low, high, lowID, highID bool }
	links := map[point]*seenBy{}
	var roots []point
	for i, n := range rows {
		root := find(at[i])
		l := links[root]
		if l == nil {
			l = &seenBy{}
			links[root] = l
			roots = append(roots, root)
		}
		near, far := strings.HasPrefix(localKeys[i], "id:"), strings.HasPrefix(remoteKeys[i], "id:")
		if n.DeviceID == root.low {
			l.low, l.lowID, l.highID = true, l.lowID || near, l.highID || far
		} else {
			l.high, l.highID, l.lowID = true, l.highID || near, l.lowID || far
		}
	}
	type halves struct{ low, high []point }
	pairs := map[[2]int64]*halves{}
	for _, root := range roots {
		key := [2]int64{root.low, root.high}
		h := pairs[key]
		if h == nil {
			h = &halves{}
			pairs[key] = h
		}
		switch l := links[root]; {
		case !l.high && !l.highID:
			h.low = append(h.low, root)
		case !l.low && !l.lowID:
			h.high = append(h.high, root)
		}
	}
	for _, h := range pairs { // the pairs are independent, so order is free
		if len(h.low) == 1 && len(h.high) == 1 {
			parent[h.low[0]] = h.high[0]
		}
	}
}
