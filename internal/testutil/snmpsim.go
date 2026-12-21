//go:build integration

package testutil

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"

	"gncnms/internal/snmpx"
)

// StartSnmpsim runs snmpsim on 127.0.0.1:port with testdata/snmprec (the
// community is the file name, e.g. "mikrotik") and returns the address once
// it answers. It skips the test when snmpsim is not installed in .dev/venv.
// Packages run in parallel, so each picks its own port.
func StartSnmpsim(t testing.TB, port int) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(file), "..", "..")
	bin := filepath.Join(root, ".dev", "venv", "bin", "snmpsim-command-responder")
	if _, err := os.Stat(bin); err != nil {
		t.Skip("snmpsim not installed (.dev/venv): run scripts/dev-stack.sh")
	}
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	// snmpsim refuses to run as root and drops to nobody, which must be able
	// to write its cache.
	cache, err := os.MkdirTemp("", "gnc-snmpsim-")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(cache, 0o777)
	t.Cleanup(func() { _ = os.RemoveAll(cache) })
	args := []string{
		"--data-dir=" + filepath.Join(root, "testdata", "snmprec"),
		"--agent-udpv4-endpoint=" + addr,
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
	deadline := time.Now().Add(20 * time.Second)
	for {
		c, err := snmpx.Dial(addr, auth, 2*time.Second)
		if err == nil {
			_, err = c.Get(context.Background(), ".1.3.6.1.2.1.1.5.0")
			c.Close()
			if err == nil {
				return addr
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("snmpsim did not become ready: %v", err)
		}
		time.Sleep(300 * time.Millisecond)
	}
}
