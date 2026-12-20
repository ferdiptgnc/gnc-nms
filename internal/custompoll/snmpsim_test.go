//go:build integration

package custompoll

import (
	"context"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"gncnms/internal/snmpx"
	"gncnms/internal/store"
)

// TestSnmpsimPollers runs the demo pollers against the simulated MikroTik
// (testdata/snmprec/mikrotik.snmprec) over real UDP SNMP.
func TestSnmpsimPollers(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(file), "..", "..")
	bin := filepath.Join(root, ".dev", "venv", "bin", "snmpsim-command-responder")
	if _, err := os.Stat(bin); err != nil {
		t.Skip("snmpsim not installed (.dev/venv): run scripts/dev-stack.sh")
	}
	const port = "1162" // the poller package's test uses 1161; packages run in parallel
	// snmpsim refuses to run as root and drops to nobody, which must be able
	// to write its cache (see internal/poller/snmpsim_test.go).
	cache, err := os.MkdirTemp("", "gnc-snmpsim-")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(cache, 0o777)
	t.Cleanup(func() { _ = os.RemoveAll(cache) })
	args := []string{
		"--data-dir=" + filepath.Join(root, "testdata", "snmprec"),
		"--agent-udpv4-endpoint=127.0.0.1:" + port,
		"--cache-dir=" + cache,
	}
	if os.Geteuid() == 0 {
		args = append(args, "--process-user=nobody", "--process-group=nogroup")
	}
	cmd := exec.Command(bin, args...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })

	auth := snmpx.Auth{Version: "2c", Community: "mikrotik"}
	var c snmpx.Client
	deadline := time.Now().Add(20 * time.Second)
	for {
		c, err = snmpx.Dial(net.JoinHostPort("127.0.0.1", port), auth, 2*time.Second)
		if err == nil {
			if _, err = c.Get(context.Background(), ".1.3.6.1.2.1.1.5.0"); err == nil {
				break
			}
			c.Close()
		}
		if time.Now().After(deadline) {
			t.Fatalf("snmpsim did not become ready: %v", err)
		}
		time.Sleep(300 * time.Millisecond)
	}
	defer c.Close()

	leases := store.Poller{ID: 1, Key: "demo.dhcp_leases", Name: "Lease DHCP", Kind: "scalar",
		Definition: store.PollerDefinition{Graph: []string{"leases"}, Fields: []store.PollerField{
			{Name: "leases", OID: ".1.3.6.1.4.1.14988.1.1.6.1.0", Type: TypeGauge}}}}
	optical := store.Poller{ID: 2, Key: "demo.optical", Name: "Optik SFP", Kind: "table",
		Definition: store.PollerDefinition{Table: ".1.3.6.1.4.1.14988.1.1.19.1.1", Label: "name", Graph: []string{"rx_dbm"},
			Fields: []store.PollerField{
				{Name: "name", OID: ".2", Type: TypeText},
				{Name: "rx", OID: ".10", Type: TypeGauge, Hidden: true},
				{Name: "rx_dbm", Type: TypeGauge, Formula: "rx/1000", Unit: "dBm"},
			}}}
	for _, p := range []*store.Poller{&leases, &optical} {
		Defaults(p)
		if errs := Validate(*p); errs != nil {
			t.Fatalf("%s invalid: %v", p.Key, errs)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res := RunBatch(ctx, c, []store.Poller{leases, optical})
	if res[0].Err != nil || len(res[0].Rows) != 1 || res[0].Rows[0].Values["leases"] != 17.0 {
		t.Fatalf("leases: %+v", res[0])
	}
	opt := res[1]
	if opt.Err != nil || len(opt.Rows) != 2 {
		t.Fatalf("optical: %+v", opt)
	}
	r1, r2 := opt.Rows[0], opt.Rows[1]
	if r1.Index != "1" || r1.Values["name"] != "sfp-sfpplus1" || r2.Values["name"] != "sfp-sfpplus2" {
		t.Fatalf("optical rows %+v", opt.Rows)
	}
	if v, ok := r1.Values["rx_dbm"].(float64); !ok || math.Abs(v-(-7.4)) > 0.25 {
		t.Fatalf("sfp1 rx_dbm = %v", r1.Values["rx_dbm"])
	}
	if v, ok := r2.Values["rx_dbm"].(float64); !ok || math.Abs(v-(-26.5)) > 1e-9 {
		t.Fatalf("sfp2 rx_dbm = %v", r2.Values["rx_dbm"])
	}
	t.Logf("leases %v, sfp1 %v dBm, sfp2 %v dBm", res[0].Rows[0].Values["leases"], r1.Values["rx_dbm"], r2.Values["rx_dbm"])
}
