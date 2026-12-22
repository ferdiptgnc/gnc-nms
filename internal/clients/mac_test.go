package clients

import "testing"

func TestNormalizeMAC(t *testing.T) {
	for _, in := range []string{"3C:22:FB:1A:2B:3C", "3c-22-fb-1a-2b-3c", "3c22.fb1a.2b3c", "3C22FB1A2B3C"} {
		if got, ok := NormalizeMAC(in); !ok || got != "3c:22:fb:1a:2b:3c" {
			t.Errorf("NormalizeMAC(%q) = %q, %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "00:11:22:33:44:55:66:77", "zz:22:fb:1a:2b:3c"} {
		if got, ok := NormalizeMAC(in); ok || got != "" {
			t.Errorf("NormalizeMAC(%q) = %q, %v, want \"\", false", in, got, ok)
		}
	}
}
