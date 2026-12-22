package routeros

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

// ParseDuration reads a RouterOS duration: the unit form "1w2d3h4m5s500ms"
// (v7) or the clock form "[Nw][Nd]HH:MM:SS" (v6). It reports false for
// "never", the empty string and anything else it cannot read.
func ParseDuration(s string) (time.Duration, bool) {
	if s == "" {
		return 0, false
	}
	colon := strings.IndexByte(s, ':')
	if colon < 0 {
		return parseUnits(s)
	}
	start := colon
	for start > 0 && isDigit(s[start-1]) {
		start--
	}
	var total time.Duration
	if start > 0 {
		days, ok := parseUnits(s[:start])
		if !ok {
			return 0, false
		}
		total = days
	}
	clock, ok := parseClock(s[start:])
	if !ok {
		return 0, false
	}
	return total + clock, true
}

// parseUnits reads a sequence of number+unit pairs, units w, d, h, m, s, ms.
func parseUnits(s string) (time.Duration, bool) {
	var total time.Duration
	for s != "" {
		i := 0
		for i < len(s) && isDigit(s[i]) {
			i++
		}
		if i == 0 {
			return 0, false
		}
		n, err := strconv.ParseInt(s[:i], 10, 64)
		if err != nil {
			return 0, false
		}
		s = s[i:]
		var unit time.Duration
		switch {
		case strings.HasPrefix(s, "ms"):
			unit, s = time.Millisecond, s[2:]
		case strings.HasPrefix(s, "w"):
			unit, s = 7*24*time.Hour, s[1:]
		case strings.HasPrefix(s, "d"):
			unit, s = 24*time.Hour, s[1:]
		case strings.HasPrefix(s, "h"):
			unit, s = time.Hour, s[1:]
		case strings.HasPrefix(s, "m"):
			unit, s = time.Minute, s[1:]
		case strings.HasPrefix(s, "s"):
			unit, s = time.Second, s[1:]
		default:
			return 0, false
		}
		total += time.Duration(n) * unit
	}
	return total, true
}

// parseClock reads "HH:MM:SS".
func parseClock(s string) (time.Duration, bool) {
	parts := strings.Split(s, ":")
	if len(parts) != 3 {
		return 0, false
	}
	units := [3]time.Duration{time.Hour, time.Minute, time.Second}
	var total time.Duration
	for i, p := range parts {
		if p == "" || strings.ContainsFunc(p, func(r rune) bool { return r < '0' || r > '9' }) {
			return 0, false
		}
		n, err := strconv.ParseInt(p, 10, 64)
		if err != nil {
			return 0, false
		}
		total += time.Duration(n) * units[i]
	}
	return total, true
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

// PoolSize counts the IPv4 addresses in a RouterOS pool's ranges: a
// comma-separated list of "a-b" (inclusive), "a" and "a/len" items.
func PoolSize(ranges string) (int, error) {
	total := 0
	for item := range strings.SplitSeq(ranges, ",") {
		n, err := rangeSize(strings.TrimSpace(item))
		if err != nil {
			return 0, err
		}
		total += n
	}
	return total, nil
}

func rangeSize(item string) (int, error) {
	if lo, hi, ok := strings.Cut(item, "-"); ok {
		a, err := ipv4(lo)
		if err != nil {
			return 0, err
		}
		b, err := ipv4(hi)
		if err != nil {
			return 0, err
		}
		if b < a {
			return 0, fmt.Errorf("routeros: range %q ends before it starts", item)
		}
		return int(b-a) + 1, nil
	}
	if strings.Contains(item, "/") {
		p, err := netip.ParsePrefix(item)
		if err != nil || !p.Addr().Is4() {
			return 0, fmt.Errorf("routeros: %q is not an IPv4 prefix", item)
		}
		return 1 << (32 - p.Bits()), nil
	}
	if _, err := ipv4(item); err != nil {
		return 0, err
	}
	return 1, nil
}

func ipv4(s string) (uint32, error) {
	a, err := netip.ParseAddr(strings.TrimSpace(s))
	if err != nil || !a.Is4() {
		return 0, fmt.Errorf("routeros: %q is not an IPv4 address", s)
	}
	b := a.As4()
	return binary.BigEndian.Uint32(b[:]), nil
}
