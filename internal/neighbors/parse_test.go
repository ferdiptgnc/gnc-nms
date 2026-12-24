package neighbors

import (
	"reflect"
	"strings"
	"testing"

	"gncnms/internal/snmpx"
)

func pdu(root, suffix string, v snmpx.Value) snmpx.PDU {
	return snmpx.PDU{OID: "." + root + "." + suffix, Value: v}
}

const (
	remRoot  = "1.0.8802.1.1.2.1.4.1.1"
	manRoot  = "1.0.8802.1.1.2.1.4.2.1"
	locRoot  = "1.0.8802.1.1.2.1.3.7.1"
	cdpRoot  = "1.3.6.1.4.1.9.9.23.1.2.1.1"
	mtkRoot  = "1.3.6.1.4.1.14988.1.1.11.1.1"
	coreName = "cisco-core-01"
)

var testMAC = []byte{0x00, 0x1A, 0x2B, 0x3C, 0x4D, 0x5E}

const testMACText = "00:1a:2b:3c:4d:5e"

// remEntry is one lldpRemTable row at index 0.<port>.<rem>.
func remEntry(idx string, chassisType int64, chassis []byte, portType int64, port []byte, desc, name string) []snmpx.PDU {
	return []snmpx.PDU{
		pdu(remRoot, "4."+idx, snmpx.Int(chassisType)),
		pdu(remRoot, "5."+idx, snmpx.Bytes(chassis)),
		pdu(remRoot, "6."+idx, snmpx.Int(portType)),
		pdu(remRoot, "7."+idx, snmpx.Bytes(port)),
		pdu(remRoot, "8."+idx, snmpx.Str(desc)),
		pdu(remRoot, "9."+idx, snmpx.Str(name)),
	}
}

func locEntry(num string, subtype int64, id, desc string) []snmpx.PDU {
	return []snmpx.PDU{
		pdu(locRoot, "2."+num, snmpx.Int(subtype)),
		pdu(locRoot, "3."+num, snmpx.Str(id)),
		pdu(locRoot, "4."+num, snmpx.Str(desc)),
	}
}

func one(t *testing.T, got []Neighbor) Neighbor {
	t.Helper()
	if len(got) != 1 {
		t.Fatalf("got %d neighbours, want 1: %+v", len(got), got)
	}
	return got[0]
}

func TestFormatMAC(t *testing.T) {
	if got := FormatMAC(testMAC); got != testMACText {
		t.Errorf("FormatMAC = %q, want %q", got, testMACText)
	}
	for _, b := range [][]byte{nil, {1, 2, 3}, make([]byte, 7)} {
		if got := FormatMAC(b); got != "" {
			t.Errorf("FormatMAC(%v) = %q, want empty", b, got)
		}
	}
}

func TestParseLLDP(t *testing.T) {
	rem := append(remEntry("0.13.2", 7, []byte("sw-b"), 7, []byte("port-3"), "", "sw-b"),
		remEntry("0.12.1", 4, testMAC, 5, []byte("Gi1/0/1"), "uplink", coreName)...)
	got := ParseLLDP(rem, nil, nil, nil)
	want := []Neighbor{
		{Protocol: "lldp", RemoteChassisID: testMACText, RemoteSysName: coreName, RemotePort: "Gi1/0/1", RemotePortDescr: "uplink",
			LocalPortName: "port 12"},
		{Protocol: "lldp", RemoteChassisID: "sw-b", RemoteSysName: "sw-b", RemotePort: "port-3", LocalPortName: "port 13"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestLLDPIDSubtypes(t *testing.T) {
	v6 := append([]byte{2, 0x20, 0x01, 0x0d, 0xb8}, make([]byte, 11)...)
	v6 = append(v6, 1)
	cases := []struct {
		name                  string
		chassisType, portType int64
		chassis, port         []byte
		wantChassis, wantPort string
	}{
		{"mac port", 4, 3, testMAC, testMAC, testMACText, testMACText},
		{"network IPv4", 5, 4, []byte{1, 10, 0, 0, 9}, []byte{1, 10, 0, 0, 8}, "10.0.0.9", "10.0.0.8"},
		{"network IPv6", 5, 4, v6, v6, "2001:db8::1", "2001:db8::1"},
		{"mac sent as text", 4, 3, []byte("001a.2b3c.4d5e"), []byte("Gi0/1"), "001a.2b3c.4d5e", "Gi0/1"},
		{"control and invalid bytes", 7, 7, []byte("a\x00b\x1b\x00"), []byte{'x', 0xff}, "ab", "x\uFFFD"},
	}
	for _, c := range cases {
		n := one(t, ParseLLDP(remEntry("0.1.1", c.chassisType, c.chassis, c.portType, c.port, "", "x"), nil, nil, nil))
		if n.RemoteChassisID != c.wantChassis || n.RemotePort != c.wantPort {
			t.Errorf("%s: chassis %q port %q, want %q %q", c.name, n.RemoteChassisID, n.RemotePort, c.wantChassis, c.wantPort)
		}
	}
}

func TestLLDPManagementAddress(t *testing.T) {
	v6 := "32.1.13.184.0.0.0.0.0.0.0.0.0.0.0.1"
	cases := []struct {
		name  string
		index []string
		want  string
	}{
		{"with length", []string{"0.12.1.1.4.10.0.0.2"}, "10.0.0.2"},
		{"without length", []string{"0.12.1.1.10.0.0.2"}, "10.0.0.2"},
		{"IPv6 with length", []string{"0.12.1.2.16." + v6}, "2001:db8::1"},
		{"IPv6 without length", []string{"0.12.1.2." + v6}, "2001:db8::1"},
		{"IPv4 preferred", []string{"0.12.1.2.16." + v6, "0.12.1.1.4.10.0.0.2"}, "10.0.0.2"},
		{"IPv4 preferred, IPv4 first", []string{"0.12.1.1.4.10.0.0.2", "0.12.1.2.16." + v6}, "10.0.0.2"},
		{"other family", []string{"0.12.1.6.6.0.26.43.60.77.94"}, ""},
		{"truncated", []string{"0.12.1.1.4.10.0"}, ""},
		{"not an octet", []string{"0.12.1.1.4.10.0.0.999"}, ""},
		{"other entry", []string{"0.12.2.1.4.10.0.0.2"}, ""},
	}
	for _, c := range cases {
		var man []snmpx.PDU
		for _, idx := range c.index {
			man = append(man, pdu(manRoot, "3."+idx, snmpx.Int(2)))
		}
		n := one(t, ParseLLDP(remEntry("0.12.1", 4, testMAC, 5, []byte("Gi1/0/1"), "", coreName), man, nil, nil))
		if n.RemoteMgmtIP != c.want {
			t.Errorf("%s: RemoteMgmtIP = %q, want %q", c.name, n.RemoteMgmtIP, c.want)
		}
	}
}

var lldpPorts = []LocalPort{
	{IfIndex: 2, Name: "ether1", Descr: "ether1"},
	{IfIndex: 3, Name: "ether2", Descr: "ether2", Alias: "to-core"},
	{IfIndex: 7, Name: "ether6", Descr: "GigabitEthernet 0/6"},
	{IfIndex: 9, Descr: "sfp1", Alias: "to-ap"},
}

func TestLLDPLocalPort(t *testing.T) {
	cases := []struct {
		name      string
		num       string
		loc       []snmpx.PDU
		wantIndex int
		wantName  string
	}{
		{"id subtype 5 by ifName", "7", locEntry("7", 5, "ether2", ""), 3, "ether2"},
		{"id subtype 7 by ifDescr", "1", locEntry("1", 7, "sfp1", ""), 9, "sfp1"},
		{"desc by ifDescr", "1", locEntry("1", 3, "x", "GigabitEthernet 0/6"), 7, "ether6"},
		{"desc by ifAlias", "7", locEntry("7", 7, "nope", "to-core"), 3, "ether2"},
		{"other subtype ignores id", "2", locEntry("2", 1, "ether2", ""), 2, "ether1"},
		{"no loc entry", "3", nil, 3, "ether2"},
		{"nothing matches", "55", locEntry("55", 5, "wlan9", "radio"), 0, "wlan9"},
	}
	for _, c := range cases {
		n := one(t, ParseLLDP(remEntry("0."+c.num+".1", 4, testMAC, 5, []byte("p"), "", "x"), nil, c.loc, lldpPorts))
		if n.LocalIfIndex != c.wantIndex || n.LocalPortName != c.wantName {
			t.Errorf("%s: (%d, %q), want (%d, %q)", c.name, n.LocalIfIndex, n.LocalPortName, c.wantIndex, c.wantName)
		}
	}
}

func TestLLDPLocalPortAmbiguousKeyIsSkipped(t *testing.T) {
	ports := []LocalPort{
		{IfIndex: 1, Name: "ge1", Alias: "uplink"},
		{IfIndex: 2, Name: "ge2", Alias: "uplink"},
		{IfIndex: 5, Name: "ge5"},
	}
	n := one(t, ParseLLDP(remEntry("0.5.1", 4, testMAC, 5, []byte("p"), "", "x"), nil, locEntry("5", 1, "", "uplink"), ports))
	if n.LocalIfIndex != 5 {
		t.Errorf("LocalIfIndex = %d, want 5 (from localPortNum)", n.LocalIfIndex)
	}
}

func TestLLDPLocalPortNameIsNeverEmpty(t *testing.T) {
	for name, c := range map[string]struct {
		loc  []snmpx.PDU
		want string
	}{
		"port id":          {locEntry("55", 5, "wlan9", "radio"), "wlan9"},
		"port description": {locEntry("55", 5, "", "radio"), "radio"},
		"port number":      {locEntry("55", 5, " \x00", ""), "port 55"},
		"no local entry":   {nil, "port 55"},
	} {
		n := one(t, ParseLLDP(remEntry("0.55.1", 4, testMAC, 5, []byte("p"), "", "x"), nil, c.loc, lldpPorts))
		if n.LocalPortName != c.want {
			t.Errorf("%s: LocalPortName = %q, want %q", name, n.LocalPortName, c.want)
		}
	}
}

func TestUnknownLocalPortIsNamedByIfIndex(t *testing.T) {
	ports := []LocalPort{{IfIndex: 8}} // a port with no name at all
	for _, i := range []string{"7", "8"} {
		cdp := one(t, ParseCDP(cdpEntry(i+".1", 1, []byte{10, 0, 0, 5}, "d", "p", ""), ports))
		mtk := one(t, ParseMikroTikSNMP([]snmpx.PDU{
			pdu(mtkRoot, "6.1", snmpx.Str("ap")),
			pdu(mtkRoot, "8.1", snmpx.Str(i)),
		}, ports))
		if want := "ifIndex " + i; cdp.LocalPortName != want || mtk.LocalPortName != want {
			t.Errorf("cdp %q, mikrotik %q, want %q", cdp.LocalPortName, mtk.LocalPortName, want)
		}
	}
}

func TestTextIsTrimmedAfterCleaning(t *testing.T) {
	n := one(t, ParseRouterOS([]map[string]string{{"identity": " \x1b core \x07", "platform": "x \x00"}}, nil))
	if n.RemoteSysName != "core" || n.RemotePlatform != "x" {
		t.Errorf("got %q %q", n.RemoteSysName, n.RemotePlatform)
	}
}

func cdpEntry(idx string, addrType int64, addr []byte, device, port, platform string) []snmpx.PDU {
	return []snmpx.PDU{
		pdu(cdpRoot, "3."+idx, snmpx.Int(addrType)),
		pdu(cdpRoot, "4."+idx, snmpx.Bytes(addr)),
		pdu(cdpRoot, "6."+idx, snmpx.Str(device)),
		pdu(cdpRoot, "7."+idx, snmpx.Str(port)),
		pdu(cdpRoot, "8."+idx, snmpx.Str(platform)),
	}
}

func TestParseCDP(t *testing.T) {
	ports := []LocalPort{{IfIndex: 10101, Name: "Gi1/0/1"}}
	cache := cdpEntry("10101.3", 1, []byte{10, 0, 0, 5}, "SW-RUIJIE.gnc.local", "GigabitEthernet 0/1", "Ruijie S2910")
	got := one(t, ParseCDP(cache, ports))
	want := Neighbor{Protocol: "cdp", LocalIfIndex: 10101, LocalPortName: "Gi1/0/1", RemoteSysName: "SW-RUIJIE.gnc.local",
		RemotePort: "GigabitEthernet 0/1", RemoteMgmtIP: "10.0.0.5", RemotePlatform: "Ruijie S2910"}
	if got != want {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}

	other := one(t, ParseCDP(cdpEntry("4.1", 20, []byte{10, 0, 0, 5}, "d", "p", ""), ports))
	if other.RemoteMgmtIP != "" || other.LocalIfIndex != 4 || other.LocalPortName != "ifIndex 4" {
		t.Errorf("non-IP address type, unknown port: %+v", other)
	}
}

func TestParseMikroTikSNMP(t *testing.T) {
	ports := []LocalPort{{IfIndex: 3, Name: "ether2"}}
	for name, ip := range map[string]snmpx.Value{
		"IpAddress": snmpx.Str("10.0.0.7"), // how gosnmp's IpAddress arrives
		"4 bytes":   snmpx.Bytes([]byte{10, 0, 0, 7}),
	} {
		table := []snmpx.PDU{
			pdu(mtkRoot, "2.1", ip),
			pdu(mtkRoot, "3.1", snmpx.Bytes(testMAC)),
			pdu(mtkRoot, "5.1", snmpx.Str("MikroTik")),
			pdu(mtkRoot, "6.1", snmpx.Str("ap-lobby")),
			pdu(mtkRoot, "8.1", snmpx.Int(3)),
		}
		got := one(t, ParseMikroTikSNMP(table, ports))
		want := Neighbor{Protocol: "mndp", LocalIfIndex: 3, LocalPortName: "ether2", RemoteChassisID: testMACText,
			RemoteSysName: "ap-lobby", RemoteMgmtIP: "10.0.0.7", RemotePlatform: "MikroTik"}
		if got != want {
			t.Errorf("%s: got %+v\nwant %+v", name, got, want)
		}
	}
}

func TestParseRouterOS(t *testing.T) {
	ports := []LocalPort{{IfIndex: 1, Name: "ether1"}, {IfIndex: 4, Descr: "ether4"}}
	rows := []map[string]string{
		{"interface": "ether1", "address": "10.0.0.2", "mac-address": "00:1A:2B:3C:4D:5E", "identity": coreName,
			"platform": "cisco", "interface-name": "Gi1/0/1", "discovered-by": "cdp,lldp"},
		{"interface": "ether4,bridge", "address": "fe80::1%ether4,10.0.0.3", "identity": "b", "discovered-by": "mndp"},
		{"interface": "wlan1", "address": "fe80::2%wlan1,2001:db8::2", "identity": "c", "discovered-by": "cdp"},
	}
	got := ParseRouterOS(rows, ports)
	want := []Neighbor{
		{Protocol: "lldp", LocalIfIndex: 1, LocalPortName: "ether1", RemoteChassisID: testMACText, RemoteSysName: coreName,
			RemotePort: "Gi1/0/1", RemoteMgmtIP: "10.0.0.2", RemotePlatform: "cisco"},
		{Protocol: "mndp", LocalIfIndex: 4, LocalPortName: "ether4", RemoteSysName: "b", RemoteMgmtIP: "10.0.0.3"},
		{Protocol: "cdp", LocalPortName: "wlan1", RemoteSysName: "c", RemoteMgmtIP: "fe80::2"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestParseGarbage(t *testing.T) {
	junk := func(root string) []snmpx.PDU {
		out := []snmpx.PDU{
			{OID: "", Value: snmpx.Str("x")},
			{OID: ".1.3.6.1.2.1.1.1.0", Value: snmpx.Str("x")},
			{OID: "." + root, Value: snmpx.Str("x")},
		}
		for _, suffix := range []string{"9", "a.b.c", "6..1", "5.-1.2.3", "3.1", "99.1.2.3", "3.0.1.1.1.4294967296"} {
			for _, v := range []snmpx.Value{{}, snmpx.Int(-1), snmpx.Uint(1 << 63), snmpx.Str(""), snmpx.OID("1.2"), snmpx.Bytes([]byte{1})} {
				out = append(out, pdu(root, suffix, v))
			}
		}
		return out
	}
	// Rows that have a valid index but no usable identity are not neighbours.
	bare := []snmpx.PDU{pdu(remRoot, "4.0.1.1", snmpx.Int(4)), pdu(remRoot, "5.0.1.1", snmpx.Int(7))}
	got := map[string][]Neighbor{
		"lldp":      ParseLLDP(junk(remRoot), junk(manRoot), junk(locRoot), lldpPorts),
		"lldp bare": ParseLLDP(bare, nil, nil, lldpPorts),
		"cdp":       ParseCDP(junk(cdpRoot), lldpPorts),
		"cdp bare":  ParseCDP([]snmpx.PDU{pdu(cdpRoot, "8.1.1", snmpx.Str("x"))}, nil),
		"mikrotik":  ParseMikroTikSNMP(junk(mtkRoot), lldpPorts),
		"routeros":  ParseRouterOS([]map[string]string{nil, {}, {"interface": "ether1", "address": "not-an-ip,,0.0.0.0"}}, lldpPorts),
	}
	for name, n := range got {
		if len(n) != 0 {
			t.Errorf("%s: got %+v, want none", name, n)
		}
	}
}

func TestTextIsStorable(t *testing.T) {
	n := one(t, ParseRouterOS([]map[string]string{{"identity": "a\x00b\nc\xff", "interface": "e\x00"}}, nil))
	if strings.ContainsAny(n.RemoteSysName+n.LocalPortName, "\x00\n") || n.RemoteSysName != "abc\uFFFD" {
		t.Errorf("got %q %q", n.RemoteSysName, n.LocalPortName)
	}
}
