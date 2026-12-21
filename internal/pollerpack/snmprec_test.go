package pollerpack

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gncnms/internal/snmpx"
)

// TestSnmprecSorted guards the simulator data: snmpsim looks records up by
// OID order, so every file must list OIDs in strictly increasing order.
func TestSnmprecSorted(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "testdata", "snmprec", "*.snmprec"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no snmprec files: %v", err)
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		prev := ""
		for n, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
			oid, _, _ := strings.Cut(line, "|")
			if prev != "" && snmpx.CompareOID(prev, oid) >= 0 {
				t.Errorf("%s:%d: %s does not sort after %s", filepath.Base(f), n+1, oid, prev)
			}
			prev = oid
		}
	}
}
