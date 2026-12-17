package vendor

import "testing"

func TestDetect(t *testing.T) {
	cases := []struct{ oid, descr, vendor, os string }{
		{".1.3.6.1.4.1.9.1.1745", "Cisco IOS XE Software, Version 17.03.04", "cisco", "iosxe"},
		{".1.3.6.1.4.1.9.12.3.1.3.1084", "Cisco NX-OS(tm) n9000", "cisco", "nxos"},
		{".1.3.6.1.4.1.9.1.1208", "Cisco IOS Software, C2960X Software, Version 15.2(7)E6", "cisco", "ios"},
		{".1.3.6.1.4.1.14988.1", "RouterOS RB4011iGS+", "mikrotik", "routeros"},
		{".1.3.6.1.4.1.4881.1.1.10.1.1", "Ruijie Full Layer 3 Switch(S5750)", "ruijie", "rgos"},
		{".1.3.6.1.4.1.12356.101.1.1", "", "fortinet", "fortios"},
		{".1.3.6.1.4.1.14823.1.1.1", "ArubaOS (MODEL: 7010), Version 8.10.0.6", "aruba", "arubaos"},
		{".1.3.6.1.4.1.14823.1.2.1", "ArubaOS (MODEL: 505), Version 8.10.0.7", "aruba", "aruba-instant"},
		{".1.3.6.1.4.1.47196.4.1.1.1.1", "Aruba JL658A 6300M FL.10.10.1000", "aruba", "arubaos-cx"},
		{".1.3.6.1.4.1.8072.3.2.10", "Linux server 6.1", "generic", "generic"},
		{".1.3.6.1.4.1.149880", "", "generic", "generic"}, // must not match MikroTik 14988 by string prefix
	}
	for _, c := range cases {
		d := Detect(c.oid, c.descr)
		if d.Name() != c.vendor || d.OS() != c.os {
			t.Errorf("%s %q: got %s/%s want %s/%s", c.oid, c.descr, d.Name(), d.OS(), c.vendor, c.os)
		}
	}
}
