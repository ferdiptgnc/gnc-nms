//go:build integration

package pollerpack

import (
	"context"
	"strings"
	"testing"
	"time"

	"gncnms/internal/custompoll"
	"gncnms/internal/snmpx"
	"gncnms/internal/store"
	"gncnms/internal/testutil"
)

// community picks the simulated device by the entry key's vendor prefix
// (scopes can be tag-only, like mikrotik.simple_queues).
func community(e Entry) string {
	prefix, _, _ := strings.Cut(e.Key, ".")
	if prefix == "standard" {
		return "cisco" // standard MIBs: the simulated Cisco answers them
	}
	return prefix // mikrotik, fortigate, cisco, ruijie, aruba: the snmprec file names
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
		if e.Key == "ruijie.optical" {
			// Port 26 has no DDM (RX/TX -10000, temperature 0): no readings,
			// so "Sinyal SFP lemah" cannot fire for it. Port 25 has DDM.
			saw25, saw26 := false, false
			for _, r := range res.Rows {
				switch r.Index {
				case "26":
					saw26 = true
					if r.Values["rx_dbm"] != nil || r.Values["tx_dbm"] != nil || r.Values["temperature"] != nil {
						t.Errorf("ruijie.optical port 26 (no DDM) values = %v", r.Values)
					}
				case "25":
					saw25 = true
					rx, ok := r.Values["rx_dbm"].(float64)
					if !ok || rx < -7 || rx > -5 {
						t.Errorf("ruijie.optical port 25 rx_dbm = %v, want -7..-5", r.Values["rx_dbm"])
					}
				}
			}
			if !saw25 || !saw26 {
				t.Errorf("ruijie.optical rows: saw port 25 = %v, port 26 = %v", saw25, saw26)
			}
		}
	}
}
