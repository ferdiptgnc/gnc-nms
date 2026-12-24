package neighbors

import (
	"testing"

	"gncnms/internal/store"
)

type matchCase struct {
	name string
	n    Neighbor
	self int64
	dev  int64 // 0: no match
	port int64
}

func runMatch(t *testing.T, devices []store.Device, ports []store.Port, cases ...matchCase) {
	t.Helper()
	ix := NewIndex(devices, ports)
	for _, c := range cases {
		dev, port, ok := ix.Match(c.n, c.self)
		if dev != c.dev || port != c.port || ok != (c.dev != 0) {
			t.Errorf("%s: Match = (%d, %d, %v), want (%d, %d, %v)", c.name, dev, port, ok, c.dev, c.port, c.dev != 0)
		}
	}
}

func TestMatchByIP(t *testing.T) {
	runMatch(t, []store.Device{
		{ID: 1, IP: "10.0.0.1"},
		{ID: 2, IP: "10.0.0.2"},
		{ID: 3, IP: "2001:db8::1"},
		{ID: 4, IP: ""},
		{ID: 5, IP: "bogus"},
	}, nil,
		matchCase{name: "unique", n: Neighbor{RemoteMgmtIP: "10.0.0.2"}, self: 1, dev: 2},
		matchCase{name: "spaces", n: Neighbor{RemoteMgmtIP: " 10.0.0.2 "}, self: 1, dev: 2},
		matchCase{name: "ipv6 canonical", n: Neighbor{RemoteMgmtIP: "2001:0DB8:0:0:0:0:0:1"}, self: 1, dev: 3},
		matchCase{name: "v4-mapped", n: Neighbor{RemoteMgmtIP: "::ffff:10.0.0.2"}, self: 1, dev: 2},
		matchCase{name: "empty", n: Neighbor{RemoteMgmtIP: "  "}, self: 1},
		matchCase{name: "unparsable", n: Neighbor{RemoteMgmtIP: "bogus"}, self: 1},
	)
}

func TestAmbiguousIPFallsThrough(t *testing.T) {
	runMatch(t,
		[]store.Device{{ID: 1, IP: "10.0.0.1"}, {ID: 2, IP: "10.0.0.1"}},
		[]store.Port{{ID: 20, DeviceID: 2, MAC: "00:1a:2b:3c:00:01"}},
		matchCase{name: "shared IP, port MAC", n: Neighbor{RemoteMgmtIP: "10.0.0.1", RemoteChassisID: "00:1A:2B:3C:00:01"}, self: 9, dev: 2},
		matchCase{name: "shared IP only", n: Neighbor{RemoteMgmtIP: "10.0.0.1"}, self: 9},
	)
}

func TestMatchByChassisID(t *testing.T) {
	runMatch(t,
		[]store.Device{
			{ID: 1, LLDPChassisID: "00-1A-2B-3C-00-AA"},
			{ID: 2, LLDPChassisID: "core-chassis"},
		},
		nil,
		matchCase{name: "chassis MAC", n: Neighbor{RemoteChassisID: "001a.2b3c.00aa"}, self: 9, dev: 1},
		matchCase{name: "chassis not a MAC", n: Neighbor{RemoteChassisID: "core-chassis"}, self: 9},
		matchCase{name: "empty chassis", n: Neighbor{}, self: 9},
	)
}

// R8: a switch giving every port its base MAC is still one candidate.
func TestSharedMACOnOneDevice(t *testing.T) {
	ports := []store.Port{}
	for i := range int64(24) {
		ports = append(ports, store.Port{ID: 100 + i, DeviceID: 2, Name: "", MAC: "00:1a:2b:3c:00:01"})
	}
	runMatch(t, []store.Device{{ID: 2}}, ports,
		matchCase{name: "device unique, port unknown", n: Neighbor{RemoteChassisID: "00:1a:2b:3c:00:01", RemotePort: "00:1a:2b:3c:00:01"}, self: 9, dev: 2},
	)
}

func TestIgnoresPortsOfUnknownDevices(t *testing.T) {
	runMatch(t, []store.Device{{ID: 1}},
		[]store.Port{{ID: 70, DeviceID: 7, MAC: "00:1a:2b:3c:00:07"}},
		matchCase{name: "port of a device not indexed", n: Neighbor{RemoteChassisID: "00:1a:2b:3c:00:07"}, self: 1},
	)
}

func TestAmbiguousNameSkipped(t *testing.T) {
	runMatch(t, []store.Device{
		{ID: 1, TenantID: 1, Hostname: "core-sw"},
		{ID: 2, TenantID: 2, SysName: "Core-SW.example.net"},
	}, nil,
		matchCase{name: "two core-sw", n: Neighbor{RemoteSysName: "core-sw"}, self: 9},
	)
}

func TestNameNormalised(t *testing.T) {
	runMatch(t, []store.Device{
		{ID: 1, Hostname: "access-1", SysName: "sw-ruijie"},
		{ID: 2, Hostname: "edge-rtr", SysName: "edge-rtr.gnc.local"},
		{ID: 3, Hostname: "  ", SysName: ""},
	}, nil,
		matchCase{name: "sysName", n: Neighbor{RemoteSysName: "SW-RUIJIE.gnc.local"}, self: 9, dev: 1},
		matchCase{name: "hostname", n: Neighbor{RemoteSysName: " Access-1 "}, self: 9, dev: 1},
		matchCase{name: "same sysName and hostname", n: Neighbor{RemoteSysName: "edge-rtr"}, self: 9, dev: 2},
		matchCase{name: "blank", n: Neighbor{RemoteSysName: "  "}, self: 9},
		matchCase{name: "only a domain", n: Neighbor{RemoteSysName: ".gnc.local"}, self: 9},
	)
	if got := NormalizeName("  SW-Ruijie.GNC.local "); got != "sw-ruijie" {
		t.Errorf("NormalizeName = %q", got)
	}
}

func TestPortByMAC(t *testing.T) {
	runMatch(t,
		[]store.Device{{ID: 1, SysName: "a"}, {ID: 2, SysName: "b"}},
		[]store.Port{
			{ID: 10, DeviceID: 1, MAC: "00:1a:2b:3c:00:02"},
			{ID: 20, DeviceID: 2, MAC: "00:1a:2b:3c:00:01"},
			{ID: 21, DeviceID: 2, MAC: "00:1a:2b:3c:00:02"},
		},
		matchCase{name: "matched device only", n: Neighbor{RemoteSysName: "b", RemotePort: "00:1A:2B:3C:00:02"}, self: 9, dev: 2, port: 21},
		matchCase{name: "unknown port", n: Neighbor{RemoteSysName: "b", RemotePort: "00:1a:2b:3c:00:99"}, self: 9, dev: 2},
	)
}

func TestPortOrder(t *testing.T) {
	runMatch(t,
		[]store.Device{{ID: 1, SysName: "b"}},
		[]store.Port{
			{ID: 10, DeviceID: 1, Alias: "Gi0/1", MAC: "00:1a:2b:3c:00:01"},
			{ID: 11, DeviceID: 1, Descr: "Gi0/1"},
			{ID: 12, DeviceID: 1, Name: "ether2", Descr: "x"},
			{ID: 13, DeviceID: 1, Descr: "ether2"},
			{ID: 14, DeviceID: 1, Alias: " Uplink "},
			{ID: 15, DeviceID: 1},
		},
		matchCase{name: "descr before alias", n: Neighbor{RemoteSysName: "b", RemotePort: "Gi0/1"}, self: 9, dev: 1, port: 11},
		matchCase{name: "name before descr", n: Neighbor{RemoteSysName: "b", RemotePort: "ETHER2"}, self: 9, dev: 1, port: 12},
		matchCase{name: "alias, trimmed", n: Neighbor{RemoteSysName: "b", RemotePort: "uplink"}, self: 9, dev: 1, port: 14},
		matchCase{name: "blank port", n: Neighbor{RemoteSysName: "b", RemotePort: "  "}, self: 9, dev: 1},
		matchCase{name: "port descr unused", n: Neighbor{RemoteSysName: "b", RemotePortDescr: "ether2"}, self: 9, dev: 1},
	)
}

// R8: a key held by two ports moves port matching to the next method.
func TestAmbiguousPortKey(t *testing.T) {
	runMatch(t,
		[]store.Device{{ID: 1, SysName: "b"}},
		[]store.Port{
			{ID: 10, DeviceID: 1, Name: "p1"},
			{ID: 11, DeviceID: 1, Name: "p1", Descr: "p1"},
			{ID: 12, DeviceID: 1, Name: "p2"},
			{ID: 13, DeviceID: 1, Name: "p2"},
		},
		matchCase{name: "next method", n: Neighbor{RemoteSysName: "b", RemotePort: "p1"}, self: 9, dev: 1, port: 11},
		matchCase{name: "no unique method", n: Neighbor{RemoteSysName: "b", RemotePort: "p2"}, self: 9, dev: 1},
	)
}

func TestNeverSelf(t *testing.T) {
	runMatch(t,
		[]store.Device{{ID: 1, IP: "10.0.0.1", SysName: "a", LLDPChassisID: "00:1a:2b:3c:00:01"}},
		[]store.Port{{ID: 10, DeviceID: 1, Name: "ether1", MAC: "00:1a:2b:3c:00:01"}},
		matchCase{name: "every key is self", n: Neighbor{
			RemoteMgmtIP: "10.0.0.1", RemoteChassisID: "00:1a:2b:3c:00:01", RemoteSysName: "a", RemotePort: "ether1",
		}, self: 1},
	)
}

// R7: self is removed before deciding whether a key is unique.
func TestSelfDoesNotMakeKeyAmbiguous(t *testing.T) {
	runMatch(t,
		[]store.Device{
			{ID: 1, IP: "10.0.0.1"},
			{ID: 2, IP: "10.0.0.1"},
			{ID: 3, IP: "10.0.0.3"},
			{ID: 4, SysName: "d"},
		},
		nil,
		matchCase{name: "{self, X} is X", n: Neighbor{RemoteMgmtIP: "10.0.0.1"}, self: 1, dev: 2},
		matchCase{name: "{self} moves on", n: Neighbor{RemoteMgmtIP: "10.0.0.3", RemoteSysName: "d"}, self: 3, dev: 4},
	)
}

// R10: an IP used as a name is not cut at its first dot.
func TestIPNameKeptWhole(t *testing.T) {
	if got := NormalizeName(" 10.1.1.1 "); got != "10.1.1.1" {
		t.Errorf("NormalizeName = %q, want 10.1.1.1", got)
	}
	runMatch(t, []store.Device{{ID: 1, Hostname: "10.1.1.1"}}, nil,
		matchCase{name: "another address as sysName", n: Neighbor{RemoteSysName: "10.2.2.2"}, self: 9},
		matchCase{name: "the same address", n: Neighbor{RemoteSysName: "10.1.1.1"}, self: 9, dev: 1},
	)
}

// R10: the all-zero and broadcast MACs identify nothing.
func TestNullMACsIgnored(t *testing.T) {
	runMatch(t,
		[]store.Device{{ID: 2, SysName: "b"}},
		[]store.Port{
			{ID: 20, DeviceID: 2, MAC: "00:00:00:00:00:00"},
			{ID: 21, DeviceID: 2, MAC: "ff:ff:ff:ff:ff:ff"},
		},
		matchCase{name: "all-zero chassis", n: Neighbor{RemoteChassisID: "00:00:00:00:00:00"}, self: 9},
		matchCase{name: "broadcast chassis", n: Neighbor{RemoteChassisID: "FF-FF-FF-FF-FF-FF"}, self: 9},
		matchCase{name: "all-zero port", n: Neighbor{RemoteSysName: "b", RemotePort: "0000.0000.0000"}, self: 9, dev: 2},
		matchCase{name: "broadcast port", n: Neighbor{RemoteSysName: "b", RemotePort: "ff:ff:ff:ff:ff:ff"}, self: 9, dev: 2},
	)
}

// R7a: a name the reporting device shares is ambiguous, unlike an IP or MAC.
func TestNameSharedWithSelfSkipped(t *testing.T) {
	runMatch(t, []store.Device{
		{ID: 1, TenantID: 1, Hostname: "core-sw"},
		{ID: 2, TenantID: 2, Hostname: "core-sw"},
		{ID: 3, TenantID: 1, Hostname: "alone"},
	}, nil,
		matchCase{name: "self and another core-sw", n: Neighbor{RemoteSysName: "core-sw"}, self: 1},
		matchCase{name: "only self", n: Neighbor{RemoteSysName: "alone"}, self: 3},
	)
}
