package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gncnms/internal/auth"
	"gncnms/internal/snmpx"
	"gncnms/internal/store"
)

// liveEnv wires Server.SNMP to a fake answering from m, and counts dials.
func liveEnv(t *testing.T, m map[string]snmpx.Value) (*env, *atomic.Int32) {
	var dials atomic.Int32
	e := newEnv(t)
	e.s.SNMP = func(context.Context, store.Device) (snmpx.Client, error) {
		dials.Add(1)
		return snmpx.NewFake(m), nil
	}
	return e, &dials
}

// liveDevice creates a device with an SNMP credential and ports 1..n.
func (e *env) liveDevice(tenant int64, ip string, ports int) store.Device {
	e.t.Helper()
	ctx := context.Background()
	all := store.Scope{All: true}
	c, err := e.st.Credentials.Create(ctx, all, store.Credential{TenantID: tenant, Name: "ro-" + ip, Version: "2c",
		Auth: snmpx.Auth{Version: "2c", Community: "public"}})
	if err != nil {
		e.t.Fatal(err)
	}
	d, err := e.st.Devices.Create(ctx, all, store.Device{TenantID: tenant, Hostname: "dev-" + ip, IP: ip, SNMPCredentialID: &c.ID}, store.WriteOpts{})
	if err != nil {
		e.t.Fatal(err)
	}
	ps := make([]store.Port, 0, ports)
	for i := 1; i <= ports; i++ {
		ps = append(ps, store.Port{IfIndex: i, Name: fmt.Sprintf("ether%d", i)})
	}
	if err := e.st.Ports.Upsert(ctx, tenant, d.ID, ps); err != nil {
		e.t.Fatal(err)
	}
	return d
}

func hcCounters(ports int) map[string]snmpx.Value {
	m := map[string]snmpx.Value{}
	for i := 1; i <= ports; i++ {
		m[fmt.Sprintf(".1.3.6.1.2.1.31.1.1.1.6.%d", i)] = snmpx.Uint(18446744073709551000) // above 2^53
		m[fmt.Sprintf(".1.3.6.1.2.1.31.1.1.1.10.%d", i)] = snmpx.Uint(456)
		m[fmt.Sprintf(".1.3.6.1.2.1.2.2.1.8.%d", i)] = snmpx.Int(1)
	}
	return m
}

type liveResp struct {
	At        int64  `json:"at"`
	InOctets  string `json:"in_octets"`
	OutOctets string `json:"out_octets"`
	HC        bool   `json:"hc"`
	Oper      int    `json:"oper_status"`
}

func livePath(d store.Device, ifIndex int) string {
	return fmt.Sprintf("/api/v1/devices/%d/ports/%d/live", d.ID, ifIndex)
}

func TestLiveReadsCountersInScope(t *testing.T) {
	e, _ := liveEnv(t, hcCounters(2))
	dA := e.liveDevice(e.tA.ID, "10.1.0.1", 2)
	_, viewerA := e.user("view@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	_, adminB := e.user("admin@beta.example", auth.RoleTenantAdmin, &e.tB.ID)

	before := time.Now().UnixMilli()
	code, b := e.do(viewerA, "GET", livePath(dA, 2), nil)
	if code != 200 {
		t.Fatalf("viewer A: %d %s", code, b)
	}
	var lr liveResp
	if err := json.Unmarshal(b, &lr); err != nil {
		t.Fatal(err)
	}
	// Counters travel as strings: 64-bit values do not fit a JavaScript number.
	if lr.InOctets != "18446744073709551000" || lr.OutOctets != "456" || !lr.HC || lr.Oper != 1 || lr.At < before {
		t.Fatalf("reading %+v", lr)
	}
	if code, _ := e.do(adminB, "GET", livePath(dA, 2), nil); code != 404 {
		t.Fatalf("other customer: %d", code)
	}
	if code, _ := e.do(viewerA, "GET", livePath(dA, 9), nil); code != 404 {
		t.Fatalf("unknown port: %d", code)
	}
	if code, _ := e.do(viewerA, "GET", fmt.Sprintf("/api/v1/devices/%d/ports/abc/live", dA.ID), nil); code != 400 {
		t.Fatalf("bad ifindex: %d", code)
	}
}

func TestLiveFallsBackTo32BitCounters(t *testing.T) {
	e, _ := liveEnv(t, map[string]snmpx.Value{
		".1.3.6.1.2.1.2.2.1.10.1": snmpx.Uint(4000000000),
		".1.3.6.1.2.1.2.2.1.16.1": snmpx.Uint(7),
		".1.3.6.1.2.1.2.2.1.8.1":  snmpx.Int(2),
	})
	d := e.liveDevice(e.tA.ID, "10.1.0.2", 1)
	_, adm := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	code, b := e.do(adm, "GET", livePath(d, 1), nil)
	var lr liveResp
	_ = json.Unmarshal(b, &lr)
	if code != 200 || lr.HC || lr.InOctets != "4000000000" || lr.OutOctets != "7" || lr.Oper != 2 {
		t.Fatalf("32-bit: %d %s", code, b)
	}
}

func TestLiveRefusesWhatItCannotRead(t *testing.T) {
	e, dials := liveEnv(t, map[string]snmpx.Value{}) // agent answers nothing
	_, adm := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	ctx := context.Background()

	noCred := e.device(e.tA.ID, "10.1.0.3")
	if err := e.st.Ports.Upsert(ctx, e.tA.ID, noCred.ID, []store.Port{{IfIndex: 1, Name: "ether1"}}); err != nil {
		t.Fatal(err)
	}
	if code, b := e.do(adm, "GET", livePath(noCred, 1), nil); code != 409 || !strings.Contains(string(b), "kredensial SNMP") {
		t.Fatalf("no credential: %d %s", code, b)
	}

	off := e.liveDevice(e.tA.ID, "10.1.0.4", 1)
	off.Disabled = true
	if _, err := e.st.Devices.Update(ctx, store.Scope{All: true}, off, store.WriteOpts{}); err != nil {
		t.Fatal(err)
	}
	if code, b := e.do(adm, "GET", livePath(off, 1), nil); code != 409 || !strings.Contains(string(b), "tidak aktif") {
		t.Fatalf("disabled: %d %s", code, b)
	}
	if n := dials.Load(); n != 0 {
		t.Fatalf("dialled %d times for devices that cannot be read", n)
	}

	silent := e.liveDevice(e.tA.ID, "10.1.0.5", 1)
	if code, b := e.do(adm, "GET", livePath(silent, 1), nil); code != 502 || !strings.Contains(string(b), "counter") {
		t.Fatalf("no counters: %d %s", code, b)
	}

	e.s.SNMP = func(context.Context, store.Device) (snmpx.Client, error) { return nil, errors.New("timeout") }
	other := e.liveDevice(e.tA.ID, "10.1.0.6", 1)
	if code, b := e.do(adm, "GET", livePath(other, 1), nil); code != 502 || !strings.Contains(string(b), "SNMP gagal") {
		t.Fatalf("dial error: %d %s", code, b)
	}

	e.s.SNMP = nil
	if code, _ := e.do(adm, "GET", livePath(other, 1), nil); code != 503 {
		t.Fatalf("SNMP off: %d", code)
	}
}

func TestLiveReusesAReadWithinTheMinimumGap(t *testing.T) {
	e, dials := liveEnv(t, hcCounters(1))
	d := e.liveDevice(e.tA.ID, "10.1.0.7", 1)
	_, adm := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	now := time.Unix(1_700_000_000, 0)
	e.s.live.now = func() time.Time { return now }

	_, b1 := e.do(adm, "GET", livePath(d, 1), nil)
	_, b2 := e.do(adm, "GET", livePath(d, 1), nil)
	if dials.Load() != 1 || string(b1) != string(b2) {
		t.Fatalf("within the gap: %d dials, %s vs %s", dials.Load(), b1, b2)
	}
	now = now.Add(liveMinGap)
	if code, _ := e.do(adm, "GET", livePath(d, 1), nil); code != 200 || dials.Load() != 2 {
		t.Fatalf("after the gap: %d %d dials", code, dials.Load())
	}
}

func TestLiveLimitsPortsPerDevice(t *testing.T) {
	e, _ := liveEnv(t, hcCounters(liveMaxPorts+1))
	d := e.liveDevice(e.tA.ID, "10.1.0.8", liveMaxPorts+1)
	d2 := e.liveDevice(e.tA.ID, "10.1.0.9", 1)
	_, adm := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	now := time.Unix(1_700_000_000, 0)
	e.s.live.now = func() time.Time { return now }

	for i := 1; i <= liveMaxPorts; i++ {
		if code, b := e.do(adm, "GET", livePath(d, i), nil); code != 200 {
			t.Fatalf("port %d: %d %s", i, code, b)
		}
	}
	code, b := e.do(adm, "GET", livePath(d, liveMaxPorts+1), nil)
	if code != 429 || !strings.Contains(string(b), fmt.Sprint(liveMaxPorts)) {
		t.Fatalf("one port too many: %d %s", code, b)
	}
	// Another device has its own allowance, and a port already live keeps reading.
	if code, _ := e.do(adm, "GET", livePath(d2, 1), nil); code != 200 {
		t.Fatalf("other device: %d", code)
	}
	if code, _ := e.do(adm, "GET", livePath(d, 1), nil); code != 200 {
		t.Fatalf("a live port: %d", code)
	}
	// Ports nobody has read for liveIdle free their place.
	now = now.Add(liveIdle + time.Second)
	if code, b := e.do(adm, "GET", livePath(d, liveMaxPorts+1), nil); code != 200 {
		t.Fatalf("after the idle time: %d %s", code, b)
	}
	if n := len(e.s.live.entries); n != 1 {
		t.Fatalf("idle entries kept: %d", n)
	}
}

func TestLiveIsNotAProbe(t *testing.T) {
	// Live reads must not use up the staff probe allowance (walk and Uji).
	e, _ := liveEnv(t, hcCounters(1))
	d := e.liveDevice(e.tA.ID, "10.1.0.10", 1)
	_, adm := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	now := time.Unix(1_700_000_000, 0)
	e.s.live.now = func() time.Time { return now }
	for i := 0; i < probeRate+2; i++ {
		now = now.Add(liveMinGap)
		if code, b := e.do(adm, "GET", livePath(d, 1), nil); code != http.StatusOK {
			t.Fatalf("read %d: %d %s", i, code, b)
		}
	}
	if as := auditActions(t, e); len(as["snmp.live"]) != 0 {
		t.Fatalf("live reads were audited: %v", as)
	}
}

// v1Agent answers like an SNMPv1 agent: one unknown OID fails the whole GET.
type v1Agent struct{ *snmpx.Fake }

func (a v1Agent) Get(ctx context.Context, oids ...string) (map[string]snmpx.Value, error) {
	for _, o := range oids {
		if strings.HasPrefix(o, ".1.3.6.1.2.1.31.") {
			out := map[string]snmpx.Value{}
			for _, o := range oids {
				out[snmpx.Normalize(o)] = snmpx.Value{}
			}
			return out, nil
		}
	}
	return a.Fake.Get(ctx, oids...)
}

func TestLiveRetriesWithout64BitColumns(t *testing.T) {
	e := newEnv(t)
	e.s.SNMP = func(context.Context, store.Device) (snmpx.Client, error) {
		return v1Agent{snmpx.NewFake(map[string]snmpx.Value{
			".1.3.6.1.2.1.2.2.1.10.1": snmpx.Uint(10),
			".1.3.6.1.2.1.2.2.1.16.1": snmpx.Uint(20),
			".1.3.6.1.2.1.2.2.1.8.1":  snmpx.Int(1),
		})}, nil
	}
	d := e.liveDevice(e.tA.ID, "10.1.0.11", 1)
	_, adm := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	code, b := e.do(adm, "GET", livePath(d, 1), nil)
	var lr liveResp
	_ = json.Unmarshal(b, &lr)
	if code != 200 || lr.HC || lr.InOctets != "10" || lr.OutOctets != "20" || lr.Oper != 1 {
		t.Fatalf("v1 agent: %d %s", code, b)
	}
}
