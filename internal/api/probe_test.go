package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"gncnms/internal/auth"
	"gncnms/internal/mib"
	"gncnms/internal/snmpx"
	"gncnms/internal/store"
)

// probeEnv wires Server.SNMP to client and a fresh MIB holder.
func probeEnv(t *testing.T, client func() snmpx.Client) *env {
	e := newEnv(t)
	e.s.MIB = &mib.Holder{}
	e.s.SNMP = func(context.Context, store.Device) (snmpx.Client, error) { return client(), nil }
	return e
}

func ifFake() snmpx.Client {
	m := map[string]snmpx.Value{}
	for i := 1; i <= 30; i++ {
		m[fmt.Sprintf(".1.3.6.1.2.1.2.2.1.2.%d", i)] = snmpx.Str(fmt.Sprintf("ether%d", i))
		m[fmt.Sprintf(".1.3.6.1.2.1.2.2.1.5.%d", i)] = snmpx.Uint(1000000000)
	}
	return snmpx.NewFake(m)
}

type walkResp struct {
	Rows []struct {
		OID, Name, Type, Value string
	} `json:"rows"`
	Truncated  bool  `json:"truncated"`
	DurationMs int64 `json:"duration_ms"`
}

func auditActions(t *testing.T, e *env) map[string][]string {
	t.Helper()
	as, err := e.st.Audit.List(context.Background(), store.Scope{All: true}, 100)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, a := range as {
		out[a.Action] = append(out[a.Action], a.Target)
	}
	return out
}

func TestWalk(t *testing.T) {
	e := probeEnv(t, ifFake)
	dA := e.device(e.tA.ID, "10.1.0.1")
	dB := e.device(e.tB.ID, "10.2.0.1")
	_, adm := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	_, noc := e.user("noc@gnc.example", auth.RoleNOC, nil, e.tA.ID)
	_, ta := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	walk := func(c *http.Client, d store.Device, body map[string]any) (int, []byte) {
		return e.do(c, "POST", fmt.Sprintf("/api/v1/devices/%d/snmp/walk", d.ID), body)
	}
	code, b := walk(adm, dA, map[string]any{"oid": ".1.3.6.1.2.1.2.2.1.2", "max_rows": 5})
	var wr walkResp
	_ = json.Unmarshal(b, &wr)
	if code != 200 || len(wr.Rows) != 5 || !wr.Truncated {
		t.Fatalf("walk: %d %s", code, b)
	}
	r0 := wr.Rows[0]
	if r0.OID != ".1.3.6.1.2.1.2.2.1.2.1" || r0.Name != "IF-MIB::ifDescr.1" || r0.Type != "octets" || r0.Value != "ether1" {
		t.Fatalf("row %+v", r0)
	}
	// a MIB name works as the root too
	if code, b := walk(adm, dA, map[string]any{"oid": "IF-MIB::ifSpeed"}); code != 200 || !strings.Contains(string(b), `"type":"uint"`) || strings.Contains(string(b), `"truncated":true`) {
		t.Fatalf("walk by name: %d %s", code, b)
	}
	if code, _ := walk(adm, dA, map[string]any{"oid": ".1.3.6.1.2.1.2", "max_rows": 6000}); code != 400 {
		t.Fatalf("max_rows 6000: %d", code)
	}
	if code, _ := walk(adm, dA, map[string]any{"oid": "noSuchName"}); code != 400 {
		t.Fatalf("unknown name: %d", code)
	}
	if code, _ := walk(ta, dA, map[string]any{"oid": ".1.3.6.1.2.1.2"}); code != 403 {
		t.Fatalf("tenant_admin: %d", code)
	}
	if code, _ := walk(noc, dB, map[string]any{"oid": ".1.3.6.1.2.1.2"}); code != 404 {
		t.Fatalf("noc unassigned: %d", code)
	}
	if code, _ := walk(noc, dA, map[string]any{"oid": ".1.3.6.1.2.1.2"}); code != 200 {
		t.Fatalf("noc assigned: %d", code)
	}
	walks := auditActions(t, e)["snmp.walk"]
	if len(walks) != 3 || !strings.Contains(walks[len(walks)-1], fmt.Sprintf("device:%d", dA.ID)) || !strings.Contains(walks[len(walks)-1], ".1.3.6.1.2.1.2.2.1.2") {
		t.Fatalf("audit %v", walks)
	}
}

type blockingClient struct {
	snmpx.Client
	started, release chan struct{}
}

func (b blockingClient) WalkLimit(ctx context.Context, root string, max int) ([]snmpx.PDU, bool, error) {
	b.started <- struct{}{}
	<-b.release
	return b.Client.WalkLimit(ctx, root, max)
}

func TestWalkBusyAndRate(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	block := true
	e := probeEnv(t, func() snmpx.Client {
		if block {
			block = false
			return blockingClient{ifFake(), started, release}
		}
		return ifFake()
	})
	d := e.device(e.tA.ID, "10.1.0.1")
	d2 := e.device(e.tA.ID, "10.1.0.2")
	_, adm := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	path := fmt.Sprintf("/api/v1/devices/%d/snmp/walk", d.ID)
	body := map[string]any{"oid": ".1.3.6.1.2.1.2.2.1.2"}
	done := make(chan int)
	go func() {
		code, _ := e.do(adm, "POST", path, body)
		done <- code
	}()
	<-started
	if code, b := e.do(adm, "POST", path, body); code != 409 {
		t.Fatalf("second walk while busy: %d %s", code, b)
	}
	if code, b := e.do(adm, "POST", "/api/v1/pollers/test", map[string]any{"device_id": d.ID, "kind": "scalar",
		"definition": map[string]any{"fields": []map[string]any{{"name": "x", "oid": ".1.3.6.1.2.1.1.3.0", "type": "timeticks"}}}}); code != 409 {
		t.Fatalf("Uji while busy: %d %s", code, b)
	}
	close(release)
	if code := <-done; code != 200 {
		t.Fatalf("held walk: %d", code)
	}
	path2 := fmt.Sprintf("/api/v1/devices/%d/snmp/walk", d2.ID)
	for i := 2; i <= 10; i++ { // the held walk was the first
		if code, b := e.do(adm, "POST", path2, body); code != 200 {
			t.Fatalf("walk %d: %d %s", i, code, b)
		}
	}
	if code, b := e.do(adm, "POST", path2, body); code != 429 {
		t.Fatalf("11th walk: %d %s", code, b)
	}
}

func TestPollerTest(t *testing.T) {
	e := probeEnv(t, ifFake)
	d := e.device(e.tA.ID, "10.1.0.1")
	_, adm := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	_, ta := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	def := map[string]any{"table": ".1.3.6.1.2.1.2.2.1", "label": "name", "fields": []map[string]any{
		{"name": "name", "oid": ".2", "type": "text"},
		{"name": "speed", "oid": ".5", "type": "gauge"},
		{"name": "mbps", "type": "gauge", "formula": "speed/1000000"},
		{"name": "mtu", "oid": ".4", "type": "gauge"},
	}}
	code, b := e.do(adm, "POST", "/api/v1/pollers/test", map[string]any{"device_id": d.ID, "kind": "table", "definition": def})
	var v struct {
		Rows []struct {
			Idx    string         `json:"idx"`
			Values map[string]any `json:"values"`
		} `json:"rows"`
		Truncated bool              `json:"truncated"`
		Errors    map[string]string `json:"errors"`
	}
	_ = json.Unmarshal(b, &v)
	if code != 200 || len(v.Rows) != 20 || !v.Truncated {
		t.Fatalf("test: %d %s", code, b)
	}
	if v.Rows[0].Idx != "1" || v.Rows[0].Values["name"] != "ether1" || v.Rows[0].Values["mbps"] != 1000.0 {
		t.Fatalf("row %+v", v.Rows[0])
	}
	if v.Errors["mtu"] == "" || v.Errors["name"] != "" {
		t.Fatalf("field errors %v", v.Errors)
	}
	bad := map[string]any{"table": ".1.3.6.1.2.1.2.2.1", "fields": []map[string]any{{"name": "x", "type": "gauge", "formula": "y+"}}}
	code, b = e.do(adm, "POST", "/api/v1/pollers/test", map[string]any{"device_id": d.ID, "kind": "table", "definition": bad})
	if code != 400 || !strings.Contains(string(b), "definition.fields[0].formula") {
		t.Fatalf("invalid definition: %d %s", code, b)
	}
	if code, _ := e.do(ta, "POST", "/api/v1/pollers/test", map[string]any{"device_id": d.ID, "kind": "table", "definition": def}); code != 403 {
		t.Fatalf("tenant_admin: %d", code)
	}
	if n := len(auditActions(t, e)["poller.test"]); n != 1 {
		t.Fatalf("poller.test audits = %d", n)
	}
}

func TestProbeAuditHidesOIDsFromTenants(t *testing.T) {
	e := probeEnv(t, ifFake)
	d := e.device(e.tA.ID, "10.1.0.1")
	_, adm := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	_, ta := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	if code, b := e.do(adm, "POST", fmt.Sprintf("/api/v1/devices/%d/snmp/walk", d.ID), map[string]any{"oid": "IF-MIB::ifDescr"}); code != 200 {
		t.Fatalf("walk: %d %s", code, b)
	}
	def := map[string]any{"table": ".1.3.6.1.2.1.2.2.1", "fields": []map[string]any{{"name": "name", "oid": ".2", "type": "text"}}}
	if code, b := e.do(adm, "POST", "/api/v1/pollers/test", map[string]any{"device_id": d.ID, "kind": "table", "definition": def}); code != 200 {
		t.Fatalf("test: %d %s", code, b)
	}
	code, b := e.do(ta, "GET", "/api/v1/audit", nil)
	if code != 200 {
		t.Fatalf("tenant audit: %d %s", code, b)
	}
	if strings.Contains(string(b), ".1.3.6.1") || strings.Contains(string(b), "IF-MIB") {
		t.Fatalf("tenant audit shows an OID: %s", b)
	}
}

func TestWalkShowsBinaryOctetsAsHex(t *testing.T) {
	e := probeEnv(t, func() snmpx.Client {
		return snmpx.NewFake(map[string]snmpx.Value{
			".1.3.6.1.2.1.2.2.1.6.1": snmpx.Bytes([]byte{0x00, 0x0c, 0x29, 0xab, 0xcd, 0xef}),
			".1.3.6.1.2.1.2.2.1.6.2": snmpx.Str("ether2"),
			".1.3.6.1.2.1.2.2.1.6.3": snmpx.Bytes([]byte("sfp1\x00")),
		})
	})
	d := e.device(e.tA.ID, "10.1.0.1")
	_, adm := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	code, b := e.do(adm, "POST", fmt.Sprintf("/api/v1/devices/%d/snmp/walk", d.ID), map[string]any{"oid": ".1.3.6.1.2.1.2.2.1.6"})
	var wr walkResp
	_ = json.Unmarshal(b, &wr)
	if code != 200 || len(wr.Rows) != 3 {
		t.Fatalf("walk: %d %s", code, b)
	}
	if r := wr.Rows[0]; r.Type != "hex" || r.Value != "00 0C 29 AB CD EF" {
		t.Errorf("binary row %+v", r)
	}
	if r := wr.Rows[1]; r.Type != "octets" || r.Value != "ether2" {
		t.Errorf("text row %+v", r)
	}
	if r := wr.Rows[2]; r.Type != "octets" || r.Value != "sfp1" {
		t.Errorf("text with a trailing NUL %+v", r)
	}
}
