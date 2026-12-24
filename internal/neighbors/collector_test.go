package neighbors

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"gncnms/internal/clients"
	"gncnms/internal/routeros/routerostest"
	"gncnms/internal/secret"
	"gncnms/internal/snmpx"
	"gncnms/internal/status"
	"gncnms/internal/store"
	"gncnms/internal/testutil"
)

const lldpLocChassis = ".1.0.8802.1.1.2.1.3.2.0"

var testNow = time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)

// fakeSNMP is a snmpx.Fake that fails the walks under the roots in fail and
// records what was walked.
type fakeSNMP struct {
	mu     sync.Mutex
	data   []snmpx.PDU
	fail   []string
	walked []string
	dials  int
	onWalk func()
}

func (f *fakeSNMP) client() snmpx.Client {
	m := map[string]snmpx.Value{}
	for _, p := range f.data {
		m[p.OID] = p.Value
	}
	return &fakeSNMPClient{Client: snmpx.NewFake(m), f: f}
}

type fakeSNMPClient struct {
	snmpx.Client
	f *fakeSNMP
}

func (c *fakeSNMPClient) WalkLimit(ctx context.Context, root string, max int) ([]snmpx.PDU, bool, error) {
	c.f.mu.Lock()
	root = snmpx.Normalize(root)
	c.f.walked = append(c.f.walked, root)
	fail := slices.ContainsFunc(c.f.fail, func(p string) bool { return snmpx.HasPrefix(root, p) })
	hook := c.f.onWalk
	c.f.mu.Unlock()
	if hook != nil {
		hook()
	}
	if fail {
		return nil, false, errors.New("request timeout")
	}
	return c.Client.WalkLimit(ctx, root, max)
}

type env struct {
	st     *store.Store
	c      *Collector
	snmp   *fakeSNMP
	tenant store.Tenant
	cred   store.Credential
	now    time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	box, _ := secret.New(make([]byte, 32))
	e := &env{st: store.New(testutil.NewDB(t), box), snmp: &fakeSNMP{}, now: testNow}
	var err error
	if e.tenant, err = e.st.Tenants.Create(ctx, store.Tenant{Name: "PT Alpha", Slug: "alpha"}); err != nil {
		t.Fatal(err)
	}
	if e.cred, err = e.st.Credentials.Create(ctx, e.scope(), store.Credential{TenantID: e.tenant.ID, Name: "snmp",
		Auth: snmpx.Auth{Version: "2c", Community: "public"}}); err != nil {
		t.Fatal(err)
	}
	e.c = NewCollector(Deps{Store: e.st,
		DialSNMP: func(string, snmpx.Auth, time.Duration) (snmpx.Client, error) {
			e.snmp.mu.Lock()
			defer e.snmp.mu.Unlock()
			e.snmp.dials++
			return e.snmp.client(), nil
		},
		DialRouter: clients.DialRouterOS,
		Log:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now:        func() time.Time { return e.now },
	}, time.Hour, 4)
	return e
}

func (e *env) scope() store.Scope { return store.Scope{TenantIDs: []int64{e.tenant.ID}} }

type deviceOpts struct {
	vendor, status  string
	noSNMP, disable bool
	apiCred         *int64
}

func (e *env) device(t *testing.T, ip string, o deviceOpts) store.Device {
	t.Helper()
	ctx := context.Background()
	d := store.Device{TenantID: e.tenant.ID, IP: ip, APICredentialID: o.apiCred, Disabled: o.disable}
	if !o.noSNMP {
		d.SNMPCredentialID = &e.cred.ID
	}
	d, err := e.st.Devices.Create(ctx, e.scope(), d, store.WriteOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if o.status == "" {
		o.status = status.Up
	}
	if err := e.st.Devices.SaveStatus(ctx, d.ID, store.StatusUpdate{Status: o.status, PolledAt: testNow,
		Identity: &store.DeviceIdentity{Vendor: o.vendor}}); err != nil {
		t.Fatal(err)
	}
	return d
}

// router starts a fake RouterOS API on localhost and returns a credential for it.
func (e *env) router(t *testing.T, rows []map[string]string) (*routerostest.Server, int64) {
	t.Helper()
	srv, err := routerostest.Start(routerostest.Options{User: "nms", Password: "rahasia", Neighbors: rows})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	_, port, _ := net.SplitHostPort(srv.Addr())
	p, _ := strconv.Atoi(port)
	c, err := e.st.APICredentials.Create(context.Background(), e.scope(), store.APICredential{
		TenantID: e.tenant.ID, Name: "api", TLSMode: store.TLSPinned, Port: p, User: "nms", Password: "rahasia"})
	if err != nil {
		t.Fatal(err)
	}
	return srv, c.ID
}

func (e *env) collect(t *testing.T, id int64) {
	t.Helper()
	if err := e.c.CollectDevice(context.Background(), id); err != nil {
		t.Fatal(err)
	}
}

func (e *env) rows(t *testing.T) []store.Neighbor {
	t.Helper()
	got, err := e.st.Neighbors.ForScope(context.Background(), e.scope())
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func (e *env) neighborsAt(t *testing.T, id int64) *time.Time {
	t.Helper()
	var at *time.Time
	if err := e.st.Pool().QueryRow(context.Background(), "SELECT neighbors_at FROM devices WHERE id=$1", id).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

func lldpOne(idx, name string) []snmpx.PDU {
	return remEntry(idx, 7, []byte(name), 7, []byte("p1"), "", name)
}

func cdpOne(idx, name string) []snmpx.PDU {
	return cdpEntry(idx, 1, []byte{10, 9, 9, 9}, name, "Gi0/1", "cisco")
}

func TestCollectorSavesMatchedRows(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	d := e.device(t, "10.0.0.1", deviceOpts{})
	remote := e.device(t, "10.0.0.2", deviceOpts{})
	if err := e.st.Ports.Upsert(ctx, e.tenant.ID, d.ID, []store.Port{{IfIndex: 5, Name: "ether5"}}); err != nil {
		t.Fatal(err)
	}
	if err := e.st.Ports.Upsert(ctx, e.tenant.ID, remote.ID, []store.Port{{IfIndex: 1, Name: "p1"}}); err != nil {
		t.Fatal(err)
	}
	e.snmp.data = append(lldpOne("0.5.1", "sw"), pdu(manRoot, "3.0.5.1.1.4.10.0.0.2", snmpx.Int(2)))
	e.snmp.data = append(e.snmp.data, lldpOne("0.9.1", "stranger")...)
	e.collect(t, d.ID)

	got := map[string]store.Neighbor{}
	for _, n := range e.rows(t) {
		got[n.RemoteSysName] = n
	}
	sw := got["sw"]
	if sw.LocalPortID == nil || sw.RemoteDeviceID == nil || *sw.RemoteDeviceID != remote.ID || sw.RemotePortID == nil ||
		sw.LocalPortName != "ether5" || !sw.LastSeen.Equal(testNow) {
		t.Fatalf("matched row %+v", sw)
	}
	x := got["stranger"]
	if x.ID == 0 || x.LocalPortID != nil || x.RemoteDeviceID != nil || x.RemotePortID != nil || x.LocalPortName != "port 9" {
		t.Fatalf("unmatched row %+v", x)
	}
	if at := e.neighborsAt(t, d.ID); at == nil || !at.Equal(testNow) {
		t.Fatalf("neighbors_at %v", at)
	}
}

func TestCollectorKeepsRowsOnWalkError(t *testing.T) {
	e := newEnv(t)
	d := e.device(t, "10.0.0.1", deviceOpts{vendor: "cisco"})
	e.snmp.data = append(lldpOne("0.1.1", "a"), cdpOne("2.1", "b")...)
	e.collect(t, d.ID)

	e.now = testNow.Add(time.Hour)
	e.snmp.fail = []string{"." + remRoot, "." + cdpRoot}
	if err := e.c.CollectDevice(context.Background(), d.ID); err == nil {
		t.Fatal("want the walk error")
	}
	got := e.rows(t)
	if len(got) != 2 {
		t.Fatalf("rows %+v", got)
	}
	for _, n := range got {
		if n.Missing || !n.LastSeen.Equal(testNow) {
			t.Fatalf("row changed: %+v", n)
		}
	}
	if at := e.neighborsAt(t, d.ID); at == nil || !at.Equal(testNow) {
		t.Fatalf("neighbors_at %v", at)
	}
}

func TestCollectorPartialTables(t *testing.T) {
	for _, failing := range []string{remRoot, manRoot, locRoot, cdpRoot} {
		t.Run(failing, func(t *testing.T) {
			e := newEnv(t)
			d := e.device(t, "10.0.0.1", deviceOpts{vendor: "cisco"})
			e.snmp.data = append(lldpOne("0.1.1", "lldp-old"), cdpOne("2.1", "cdp-old")...)
			e.collect(t, d.ID)

			e.now = testNow.Add(time.Hour)
			e.snmp.data = append(lldpOne("0.1.1", "lldp-old"), cdpOne("3.1", "cdp-new")...)
			e.snmp.data = append(e.snmp.data, lldpOne("0.4.1", "lldp-new")...)
			e.snmp.fail = []string{"." + failing}
			if err := e.c.CollectDevice(context.Background(), d.ID); err == nil {
				t.Fatal("want the walk error")
			}
			got := map[string]store.Neighbor{}
			for _, n := range e.rows(t) {
				got[n.RemoteSysName] = n
				if n.Missing {
					t.Errorf("missing after a partial run: %+v", n)
				}
			}
			// The table that answered is saved; the failed one is left alone.
			saved, kept := "lldp-new", "cdp-new"
			if failing != cdpRoot {
				saved, kept = "cdp-new", "lldp-new"
			}
			if got[saved].ID == 0 || got[kept].ID != 0 || got["lldp-old"].ID == 0 || got["cdp-old"].ID == 0 {
				t.Fatalf("rows %+v", got)
			}
			if at := e.neighborsAt(t, d.ID); at == nil || !at.Equal(testNow) {
				t.Fatalf("neighbors_at %v", at)
			}
		})
	}
}

func TestCollectorTablesByVendor(t *testing.T) {
	for vendor, want := range map[string][]string{
		"":         {locRoot, manRoot, remRoot},
		"cisco":    {locRoot, manRoot, remRoot, cdpRoot},
		"mikrotik": {locRoot, manRoot, remRoot, mtkRoot},
	} {
		e := newEnv(t)
		d := e.device(t, "10.0.0.1", deviceOpts{vendor: vendor})
		e.collect(t, d.ID)
		var got []string
		for _, root := range e.snmp.walked {
			got = append(got, strings.TrimPrefix(root, "."))
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%q walked %v, want %v", vendor, got, want)
		}
	}
}

func TestCollectorRouterOSPreferred(t *testing.T) {
	e := newEnv(t)
	srv, cred := e.router(t, []map[string]string{{"interface": "ether1", "identity": "ap", "mac-address": "00:1A:2B:3C:4D:5E"}})
	d := e.device(t, "127.0.0.1", deviceOpts{vendor: "mikrotik", apiCred: &cred})
	e.collect(t, d.ID)

	if !slices.Contains(srv.Commands(), "/ip/neighbor/print") {
		t.Fatalf("commands %v", srv.Commands())
	}
	if slices.Contains(e.snmp.walked, "."+mtkRoot) || !slices.Contains(e.snmp.walked, "."+remRoot) {
		t.Fatalf("walked %v", e.snmp.walked)
	}
	if got := e.rows(t); len(got) != 1 || got[0].RemoteSysName != "ap" || got[0].Protocol != "mndp" {
		t.Fatalf("rows %+v", got)
	}
	got, err := e.st.Devices.ByID(context.Background(), d.ID)
	if err != nil || got.APICertSHA256 != srv.Fingerprint() {
		t.Fatalf("pin %q %v", got.APICertSHA256, err)
	}

	// The pin holds: another certificate is refused, and nothing turns missing.
	if err := srv.RotateCert(); err != nil {
		t.Fatal(err)
	}
	e.now = testNow.Add(time.Hour)
	if err := e.c.CollectDevice(context.Background(), d.ID); err == nil {
		t.Fatal("want a certificate error")
	}
	if rows := e.rows(t); len(rows) != 1 || rows[0].Missing {
		t.Fatalf("rows %+v", rows)
	}
}

func TestCollectorRouterOSWithoutSNMP(t *testing.T) {
	e := newEnv(t)
	_, cred := e.router(t, []map[string]string{{"interface": "ether1", "identity": "ap"}})
	d := e.device(t, "127.0.0.1", deviceOpts{vendor: "mikrotik", apiCred: &cred, noSNMP: true})
	e.collect(t, d.ID)
	if got := e.rows(t); len(got) != 1 || e.snmp.dials != 0 {
		t.Fatalf("rows %+v, SNMP dials %d", got, e.snmp.dials)
	}
	if at := e.neighborsAt(t, d.ID); at == nil || !at.Equal(testNow) {
		t.Fatalf("neighbors_at %v", at)
	}
}

func TestCollectorSkips(t *testing.T) {
	e := newEnv(t)
	e.snmp.data = lldpOne("0.1.1", "a")
	for i, o := range []deviceOpts{{disable: true}, {status: status.Down}, {status: status.Unreachable}, {noSNMP: true}} {
		e.collect(t, e.device(t, "10.0.0."+strconv.Itoa(i+1), o).ID)
	}
	e.collect(t, 999999) // gone
	if e.snmp.dials != 0 || len(e.rows(t)) != 0 {
		t.Fatalf("dials %d, rows %+v", e.snmp.dials, e.rows(t))
	}
}

func TestCollectorStoresLocalChassis(t *testing.T) {
	e := newEnv(t)
	d := e.device(t, "10.0.0.1", deviceOpts{})
	chassis := func() string {
		got, err := e.st.Devices.ByID(context.Background(), d.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got.LLDPChassisID
	}
	e.snmp.data = []snmpx.PDU{{OID: lldpLocChassis, Value: snmpx.Bytes(testMAC)}}
	e.collect(t, d.ID)
	if got := chassis(); got != testMACText {
		t.Fatalf("chassis %q", got)
	}
	// Anything else is not a MAC and leaves the stored one.
	e.snmp.data = []snmpx.PDU{{OID: lldpLocChassis, Value: snmpx.Str("switch-1")}}
	e.collect(t, d.ID)
	if got := chassis(); got != testMACText {
		t.Fatalf("chassis %q", got)
	}
}

func TestCollectorTruncates512(t *testing.T) {
	e := newEnv(t)
	d := e.device(t, "10.0.0.1", deviceOpts{})
	e.snmp.data = lldpOne("0.1.1", "gone")
	e.collect(t, d.ID)

	e.now = testNow.Add(time.Hour)
	e.snmp.data = nil
	for i := range 513 {
		e.snmp.data = append(e.snmp.data, lldpOne("0.2."+strconv.Itoa(i+1), "n"+strconv.Itoa(i))...)
	}
	var log strings.Builder
	e.c.d.Log = slog.New(slog.NewTextHandler(&log, nil))
	e.collect(t, d.ID)
	got := e.rows(t)
	if len(got) != 513 { // 512 new ones and the old row
		t.Fatalf("%d rows", len(got))
	}
	for _, n := range got {
		if n.Missing {
			t.Fatalf("a cut list cannot say who left: %+v", n)
		}
	}
	if !strings.Contains(log.String(), "level=WARN") {
		t.Fatalf("log %q", log.String())
	}
}

func TestCollectorTruncatedWalk(t *testing.T) {
	e := newEnv(t)
	d := e.device(t, "10.0.0.1", deviceOpts{})
	for i := range 900 { // 5400 values, over the walk limit of 5000
		e.snmp.data = append(e.snmp.data, lldpOne("0.2."+strconv.Itoa(i+1), "n"+strconv.Itoa(i))...)
	}
	e.collect(t, d.ID)
	if at := e.neighborsAt(t, d.ID); at != nil {
		t.Fatalf("neighbors_at %v, want NULL", at)
	}
}

func TestCollectorOneAtATimePerDevice(t *testing.T) {
	e := newEnv(t)
	d := e.device(t, "10.0.0.1", deviceOpts{})
	var mu sync.Mutex
	running, most := 0, 0
	e.snmp.onWalk = func() {
		mu.Lock()
		running++
		most = max(most, running)
		mu.Unlock()
		time.Sleep(5 * time.Millisecond)
		mu.Lock()
		running--
		mu.Unlock()
	}
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() { _ = e.c.CollectDevice(context.Background(), d.ID) })
	}
	wg.Go(func() { e.c.RunOnce(context.Background()) })
	wg.Wait()
	if most != 1 {
		t.Fatalf("%d walks at once", most)
	}
}

func TestCollectorRunOnce(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	a := e.device(t, "10.0.0.1", deviceOpts{})
	b := e.device(t, "10.0.0.2", deviceOpts{})
	off := e.device(t, "10.0.0.3", deviceOpts{disable: true})
	// Rows last seen over seven days ago go; younger ones stay.
	for name, age := range map[string]time.Duration{"expired": 7*24*time.Hour + time.Minute, "recent": 6 * 24 * time.Hour} {
		if err := e.st.Neighbors.Save(ctx, off.ID, e.tenant.ID,
			[]store.NeighborRow{{Protocol: "lldp", RemoteSysName: name, RemotePort: name}}, testNow.Add(-age), true); err != nil {
			t.Fatal(err)
		}
	}
	e.snmp.data = lldpOne("0.1.1", "x")
	e.c.RunOnce(ctx)
	got := map[int64][]string{}
	for _, n := range e.rows(t) {
		got[n.DeviceID] = append(got[n.DeviceID], n.RemoteSysName)
	}
	if !slices.Equal(got[a.ID], []string{"x"}) || !slices.Equal(got[b.ID], []string{"x"}) || !slices.Equal(got[off.ID], []string{"recent"}) {
		t.Fatalf("rows %v", got)
	}
}

func TestCollectorMergesDuplicateKeys(t *testing.T) {
	e := newEnv(t)
	d := e.device(t, "10.0.0.1", deviceOpts{})
	// A stale and a fresh entry of one neighbour differ only in remIndex, so
	// they share the key of a row. Each has something the other lacks.
	e.snmp.data = append(remEntry("0.1.1", 7, []byte("sw"), 7, []byte("p1"), "first", "sw"),
		remEntry("0.1.2", 7, []byte("sw"), 7, []byte("p1"), "", "sw-later")...)
	e.snmp.data = append(e.snmp.data, pdu(manRoot, "3.0.1.2.1.4.10.0.0.9", snmpx.Int(2)))
	e.collect(t, d.ID)
	got := e.rows(t)
	if len(got) != 1 || got[0].RemotePortDescr != "first" || got[0].RemoteSysName != "sw" || got[0].RemoteMgmtIP != "10.0.0.9" {
		t.Fatalf("rows %+v", got)
	}
}

func TestCollectorRouterOSReplacesLLDP(t *testing.T) {
	for name, apiDown := range map[string]bool{"API answers": false, "API fails": true} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			srv, cred := e.router(t, []map[string]string{{"interface": "ether1", "identity": "from-api", "discovered-by": "lldp"}})
			d := e.device(t, "127.0.0.1", deviceOpts{vendor: "mikrotik", apiCred: &cred})
			e.snmp.data = append(lldpOne("0.1.1", "from-snmp"), snmpx.PDU{OID: lldpLocChassis, Value: snmpx.Bytes(testMAC)})
			want, complete := "from-api", true
			if apiDown {
				srv.Close()
				want, complete = "from-snmp", false
			}
			if err := e.c.CollectDevice(context.Background(), d.ID); (err != nil) != apiDown {
				t.Fatalf("err %v", err)
			}
			if got := e.rows(t); len(got) != 1 || got[0].RemoteSysName != want {
				t.Fatalf("rows %+v", got)
			}
			if at := e.neighborsAt(t, d.ID); (at != nil) != complete {
				t.Fatalf("neighbors_at %v", at)
			}
			got, err := e.st.Devices.ByID(context.Background(), d.ID)
			if err != nil || got.LLDPChassisID != testMACText {
				t.Fatalf("chassis %q %v", got.LLDPChassisID, err)
			}
		})
	}
}
