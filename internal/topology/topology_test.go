package topology

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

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
