package poller

import (
	"context"
	"testing"

	"gncnms/internal/snmpx"
)

func TestInterfacesFallback32Bit(t *testing.T) {
	c := snmpx.NewFake(map[string]snmpx.Value{
		".1.3.6.1.2.1.2.2.1.2.1":  snmpx.Str("FastEthernet0/1"),
		".1.3.6.1.2.1.2.2.1.3.1":  snmpx.Int(6),
		".1.3.6.1.2.1.2.2.1.5.1":  snmpx.Uint(100000000),
		".1.3.6.1.2.1.2.2.1.6.1":  snmpx.Bytes([]byte{0x00, 0x1a, 0x2b, 0x3c, 0x4d, 0x5e}),
		".1.3.6.1.2.1.2.2.1.7.1":  snmpx.Int(1),
		".1.3.6.1.2.1.2.2.1.8.1":  snmpx.Int(1),
		".1.3.6.1.2.1.2.2.1.10.1": snmpx.Uint(1000),
		".1.3.6.1.2.1.2.2.1.14.1": snmpx.Uint(3),
		".1.3.6.1.2.1.2.2.1.16.1": snmpx.Uint(2000),
	})
	ifs, err := ReadInterfaces(context.Background(), c)
	if err != nil || len(ifs) != 1 {
		t.Fatalf("ifs %+v %v", ifs, err)
	}
	i := ifs[0]
	if i.HC || i.InOctets != 1000 || i.OutOctets != 2000 || i.InErrors != 3 || i.Name != "FastEthernet0/1" ||
		i.SpeedBps != 100000000 || i.MAC != "00:1a:2b:3c:4d:5e" || i.Oper != 1 {
		t.Fatalf("iface %+v", i)
	}
}

func TestInterfacesHC(t *testing.T) {
	c := snmpx.NewFake(map[string]snmpx.Value{
		".1.3.6.1.2.1.2.2.1.2.5":      snmpx.Str("sfp-sfpplus1"),
		".1.3.6.1.2.1.2.2.1.5.5":      snmpx.Uint(4294967295),
		".1.3.6.1.2.1.2.2.1.8.5":      snmpx.Int(2),
		".1.3.6.1.2.1.2.2.1.10.5":     snmpx.Uint(10),
		".1.3.6.1.2.1.31.1.1.1.1.5":   snmpx.Str("sfp1"),
		".1.3.6.1.2.1.31.1.1.1.6.5":   snmpx.Uint(5000000000000),
		".1.3.6.1.2.1.31.1.1.1.10.5":  snmpx.Uint(6000000000000),
		".1.3.6.1.2.1.31.1.1.1.15.5":  snmpx.Uint(10000),
		".1.3.6.1.2.1.31.1.1.1.18.5":  snmpx.Str("Uplink ke ISP"),
	})
	ifs, _ := ReadInterfaces(context.Background(), c)
	i := ifs[0]
	if !i.HC || i.InOctets != 5000000000000 || i.OutOctets != 6000000000000 || i.Name != "sfp1" ||
		i.Alias != "Uplink ke ISP" || i.SpeedBps != 10000000000 || i.Oper != 2 {
		t.Fatalf("iface %+v", i)
	}
}
