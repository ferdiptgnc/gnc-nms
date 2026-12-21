//go:build integration

package pollerpack

import (
	"context"
	"testing"
	"time"

	"gncnms/internal/custompoll"
	"gncnms/internal/snmpx"
	"gncnms/internal/store"
	"gncnms/internal/testutil"
)

// community picks the simulator data file for an entry's scope.
func community(e Entry) string {
	if len(e.Scope.Vendors) == 0 {
		return "cisco" // standard MIBs: the simulated Cisco answers them
	}
	switch e.Scope.Vendors[0] {
	case "fortinet":
		return "fortigate"
	default:
		return e.Scope.Vendors[0]
	}
}

// TestSnmpsimPacks runs every pack poller against the simulator over real
// UDP SNMP: each must return rows, and every field customers see must have
// a value in at least one row.
func TestSnmpsimPacks(t *testing.T) {
	addr := testutil.StartSnmpsim(t, 1163)
	entries, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		c, err := snmpx.Dial(addr, snmpx.Auth{Version: "2c", Community: community(e)}, 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		res := custompoll.RunBatch(context.Background(), c, []store.Poller{e.Poller()})[0]
		c.Close()
		if res.Err != nil || len(res.Rows) == 0 {
			t.Errorf("%s: err=%v rows=%d", e.Key, res.Err, len(res.Rows))
			continue
		}
		for _, f := range e.Definition.Fields {
			if f.Hidden {
				continue
			}
			found := false
			for _, r := range res.Rows {
				if r.Values[f.Name] != nil {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("%s: field %s has no value in %d rows", e.Key, f.Name, len(res.Rows))
			}
		}
	}
}
