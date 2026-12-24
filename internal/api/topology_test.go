package api

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"gncnms/internal/auth"
	"gncnms/internal/store"
)

type topologyBody struct {
	Nodes     []map[string]any      `json:"nodes"`
	Edges     []map[string]any      `json:"edges"`
	Sites     []map[string]any      `json:"sites"`
	Positions map[string][2]float64 `json:"positions"`
	LayoutKey string                `json:"layout_key"`
	CanEdit   bool                  `json:"can_edit_layout"`
}

func (e *env) topology(c *http.Client, query string) (topologyBody, string) {
	e.t.Helper()
	code, b := e.do(c, "GET", "/api/v1/topology"+query, nil)
	var out topologyBody
	if err := json.Unmarshal(b, &out); err != nil || code != 200 {
		e.t.Fatalf("topology%s: %d %s", query, code, b)
	}
	return out, string(b)
}

func (e *env) putLayout(c *http.Client, key string, positions any) int {
	e.t.Helper()
	code, _ := e.do(c, "PUT", "/api/v1/topology/layout", map[string]any{"layout_key": key, "positions": positions})
	return code
}

func TestTopologyLayoutPermissions(t *testing.T) {
	e := newEnv(t)
	dA := e.device(e.tA.ID, "10.1.0.1")
	dB := e.device(e.tB.ID, "10.2.0.1")
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	_, admA := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	_, noc := e.user("noc@gnc.example", auth.RoleNOC, nil, e.tA.ID, e.tB.ID)
	_, root := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)

	keyA, keyB := fmt.Sprintf("tenant:%d", e.tA.ID), fmt.Sprintf("tenant:%d", e.tB.ID)
	nodeA, nodeB := fmt.Sprintf("d:%d", dA.ID), fmt.Sprintf("d:%d", dB.ID)
	siteA := fmt.Sprintf("s:%d|", e.tA.ID)
	pos := map[string][2]float64{nodeA: {10, 20.5}, siteA: {-1, 0}}

	for _, tc := range []struct {
		name string
		c    *http.Client
		key  string
		want int
	}{
		{"viewer own", va, keyA, 403},
		{"viewer all", va, "all", 403},
		{"tenant admin all", admA, "all", 403},
		{"tenant admin other", admA, keyB, 403},
		{"tenant admin own", admA, keyA, 204},
		{"noc all", noc, "all", 204},
		{"noc tenant", noc, keyB, 204},
		{"platform admin all", root, "all", 204},
		{"platform admin tenant", root, keyA, 204},
		{"bad key", root, "tenant:x", 400},
		{"padded key", root, "tenant:0" + fmt.Sprint(e.tA.ID), 400},
		{"empty key", root, "", 400},
	} {
		if got := e.putLayout(tc.c, tc.key, pos); got != tc.want {
			t.Errorf("%s: %d, want %d", tc.name, got, tc.want)
		}
	}

	many := map[string][2]float64{}
	for i := range 2001 {
		many[fmt.Sprintf("d:%d", i)] = [2]float64{1, 1}
	}
	if got := e.putLayout(root, "all", many); got != 400 {
		t.Errorf("2001 positions: %d", got)
	}
	delete(many, "d:0")
	if got := e.putLayout(root, keyB, many); got != 204 {
		t.Errorf("2000 positions: %d", got)
	}
	// Sent raw: these are what a client can send that must not be stored.
	for _, bad := range []string{`null`, `{"d:1":[1]}`, `{"d:1":[1,2,3]}`, `{"d:1":[1,null]}`, `{"d:1":null}`,
		`{"d:1":[1e999,0]}`, `{"d:1":["1",0]}`, `{"":[1,2]}`, `{"d:\u0000":[1,2]}`} {
		req, _ := http.NewRequest("PUT", e.srv.URL+"/api/v1/topology/layout",
			strings.NewReader(`{"layout_key":"all","positions":`+bad+`}`))
		resp, err := root.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 400 {
			t.Errorf("%s: %d", bad, resp.StatusCode)
		}
	}

	got, _ := e.topology(va, "")
	if got.LayoutKey != keyA || got.CanEdit || !maps.Equal(got.Positions, pos) {
		t.Errorf("viewer GET: %q %v %v", got.LayoutKey, got.CanEdit, got.Positions)
	}
	got, _ = e.topology(admA, "")
	if got.LayoutKey != keyA || !got.CanEdit {
		t.Errorf("tenant admin GET: %q %v", got.LayoutKey, got.CanEdit)
	}
	got, _ = e.topology(root, "")
	if got.LayoutKey != "all" || !got.CanEdit || !maps.Equal(got.Positions, pos) || len(got.Nodes) != 2 {
		t.Errorf("platform admin GET: %q %v %v", got.LayoutKey, got.CanEdit, got.Positions)
	}
	if got.Sites[0]["label"] != "PT Alpha, Tanpa lokasi" {
		t.Errorf("label %v", got.Sites[0]["label"])
	}
	got, _ = e.topology(root, fmt.Sprintf("?tenant=%d", e.tA.ID))
	if got.LayoutKey != keyA || len(got.Nodes) != 1 || got.Sites[0]["label"] != "Tanpa lokasi" {
		t.Errorf("platform admin ?tenant: %+v", got)
	}
	// A tenant outside the caller's scope gives nothing, saved layout included.
	got, _ = e.topology(va, fmt.Sprintf("?tenant=%d", e.tB.ID))
	if got.LayoutKey != keyB || got.CanEdit || len(got.Nodes) != 0 || len(got.Positions) != 0 {
		t.Errorf("viewer of A asking for B: %+v", got)
	}

	// A noc who does not see every tenant keeps the others' positions in "all".
	gamma, err := e.st.Tenants.Create(context.Background(), store.Tenant{Name: "PT Gamma", Slug: "gamma"})
	if err != nil {
		t.Fatal(err)
	}
	_, nocA := e.user("noc-a@gnc.example", auth.RoleNOC, nil, e.tA.ID, gamma.ID)
	if got := e.putLayout(root, "all", map[string][2]float64{nodeA: {1, 1}, nodeB: {2, 2}}); got != 204 {
		t.Fatalf("put all: %d", got)
	}
	got, _ = e.topology(nocA, "")
	if got.LayoutKey != "all" || !maps.Equal(got.Positions, map[string][2]float64{nodeA: {1, 1}}) {
		t.Errorf("noc A GET: %q %v", got.LayoutKey, got.Positions)
	}
	if got := e.putLayout(nocA, "all", map[string][2]float64{nodeA: {3, 3}, nodeB: {9, 9}}); got != 204 {
		t.Fatalf("noc A put: %d", got)
	}
	saved, err := e.st.MapLayouts.Get(context.Background(), "all")
	if err != nil || !maps.Equal(saved, map[string][2]float64{nodeA: {3, 3}, nodeB: {2, 2}}) {
		t.Errorf("saved %v %v", saved, err)
	}
}

func TestTopologyHidesCrossTenantParent(t *testing.T) {
	e := newEnv(t)
	all := store.Scope{All: true}
	core, err := e.st.Devices.Create(context.Background(), all,
		store.Device{TenantID: e.tB.ID, Hostname: "gnc-core", IP: "10.99.0.1", Location: "POP Rahasia"}, store.WriteOpts{})
	if err != nil {
		t.Fatal(err)
	}
	cpe, err := e.st.Devices.Create(context.Background(), all,
		store.Device{TenantID: e.tA.ID, Hostname: "cpe", IP: "10.1.0.1", ParentID: &core.ID}, store.WriteOpts{CrossTenantParent: true})
	if err != nil {
		t.Fatal(err)
	}
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	_, root := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)
	// Even a saved position under the hidden device's key stays hidden.
	coreKey := fmt.Sprintf("d:%d", core.ID)
	if got := e.putLayout(root, fmt.Sprintf("tenant:%d", e.tA.ID), map[string][2]float64{coreKey: {1, 1}, "ext:gnc": {2, 2}}); got != 204 {
		t.Fatalf("put: %d", got)
	}

	got, raw := e.topology(va, "")
	for _, secret := range []string{"gnc-core", "10.99.0.1", "POP Rahasia", "PT Beta", coreKey} {
		if strings.Contains(raw, secret) {
			t.Fatalf("viewer sees %q: %s", secret, raw)
		}
	}
	ids := field(got.Nodes, "id")
	if !slices.Equal(ids, []string{fmt.Sprintf("d:%d", cpe.ID), "ext:gnc"}) || len(got.Positions) != 1 {
		t.Fatalf("viewer: %s", raw)
	}
	if !slices.Equal(field(got.Edges, "id"), []string{fmt.Sprintf("p:%d:ext:gnc", cpe.ID)}) {
		t.Fatalf("viewer edges: %s", raw)
	}

	got, raw = e.topology(root, "")
	if !slices.Equal(field(got.Edges, "id"), []string{fmt.Sprintf("p:%d:%d", cpe.ID, core.ID)}) || strings.Contains(raw, "ext:gnc") {
		t.Fatalf("admin: %s", raw)
	}
	// Narrowed to one customer, staff see the neutral node too.
	_, raw = e.topology(root, fmt.Sprintf("?tenant=%d", e.tA.ID))
	if strings.Contains(raw, "gnc-core") || !strings.Contains(raw, "Jaringan GNC") {
		t.Fatalf("admin ?tenant: %s", raw)
	}
}

func TestTopologyDrawsNeighbors(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	sw := e.device(e.tA.ID, "10.1.0.1")
	core := e.device(e.tB.ID, "10.2.0.1")
	portID := func(d store.Device, name string) *int64 {
		if err := e.st.Ports.Upsert(ctx, d.TenantID, d.ID, []store.Port{{IfIndex: 1, Name: name, SpeedBps: 1e9, OperStatus: 1}}); err != nil {
			t.Fatal(err)
		}
		ports, err := e.st.Ports.ListByDevice(ctx, store.Scope{All: true}, d.ID)
		if err != nil || len(ports) != 1 {
			t.Fatalf("ports: %v %v", ports, err)
		}
		return &ports[0].ID
	}
	rows := []store.NeighborRow{
		{Protocol: "lldp", LocalPortID: portID(sw, "ether1"), LocalPortName: "ether1", RemoteSysName: "reported-core",
			RemotePort: "xe-reported", RemoteDeviceID: &core.ID, RemotePortID: portID(core, "xe-secret")},
		{Protocol: "lldp", LocalPortName: "ether2", RemoteChassisID: "aa:bb:cc:dd:ee:ff", RemoteSysName: "ap"},
	}
	if err := e.st.Neighbors.Save(ctx, sw.ID, e.tA.ID, rows, time.Now(), true); err != nil {
		t.Fatal(err)
	}
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	_, noc := e.user("noc@gnc.example", auth.RoleNOC, nil, e.tA.ID)
	_, root := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)

	got, raw := e.topology(va, "")
	for _, secret := range []string{"xe-secret", "dev-10.2.0.1"} {
		if strings.Contains(raw, secret) {
			t.Fatalf("viewer sees %q: %s", secret, raw)
		}
	}
	node := "u:aa:bb:cc:dd:ee:ff"
	if ids := field(got.Nodes, "id"); !slices.Equal(ids, []string{fmt.Sprintf("d:%d", sw.ID), "ext:gnc", node}) {
		t.Fatalf("viewer nodes: %s", raw)
	}
	if labels := field(got.Edges, "from_port"); !slices.Equal(labels, []string{"ether1", "ether2"}) {
		t.Fatalf("viewer edges: %s", raw)
	}
	got, raw = e.topology(root, "")
	if !slices.Contains(field(got.Edges, "to_port"), "xe-secret") {
		t.Fatalf("admin: %s", raw)
	}

	// A neighbour node's position is kept, including by staff with a limited
	// scope on the shared layout.
	if code := e.putLayout(noc, "all", map[string][2]float64{node: {3, 4}}); code != 204 {
		t.Fatalf("put: %d", code)
	}
	if got, raw = e.topology(root, ""); got.Positions[node] != [2]float64{3, 4} {
		t.Fatalf("positions: %s", raw)
	}
}
