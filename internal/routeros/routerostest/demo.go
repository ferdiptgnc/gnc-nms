package routerostest

import "strconv"

// Demo returns the DHCP leases, pools, used addresses and neighbours of the
// demo router in the dev stack: an office pool with room to spare and a guest
// pool that is 90.9% used. Its neighbours mirror the cabling of the simulated
// MikroTik (scripts/gen-snmprec.py), as the dev stack gives that device this
// router's API credential.
func Demo() (leases, pools, used, neighbors []map[string]string) {
	bound := func(key, name, ip, mac, expires string) map[string]string {
		return map[string]string{
			key: name, "active-address": ip, "active-mac-address": mac,
			"status": "bound", "expires-after": expires, "server": "dhcp-kantor",
		}
	}
	leases = []map[string]string{
		bound("host-name", "laptop-keuangan", "10.10.1.23", "3C:22:FB:1A:2B:3C", "6h12m"),
		bound("host-name", "printer-lt2", "10.10.1.40", "00:1B:A9:4C:22:10", "23h50m"),
		bound("host-name", "hp-direktur", "10.10.1.51", "9C:E0:63:7A:11:02", "2h05m"),
		bound("comment", "cctv-gerbang", "10.10.1.60", "E0:50:8B:33:44:55", "1d2h"),
		{"host-name": "hp-tamu", "address": "10.20.0.15", "mac-address": "5C:CF:7F:01:02:03", "status": "waiting", "server": "dhcp-tamu"},
	}
	pools = []map[string]string{
		{"name": "pool-kantor", "ranges": "10.10.1.10-10.10.1.254"},
		{"name": "pool-tamu", "ranges": "10.20.0.10-10.20.0.20"},
	}
	for _, l := range leases[:4] {
		used = append(used, map[string]string{"pool": "pool-kantor", "address": l["active-address"]})
	}
	for i := 10; i <= 19; i++ {
		used = append(used, map[string]string{"pool": "pool-tamu", "address": "10.20.0." + strconv.Itoa(i)})
	}
	seen := func(iface, identity, address, mac, remotePort, platform string) map[string]string {
		return map[string]string{
			"interface": iface, "identity": identity, "address": address, "mac-address": mac,
			"interface-name": remotePort, "platform": platform, "discovered-by": "lldp,mndp",
		}
	}
	neighbors = []map[string]string{
		seen("sfp-sfpplus1", "cisco-core-01", "127.0.0.11", "00:1A:2B:01:00:01", "Te1/1/1", "cisco C9300-48P"),
		seen("ether2", "ap-gudang-02", "10.20.0.50", "00:1A:2B:63:00:01", "ether1", "MikroTik"),
	}
	return leases, pools, used, neighbors
}
