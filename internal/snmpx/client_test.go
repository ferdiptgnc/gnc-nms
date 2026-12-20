package snmpx

import (
	"context"
	"testing"
)

func TestValueType(t *testing.T) {
	cases := []struct {
		v    Value
		want string
	}{
		{Int(-3), "int"},
		{Uint(7), "uint"},
		{Str("x"), "octets"},
		{Bytes([]byte{1, 2}), "octets"},
		{OID(".1.3.6"), "oid"},
		{Value{}, ""},
	}
	for _, c := range cases {
		if got := c.v.Type(); got != c.want {
			t.Errorf("%#v.Type() = %q, want %q", c.v, got, c.want)
		}
	}
}

func TestFakeWalkLimit(t *testing.T) {
	root := ".1.3.6.1.2.1.2.2.1.2"
	f := NewFake(map[string]Value{
		root + ".10":             Str("e"),
		root + ".2":              Str("b"),
		root + ".1":              Str("a"),
		root + ".3":              Str("c"),
		root + ".4":              Str("d"),
		".1.3.6.1.2.1.2.2.1.3.1": Int(6), // outside root
	})
	ctx := context.Background()
	got, truncated, err := f.WalkLimit(ctx, root, 3)
	if err != nil || !truncated || len(got) != 3 {
		t.Fatalf("max=3: got %d pdus, truncated=%v, err=%v", len(got), truncated, err)
	}
	for i, want := range []string{root + ".1", root + ".2", root + ".3"} {
		if got[i].OID != want {
			t.Errorf("pdu %d = %s, want %s", i, got[i].OID, want)
		}
	}
	got, truncated, err = f.WalkLimit(ctx, root, 10)
	if err != nil || truncated || len(got) != 5 {
		t.Fatalf("max=10: got %d pdus, truncated=%v, err=%v", len(got), truncated, err)
	}
	if got[4].OID != root+".10" {
		t.Errorf("last pdu = %s, want %s.10", got[4].OID, root)
	}
}
