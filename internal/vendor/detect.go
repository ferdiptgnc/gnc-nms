package vendor

import (
	"strings"

	"gncnms/internal/snmpx"
)

type rule struct {
	prefix string
	make   func(descr string) Driver
}

var rules = []rule{
	{".1.3.6.1.4.1.14988.1", func(string) Driver { return mikrotik{base{"mikrotik", "routeros"}} }},
	{".1.3.6.1.4.1.4881.1", func(string) Driver { return ruijie{base{"ruijie", "rgos"}} }},
	{".1.3.6.1.4.1.52642.1.1.10.1", func(string) Driver { return ruijie{base{"ruijie", "rgos"}} }},
	{".1.3.6.1.4.1.12356.101.1", func(string) Driver { return fortigate{base{"fortinet", "fortios"}} }},
	{".1.3.6.1.4.1.12356.15", func(string) Driver { return fortigate{base{"fortinet", "fortios"}} }},
	{".1.3.6.1.4.1.14823.1.2", func(string) Driver { return aruba{base{"aruba", "aruba-instant"}} }},
	{".1.3.6.1.4.1.14823", func(string) Driver { return aruba{base{"aruba", "arubaos"}} }},
	{".1.3.6.1.4.1.47196.4.1.1.1", func(string) Driver { return arubaCX{base{"aruba", "arubaos-cx"}} }},
	{".1.3.6.1.4.1.9", func(d string) Driver { return cisco{base{"cisco", ciscoOS(d)}} }},
}

func ciscoOS(descr string) string {
	d := strings.ToUpper(descr)
	switch {
	case strings.Contains(d, "NX-OS"):
		return "nxos"
	case strings.Contains(d, "IOS XE"), strings.Contains(d, "IOS-XE"):
		return "iosxe"
	case strings.Contains(d, "IOS XR"):
		return "iosxr"
	}
	return "ios"
}

// Detect picks the driver whose sysObjectID prefix is the longest match.
// Devices with an unknown sysObjectID fall back to sysDescr hints, then to
// the generic HOST-RESOURCES driver.
func Detect(sysObjectID, sysDescr string) Driver {
	best := -1
	for i, r := range rules {
		if snmpx.HasPrefix(sysObjectID, r.prefix) && (best < 0 || len(r.prefix) > len(rules[best].prefix)) {
			best = i
		}
	}
	if best >= 0 {
		return rules[best].make(sysDescr)
	}
	switch d := strings.ToLower(sysDescr); {
	case strings.HasPrefix(d, "routeros"):
		return mikrotik{base{"mikrotik", "routeros"}}
	case strings.Contains(d, "cisco ios"), strings.Contains(d, "cisco nx-os"):
		return cisco{base{"cisco", ciscoOS(sysDescr)}}
	}
	return generic{base{"generic", "generic"}}
}
