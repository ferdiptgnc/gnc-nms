//go:build integration

package poller

import (
	"context"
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

// TestSnmpsimVendors polls the five simulated vendors served by snmpsim
// (testdata/snmprec, community = vendor name) over real UDP SNMP.
func TestSnmpsimVendors(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(file), "..", "..")
	bin := filepath.Join(root, ".dev", "venv", "bin", "snmpsim-command-responder")
	if _, err := os.Stat(bin); err != nil {
		t.Skip("snmpsim not installed (.dev/venv): run scripts/dev-stack.sh")
	}
	const port = "1161"
	// snmpsim refuses to run as root; it drops to nobody, which must be able
	// to write its cache, so the cache dir is world-writable and outside any
	// 0700 parent (t.TempDir's parent is 0700).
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

	cases := []struct{ community, vendor, os string }{
		{"cisco", "cisco", "iosxe"},
		{"mikrotik", "mikrotik", "routeros"},
		{"ruijie", "ruijie", "rgos"},
		{"fortigate", "fortinet", "fortios"},
		{"aruba", "aruba", "aruba-instant"},
	}
	ctx := context.Background()
	waitReady(t, port)
	for _, tc := range cases {
		t.Run(tc.community, func(t *testing.T) {
			d := store.Device{ID: 1, TenantID: 1, IP: "127.0.0.1", SNMPPort: 1161}
			auth := &snmpx.Auth{Version: "2c", Community: tc.community}
			r := PollDevice(ctx, d, auth, snmpx.Dial, fakePing{rtt: 1})
			if !r.SNMPOK {
				t.Fatalf("snmp failed: %v", r.Err)
			}
			if r.Identity.Vendor != tc.vendor || r.Identity.OS != tc.os {
				t.Fatalf("detected %s/%s, want %s/%s", r.Identity.Vendor, r.Identity.OS, tc.vendor, tc.os)
			}
			if len(r.Readings) == 0 {
				t.Fatal("no health readings")
			}
			if len(r.Ifaces) != 4 {
				t.Fatalf("got %d interfaces, want 4", len(r.Ifaces))
			}
			if r.Sys.Uptime == 0 {
				t.Fatal("uptime not read")
			}
			t.Logf("%s: %s %s %s, %d readings", tc.community, r.Identity.Model, r.Identity.Version, r.Identity.Serial, len(r.Readings))
		})
	}
}

func waitReady(t *testing.T, port string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		c, err := snmpx.Dial(net.JoinHostPort("127.0.0.1", port), snmpx.Auth{Version: "2c", Community: "cisco"}, time.Second)
		if err == nil {
			_, err = c.Get(context.Background(), ".1.3.6.1.2.1.1.5.0")
			c.Close()
			if err == nil {
				return
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatal("snmpsim did not become ready")
}
