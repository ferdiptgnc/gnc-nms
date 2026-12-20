package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"gncnms/internal/auth"
	"gncnms/internal/mib"
)

const apiTestMIB = `GNC-API-MIB DEFINITIONS ::= BEGIN
IMPORTS
    MODULE-IDENTITY, OBJECT-TYPE, Integer32, enterprises FROM SNMPv2-SMI;

gncApi MODULE-IDENTITY
    LAST-UPDATED "202612200000Z"
    ORGANIZATION "GNC"
    CONTACT-INFO "noc"
    DESCRIPTION "Test module."
    ::= { enterprises 99998 }

gncApiValue OBJECT-TYPE
    SYNTAX      Integer32
    MAX-ACCESS  read-only
    STATUS      current
    DESCRIPTION "A test value."
    ::= { gncApi 1 }
END
`

func TestMibs(t *testing.T) {
	e := newEnv(t)
	e.s.MIB = &mib.Holder{}
	_, adm := e.user("root@gnc.example", auth.RolePlatformAdmin, nil)
	_, noc := e.user("noc@gnc.example", auth.RoleNOC, nil, e.tA.ID)
	if code, _ := e.do(noc, "POST", "/api/v1/mibs", map[string]string{"filename": "gnc.mib", "source": apiTestMIB}); code != 403 {
		t.Fatalf("noc upload: %d", code)
	}
	code, b := e.do(adm, "POST", "/api/v1/mibs", map[string]string{"filename": "gnc.mib", "source": apiTestMIB})
	if code != 201 || !strings.Contains(string(b), `"module":"GNC-API-MIB"`) || strings.Contains(string(b), "source") {
		t.Fatalf("upload: %d %s", code, b)
	}
	var m struct {
		ID int64 `json:"id"`
	}
	_ = json.Unmarshal(b, &m)
	if oid, ok := e.s.MIB.Get().OID("GNC-API-MIB::gncApiValue"); !ok || oid != ".1.3.6.1.4.1.99998.1" {
		t.Fatalf("holder after upload: %q %v", oid, ok)
	}
	if code, b := e.do(noc, "GET", "/api/v1/mibs/resolve?q=gncApiValue", nil); code != 200 || !strings.Contains(string(b), `"oid":".1.3.6.1.4.1.99998.1"`) || !strings.Contains(string(b), `"name":"GNC-API-MIB::gncApiValue"`) {
		t.Fatalf("resolve uploaded: %d %s", code, b)
	}
	if code, b := e.do(adm, "GET", "/api/v1/mibs", nil); code != 200 || !strings.Contains(string(b), "gnc.mib") || strings.Contains(string(b), "DEFINITIONS") {
		t.Fatalf("list: %d %s", code, b)
	}
	if code, _ := e.do(adm, "POST", "/api/v1/mibs", map[string]string{"filename": "gnc.mib", "source": apiTestMIB}); code != 409 {
		t.Fatalf("duplicate module: %d", code)
	}
	broken := "BROKEN-MIB DEFINITIONS ::= BEGIN\n  this is not ::= valid smi {\nEND\n"
	if code, b := e.do(adm, "POST", "/api/v1/mibs", map[string]string{"filename": "broken.mib", "source": broken}); code != 400 || !strings.Contains(string(b), "error") {
		t.Fatalf("broken: %d %s", code, b)
	}
	if code, b := e.do(adm, "GET", "/api/v1/mibs", nil); code != 200 || strings.Contains(string(b), "BROKEN-MIB") {
		t.Fatalf("broken module stored: %s", b)
	}
	if code, b := e.do(adm, "POST", "/api/v1/mibs", map[string]string{"filename": "notmib.txt", "source": "hello"}); code != 400 {
		t.Fatalf("not a MIB: %d %s", code, b)
	}
	big := "BIG-MIB DEFINITIONS ::= BEGIN\n" + strings.Repeat("-- padding padding padding\n", 2500*1024/27) + "END\n"
	if code, b := e.do(adm, "POST", "/api/v1/mibs", map[string]string{"filename": "big.mib", "source": big}); (code != 413 && code != 400) || !strings.Contains(string(b), "2 MB") {
		t.Fatalf("2.5 MB: %d %.200s", code, b)
	}
	if code, b := e.do(adm, "GET", "/api/v1/mibs/resolve?q=ifDescr", nil); code != 200 || !strings.Contains(string(b), `"oid":".1.3.6.1.2.1.2.2.1.2"`) {
		t.Fatalf("resolve ifDescr: %d %s", code, b)
	}
	if code, _ := e.do(adm, "GET", "/api/v1/mibs/resolve?q=tidakAda", nil); code != 404 {
		t.Fatalf("resolve unknown: %d", code)
	}
	if code, _ := e.do(noc, "DELETE", fmt.Sprintf("/api/v1/mibs/%d", m.ID), nil); code != 403 {
		t.Fatalf("noc delete: %d", code)
	}
	if code, b := e.do(adm, "DELETE", fmt.Sprintf("/api/v1/mibs/%d", m.ID), nil); code != 200 {
		t.Fatalf("delete: %d %s", code, b)
	}
	if _, ok := e.s.MIB.Get().OID("GNC-API-MIB::gncApiValue"); ok {
		t.Fatal("name still resolves after delete")
	}
	acts := auditActions(t, e)
	if len(acts["mib.upload"]) != 1 || len(acts["mib.delete"]) != 1 {
		t.Fatalf("audit %v", acts)
	}
}
