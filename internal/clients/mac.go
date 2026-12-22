package clients

import (
	"encoding/hex"
	"net"
	"strings"
)

// NormalizeMAC returns a MAC-48 address as lowercase colon pairs. Colons,
// dashes and dots in the input are ignored.
func NormalizeMAC(s string) (string, bool) {
	s = strings.NewReplacer(":", "", "-", "", ".", "").Replace(s)
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != 6 {
		return "", false
	}
	return net.HardwareAddr(b).String(), true
}
