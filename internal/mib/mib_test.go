package mib

import "testing"

const testModule = `GNC-TEST-MIB DEFINITIONS ::= BEGIN
IMPORTS
    MODULE-IDENTITY, OBJECT-TYPE, Integer32, enterprises FROM SNMPv2-SMI;

gncTest MODULE-IDENTITY
    LAST-UPDATED "202612200000Z"
    ORGANIZATION "GNC"
    CONTACT-INFO "noc"
    DESCRIPTION "Test module."
    ::= { enterprises 99999 }

gncTestValue OBJECT-TYPE
    SYNTAX      Integer32
    MAX-ACCESS  read-only
    STATUS      current
    DESCRIPTION "A test value."
    ::= { gncTest 1 }
END
`

func TestModuleName(t *testing.T) {
	if got, err := ModuleName("-- header\nFOO-MIB DEFINITIONS ::= BEGIN"); err != nil || got != "FOO-MIB" {
		t.Errorf("ModuleName = %q, %v", got, err)
	}
	if got, err := ModuleName(testModule); err != nil || got != "GNC-TEST-MIB" {
		t.Errorf("ModuleName(test module) = %q, %v", got, err)
	}
	for _, bad := range []string{"", "hello world", "<html><body>not a mib</body></html>"} {
		if _, err := ModuleName(bad); err == nil {
			t.Errorf("ModuleName(%q) succeeded", bad)
		}
	}
}

func TestStdResolve(t *testing.T) {
	x, errs := Build(nil)
	if len(errs) != 0 {
		t.Fatalf("standard modules failed to load: %v", errs)
	}
	if got, ok := x.Name(".1.3.6.1.2.1.2.2.1.2.3"); !ok || got != "IF-MIB::ifDescr.3" {
		t.Errorf("Name(ifDescr.3) = %q, %v", got, ok)
	}
	if got, ok := x.Name("1.3.6.1.2.1.1.5.0"); !ok || got != "SNMPv2-MIB::sysName.0" {
		t.Errorf("Name(sysName.0) = %q, %v", got, ok)
	}
	if got, ok := x.Name(".1.3.6.1.2.1.31.1.1.1.18"); !ok || got != "IF-MIB::ifAlias" {
		t.Errorf("Name(ifAlias) = %q, %v", got, ok)
	}
	for _, q := range []string{"ifDescr", "IF-MIB::ifDescr"} {
		if got, ok := x.OID(q); !ok || got != ".1.3.6.1.2.1.2.2.1.2" {
			t.Errorf("OID(%q) = %q, %v", q, got, ok)
		}
	}
	if got, ok := x.OID("IF-MIB::ifDescr.3"); !ok || got != ".1.3.6.1.2.1.2.2.1.2.3" {
		t.Errorf("OID(ifDescr.3) = %q, %v", got, ok)
	}
	for _, q := range []string{"entPhySensorValue", "hrStorageUsed", "pethPsePortDetectionStatus", "dot1qVlanStaticName", "dot1dBasePortIfIndex"} {
		if _, ok := x.OID(q); !ok {
			t.Errorf("OID(%q) not found", q)
		}
	}
	if _, ok := x.OID("noSuchThing"); ok {
		t.Error("unknown name resolved")
	}
	if got, ok := x.Name(".1.3.6.1.4.1.99999.1"); !ok || got != "SNMPv2-SMI::enterprises.99999.1" {
		t.Errorf("unknown enterprise OID = %q, %v; want the longest known prefix", got, ok)
	}
	if _, ok := x.Name("not-an-oid"); ok {
		t.Error("non-numeric input resolved")
	}
}

func TestUserModule(t *testing.T) {
	x, errs := Build(map[string]string{"GNC-TEST-MIB": testModule})
	if len(errs) != 0 {
		t.Fatalf("errors: %v", errs)
	}
	if got, ok := x.Name(".1.3.6.1.4.1.99999.1.0"); !ok || got != "GNC-TEST-MIB::gncTestValue.0" {
		t.Errorf("Name = %q, %v", got, ok)
	}
	if got, ok := x.OID("gncTestValue"); !ok || got != ".1.3.6.1.4.1.99999.1" {
		t.Errorf("OID = %q, %v", got, ok)
	}
}

func TestBrokenUserModule(t *testing.T) {
	broken := "BROKEN-MIB DEFINITIONS ::= BEGIN\n  this is not ::= valid smi {\nEND\n"
	x, errs := Build(map[string]string{"BROKEN-MIB": broken, "GNC-TEST-MIB": testModule})
	if errs["BROKEN-MIB"] == nil || len(errs) != 1 {
		t.Fatalf("errors = %v, want only BROKEN-MIB", errs)
	}
	if _, ok := x.OID("ifDescr"); !ok {
		t.Error("standard names must still resolve")
	}
	if _, ok := x.OID("gncTestValue"); !ok {
		t.Error("valid user module must still load")
	}
}

func TestHolderRebuild(t *testing.T) {
	var h Holder
	if _, ok := h.Get().OID("ifDescr"); !ok {
		t.Fatal("holder must resolve standard names before any rebuild")
	}
	if errs := h.Rebuild(map[string]string{"GNC-TEST-MIB": testModule}); len(errs) != 0 {
		t.Fatalf("rebuild errors: %v", errs)
	}
	x := h.Get()
	if _, ok := x.OID("gncTestValue"); !ok {
		t.Error("rebuilt index lacks the user module")
	}
	if _, ok := x.OID("ifDescr"); !ok {
		t.Error("rebuilt index lacks standard names")
	}
	h.Rebuild(nil)
	if _, ok := h.Get().OID("gncTestValue"); ok {
		t.Error("module still resolves after it was removed")
	}
}
