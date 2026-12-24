package topology

import (
	"fmt"
	"slices"
	"strings"

	"gncnms/internal/store"
)

// joinMatched moves the unmatched rows that belong to a link already known on
// the same reporter port (CDP often fails to match where LLDP did) to that
// link's list, and returns the rest. A row belongs when it names the neighbour
// a matched row of the port names, or, for a link between two devices on the
// map, the device at its far end. A moved row takes the matched remote and no
// remote port, so it adds nothing about the far side.
func joinMatched(unmatched []store.Neighbor, onMap map[int64]Node, ps ports, direct, outside *[]store.Neighbor) []store.Neighbor {
	local := func(n store.Neighbor) end {
		return end{n.DeviceID, ps.end(n.DeviceID, n.LocalPortID, n.LocalPortName)}
	}
	// farAt lists the devices that a port of a device is linked to, as either
	// side's rows tell it.
	farAt := map[end][]int64{}
	for _, m := range *direct {
		remote := *m.RemoteDeviceID
		near, far := local(m), end{remote, ps.end(remote, m.RemotePortID, m.RemotePort)}
		farAt[near] = append(farAt[near], remote)
		farAt[far] = append(farAt[far], m.DeviceID)
	}
	var toDirect, toOutside, rest []store.Neighbor
	join := func(to *[]store.Neighbor, u store.Neighbor, remote *int64, tenant int64) {
		u.RemoteDeviceID, u.RemoteTenantID = remote, tenant
		u.RemotePortID, u.RemotePort = nil, ""
		*to = append(*to, u)
	}
	for _, u := range unmatched {
		at := local(u)
		if at.port == "" {
			rest = append(rest, u)
			continue
		}
		same := func(m store.Neighbor) bool { return local(m) == at && sameIdentity(u, m) }
		if i := slices.IndexFunc(*direct, same); i >= 0 {
			join(&toDirect, u, (*direct)[i].RemoteDeviceID, (*direct)[i].RemoteTenantID)
		} else if i := slices.IndexFunc(*outside, same); i >= 0 {
			join(&toOutside, u, (*outside)[i].RemoteDeviceID, (*outside)[i].RemoteTenantID)
		} else if i := slices.IndexFunc(farAt[at], func(id int64) bool { return names(u, onMap[id]) }); i >= 0 {
			id := farAt[at][i]
			join(&toDirect, u, &id, onMap[id].TenantID)
		} else {
			rest = append(rest, u)
		}
	}
	*direct = append(*direct, toDirect...)
	*outside = append(*outside, toOutside...)
	return rest
}

// names reports whether a row's sysName or management IP is that of a node.
func names(n store.Neighbor, node Node) bool {
	name := normalizeName(n.RemoteSysName)
	return name != "" && name == normalizeName(node.Name) || n.RemoteMgmtIP != "" && n.RemoteMgmtIP == node.IP
}

// sameIdentity reports whether two rows name their neighbour by the same
// sysName, chassis ID or management IP.
func sameIdentity(a, b store.Neighbor) bool {
	same := func(x, y string) bool { return x != "" && x == y }
	ca, _ := chassisID(a.RemoteChassisID)
	cb, _ := chassisID(b.RemoteChassisID)
	return same(normalizeName(a.RemoteSysName), normalizeName(b.RemoteSysName)) ||
		same(ca, cb) || same(a.RemoteMgmtIP, b.RemoteMgmtIP)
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
//
// The rows that are not missing make the links first, so that an old row
// cannot bridge two cables. A missing row then joins the one such link it
// touches, is dropped from the map if it touches two, and otherwise makes
// links with the other missing rows.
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
	ends := make([][]point, len(rows)) // the port ends each row names
	localKeys, remoteKeys := make([]string, len(rows)), make([]string, len(rows))
	for i, n := range rows {
		remote := *n.RemoteDeviceID
		low, high := min(n.DeviceID, remote), max(n.DeviceID, remote)
		localKeys[i] = ps.end(n.DeviceID, n.LocalPortID, n.LocalPortName)
		remoteKeys[i] = ps.end(remote, n.RemotePortID, n.RemotePort)
		for _, e := range []end{{n.DeviceID, localKeys[i]}, {remote, remoteKeys[i]}} {
			if e.port != "" {
				ends[i] = append(ends[i], point{low, high, e})
			}
		}
	}
	at := make([]point, len(rows)) // where each row's link is found
	join := func(i int) {
		if len(ends[i]) == 0 { // no port at all: a link of its own
			n := rows[i]
			remote := *n.RemoteDeviceID
			at[i] = point{min(n.DeviceID, remote), max(n.DeviceID, remote), end{int64(-i - 1), ""}}
			return
		}
		at[i] = ends[i][0]
		for _, p := range ends[i][1:] {
			parent[find(at[i])] = find(p)
		}
	}

	var live, gone []int
	liveEnds := map[point]bool{}
	for i, n := range rows {
		if n.Missing {
			continue
		}
		join(i)
		live = append(live, i)
		for _, p := range ends[i] {
			liveEnds[p] = true
		}
	}
	pairOneSided(rows, live, at, localKeys, remoteKeys, find, parent)
	dropped := make([]bool, len(rows))
	for i, n := range rows {
		if !n.Missing {
			continue
		}
		touched := map[point]bool{} // the links of live rows
		for _, p := range ends[i] {
			if liveEnds[p] {
				touched[find(p)] = true
				at[i] = p
			}
		}
		switch len(touched) {
		case 0:
			join(i)
			gone = append(gone, i)
		case 2:
			dropped[i] = true
		}
	}
	pairOneSided(rows, gone, at, localKeys, remoteKeys, find, parent)

	var links []*link
	byRoot := map[point]*link{}
	for i, n := range rows {
		if dropped[i] {
			continue
		}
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
		sides := l.current()
		a, b := sides[0].key(), sides[1].key()
		l.id = fmt.Sprintf("n:%d:%d:%s|%s", sides[0].device, sides[1].device, min(a, b), max(a, b))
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
// either, which belongs to which is unknown, and all stay apart. Only the rows
// listed in among are looked at.
func pairOneSided(rows []store.Neighbor, among []int, at []point, localKeys, remoteKeys []string,
	find func(point) point, parent map[point]point) {
	type seenBy struct{ low, high, lowID, highID bool }
	links := map[point]*seenBy{}
	var roots []point
	for _, i := range among {
		n := rows[i]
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
