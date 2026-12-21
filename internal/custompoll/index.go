package custompoll

import (
	"net"
	"regexp"
	"strconv"
	"strings"

	"gncnms/internal/store"
)

// maxIndexSub bounds an index range; real table indexes are far shorter.
const maxIndexSub = 128

var indexRangeRe = regexp.MustCompile(`^(\d{1,3})(?:-(\d{1,3}))?$`)

// indexRange parses "7" or "1-6" into 1-based bounds; ok is false unless
// 1 <= a <= b <= maxIndexSub.
func indexRange(s string) (a, b int, ok bool) {
	m := indexRangeRe.FindStringSubmatch(s)
	if m == nil {
		return 0, 0, false
	}
	a, _ = strconv.Atoi(m[1])
	b = a
	if m[2] != "" {
		b, _ = strconv.Atoi(m[2])
	}
	return a, b, a >= 1 && a <= b && b <= maxIndexSub
}

// indexWidth is the number of sub-identifiers a typed index field must span;
// 0 means any width.
func indexWidth(typ string) int {
	switch typ {
	case TypeMAC:
		return 6
	case TypeIP:
		return 4
	case TypeGauge:
		return 1
	}
	return 0
}

// IndexValue reads an index field from a row index such as
// "220.44.110.1.2.3.5". It returns nil when the range falls outside the
// index or a part does not fit the field's type.
func IndexValue(f store.PollerField, index string) any {
	a, b, ok := indexRange(f.Index)
	if !ok || index == "" {
		return nil
	}
	parts := strings.Split(index, ".")
	if b > len(parts) {
		return nil
	}
	sel := parts[a-1 : b]
	nums := make([]uint64, len(sel))
	for i, p := range sel {
		n, err := strconv.ParseUint(p, 10, 32)
		if err != nil {
			return nil
		}
		nums[i] = n
	}
	if w := indexWidth(f.Type); w != 0 && len(nums) != w {
		return nil
	}
	switch f.Type {
	case TypeGauge:
		return float64(nums[0])
	case TypeText:
		return strings.Join(sel, ".")
	case TypeMAC, TypeIP:
		bs := make([]byte, len(nums))
		for i, n := range nums {
			if n > 255 {
				return nil
			}
			bs[i] = byte(n)
		}
		if f.Type == TypeMAC {
			return colonHex(bs)
		}
		return net.IP(bs).String()
	}
	return nil
}
