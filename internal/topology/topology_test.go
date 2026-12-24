package topology

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"gncnms/internal/store"
)

func dev(id, tenant int64, name, status string, parent int64) store.Device {
	d := store.Device{ID: id, TenantID: tenant, TenantName: map[int64]string{1: "PT A", 2: "PT B"}[tenant],
		Hostname: name, IP: "10.0.0." + name, Status: status}
	if parent != 0 {
		d.ParentID = &parent
	}
	return d
}

func edges(g Graph) []string {
	out := []string{}
	for _, e := range g.Edges {
		out = append(out, strings.Join([]string{e.ID, e.From, e.To, e.Kind, e.Status}, " "))
	}
	slices.Sort(out)
	return out
}

func TestBuildParentEdges(t *testing.T) {
	core := dev(1, 1, "core", "up", 0)
	sw := dev(2, 1, "sw", "up", 1)
	sw.Vendor, sw.Model, sw.StatusReason, sw.ICMPRTTms = "mikrotik", "CRS326", "cpu_high", 1.5
	ap := dev(3, 1, "ap", "down", 2)
	g := Build([]store.Device{core, sw, ap}, map[int64]store.Device{1: core, 2: sw}, store.Scope{TenantIDs: []int64{1}}, false)

	want := []string{"p:2:1 d:1 d:2 parent up", "p:3:2 d:2 d:3 parent down"}
	if got := edges(g); !slices.Equal(got, want) {
		t.Fatalf("edges %q, want %q", got, want)
	}
	wantNode := Node{ID: "d:2", DeviceID: 2, Name: "sw", IP: "10.0.0.sw", Status: "up", Reason: "cpu_high",
		Vendor: "mikrotik", Model: "CRS326", TenantID: 1, TenantName: "PT A", Site: "1|", RTTms: 1.5}
	if len(g.Nodes) != 3 || g.Nodes[1] != wantNode {
		t.Fatalf("nodes %+v", g.Nodes)
	}

	// A down parent takes the edge to its child down too.
	core.Status = "down"
	g = Build([]store.Device{core, sw}, map[int64]store.Device{1: core}, store.Scope{All: true}, false)
	if got := edges(g); !slices.Equal(got, []string{"p:2:1 d:1 d:2 parent down"}) {
		t.Fatalf("edges %q", got)
	}

	b, _ := json.Marshal(g)
	for _, key := range []string{`"nodes"`, `"edges"`, `"sites"`, `"id"`, `"device_id"`, `"name"`, `"ip"`, `"status"`, `"reason"`,
		`"vendor"`, `"model"`, `"tenant_id"`, `"tenant_name"`, `"site"`, `"rtt_ms"`, `"external"`, `"key"`, `"label"`,
		`"from"`, `"to"`, `"kind"`, `"from_port"`, `"to_port"`, `"util":null`, `"speed_bps"`, `"in_bps"`, `"out_bps"`} {
		if !strings.Contains(string(b), key) {
			t.Errorf("JSON lacks %s: %s", key, b)
		}
	}
}

func TestBuildHidesOutOfScopeParent(t *testing.T) {
	hidden := func(id int64, status string) store.Device {
		d := dev(id, 2, "gnc-core", status, 0)
		d.Vendor, d.Model, d.Location, d.StatusReason, d.ICMPRTTms = "cisco", "ASR9000", "POP Rahasia", "no_ping", 7
		return d
	}
	a1, a2 := dev(1, 1, "a1", "up", 987654), dev(2, 1, "a2", "up", 876543)
	sc := store.Scope{TenantIDs: []int64{1}}
	for _, tc := range []struct{ first, second, want string }{
		{"up", "up", ""},
		{"up", "down", "down"},
		{"unreachable", "up", "down"},
		{"warning", "unknown", ""},
	} {
		g := Build([]store.Device{a1, a2},
			map[int64]store.Device{987654: hidden(987654, tc.first), 876543: hidden(876543, tc.second)}, sc, false)
		if len(g.Nodes) != 3 {
			t.Fatalf("hidden parents must collapse into one node: %+v", g.Nodes)
		}
		want := Node{ID: "ext:gnc", Name: "Jaringan GNC", Status: tc.want, External: true}
		if g.Nodes[2] != want {
			t.Fatalf("%s/%s: external node %+v, want %+v", tc.first, tc.second, g.Nodes[2], want)
		}
		status := "up"
		if tc.want == "down" {
			status = "down"
		}
		wantEdges := []string{"p:1:ext:gnc ext:gnc d:1 parent " + status, "p:2:ext:gnc ext:gnc d:2 parent " + status}
		if got := edges(g); !slices.Equal(got, wantEdges) {
			t.Fatalf("edges %q, want %q", got, wantEdges)
		}
		if len(g.Sites) != 1 {
			t.Fatalf("sites %+v", g.Sites)
		}
		b, _ := json.Marshal(g)
		for _, secret := range []string{"987654", "876543", "gnc-core", "ASR9000", "cisco", "POP Rahasia", "PT B", "no_ping"} {
			if strings.Contains(string(b), secret) {
				t.Fatalf("output reveals %q: %s", secret, b)
			}
		}
	}
}

func TestBuildSiteLabels(t *testing.T) {
	a := dev(1, 1, "a", "up", 0)
	b := dev(2, 1, "b", "up", 0)
	b.Location = "Gudang"
	c := dev(3, 1, "c", "up", 0)
	c.Location = "Gudang"
	d := dev(4, 2, "d", "up", 0)
	d.Location = "Gudang"
	ds := []store.Device{a, b, c, d}

	g := Build(ds, nil, store.Scope{All: true}, false)
	want := []Site{{Key: "1|", Label: "Tanpa lokasi", TenantID: 1}, {Key: "1|Gudang", Label: "Gudang", TenantID: 1},
		{Key: "2|Gudang", Label: "Gudang", TenantID: 2}}
	if !slices.Equal(g.Sites, want) {
		t.Fatalf("sites %+v", g.Sites)
	}
	if g.Nodes[0].Site != "1|" || g.Nodes[2].Site != "1|Gudang" || g.Nodes[3].Site != "2|Gudang" {
		t.Fatalf("node sites %+v", g.Nodes)
	}

	g = Build(ds, nil, store.Scope{All: true}, true)
	labels := []string{g.Sites[0].Label, g.Sites[1].Label, g.Sites[2].Label}
	if !slices.Equal(labels, []string{"PT A, Tanpa lokasi", "PT A, Gudang", "PT B, Gudang"}) {
		t.Fatalf("labels %q", labels)
	}
}

func TestBuildEmpty(t *testing.T) {
	b, _ := json.Marshal(Build(nil, nil, store.Scope{All: true}, true))
	if string(b) != `{"nodes":[],"edges":[],"sites":[]}` {
		t.Fatalf("got %s", b)
	}
}

var t0 = time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)

func id64(v int64) *int64 { return &v }

func port(id, tenant, device int64, name string) store.Port {
	return store.Port{ID: id, TenantID: tenant, DeviceID: device, Name: name, SpeedBps: 1e9, OperStatus: 1}
}

func portMap(ps ...store.Port) map[int64]store.Port {
	m := map[int64]store.Port{}
	for _, p := range ps {
		m[p.ID] = p
	}
	return m
}

// seen is a neighbour row of reporter about the monitored device remote (0:
// unmatched). Port IDs of 0 are unresolved.
func seen(proto string, reporter, localPort int64, localName string, remote, remotePort int64, remoteName string) store.Neighbor {
	n := store.Neighbor{TenantID: 1, DeviceID: reporter, LastSeen: t0}
	n.Protocol, n.LocalPortName, n.RemotePort = proto, localName, remoteName
	if localPort != 0 {
		n.LocalPortID = id64(localPort)
	}
	if remote != 0 {
		n.RemoteDeviceID, n.RemoteTenantID = id64(remote), 1
	}
	if remotePort != 0 {
		n.RemotePortID = id64(remotePort)
	}
	return n
}

var (
	scopeA  = store.Scope{TenantIDs: []int64{1}}
	portsAB = portMap(port(11, 1, 1, "Gi1/0/1"), port(21, 1, 2, "ether1"))
)

// graphAB is two unrelated devices of tenant A.
func graphAB() Graph {
	return Build([]store.Device{dev(1, 1, "a", "up", 0), dev(2, 1, "b", "up", 0)}, nil, scopeA, false)
}

func physical(t *testing.T, ns []store.Neighbor, ports map[int64]store.Port) Edge {
	t.Helper()
	g := graphAB()
	AddNeighbors(&g, ns, ports, scopeA)
	if len(g.Edges) != 1 {
		t.Fatalf("want one edge, got %+v", g.Edges)
	}
	return g.Edges[0]
}

func TestNeighborEdgesMergeBothDirections(t *testing.T) {
	rows := []store.Neighbor{
		seen("lldp", 2, 21, "ether1", 1, 11, "Gi1/0/1"),
		seen("cdp", 1, 11, "Gi1/0/1", 2, 21, "ether1"),
		seen("lldp", 1, 11, "Gi1/0/1", 2, 21, "ether1"),
	}
	e := physical(t, rows, portsAB)
	want := Edge{ID: "n:1:2:id:11|id:21", From: "d:1", To: "d:2", Kind: "lldp", FromPort: "Gi1/0/1", ToPort: "ether1",
		Status: "up", Util: e.Util, SpeedBps: 1e9}
	if e != want || e.Util == nil || *e.Util != 0 {
		t.Fatalf("edge %+v, want %+v", e, want)
	}

	// The newest row names the protocol; CDP beats MNDP when seen together.
	rows[1].LastSeen = t0.Add(time.Minute)
	if e := physical(t, rows, portsAB); e.Kind != "cdp" {
		t.Fatalf("kind %q", e.Kind)
	}
	mndp := seen("mndp", 2, 21, "ether1", 1, 11, "Gi1/0/1")
	if e := physical(t, []store.Neighbor{mndp, seen("cdp", 1, 11, "Gi1/0/1", 2, 21, "ether1")}, portsAB); e.Kind != "cdp" {
		t.Fatalf("kind %q", e.Kind)
	}
}

func TestNeighborEdgesMergeByPortName(t *testing.T) {
	// One side knows the remote port by name only, the other has its ID.
	e := physical(t, []store.Neighbor{
		seen("lldp", 1, 11, "Gi1/0/1", 2, 0, " Ether1 "),
		seen("lldp", 2, 21, "ether1", 1, 0, "unknown-port"),
	}, portsAB)
	if e.ID != "n:1:2:id:11|id:21" || e.FromPort != "Gi1/0/1" || e.ToPort != "ether1" {
		t.Fatalf("edge %+v", e)
	}
	// Without a matched port the name is the key and the reported text the label.
	e = physical(t, []store.Neighbor{seen("cdp", 1, 0, " Gi9 ", 2, 0, "Eth9")}, nil)
	if e.ID != "n:1:2:name:eth9|name:gi9" || e.FromPort != " Gi9 " || e.ToPort != "Eth9" || e.Util != nil {
		t.Fatalf("edge %+v", e)
	}
}

func TestParallelCablesStayApart(t *testing.T) {
	g := graphAB()
	AddNeighbors(&g, []store.Neighbor{
		seen("lldp", 1, 11, "Gi1/0/1", 2, 21, "ether1"),
		seen("lldp", 1, 12, "Gi1/0/2", 2, 22, "ether2"),
		seen("cdp", 2, 22, "ether2", 1, 12, "Gi1/0/2"),
		// Unknown remote ports must not join cables.
		seen("lldp", 1, 13, "Gi1/0/3", 2, 0, ""),
		seen("lldp", 1, 14, "Gi1/0/4", 2, 0, ""),
	}, portMap(port(11, 1, 1, "Gi1/0/1"), port(12, 1, 1, "Gi1/0/2"), port(21, 1, 2, "ether1"), port(22, 1, 2, "ether2")), scopeA)
	want := []string{"n:1:2:id:11|id:21 d:1 d:2 lldp up", "n:1:2:id:12|id:22 d:1 d:2 lldp up",
		"n:1:2:|id:13 d:1 d:2 lldp up", "n:1:2:|id:14 d:1 d:2 lldp up"}
	if got := edges(g); !slices.Equal(got, want) {
		t.Fatalf("edges %q, want %q", got, want)
	}
}

func TestNeighborReplacesParentEdge(t *testing.T) {
	a, b := dev(1, 1, "a", "up", 0), dev(2, 1, "b", "up", 1)
	g := Build([]store.Device{a, b}, map[int64]store.Device{1: a}, scopeA, false)
	AddNeighbors(&g, []store.Neighbor{
		seen("lldp", 1, 11, "Gi1/0/1", 2, 21, "ether1"),
		seen("lldp", 1, 12, "Gi1/0/2", 2, 22, "ether2"),
	}, portsAB, scopeA)
	if len(g.Edges) != 2 || !g.Edges[0].Parent || !g.Edges[1].Parent || g.Edges[0].Kind != "lldp" || g.Edges[1].Kind != "lldp" {
		t.Fatalf("edges %+v", g.Edges)
	}
	b2, _ := json.Marshal(g)
	for _, key := range []string{`"parent":true`, `"unmonitored":false`} {
		if !strings.Contains(string(b2), key) {
			t.Errorf("JSON lacks %s: %s", key, b2)
		}
	}
}

func TestNeighborReplacesExternalParentEdge(t *testing.T) {
	a := dev(1, 1, "a", "up", 9)
	g := Build([]store.Device{a}, map[int64]store.Device{9: dev(9, 2, "gnc-core", "up", 0)}, scopeA, false)
	row := seen("lldp", 1, 11, "Gi1/0/1", 9, 0, "xe-0")
	row.RemoteTenantID = 2
	AddNeighbors(&g, []store.Neighbor{row}, portsAB, scopeA)
	if got := edges(g); !slices.Equal(got, []string{"n:1:ext:id:11 ext:gnc d:1 lldp up"}) || !g.Edges[0].Parent || len(g.Nodes) != 2 {
		t.Fatalf("edges %q nodes %+v", got, g.Nodes)
	}
	// The parent end has no port name; the figures are still the reporter's.
	if e := g.Edges[0]; e.FromPort != "" || e.ToPort != "Gi1/0/1" || e.SpeedBps != 1e9 {
		t.Fatalf("edge %+v", e)
	}
}

// The layout ranks From above To, so a link that replaces a parent edge runs
// from the parent even when the child has the lower ID. The edge ID, which
// saved state may hold, does not change with it.
func TestReplacedParentEdgeKeepsItsDirection(t *testing.T) {
	a, b := dev(1, 1, "a", "up", 2), dev(2, 1, "b", "up", 0)
	g := Build([]store.Device{a, b}, map[int64]store.Device{2: b}, scopeA, false)
	child, parent := port(11, 1, 1, "Gi1/0/1"), port(21, 1, 2, "ether1")
	child.OutBps, parent.OutBps = 100e6, 200e6
	AddNeighbors(&g, []store.Neighbor{
		seen("lldp", 1, 11, "Gi1/0/1", 2, 21, "ether1"),
		seen("lldp", 2, 21, "ether1", 1, 11, "Gi1/0/1"),
	}, portMap(child, parent), scopeA)
	e := g.Edges[0]
	if len(g.Edges) != 1 || e.ID != "n:1:2:id:11|id:21" || e.From != "d:2" || e.To != "d:1" || !e.Parent ||
		e.FromPort != "ether1" || e.ToPort != "Gi1/0/1" || e.OutBps != 200e6 {
		t.Fatalf("edges %+v", g.Edges)
	}
}

func TestEdgeUtilFromPorts(t *testing.T) {
	local := port(11, 1, 1, "Gi1/0/1")
	local.InBps, local.OutBps = 100e6, 850e6
	remote := port(21, 1, 2, "ether1")
	remote.SpeedBps, remote.InBps = 10e9, 850e6
	row := []store.Neighbor{seen("lldp", 1, 11, "Gi1/0/1", 2, 21, "ether1")}
	e := physical(t, row, portMap(local, remote))
	if e.Util == nil || *e.Util != 85 || e.SpeedBps != 1e9 || e.InBps != 100e6 || e.OutBps != 850e6 {
		t.Fatalf("edge %+v util %v", e, e.Util)
	}
	// Without the From port the To port gives the figures.
	e = physical(t, row, portMap(remote))
	if e.Util == nil || *e.Util != 8.5 || e.SpeedBps != 10e9 || e.InBps != 850e6 {
		t.Fatalf("edge %+v util %v", e, e.Util)
	}
	// A port of a tenant outside the scope counts for nothing.
	local.TenantID, local.OperStatus, local.Name = 2, 2, "secret"
	e = physical(t, row, portMap(local, remote))
	if *e.Util != 8.5 || e.Status != "up" || e.FromPort != "Gi1/0/1" || e.SpeedBps != 10e9 {
		t.Fatalf("edge %+v", e)
	}
}

func TestEdgeUtilNilWhenNoSpeed(t *testing.T) {
	a, b := port(11, 1, 1, "Gi1/0/1"), port(21, 1, 2, "ether1")
	a.SpeedBps, b.SpeedBps, a.OutBps = 0, 0, 5e6
	e := physical(t, []store.Neighbor{seen("lldp", 1, 11, "Gi1/0/1", 2, 21, "ether1")}, portMap(a, b))
	if e.Util != nil {
		t.Fatalf("util %v", *e.Util)
	}
}

func TestEdgeStatus(t *testing.T) {
	rows := func(missA, missB bool) []store.Neighbor {
		ns := []store.Neighbor{seen("lldp", 1, 11, "Gi1/0/1", 2, 21, "ether1"), seen("lldp", 2, 21, "ether1", 1, 11, "Gi1/0/1")}
		ns[0].Missing, ns[1].Missing = missA, missB
		return ns
	}
	for id := range portsAB {
		ports := portMap(portsAB[11], portsAB[21])
		p := ports[id]
		p.OperStatus = 2
		ports[id] = p
		if e := physical(t, rows(true, true), ports); e.Status != "down" {
			t.Fatalf("port %d down: %q", id, e.Status)
		}
	}
	if e := physical(t, rows(true, true), portsAB); e.Status != "stale" {
		t.Fatalf("all missing: %q", e.Status)
	}
	if e := physical(t, rows(true, false), portsAB); e.Status != "up" {
		t.Fatalf("one missing: %q", e.Status)
	}
}

func TestNeighborOutOfScopeGoesToExternal(t *testing.T) {
	g := graphAB()
	lldp := seen("lldp", 1, 11, "Gi1/0/1", 9, 91, "xe-reported")
	cdp := seen("cdp", 1, 0, "gi1/0/1", 9, 0, "xe-reported")
	for _, n := range []*store.Neighbor{&lldp, &cdp} {
		n.RemoteTenantID, n.RemoteDeviceName = 2, "gnc-core"
	}
	remote := port(91, 2, 9, "xe-secret")
	remote.SpeedBps, remote.OperStatus, remote.OutBps = 123456789000, 2, 987654
	AddNeighbors(&g, []store.Neighbor{lldp, cdp}, portMap(portsAB[11], remote), scopeA)

	if got := edges(g); !slices.Equal(got, []string{"n:1:ext:id:11 d:1 ext:gnc lldp up"}) {
		t.Fatalf("edges %q", got)
	}
	if e := g.Edges[0]; e.FromPort != "Gi1/0/1" || e.ToPort != "" || e.SpeedBps != 1e9 || e.Parent {
		t.Fatalf("edge %+v", e)
	}
	want := Node{ID: "ext:gnc", Name: "Jaringan GNC", External: true}
	if len(g.Nodes) != 3 || g.Nodes[2] != want {
		t.Fatalf("nodes %+v", g.Nodes)
	}
	b, _ := json.Marshal(g)
	for _, secret := range []string{"gnc-core", "xe-secret", "123456789000", "987654", "PT B"} {
		if strings.Contains(string(b), secret) {
			t.Fatalf("output reveals %q: %s", secret, b)
		}
	}
}

func TestUnmonitoredNeighborsShareNode(t *testing.T) {
	a, b := dev(1, 1, "a", "up", 0), dev(2, 1, "b", "up", 0)
	a.Location = "Gudang"
	g := Build([]store.Device{a, b}, nil, scopeA, false)
	unmatched := func(reporter, localPort int64, chassis, ip, name string) store.Neighbor {
		n := seen("lldp", reporter, localPort, "p", 0, 0, "eth0")
		n.RemoteChassisID, n.RemoteMgmtIP, n.RemoteSysName = chassis, ip, name
		return n
	}
	cdp := unmatched(1, 11, "", "", "AP.example.net") // LLDP and CDP of one cable
	cdp.Protocol = "cdp"
	AddNeighbors(&g, []store.Neighbor{
		unmatched(2, 21, "aa:bb:cc:dd:ee:ff", "10.9.0.1", ""),
		cdp,
		unmatched(1, 11, "aa:bb:cc:dd:ee:ff", "", "ap"),
		unmatched(1, 12, "", "10.9.0.2", ""),
		unmatched(2, 22, "", "", "Printer.lan"),
		unmatched(2, 23, "", "", ""), // nothing to identify it by
	}, portsAB, scopeA)

	want := []string{
		"n:1:u:aa:bb:cc:dd:ee:ff:id:11 d:1 u:aa:bb:cc:dd:ee:ff lldp up",
		"n:1:u:t1:ip:10.9.0.2:id:12 d:1 u:t1:ip:10.9.0.2 lldp up",
		"n:2:u:aa:bb:cc:dd:ee:ff:id:21 d:2 u:aa:bb:cc:dd:ee:ff lldp up",
		"n:2:u:t1:n:printer:id:22 d:2 u:t1:n:printer lldp up",
	}
	if got := edges(g); !slices.Equal(got, want) {
		t.Fatalf("edges %q, want %q", got, want)
	}
	wantNodes := []Node{
		{ID: "u:aa:bb:cc:dd:ee:ff", Name: "AP.example.net", IP: "10.9.0.1", Site: "1|Gudang", Unmonitored: true},
		{ID: "u:t1:ip:10.9.0.2", Name: "10.9.0.2", IP: "10.9.0.2", Site: "1|Gudang", Unmonitored: true},
		{ID: "u:t1:n:printer", Name: "Printer.lan", Site: "1|", Unmonitored: true},
	}
	if len(g.Nodes) != 5 || !slices.Equal(g.Nodes[2:], wantNodes) {
		t.Fatalf("nodes %+v", g.Nodes)
	}
	if g.Edges[0].ToPort != "eth0" {
		t.Fatalf("edge %+v", g.Edges[1])
	}
}

func TestNeighborsOfHiddenDevicesAreSkipped(t *testing.T) {
	g := graphAB()
	AddNeighbors(&g, []store.Neighbor{
		seen("lldp", 7, 0, "x", 1, 11, "Gi1/0/1"), // reporter not on the map
		seen("lldp", 1, 11, "Gi1/0/1", 7, 0, "x"), // in-scope remote not on the map
	}, portsAB, scopeA)
	if len(g.Edges) != 0 || len(g.Nodes) != 2 {
		t.Fatalf("graph %+v", g)
	}
}

// unmatched is a row of reporter's local port about a neighbour no device matches.
func unmatched(proto string, reporter, localPort int64, localName, chassis, ip, sysName string) store.Neighbor {
	n := seen(proto, reporter, localPort, localName, 0, 0, "reported-port")
	n.RemoteChassisID, n.RemoteMgmtIP, n.RemoteSysName = chassis, ip, sysName
	return n
}

func TestUnmatchedRowJoinsMatchedLink(t *testing.T) {
	lldp := seen("lldp", 1, 11, "Gi1/0/1", 2, 21, "ether1")
	lldp.RemoteSysName, lldp.RemoteChassisID, lldp.RemoteMgmtIP, lldp.Missing = "B.example.net", "aa:bb:cc:00:00:02", "10.0.0.2", true
	for name, row := range map[string]store.Neighbor{
		"name":    unmatched("cdp", 1, 0, "gi1/0/1", "", "", "b"),
		"chassis": unmatched("cdp", 1, 11, "Gi1/0/1", "AABB.CC00.0002", "", ""),
		"ip":      unmatched("cdp", 1, 11, "Gi1/0/1", "", "10.0.0.2", ""),
	} {
		g := graphAB()
		row.LastSeen = t0.Add(time.Minute)
		AddNeighbors(&g, []store.Neighbor{row, lldp}, portsAB, scopeA)
		// The joined row counts for Kind and Missing. It names no far port, so
		// that side comes from the missing LLDP row.
		if got := edges(g); !slices.Equal(got, []string{"n:1:2:id:11|id:21 d:1 d:2 cdp up"}) || len(g.Nodes) != 2 {
			t.Fatalf("%s: edges %q nodes %+v", name, got, g.Nodes)
		}
		if g.Edges[0].ToPort != "ether1" {
			t.Fatalf("%s: edge %+v", name, g.Edges[0])
		}
		// Its status and figures count too.
		far := port(21, 1, 2, "ether1")
		far.OperStatus, far.SpeedBps, far.OutBps = 2, 1e8, 5e7
		g = graphAB()
		AddNeighbors(&g, []store.Neighbor{row, lldp}, portMap(portsAB[11], far), scopeA)
		if e := g.Edges[0]; e.Status != "down" || *e.Util != 50 {
			t.Fatalf("%s: far port %+v", name, e)
		}
	}
}

func TestUnmatchedRowJoinsExternalLink(t *testing.T) {
	g := graphAB()
	lldp := seen("lldp", 1, 11, "Gi1/0/1", 9, 0, "xe-0")
	lldp.RemoteTenantID, lldp.RemoteSysName, lldp.Missing = 2, "core", true
	cdp := unmatched("cdp", 1, 11, "Gi1/0/1", "", "10.9.9.9", "Core")
	cdp.LastSeen = t0.Add(time.Minute)
	AddNeighbors(&g, []store.Neighbor{lldp, cdp}, portsAB, scopeA)
	if got := edges(g); !slices.Equal(got, []string{"n:1:ext:id:11 d:1 ext:gnc cdp up"}) || len(g.Nodes) != 3 {
		t.Fatalf("edges %q nodes %+v", got, g.Nodes)
	}
	b, _ := json.Marshal(g)
	if g.Edges[0].ToPort != "" || strings.Contains(string(b), "reported-port") || strings.Contains(string(b), "10.9.9.9") {
		t.Fatalf("output: %s", b)
	}
}

func TestUnmatchedHubNeighborKeepsItsNode(t *testing.T) {
	g := graphAB()
	lldp := seen("lldp", 1, 11, "Gi1/0/1", 2, 21, "ether1")
	lldp.RemoteSysName, lldp.RemoteChassisID = "b", "aa:bb:cc:00:00:02"
	AddNeighbors(&g, []store.Neighbor{
		lldp,
		unmatched("lldp", 1, 11, "Gi1/0/1", "aa:bb:cc:00:00:99", "", "phone"),
		unmatched("cdp", 1, 12, "Gi1/0/2", "", "", "b"), // another port
	}, portsAB, scopeA)
	want := []string{"n:1:2:id:11|id:21 d:1 d:2 lldp up",
		"n:1:u:aa:bb:cc:00:00:99:id:11 d:1 u:aa:bb:cc:00:00:99 lldp up",
		"n:1:u:t1:n:b:id:12 d:1 u:t1:n:b cdp up"}
	if got := edges(g); !slices.Equal(got, want) || len(g.Nodes) != 4 {
		t.Fatalf("edges %q nodes %+v", got, g.Nodes)
	}
}

func TestUnresolvedEndsOfOneCablePair(t *testing.T) {
	ports := portMap(port(11, 1, 1, "Gi1/0/1"), port(12, 1, 1, "Gi1/0/2"), port(21, 1, 2, "ether1"), port(22, 1, 2, "ether2"))
	a1 := seen("lldp", 1, 11, "Gi1/0/1", 2, 0, "x1")
	b1 := seen("lldp", 2, 21, "ether1", 1, 0, "y1")
	a2 := seen("lldp", 1, 12, "Gi1/0/2", 2, 0, "x2")
	b2 := seen("lldp", 2, 22, "ether2", 1, 0, "y2")
	for _, tc := range []struct {
		name string
		rows []store.Neighbor
		want []string
	}{
		{"one cable", []store.Neighbor{a1, b1}, []string{"n:1:2:id:11|id:21"}},
		{"one cable, no remote port", []store.Neighbor{seen("cdp", 1, 11, "Gi1/0/1", 2, 0, ""), b1}, []string{"n:1:2:id:11|id:21"}},
		// Which end belongs to which is unknown, so nothing is paired.
		{"two cables", []store.Neighbor{a1, a2, b1, b2},
			[]string{"n:1:2:id:11|name:x1", "n:1:2:id:12|name:x2", "n:1:2:id:21|name:y1", "n:1:2:id:22|name:y2"}},
		{"two against one", []store.Neighbor{a1, a2, b1},
			[]string{"n:1:2:id:11|name:x1", "n:1:2:id:12|name:x2", "n:1:2:id:21|name:y1"}},
		// A cable resolved on both sides is no candidate.
		{"beside a resolved cable", []store.Neighbor{seen("lldp", 1, 12, "Gi1/0/2", 2, 22, "ether2"), a1, b1},
			[]string{"n:1:2:id:11|id:21", "n:1:2:id:12|id:22"}},
		// Both rows from one side are two cables.
		{"one side only", []store.Neighbor{a1, a2}, []string{"n:1:2:id:11|name:x1", "n:1:2:id:12|name:x2"}},
	} {
		g := graphAB()
		AddNeighbors(&g, tc.rows, ports, scopeA)
		got := []string{}
		for _, e := range g.Edges {
			got = append(got, e.ID)
		}
		if !slices.Equal(got, tc.want) {
			t.Fatalf("%s: edges %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestDefaultIdentitiesStayPerTenant(t *testing.T) {
	g := Build([]store.Device{dev(1, 1, "a", "up", 0), dev(2, 2, "b", "up", 0)}, nil, store.Scope{All: true}, true)
	var rows []store.Neighbor
	for _, reporter := range []int64{1, 2} {
		for port, id := range [][3]string{{"", "192.168.88.1", ""}, {"", "", "MikroTik"}, {"ether1", "", ""}, {"00-00-5E-00-53-01", "", ""}} {
			n := unmatched("lldp", reporter, 0, string(rune('a'+port)), id[0], id[1], id[2])
			n.TenantID = reporter
			rows = append(rows, n)
		}
	}
	AddNeighbors(&g, rows, nil, store.Scope{All: true})
	got := []string{}
	for _, n := range g.Nodes {
		if n.Unmonitored {
			got = append(got, n.ID+" "+n.Name)
		}
	}
	want := []string{"u:00:00:5e:00:53:01 00-00-5E-00-53-01",
		"u:t1:c:ether1 ether1", "u:t1:ip:192.168.88.1 192.168.88.1", "u:t1:n:mikrotik MikroTik",
		"u:t2:c:ether1 ether1", "u:t2:ip:192.168.88.1 192.168.88.1", "u:t2:n:mikrotik MikroTik"}
	if !slices.Equal(got, want) || len(g.Edges) != 8 {
		t.Fatalf("nodes %q, want %q; edges %d", got, want, len(g.Edges))
	}
}

func TestMovedCableIsDecidedByLiveRows(t *testing.T) {
	// old is down and slower figures show if it is used; ids are ordered so
	// that the old port would win the smallest-key choice.
	moved := func(id, device int64, name string) store.Port {
		p := port(id, 1, device, name)
		p.OperStatus, p.SpeedBps, p.InBps = 2, 1e8, 9e7
		return p
	}
	gone := func(n store.Neighbor) store.Neighbor {
		n.Missing, n.LastSeen = true, t0.Add(-time.Hour)
		return n
	}
	for _, tc := range []struct {
		name  string
		rows  []store.Neighbor
		ports map[int64]store.Port
		want  Edge
	}{
		{"B end", []store.Neighbor{
			gone(seen("lldp", 1, 11, "Gi1/0/1", 2, 21, "ether1")),
			gone(seen("lldp", 2, 21, "ether1", 1, 11, "Gi1/0/1")),
			seen("lldp", 1, 11, "Gi1/0/1", 2, 22, "ether2"),
			seen("lldp", 2, 22, "ether2", 1, 11, "Gi1/0/1"),
		}, portMap(port(11, 1, 1, "Gi1/0/1"), moved(21, 2, "ether1"), port(22, 1, 2, "ether2")),
			Edge{ID: "n:1:2:id:11|id:22", FromPort: "Gi1/0/1", ToPort: "ether2"}},
		{"A end", []store.Neighbor{
			gone(seen("lldp", 1, 11, "Gi1/0/1", 2, 21, "ether1")),
			gone(seen("lldp", 2, 21, "ether1", 1, 11, "Gi1/0/1")),
			seen("lldp", 1, 12, "Gi1/0/2", 2, 21, "ether1"),
			seen("lldp", 2, 21, "ether1", 1, 12, "Gi1/0/2"),
		}, portMap(moved(11, 1, "Gi1/0/1"), port(12, 1, 1, "Gi1/0/2"), port(21, 1, 2, "ether1")),
			Edge{ID: "n:1:2:id:12|id:21", FromPort: "Gi1/0/2", ToPort: "ether1"}},
	} {
		e := physical(t, tc.rows, tc.ports)
		want := tc.want
		want.From, want.To, want.Kind, want.Status, want.SpeedBps, want.Util = "d:1", "d:2", "lldp", "up", 1e9, e.Util
		if e != want || e.Util == nil || *e.Util != 0 {
			t.Fatalf("%s: edge %+v, want %+v", tc.name, e, want)
		}
		// With every row missing, all their ports still count.
		for i := range tc.rows {
			tc.rows[i].Missing = true
		}
		if e := physical(t, tc.rows, tc.ports); e.Status != "down" {
			t.Fatalf("%s all missing: %+v", tc.name, e)
		}
	}
}

func TestNullChassisIsNoIdentity(t *testing.T) {
	for _, null := range []string{"00:00:00:00:00:00", "FF-FF-FF-FF-FF-FF"} {
		g := graphAB()
		AddNeighbors(&g, []store.Neighbor{
			unmatched("lldp", 1, 11, "Gi1/0/1", null, "10.9.0.1", ""),
			unmatched("lldp", 1, 11, "Gi1/0/1", null, "10.9.0.2", ""),
			unmatched("lldp", 2, 21, "ether1", null, "", "cam"),
		}, portsAB, scopeA)
		got := []string{}
		for _, n := range g.Nodes[2:] {
			got = append(got, n.ID+" "+n.Name)
		}
		want := []string{"u:t1:ip:10.9.0.1 10.9.0.1", "u:t1:ip:10.9.0.2 10.9.0.2", "u:t1:n:cam cam"}
		if !slices.Equal(got, want) {
			t.Fatalf("%s: nodes %q, want %q", null, got, want)
		}
	}
}

func TestUnmatchedRowJoinsFarSideMatch(t *testing.T) {
	// Only B matched the cable; what A reports names B as the map does.
	b := seen("lldp", 2, 21, "ether1", 1, 11, "Gi1/0/1")
	b.RemoteSysName = "a"
	for name, row := range map[string]store.Neighbor{
		"name": unmatched("cdp", 1, 11, "Gi1/0/1", "", "", "B.lan"),
		"ip":   unmatched("cdp", 1, 0, "gi1/0/1", "aa:bb:cc:00:00:07", "10.0.0.b", ""),
	} {
		g := graphAB()
		AddNeighbors(&g, []store.Neighbor{row, b}, portsAB, scopeA)
		if got := edges(g); !slices.Equal(got, []string{"n:1:2:id:11|id:21 d:1 d:2 lldp up"}) || len(g.Nodes) != 2 {
			t.Fatalf("%s: edges %q nodes %+v", name, got, g.Nodes)
		}
	}
	// Another name, or another port, is another box.
	g := graphAB()
	AddNeighbors(&g, []store.Neighbor{b,
		unmatched("cdp", 1, 11, "Gi1/0/1", "", "10.9.0.1", "phone"),
		unmatched("cdp", 1, 12, "Gi1/0/2", "", "", "b"),
	}, portsAB, scopeA)
	if len(g.Edges) != 3 || len(g.Nodes) != 4 {
		t.Fatalf("edges %q", edges(g))
	}
}

// cable is one cable between ports of a and b, as both ends report it.
func cable(missing bool, aPort int64, aName string, bPort int64, bName string) []store.Neighbor {
	ns := []store.Neighbor{seen("lldp", 1, aPort, aName, 2, bPort, bName), seen("lldp", 2, bPort, bName, 1, aPort, aName)}
	for i := range ns {
		ns[i].Missing = missing
	}
	return ns
}

var portsTwoCables = portMap(port(11, 1, 1, "Gi1/0/1"), port(12, 1, 1, "Gi1/0/2"),
	port(21, 1, 2, "ether1"), port(22, 1, 2, "ether2"))

func TestSwappedCablesStayTwo(t *testing.T) {
	g := graphAB()
	AddNeighbors(&g, slices.Concat(
		cable(true, 11, "Gi1/0/1", 21, "ether1"), cable(true, 12, "Gi1/0/2", 22, "ether2"),
		cable(false, 11, "Gi1/0/1", 22, "ether2"), cable(false, 12, "Gi1/0/2", 21, "ether1"),
	), portsTwoCables, scopeA)
	want := []string{"n:1:2:id:11|id:22 d:1 d:2 lldp up", "n:1:2:id:12|id:21 d:1 d:2 lldp up"}
	if got := edges(g); !slices.Equal(got, want) {
		t.Fatalf("edges %q, want %q", got, want)
	}
}

func TestMissingCableBesideLiveOne(t *testing.T) {
	g := graphAB()
	AddNeighbors(&g, slices.Concat(cable(false, 11, "Gi1/0/1", 21, "ether1"), cable(true, 12, "Gi1/0/2", 22, "ether2")),
		portsTwoCables, scopeA)
	want := []string{"n:1:2:id:11|id:21 d:1 d:2 lldp up", "n:1:2:id:12|id:22 d:1 d:2 lldp stale"}
	if got := edges(g); !slices.Equal(got, want) {
		t.Fatalf("edges %q, want %q", got, want)
	}

	// The halves of a missing cable pair up among themselves, not with a half
	// of a live one.
	a, b := seen("lldp", 1, 11, "Gi1/0/1", 2, 0, "x"), seen("lldp", 2, 21, "ether1", 1, 0, "y")
	goneA, goneB := seen("lldp", 1, 12, "Gi1/0/2", 2, 0, "x2"), seen("lldp", 2, 22, "ether2", 1, 0, "y2")
	goneA.Missing, goneB.Missing = true, true
	g = graphAB()
	AddNeighbors(&g, []store.Neighbor{a, b, goneA, goneB}, portsTwoCables, scopeA)
	if got := edges(g); !slices.Equal(got, want) {
		t.Fatalf("unresolved: edges %q, want %q", got, want)
	}
}

// A device that is down or unreachable keeps its last port figures, which say
// nothing about the link now.
func TestLinkToDeadDevice(t *testing.T) {
	stale, live := port(21, 1, 2, "ether1"), port(11, 1, 1, "Gi1/0/1")
	stale.OutBps = 900e6
	live.OutBps = 100e6
	row := []store.Neighbor{seen("lldp", 1, 11, "Gi1/0/1", 2, 21, "ether1")}
	for _, status := range []string{"down", "unreachable"} {
		g := Build([]store.Device{dev(1, 1, "a", "up", 0), dev(2, 1, "b", status, 0)}, nil, scopeA, false)
		AddNeighbors(&g, row, portMap(live, stale), scopeA)
		if e := g.Edges[0]; e.Status != "down" || e.Util == nil || *e.Util != 10 || e.OutBps != 100e6 {
			t.Errorf("%s far side: edge %+v util %v", status, e, e.Util)
		}
		g = Build([]store.Device{dev(1, 1, "a", status, 0), dev(2, 1, "b", status, 0)}, nil, scopeA, false)
		AddNeighbors(&g, row, portMap(live, stale), scopeA)
		if e := g.Edges[0]; e.Status != "down" || e.Util != nil || e.SpeedBps != 0 || e.InBps != 0 || e.OutBps != 0 {
			t.Errorf("%s both sides: edge %+v util %v", status, e, e.Util)
		}
		// Only the reporter's side counts toward an external or unmonitored node.
		out := seen("lldp", 1, 11, "Gi1/0/1", 9, 0, "xe-0")
		out.RemoteTenantID = 2
		g = Build([]store.Device{dev(1, 1, "a", status, 0)}, nil, scopeA, false)
		AddNeighbors(&g, []store.Neighbor{out}, portMap(live), scopeA)
		if e := g.Edges[0]; e.Status != "down" || e.Util != nil || e.OutBps != 0 {
			t.Errorf("%s reporter, external: edge %+v util %v", status, e, e.Util)
		}
	}
}

func TestDownChildKeepsItsReplacedParentEdgeDown(t *testing.T) {
	a, b := dev(1, 1, "a", "up", 0), dev(2, 1, "b", "down", 1)
	g := Build([]store.Device{a, b}, map[int64]store.Device{1: a}, scopeA, false)
	if len(g.Edges) != 1 || g.Edges[0].Status != "down" {
		t.Fatalf("parent edge %+v", g.Edges)
	}
	stale := port(21, 1, 2, "ether1")
	stale.OutBps = 900e6
	AddNeighbors(&g, []store.Neighbor{seen("lldp", 1, 11, "Gi1/0/1", 2, 21, "ether1")}, portMap(portsAB[11], stale), scopeA)
	if e := g.Edges[0]; len(g.Edges) != 1 || !e.Parent || e.Status != "down" || e.Util == nil || *e.Util != 0 {
		t.Fatalf("edges %+v", g.Edges)
	}
}
