package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"gncnms/internal/auth"
	"gncnms/internal/store"
)

// identify stores what a poll would learn about d.
func (e *env) identify(d store.Device, status, vendor, model, chassis string) {
	e.t.Helper()
	ctx := context.Background()
	if err := e.st.Devices.SaveStatus(ctx, d.ID, store.StatusUpdate{Status: status, PolledAt: time.Now(),
		Identity: &store.DeviceIdentity{Vendor: vendor, Model: model}}); err != nil {
		e.t.Fatal(err)
	}
	if err := e.st.Devices.SetLLDPChassis(ctx, d.ID, chassis); err != nil {
		e.t.Fatal(err)
	}
}

// ports gives d the named ports and returns their IDs by name.
func (e *env) ports(d store.Device, names ...string) map[string]*int64 {
	e.t.Helper()
	ctx := context.Background()
	in := make([]store.Port, len(names))
	for i, n := range names {
		in[i] = store.Port{IfIndex: i + 1, Name: n}
	}
	if err := e.st.Ports.Upsert(ctx, d.TenantID, d.ID, in); err != nil {
		e.t.Fatal(err)
	}
	ps, err := e.st.Ports.ListByDevice(ctx, store.Scope{All: true}, d.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	out := map[string]*int64{}
	for i := range ps {
		out[ps[i].Name] = &ps[i].ID
	}
	return out
}

func (e *env) saw(d store.Device, at time.Time, rows ...store.NeighborRow) {
	e.t.Helper()
	if err := e.st.Neighbors.Save(context.Background(), d.ID, d.TenantID, rows, at, true); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) neighbors(c *http.Client, d store.Device) ([]neighborView, string) {
	e.t.Helper()
	code, body := e.do(c, "GET", fmt.Sprintf("/api/v1/devices/%d/neighbors", d.ID), nil)
	if code != 200 {
		e.t.Fatalf("neighbors: %d %s", code, body)
	}
	var out []neighborView
	if err := json.Unmarshal(body, &out); err != nil {
		e.t.Fatal(err)
	}
	return out, string(body)
}

func TestNeighborsMaskOutOfScope(t *testing.T) {
	e := newEnv(t)
	mine := e.device(e.tA.ID, "10.1.0.1")
	core, err := e.st.Devices.Create(context.Background(), store.Scope{All: true},
		store.Device{TenantID: e.tB.ID, Hostname: "cisco-core-01", IP: "192.0.2.77"}, store.WriteOpts{})
	if err != nil {
		t.Fatal(err)
	}
	e.identify(core, "down", "stored-vendor", "stored-model", "de:ad:be:ef:00:01")
	corePorts := e.ports(core, "stored-port")
	e.saw(mine, time.Now(), store.NeighborRow{Protocol: "lldp", LocalPortName: "ether1", RemoteSysName: "core-gnc",
		RemoteMgmtIP: "10.0.0.1", RemotePort: "Gi0/1", RemoteDeviceID: &core.ID, RemotePortID: corePorts["stored-port"]})
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	_, admA := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	_, root := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)

	for _, c := range []*http.Client{va, admA} {
		got, raw := e.neighbors(c, mine)
		if len(got) != 1 {
			t.Fatalf("customer: %s", raw)
		}
		n := got[0]
		if n.RemoteName != "core-gnc" || n.RemoteMgmtIP != "10.0.0.1" || n.RemotePort != "Gi0/1" ||
			n.RemoteDeviceID != nil || !n.RemoteOutsideScope || n.RemoteStatus != "" || n.RemotePlatform != "" ||
			n.RemoteChassisID != "" || n.MonitorURL != "" || n.Direction != "out" {
			t.Fatalf("customer: %s", raw)
		}
		for _, secret := range []string{"cisco-core-01", "192.0.2.77", `"down"`, "stored-", "de:ad:be:ef", "monitor_url"} {
			if strings.Contains(raw, secret) {
				t.Fatalf("customer sees %q: %s", secret, raw)
			}
		}
	}

	got, raw := e.neighbors(root, mine)
	if len(got) != 1 {
		t.Fatalf("staff: %s", raw)
	}
	n := got[0]
	if n.RemoteName != "cisco-core-01" || n.RemoteStatus != "down" || n.RemoteDeviceID == nil || *n.RemoteDeviceID != core.ID ||
		n.RemoteOutsideScope || n.RemotePlatform != "stored-vendor stored-model" || n.RemoteChassisID != "de:ad:be:ef:00:01" || n.MonitorURL != "" {
		t.Fatalf("staff: %s", raw)
	}
}

// What the report says wins over the matched device's record; a masked row
// without a sysName is named by its chassis ID.
func TestNeighborsReportedValuesWin(t *testing.T) {
	e := newEnv(t)
	mine := e.device(e.tA.ID, "10.1.0.1")
	peer := e.device(e.tA.ID, "10.1.0.2")
	other := e.device(e.tB.ID, "10.2.0.1")
	e.identify(peer, "up", "stored-vendor", "stored-model", "de:ad:be:ef:00:01")
	e.saw(mine, time.Now(),
		store.NeighborRow{Protocol: "lldp", LocalPortName: "ether1", RemoteChassisID: "aa:aa:aa:aa:aa:aa",
			RemotePlatform: "RB5009", RemoteDeviceID: &peer.ID},
		store.NeighborRow{Protocol: "lldp", LocalPortName: "ether2", RemoteChassisID: "bb:bb:bb:bb:bb:bb", RemoteDeviceID: &other.ID})
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)

	got, raw := e.neighbors(va, mine)
	if len(got) != 2 || got[0].RemotePlatform != "RB5009" || got[0].RemoteChassisID != "aa:aa:aa:aa:aa:aa" ||
		got[0].RemoteName != peer.Hostname || got[1].RemoteName != "bb:bb:bb:bb:bb:bb" || !got[1].RemoteOutsideScope {
		t.Fatalf("%s", raw)
	}
}

func TestNeighborsReverseNeedsReporterInScope(t *testing.T) {
	e := newEnv(t)
	mine := e.device(e.tA.ID, "10.1.0.1")
	gnc := e.device(e.tB.ID, "10.2.0.1")
	e.identify(gnc, "up", "cisco", "C9300", "de:ad:be:ef:00:02")
	minePorts := e.ports(mine, "ether7")
	e.saw(gnc, time.Now(), store.NeighborRow{Protocol: "lldp", LocalPortName: "Gi1/0/1", RemoteSysName: "cpe",
		RemotePort: "old-name", RemoteMgmtIP: "10.1.0.1", RemoteDeviceID: &mine.ID, RemotePortID: minePorts["ether7"]})
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	_, root := e.user("admin@gnc.example", auth.RolePlatformAdmin, nil)

	if got, raw := e.neighbors(va, mine); len(got) != 0 || raw != "[]\n" {
		t.Fatalf("viewer: %s", raw)
	}
	got, raw := e.neighbors(root, mine)
	if len(got) != 1 {
		t.Fatalf("staff: %s", raw)
	}
	n := got[0]
	if n.Direction != "in" || n.LocalPort != "ether7" || n.LocalPortID == nil || *n.LocalPortID != *minePorts["ether7"] ||
		n.RemoteName != gnc.Hostname || n.RemoteDeviceID == nil || *n.RemoteDeviceID != gnc.ID || n.RemoteStatus != "up" ||
		n.RemoteMgmtIP != gnc.IP || n.RemotePort != "Gi1/0/1" || n.RemotePlatform != "cisco C9300" ||
		n.RemoteChassisID != "de:ad:be:ef:00:02" || n.RemoteOutsideScope || n.MonitorURL != "" {
		t.Fatalf("staff: %s", raw)
	}
}

// R23: the device's own row to a reporter on the same port replaces the
// reporter's row.
func TestNeighborsReverseDuplicateOmitted(t *testing.T) {
	e := newEnv(t)
	mine := e.device(e.tA.ID, "10.1.0.1")
	peer := e.device(e.tA.ID, "10.1.0.2")
	p := e.ports(mine, "ether1", "ether2", "ether3")
	e.saw(mine, time.Now(), store.NeighborRow{Protocol: "lldp", LocalPortID: p["ether1"], LocalPortName: "ether1",
		RemotePort: "ether1", RemoteDeviceID: &peer.ID})
	back := func(remote, local string, localID *int64) store.NeighborRow {
		return store.NeighborRow{Protocol: "lldp", LocalPortName: remote, RemotePort: local, RemoteDeviceID: &mine.ID, RemotePortID: localID}
	}
	// Same port; a second cable on ether2; an unknown port.
	e.saw(peer, time.Now(), back("ether1", "ether1", p["ether1"]), back("ether2", "ether2", p["ether2"]),
		back("ether3", "mystery", nil))
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)

	got, raw := e.neighbors(va, mine)
	if len(got) != 2 || got[0].Direction != "out" || got[0].LocalPort != "ether1" ||
		got[1].Direction != "in" || got[1].LocalPort != "ether2" {
		t.Fatalf("%s", raw)
	}
}

func TestNeighborsMergesProtocols(t *testing.T) {
	e := newEnv(t)
	mine := e.device(e.tA.ID, "10.1.0.1")
	peer := e.device(e.tA.ID, "10.1.0.2")
	p := e.ports(mine, "Gi0/1", "Gi0/2", "Gi0/3")
	old, now := time.Now().Add(-time.Hour), time.Now()
	row := func(proto, port, platform string, remote *int64) store.NeighborRow {
		return store.NeighborRow{Protocol: proto, LocalPortID: p[port], LocalPortName: port, RemoteSysName: "sw.lab",
			RemotePlatform: platform, RemoteDeviceID: remote}
	}
	// Gi0/2: the older LLDP row is missing, the CDP row is not.
	e.saw(mine, old, row("lldp", "Gi0/2", "from-lldp", nil))
	e.saw(mine, now,
		row("cdp", "Gi0/1", "from-cdp", &peer.ID), row("lldp", "Gi0/1", "from-lldp", &peer.ID),
		row("cdp", "Gi0/2", "from-cdp", nil),
		row("mndp", "Gi0/3", "from-mndp", nil))
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	stored, err := e.st.Neighbors.ForDevice(context.Background(), store.Scope{All: true}, mine.ID)
	if err != nil {
		t.Fatal(err)
	}
	id := func(proto, port string) int64 {
		for _, n := range stored {
			if n.Protocol == proto && n.LocalPortName == port {
				return n.ID
			}
		}
		t.Fatalf("no row %s %s", proto, port)
		return 0
	}

	got, raw := e.neighbors(va, mine)
	if len(got) != 3 {
		t.Fatalf("%s", raw)
	}
	both := []string{"lldp", "cdp"}
	// Same age: LLDP wins. Different age: the newest wins.
	if n := got[0]; !slices.Equal(n.Protocols, both) || n.Protocol != "lldp" || n.ID != id("lldp", "Gi0/1") ||
		n.RemotePlatform != "from-lldp" || n.Missing {
		t.Fatalf("Gi0/1: %s", raw)
	}
	if n := got[1]; !slices.Equal(n.Protocols, both) || n.Protocol != "cdp" || n.ID != id("cdp", "Gi0/2") ||
		n.RemotePlatform != "from-cdp" || n.Missing || n.LastSeen.Sub(now).Abs() > time.Millisecond {
		t.Fatalf("Gi0/2: %s", raw)
	}
	if n := got[2]; !slices.Equal(n.Protocols, []string{"mndp"}) {
		t.Fatalf("Gi0/3: %s", raw)
	}

	// Every row behind the entry must be missing for it to be missing.
	e.saw(mine, now.Add(time.Minute))
	got, raw = e.neighbors(va, mine)
	for _, n := range got {
		if !n.Missing {
			t.Fatalf("after an empty collection: %s", raw)
		}
	}
}

func TestNeighborsSortedByPortNaturally(t *testing.T) {
	e := newEnv(t)
	mine := e.device(e.tA.ID, "10.1.0.1")
	row := func(port, name string) store.NeighborRow {
		return store.NeighborRow{Protocol: "lldp", LocalPortName: port, RemoteSysName: name, RemotePort: name}
	}
	e.saw(mine, time.Now(), row("ether10", "a"), row("ether2", "c"), row("ether2", "b"), row("ether1", "z"))
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)

	got, raw := e.neighbors(va, mine)
	var order []string
	for _, n := range got {
		order = append(order, n.LocalPort+" "+n.RemoteName)
	}
	if want := []string{"ether1 z", "ether2 b", "ether2 c", "ether10 a"}; !slices.Equal(order, want) {
		t.Fatalf("%v: %s", order, raw)
	}
}

func TestNeighborsMonitorURL(t *testing.T) {
	e := newEnv(t)
	mine := e.device(e.tA.ID, "10.1.0.1")
	e.saw(mine, time.Now(),
		store.NeighborRow{Protocol: "lldp", LocalPortName: "ether1", RemoteSysName: "AP-Gudang-02.lan", RemoteMgmtIP: "10.20.0.50"},
		store.NeighborRow{Protocol: "lldp", LocalPortName: "ether2", RemoteChassisID: "aa:bb:cc:dd:ee:ff"},
		store.NeighborRow{Protocol: "lldp", LocalPortName: "ether3", RemoteSysName: "a b&c", RemoteMgmtIP: "fe80::1"})
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	_, admA := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)

	got, raw := e.neighbors(admA, mine)
	tail := fmt.Sprintf("tenant=%d&parent=%d", e.tA.ID, mine.ID)
	want := []string{
		"/devices/new?ip=10.20.0.50&hostname=ap-gudang-02&" + tail,
		"/devices/new?" + tail,
		"/devices/new?ip=fe80%3A%3A1&hostname=a+b%26c&" + tail,
	}
	if len(got) != 3 || got[0].MonitorURL != want[0] || got[1].MonitorURL != want[1] || got[2].MonitorURL != want[2] {
		t.Fatalf("admin: %s", raw)
	}
	if got[0].RemoteName != "AP-Gudang-02.lan" || got[1].RemoteName != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("names: %s", raw)
	}
	if _, raw = e.neighbors(va, mine); strings.Contains(raw, "monitor_url") {
		t.Fatalf("viewer: %s", raw)
	}
}

func TestNeighborsScope404(t *testing.T) {
	e := newEnv(t)
	theirs := e.device(e.tB.ID, "10.2.0.1")
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	if code, body := e.do(va, "GET", fmt.Sprintf("/api/v1/devices/%d/neighbors", theirs.ID), nil); code != 404 {
		t.Fatalf("got %d %s", code, body)
	}
}

// check reports each mismatch on its own, so one run shows every failure.
func check[T any](t *testing.T, what string, got, want T) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

// R24a: LLDP and CDP of one unmonitored box make one entry with one "Pantau".
func TestNeighborsMergesUnmatched(t *testing.T) {
	e := newEnv(t)
	mine := e.device(e.tA.ID, "10.1.0.1")
	e.saw(mine, time.Now(),
		store.NeighborRow{Protocol: "lldp", LocalPortName: "Gi0/1", RemoteChassisID: "aa:bb:cc:00:00:01", RemoteSysName: "AP-1"},
		store.NeighborRow{Protocol: "cdp", LocalPortName: "Gi0/1", RemoteSysName: "AP-1.lan", RemoteMgmtIP: "10.20.0.9"})
	_, admA := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)

	got, raw := e.neighbors(admA, mine)
	check(t, "entries", len(got), 1)
	n := got[0]
	check(t, "protocols", n.Protocols, []string{"lldp", "cdp"})
	check(t, "remote_name", n.RemoteName, "AP-1")
	check(t, "remote_mgmt_ip", n.RemoteMgmtIP, "10.20.0.9")
	check(t, "monitor_url", n.MonitorURL,
		fmt.Sprintf("/devices/new?ip=10.20.0.9&hostname=ap-1&tenant=%d&parent=%d", e.tA.ID, mine.ID))
	if t.Failed() {
		t.Log(raw)
	}
}

// Each field comes from the newest row that has it; rows are joined through
// any shared MAC chassis, management IP or name.
func TestNeighborsMergeFillsFields(t *testing.T) {
	e := newEnv(t)
	mine := e.device(e.tA.ID, "10.1.0.1")
	old, now := time.Now().Add(-time.Hour), time.Now()
	// lldp and mndp share nothing; the cdp row links them by name and IP.
	e.saw(mine, old,
		store.NeighborRow{Protocol: "lldp", LocalPortName: "ether1", RemoteChassisID: "aa:bb:cc:00:00:02",
			RemoteSysName: "sw-a", RemotePort: "p-lldp", RemotePlatform: "from-lldp"},
		store.NeighborRow{Protocol: "mndp", LocalPortName: "ether1", RemoteMgmtIP: "10.20.0.7", RemotePlatform: "from-mndp"})
	e.saw(mine, now,
		store.NeighborRow{Protocol: "cdp", LocalPortName: "ether1", RemoteSysName: "SW-A.lab", RemoteMgmtIP: "10.20.0.7"})
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	stored, err := e.st.Neighbors.ForDevice(context.Background(), store.Scope{All: true}, mine.ID)
	if err != nil {
		t.Fatal(err)
	}
	var newest int64
	for _, n := range stored {
		if n.Protocol == "cdp" {
			newest = n.ID
		}
	}

	got, raw := e.neighbors(va, mine)
	check(t, "entries", len(got), 1)
	n := got[0]
	check(t, "protocols", n.Protocols, []string{"lldp", "cdp", "mndp"})
	check(t, "id", n.ID, newest)
	check(t, "protocol", n.Protocol, "cdp")
	check(t, "remote_name", n.RemoteName, "SW-A.lab")
	check(t, "remote_mgmt_ip", n.RemoteMgmtIP, "10.20.0.7")
	check(t, "remote_port", n.RemotePort, "p-lldp")
	check(t, "remote_platform", n.RemotePlatform, "from-lldp") // lldp beats mndp at the same age
	check(t, "remote_chassis_id", n.RemoteChassisID, "aa:bb:cc:00:00:02")
	check(t, "missing", n.Missing, false)
	if t.Failed() {
		t.Log(raw)
	}
}

// Only a real MAC chassis joins rows, and only on one port.
func TestNeighborsKeepsDistinctUnmatched(t *testing.T) {
	e := newEnv(t)
	mine := e.device(e.tA.ID, "10.1.0.1")
	row := func(proto, port, chassis, name string) store.NeighborRow {
		return store.NeighborRow{Protocol: proto, LocalPortName: port, RemoteChassisID: chassis, RemoteSysName: name}
	}
	e.saw(mine, time.Now(),
		row("lldp", "ether1", "00:00:00:00:00:00", "a"), row("cdp", "ether1", "00:00:00:00:00:00", "b"),
		row("lldp", "ether2", "ff:ff:ff:ff:ff:ff", "c"), row("cdp", "ether2", "ff:ff:ff:ff:ff:ff", "d"),
		row("lldp", "ether3", "", "same"), row("cdp", "ether4", "", "same"),
		row("lldp", "ether5", "AA-BB-CC-00-00-03", "e"), row("cdp", "ether5", "aa:bb:cc:00:00:03", "f"))
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)

	got, raw := e.neighbors(va, mine)
	var ports []string
	for _, n := range got {
		ports = append(ports, n.LocalPort)
	}
	check(t, "ports", ports, []string{"ether1", "ether1", "ether2", "ether2", "ether3", "ether4", "ether5"})
	if t.Failed() {
		t.Log(raw)
	}
}

func TestNeighborsMaskedNamedByIP(t *testing.T) {
	e := newEnv(t)
	mine := e.device(e.tA.ID, "10.1.0.1")
	other := e.device(e.tB.ID, "10.2.0.1")
	e.saw(mine, time.Now(), store.NeighborRow{Protocol: "lldp", LocalPortName: "ether1", RemoteMgmtIP: "10.0.0.9", RemoteDeviceID: &other.ID})
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)

	got, raw := e.neighbors(va, mine)
	check(t, "entries", len(got), 1)
	check(t, "remote_name", got[0].RemoteName, "10.0.0.9")
	check(t, "remote_outside_scope", got[0].RemoteOutsideScope, true)
	if t.Failed() {
		t.Log(raw)
	}
}

// R24b: an unmatched report of a matched neighbour folds into its entry.
func TestNeighborsFoldUnmatchedIntoMatched(t *testing.T) {
	for _, tc := range []struct {
		name   string
		masked bool
	}{{"masked", true}, {"in scope", false}} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			mine := e.device(e.tA.ID, "10.1.0.1")
			tenant := e.tA.ID
			if tc.masked {
				tenant = e.tB.ID
			}
			core := e.device(tenant, "10.2.0.1")
			e.identify(core, "down", "stored-vendor", "stored-model", "de:ad:be:ef:00:01")
			old, now := time.Now().Add(-time.Hour), time.Now()
			e.saw(mine, old, store.NeighborRow{Protocol: "lldp", LocalPortName: "ether1", RemoteChassisID: "aa:bb:cc:00:00:09",
				RemoteSysName: "core", RemoteDeviceID: &core.ID})
			// Newer, but unmatched: it only fills what the matched row lacks.
			e.saw(mine, now, store.NeighborRow{Protocol: "cdp", LocalPortName: "ether1", RemoteSysName: "Core.lab",
				RemoteMgmtIP: "10.0.0.1", RemotePort: "Gi0/1"})
			// An admin could "Pantau" an unmatched entry, so ask as one too.
			for _, role := range []string{auth.RoleTenantAdmin, auth.RoleTenantViewer} {
				_, c := e.user(role+"@alpha.example", role, &e.tA.ID)
				got, raw := e.neighbors(c, mine)
				check(t, "entries", len(got), 1)
				check(t, "monitor_url in body", strings.Contains(raw, "monitor_url"), false)
				n := got[0]
				check(t, "protocols", n.Protocols, []string{"lldp", "cdp"})
				check(t, "protocol", n.Protocol, "lldp")
				check(t, "remote_mgmt_ip", n.RemoteMgmtIP, "10.0.0.1")
				check(t, "remote_port", n.RemotePort, "Gi0/1")
				check(t, "last_seen is the newest", n.LastSeen.Sub(now).Abs() < time.Millisecond, true)
				check(t, "missing", n.Missing, false)
				check(t, "remote_outside_scope", n.RemoteOutsideScope, tc.masked)
				if tc.masked {
					check(t, "remote_name", n.RemoteName, "core")
					check(t, "remote_status", n.RemoteStatus, "")
					check(t, "remote_device_id", n.RemoteDeviceID, (*int64)(nil))
					check(t, "stored data in body", strings.Contains(raw, "stored-") || strings.Contains(raw, "de:ad:be:ef"), false)
				} else {
					check(t, "remote_name", n.RemoteName, core.Hostname)
					check(t, "remote_status", n.RemoteStatus, "down")
					check(t, "linked", n.RemoteDeviceID != nil && *n.RemoteDeviceID == core.ID, true)
				}
				if t.Failed() {
					t.Fatal(raw)
				}
			}
		})
	}
}

// A shared name does not join boxes with different MAC chassis, not even
// through a row without one. A shared IP or MAC still folds.
func TestNeighborsSameNameDifferentChassis(t *testing.T) {
	e := newEnv(t)
	mine := e.device(e.tA.ID, "10.1.0.1")
	peer := e.device(e.tA.ID, "10.1.0.2")
	row := func(proto, port, chassis, ip string, remote *int64) store.NeighborRow {
		return store.NeighborRow{Protocol: proto, LocalPortName: port, RemoteChassisID: chassis, RemoteSysName: "MikroTik",
			RemoteMgmtIP: ip, RemotePort: chassis + ip, RemoteDeviceID: remote}
	}
	e.saw(mine, time.Now(),
		// ether1: two boxes. ether2: two boxes and a report that could be either.
		row("lldp", "ether1", "aa:bb:cc:00:00:01", "", nil), row("mndp", "ether1", "aa:bb:cc:00:00:02", "", nil),
		row("lldp", "ether2", "aa:bb:cc:00:00:01", "", nil), row("mndp", "ether2", "aa:bb:cc:00:00:02", "", nil),
		row("cdp", "ether2", "", "", nil),
		// ether3: a monitored box and a second one with another chassis.
		row("lldp", "ether3", "aa:bb:cc:00:00:01", "", &peer.ID), row("mndp", "ether3", "aa:bb:cc:00:00:02", "", nil),
		// ether4: another chassis but the same IP as the monitored box.
		row("lldp", "ether4", "aa:bb:cc:00:00:01", "10.0.0.4", &peer.ID), row("mndp", "ether4", "aa:bb:cc:00:00:02", "10.0.0.4", nil))
	_, va := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)

	got, raw := e.neighbors(va, mine)
	count := map[string]int{}
	for _, n := range got {
		count[n.LocalPort]++
	}
	check(t, "entries per port", count, map[string]int{"ether1": 2, "ether2": 3, "ether3": 2, "ether4": 1})
	if t.Failed() {
		t.Log(raw)
	}
}

// R24c: a remote or reporter that disappears after the rows were read.
func TestNeighborsDeviceGoneAfterRead(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	all := store.Scope{All: true}
	mine := e.device(e.tA.ID, "10.1.0.1")
	remote := e.device(e.tA.ID, "10.1.0.2")
	reporter := e.device(e.tA.ID, "10.1.0.3")
	e.saw(mine, time.Now(), store.NeighborRow{Protocol: "lldp", LocalPortName: "ether1", RemoteSysName: "reported",
		RemoteMgmtIP: "10.0.0.2", RemoteDeviceID: &remote.ID})
	e.saw(reporter, time.Now(), store.NeighborRow{Protocol: "lldp", LocalPortName: "ether9", RemoteDeviceID: &mine.ID})
	rows, err := e.st.Neighbors.ForDevice(ctx, all, mine.ID)
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows: %v %v", rows, err)
	}
	for _, id := range []int64{remote.ID, reporter.ID} {
		if err := e.st.Devices.Delete(ctx, all, id); err != nil {
			t.Fatal(err)
		}
	}
	admin := auth.Principal{User: store.User{Role: auth.RolePlatformAdmin}, Scope: all}
	got, err := e.s.viewsOfRows(ctx, admin, mine, rows)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	n := got[0]
	check(t, "remote_name", n.RemoteName, "reported")
	check(t, "remote_mgmt_ip", n.RemoteMgmtIP, "10.0.0.2")
	check(t, "remote_outside_scope", n.RemoteOutsideScope, true)
	check(t, "remote_device_id", n.RemoteDeviceID, (*int64)(nil))
	check(t, "remote_status", n.RemoteStatus, "")
	check(t, "monitor_url", n.MonitorURL, "")
}

// R23a: an own unmatched row is linked to the reporter in scope that sees this
// device on the same port and that the row identifies.
func TestNeighborsLinkOwnRowToReporter(t *testing.T) {
	const macB = "aa:bb:cc:00:00:0b"
	row := func(proto, port, name, ip, chassis string) store.NeighborRow {
		return store.NeighborRow{Protocol: proto, LocalPortName: port, RemoteSysName: name, RemoteMgmtIP: ip, RemoteChassisID: chassis}
	}
	for _, tc := range []struct {
		name      string
		own       []store.NeighborRow // LocalPortID is filled in by port name
		noPortIDs bool
		linked    bool
		protocols []string
	}{
		{name: "by name", own: []store.NeighborRow{row("cdp", "A1", "SW-B.lab", "", "")}, linked: true, protocols: []string{"cdp"}},
		{name: "by IP", own: []store.NeighborRow{row("cdp", "A1", "other", "10.1.0.2", "")}, linked: true, protocols: []string{"cdp"}},
		{name: "by MAC", own: []store.NeighborRow{row("mndp", "A1", "", "", "AA-BB-CC-00-00-0B")}, linked: true, protocols: []string{"mndp"}},
		{name: "by port name", own: []store.NeighborRow{row("cdp", "a1", "sw-b", "", "")}, noPortIDs: true, linked: true, protocols: []string{"cdp"}},
		{name: "two protocols", own: []store.NeighborRow{row("cdp", "A1", "sw-b", "", ""), row("mndp", "A1", "", "10.1.0.2", "")},
			linked: true, protocols: []string{"cdp", "mndp"}},
		{name: "another port", own: []store.NeighborRow{row("cdp", "A2", "sw-b", "", "")}},
		{name: "another chassis", own: []store.NeighborRow{row("cdp", "A1", "sw-b", "", "aa:bb:cc:00:00:ff")}},
		{name: "nothing in common", own: []store.NeighborRow{row("cdp", "A1", "stranger", "10.9.9.9", "")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			a := e.device(e.tA.ID, "10.1.0.1")
			b, err := e.st.Devices.Create(context.Background(), store.Scope{All: true},
				store.Device{TenantID: e.tA.ID, Hostname: "sw-b", IP: "10.1.0.2"}, store.WriteOpts{})
			if err != nil {
				t.Fatal(err)
			}
			e.identify(b, "up", "cisco", "C9200", macB)
			ports := e.ports(a, "A1", "A2")
			back := store.NeighborRow{Protocol: "lldp", LocalPortName: "B1", RemotePort: "A1", RemoteDeviceID: &a.ID, RemotePortID: ports["A1"]}
			own := slices.Clone(tc.own)
			for i := range own {
				own[i].LocalPortID = ports[own[i].LocalPortName]
				if tc.noPortIDs {
					own[i].LocalPortID, back.RemotePortID = nil, nil
				}
			}
			e.saw(b, time.Now(), back)
			e.saw(a, time.Now(), own...)
			_, admA := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)

			got, raw := e.neighbors(admA, a)
			if tc.linked {
				check(t, "entries", len(got), 1)
				n := got[0]
				check(t, "direction", n.Direction, "out")
				check(t, "linked to B", n.RemoteDeviceID != nil && *n.RemoteDeviceID == b.ID, true)
				check(t, "remote_name", n.RemoteName, "sw-b")
				check(t, "remote_status", n.RemoteStatus, "up")
				check(t, "protocols", n.Protocols, tc.protocols)
				check(t, "monitor_url in body", strings.Contains(raw, "monitor_url"), false)
			} else {
				check(t, "entries", len(got), 2)
				if len(got) == 2 {
					check(t, "own row linked", got[0].RemoteDeviceID, (*int64)(nil))
					check(t, "own row has monitor_url", got[0].MonitorURL != "", true)
					check(t, "reverse row", got[1].Direction, "in")
				}
			}
			if t.Failed() {
				t.Log(raw)
			}
		})
	}
}

// R24e: addresses are matched before names, and a name never puts two chassis
// into one entry.
func TestNeighborsNameFoldKeepsChassisApart(t *testing.T) {
	const macX, macY, macZ = "aa:bb:cc:00:00:01", "aa:bb:cc:00:00:02", "aa:bb:cc:00:00:03"
	row := func(proto, chassis, ip string, remote *int64) store.NeighborRow {
		return store.NeighborRow{Protocol: proto, LocalPortName: "ether1", RemoteSysName: "MikroTik",
			RemoteChassisID: chassis, RemoteMgmtIP: ip, RemoteDeviceID: remote}
	}
	for _, tc := range []struct {
		name   string
		masked bool
		rows   func(matched *int64) []store.NeighborRow
		want   []string // "chassis of an unmatched entry" or "matched", then its protocols
	}{
		{"IP before name", false, func(m *int64) []store.NeighborRow {
			return []store.NeighborRow{row("lldp", macX, "10.0.0.1", m), row("mndp", macY, "", nil), row("cdp", "", "10.0.0.1", nil)}
		}, []string{"matched [lldp cdp]", macY + " [mndp]"}},
		{"IP before name, masked", true, func(m *int64) []store.NeighborRow {
			return []store.NeighborRow{row("lldp", macX, "10.0.0.1", m), row("mndp", macY, "", nil), row("cdp", "", "10.0.0.1", nil)}
		}, []string{"matched [lldp cdp]", macY + " [mndp]"}},
		{"two chassis, one name", false, func(m *int64) []store.NeighborRow {
			return []store.NeighborRow{row("cdp", "", "", m), row("lldp", macY, "", nil), row("mndp", macZ, "", nil)}
		}, []string{"matched [cdp]", macY + " [lldp]", macZ + " [mndp]"}},
		// One router reports different interface MACs over LLDP and MNDP.
		{"two MACs on the matched side", false, func(m *int64) []store.NeighborRow {
			return []store.NeighborRow{row("lldp", macX, "", m), row("mndp", macZ, "", m), row("cdp", "", "", nil)}
		}, []string{"matched [lldp cdp mndp]"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			mine := e.device(e.tA.ID, "10.1.0.1")
			tenant := e.tA.ID
			if tc.masked {
				tenant = e.tB.ID
			}
			peer := e.device(tenant, "10.1.0.2")
			e.saw(mine, time.Now(), tc.rows(&peer.ID)...)
			_, admA := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)

			got, raw := e.neighbors(admA, mine)
			var entries []string
			for _, n := range got {
				who := n.RemoteChassisID
				if n.RemoteDeviceID != nil || n.RemoteOutsideScope {
					who = "matched"
					check(t, "matched monitor_url", n.MonitorURL, "")
				} else {
					check(t, who+" has monitor_url", n.MonitorURL != "", true)
				}
				entries = append(entries, fmt.Sprintf("%s %v", who, n.Protocols))
			}
			slices.Sort(entries)
			slices.Sort(tc.want)
			check(t, "entries", entries, tc.want)
			if t.Failed() {
				t.Log(raw)
			}
		})
	}
}
