//go:build integration

package neighbors_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"gncnms/internal/clients"
	"gncnms/internal/metrics"
	"gncnms/internal/neighbors"
	"gncnms/internal/poller"
	"gncnms/internal/routeros"
	"gncnms/internal/routeros/routerostest"
	"gncnms/internal/secret"
	"gncnms/internal/snmpx"
	"gncnms/internal/store"
	"gncnms/internal/testutil"
	"gncnms/internal/topology"
)

type okPing struct{}

func (okPing) Ping(context.Context, string, int) (float64, float64, error) { return 1, 0, nil }

type noMetrics struct{}

func (noMetrics) Write(context.Context, []metrics.Sample) error { return nil }

// cable is one link of the simulated network (scripts/gen-snmprec.py).
type cable struct{ a, aPort, b, bPort string }

var demoCables = []cable{
	{"cisco-core-01", "Te1/1/1", "mikrotik-edge-01", "sfp-sfpplus1"},
	{"cisco-core-01", "Gi1/0/1", "ruijie-dist-01", "GigabitEthernet 0/1"},
	{"cisco-core-01", "Gi1/0/2", "fortigate-hq-01", "port1"},
	{"fortigate-hq-01", "port2", "aruba-ap-lobby", "bond0"},
}

const unmonitoredName = "ap-gudang-02"

// TestSnmpsimNeighbors collects the neighbours of the five simulated vendors
// over real UDP SNMP. All simulators answer on one address, so the devices get
// addresses that no neighbour reports: nothing is matched by management IP.
func TestSnmpsimNeighbors(t *testing.T) {
	sim := testutil.StartSnmpsim(t, 1164) // 1161-1163 are taken by other packages
	ctx := context.Background()
	box, _ := secret.New(make([]byte, 32))
	st := store.New(testutil.NewDB(t), box)
	all := store.Scope{All: true}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	dial := func(_ string, a snmpx.Auth, timeout time.Duration) (snmpx.Client, error) {
		return snmpx.Dial(sim, a, timeout)
	}

	tenant, err := st.Tenants.Create(ctx, store.Tenant{Name: "PT Demo Nusantara", Slug: "demo"})
	if err != nil {
		t.Fatal(err)
	}
	// The first poll gives each device its name, vendor and ports.
	sched := poller.NewScheduler(poller.Deps{Store: st, Writer: noMetrics{}, Dial: dial, Ping: okPing{}, Log: log}, time.Minute, 1)
	ids := map[string]int64{} // by hostname
	var mikrotik int64
	for i, community := range []string{"cisco", "mikrotik", "ruijie", "fortigate", "aruba"} {
		cred, err := st.Credentials.Create(ctx, all, store.Credential{TenantID: tenant.ID, Name: community,
			Auth: snmpx.Auth{Version: "2c", Community: community}})
		if err != nil {
			t.Fatal(err)
		}
		d, err := st.Devices.Create(ctx, all, store.Device{TenantID: tenant.ID, IP: "192.0.2." + string(rune('1'+i)),
			SNMPCredentialID: &cred.ID}, store.WriteOpts{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := sched.PollNow(ctx, d.ID); err != nil {
			t.Fatalf("poll %s: %v", community, err)
		}
		if d, err = st.Devices.ByID(ctx, d.ID); err != nil {
			t.Fatal(err)
		}
		ids[d.Hostname] = d.ID
		if community == "mikrotik" {
			mikrotik = d.ID
		}
	}

	ports := map[string]int64{} // "hostname/port"
	names := map[int64]string{} // device and port IDs, for messages
	for host, id := range ids {
		list, err := st.Ports.ListByDevice(ctx, all, id)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range list {
			ports[host+"/"+p.Name] = p.ID
		}
		names[id] = host
	}
	for _, c := range demoCables {
		for _, key := range []string{c.a + "/" + c.aPort, c.b + "/" + c.bPort} {
			if ports[key] == 0 {
				t.Fatalf("no port %s", key)
			}
		}
	}

	// The fake router of the dev stack, for the RouterOS API subtest.
	_, _, _, demoNeighbors := routerostest.Demo()
	router, err := routerostest.Start(routerostest.Options{User: "nms", Password: "rahasia", Neighbors: demoNeighbors})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { router.Close() })

	col := neighbors.NewCollector(neighbors.Deps{Store: st, DialSNMP: dial, Log: log,
		DialRouter: func(ctx context.Context, cfg routeros.Config) (clients.Router, string, error) {
			cfg.Addr = router.Addr()
			return clients.DialRouterOS(ctx, cfg)
		}}, time.Hour, 4)

	rows := func(t *testing.T) []store.Neighbor {
		t.Helper()
		got, err := st.Neighbors.ForScope(ctx, all)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	// checkRows asserts that every row is one end of a demo cable or the
	// unmonitored access point, and that both ends of every cable reported it.
	// It returns the protocols seen, as "reporter protocol remote".
	checkRows := func(t *testing.T) map[string]bool {
		t.Helper()
		seen := map[string]bool{}
		ends := map[string]bool{} // "from>to"
		for _, n := range rows(t) {
			host := names[n.DeviceID]
			seen[host+" "+n.Protocol+" "+n.RemoteSysName] = true
			if n.RemoteSysName == unmonitoredName {
				if n.RemoteDeviceID != nil || host != "mikrotik-edge-01" || n.LocalPortName != "ether2" || n.RemoteMgmtIP != "10.20.0.50" {
					t.Errorf("%s %s row of the access point: %+v", host, n.Protocol, n.NeighborRow)
				}
				continue
			}
			found := false
			for _, c := range demoCables {
				for _, e := range [][4]string{{c.a, c.aPort, c.b, c.bPort}, {c.b, c.bPort, c.a, c.aPort}} {
					if host != e[0] || n.LocalPortID == nil || *n.LocalPortID != ports[e[0]+"/"+e[1]] ||
						n.RemoteDeviceID == nil || *n.RemoteDeviceID != ids[e[2]] {
						continue
					}
					// mtxrNeighborTable does not say the remote port.
					if n.Protocol == "mndp" && n.RemotePortID == nil ||
						n.RemotePortID != nil && *n.RemotePortID == ports[e[2]+"/"+e[3]] {
						found = true
						ends[e[0]+">"+e[2]] = true
					}
				}
			}
			if !found {
				t.Errorf("%s: row matches no cable: %+v", host, n.NeighborRow)
			}
		}
		for _, c := range demoCables {
			for _, key := range []string{c.a + ">" + c.b, c.b + ">" + c.a} {
				if !ends[key] {
					t.Errorf("no matched row %s", key)
				}
			}
		}
		return seen
	}
	// checkMap builds the tenant's map as the API does.
	checkMap := func(t *testing.T) {
		t.Helper()
		sc := store.Scope{TenantIDs: []int64{tenant.ID}}
		devices, err := st.Devices.List(ctx, sc, store.DeviceFilter{})
		if err != nil {
			t.Fatal(err)
		}
		ns, err := st.Neighbors.ForScope(ctx, sc)
		if err != nil {
			t.Fatal(err)
		}
		var portIDs []int64
		for _, id := range ports {
			portIDs = append(portIDs, id)
		}
		list, err := st.Ports.ByIDs(ctx, portIDs)
		if err != nil {
			t.Fatal(err)
		}
		byID := map[int64]store.Port{}
		for _, p := range list {
			byID[p.ID] = p
		}
		g := topology.Build(devices, nil, sc, false)
		topology.AddNeighbors(&g, ns, byID, sc)
		nodes := map[string]topology.Node{}
		for _, n := range g.Nodes {
			nodes[n.ID] = n
		}
		var got []string
		unmonitored := 0
		for _, e := range g.Edges {
			from, to := nodes[e.From], nodes[e.To]
			if from.Unmonitored || to.Unmonitored {
				unmonitored++
				continue
			}
			a, b := from.Name+" "+e.FromPort, to.Name+" "+e.ToPort
			got = append(got, min(a, b)+" - "+max(a, b))
		}
		var want []string
		for _, c := range demoCables {
			a, b := c.a+" "+c.aPort, c.b+" "+c.bPort
			want = append(want, min(a, b)+" - "+max(a, b))
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("physical edges:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		if unmonitored != 1 {
			t.Errorf("edges to unmonitored neighbours = %d, want 1", unmonitored)
		}
	}

	col.RunOnce(ctx)
	seen := checkRows(t)
	for _, want := range []string{
		"cisco-core-01 lldp ruijie-dist-01", "cisco-core-01 cdp ruijie-dist-01",
		"mikrotik-edge-01 mndp cisco-core-01", "mikrotik-edge-01 mndp " + unmonitoredName,
		"mikrotik-edge-01 lldp " + unmonitoredName,
	} {
		if !seen[want] {
			t.Errorf("no row %q", want)
		}
	}
	checkMap(t)

	// With names gone, LLDP rows can only be matched by the chassis ID that
	// the first run stored.
	t.Run("chassis ID", func(t *testing.T) {
		chassis := map[string]bool{}
		for host, id := range ids {
			d, err := st.Devices.ByID(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if d.LLDPChassisID == "" || chassis[d.LLDPChassisID] {
				t.Fatalf("%s: chassis ID %q is empty or shared", host, d.LLDPChassisID)
			}
			chassis[d.LLDPChassisID] = true
		}
		type match struct{ device, port int64 }
		lldp := func() map[int64]match {
			out := map[int64]match{}
			for _, n := range rows(t) {
				if n.Protocol == "lldp" && n.RemoteDeviceID != nil && n.RemotePortID != nil {
					out[n.ID] = match{*n.RemoteDeviceID, *n.RemotePortID}
				}
			}
			return out
		}
		before := lldp()
		if len(before) != 2*len(demoCables) {
			t.Fatalf("%d matched LLDP rows, want %d", len(before), 2*len(demoCables))
		}
		if _, err := st.Pool().Exec(ctx, "UPDATE devices SET hostname='x-'||id, sys_name='x-'||id"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			for host, id := range ids {
				if _, err := st.Pool().Exec(ctx, "UPDATE devices SET hostname=$2, sys_name=$2 WHERE id=$1", id, host); err != nil {
					t.Error(err)
				}
			}
			col.RunOnce(ctx) // rematch what only a name can tie
		})
		col.RunOnce(ctx)
		after := lldp()
		for id, m := range before {
			if after[id] != m {
				t.Errorf("row %d: matched %+v without names, was %+v", id, after[id], m)
			}
		}
	})

	// The dev stack gives the MikroTik the fake router's API credential, whose
	// list then replaces the SNMP tables: it must show the same cabling.
	t.Run("RouterOS API", func(t *testing.T) {
		cred, err := st.APICredentials.Create(ctx, all, store.APICredential{
			TenantID: tenant.ID, Name: "api", TLSMode: store.TLSPinned, Port: 8729, User: "nms", Password: "rahasia"})
		if err != nil {
			t.Fatal(err)
		}
		d, err := st.Devices.ByID(ctx, mikrotik)
		if err != nil {
			t.Fatal(err)
		}
		d.APICredentialID = &cred.ID
		if _, err := st.Devices.Update(ctx, all, d, store.WriteOpts{}); err != nil {
			t.Fatal(err)
		}
		// Only the API's rows are left of the MikroTik.
		if _, err := st.Pool().Exec(ctx, "DELETE FROM neighbors WHERE device_id=$1", mikrotik); err != nil {
			t.Fatal(err)
		}
		if err := col.CollectDevice(ctx, mikrotik); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, n := range rows(t) {
			if n.DeviceID == mikrotik {
				got = append(got, n.LocalPortName+" "+n.RemoteSysName+" "+n.RemotePort)
			}
		}
		slices.Sort(got)
		want := []string{"ether2 " + unmonitoredName + " ether1", "sfp-sfpplus1 cisco-core-01 Te1/1/1"}
		if !slices.Equal(got, want) {
			t.Errorf("rows of the MikroTik = %q, want %q", got, want)
		}
		checkRows(t)
		checkMap(t)
	})
}
