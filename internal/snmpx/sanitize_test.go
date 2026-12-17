package snmpx

import (
	"context"
	"testing"
)

func TestSanitizeOctetString(t *testing.T) {
	if got := Sanitize([]byte{0x66, 0xff, 0x6f}); got != "f\uFFFDo" {
		t.Fatalf("got %q", got)
	}
	if got := Sanitize([]byte("<b>x</b>")); got != "<b>x</b>" {
		t.Fatalf("markup must be kept as text: %q", got)
	}
	if got := Sanitize([]byte("core-sw\x00\x00")); got != "core-sw" {
		t.Fatalf("trailing NULs must be trimmed: %q", got)
	}
}

func TestFakeGetAndWalk(t *testing.T) {
	f := NewFake(map[string]Value{
		".1.3.6.1.2.1.2.2.1.2.10": Str("ge-10"),
		".1.3.6.1.2.1.2.2.1.2.2":  Str("ge-2"),
		".1.3.6.1.2.1.2.2.1.3.2":  Int(6),
		".1.3.6.1.2.1.1.3.0":      Uint(12345),
	})
	ctx := context.Background()
	got, err := f.Get(ctx, "1.3.6.1.2.1.1.3.0", ".1.3.6.1.2.1.1.5.0")
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := got[".1.3.6.1.2.1.1.3.0"].Uint(); !ok || v != 12345 {
		t.Fatalf("uptime %v %v", v, ok)
	}
	if got[".1.3.6.1.2.1.1.5.0"].Exists() {
		t.Fatal("missing oid must not exist")
	}
	pdus, _ := f.Walk(ctx, ".1.3.6.1.2.1.2.2.1.2")
	if len(pdus) != 2 || pdus[0].OID != ".1.3.6.1.2.1.2.2.1.2.2" || pdus[1].Value.String() != "ge-10" {
		t.Fatalf("walk must be numeric-ordered and rooted: %+v", pdus)
	}
	if idx := Index(pdus[1].OID, ".1.3.6.1.2.1.2.2.1.2"); idx != "10" {
		t.Fatalf("index = %q", idx)
	}
}
