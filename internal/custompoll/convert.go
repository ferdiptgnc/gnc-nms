package custompoll

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"unicode"

	"gncnms/internal/snmpx"
	"gncnms/internal/store"
)

// Convert turns an SNMP value into the field's type: float64 for gauge,
// counter, timeticks (as seconds) and seconds; string for text, ip, mac and
// enum. It returns nil when the value is missing or cannot be converted.
// An enum value outside the field's map is kept as its raw text.
func Convert(f store.PollerField, v snmpx.Value) any {
	if !v.Exists() {
		return nil
	}
	switch f.Type {
	case TypeGauge, TypeCounter, TypeSeconds:
		if x, ok := v.Float(); ok {
			return x
		}
	case TypeTimeticks:
		if x, ok := v.Float(); ok {
			return x / 100
		}
	case TypeText:
		return v.String()
	case TypeEnum:
		raw := v.String()
		if label, ok := f.Enum[raw]; ok {
			return label
		}
		return raw
	case TypeIP:
		return ipText(v)
	case TypeMAC:
		return macText(v)
	}
	return nil
}

func ipText(v snmpx.Value) any {
	b := v.Raw()
	if v.Type() == "octets" && (len(b) == 4 || len(b) == 16) && !printable(b) {
		return net.IP(b).String()
	}
	s := v.String()
	if ip := net.ParseIP(strings.TrimSpace(s)); ip != nil {
		return ip.String()
	}
	if len(b) == 4 || len(b) == 16 {
		return net.IP(b).String()
	}
	return s
}

func macText(v snmpx.Value) any {
	b := v.Raw()
	if v.Type() != "octets" {
		return v.String()
	}
	if len(b) == 6 && !printable(b) {
		return colonHex(b)
	}
	s := strings.TrimSpace(v.String())
	if hw, err := net.ParseMAC(s); err == nil {
		return hw.String()
	}
	if len(b) == 6 {
		return colonHex(b)
	}
	if printable(b) {
		return s
	}
	return colonHex(b)
}

func colonHex(b []byte) string {
	parts := make([]string, len(b))
	for i, x := range b {
		parts[i] = fmt.Sprintf("%02x", x)
	}
	return strings.Join(parts, ":")
}

// printable reports whether b reads as text (so "10.0.0.1" stays text and
// four raw bytes are treated as an address).
func printable(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	for _, r := range string(b) {
		if r == unicode.ReplacementChar || !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

// floatOf returns a converted value as a formula input.
func floatOf(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case string:
		f, err := strconv.ParseFloat(x, 64)
		return f, err == nil
	}
	return 0, false
}
