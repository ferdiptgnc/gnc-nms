package routerostest

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCertFileKeepsFingerprintAcrossRestarts(t *testing.T) {
	dir := t.TempDir()
	opts := Options{CertFile: filepath.Join(dir, "cert.pem"), KeyFile: filepath.Join(dir, "key.pem")}

	first, err := Start(opts)
	if err != nil {
		t.Fatalf("Start creating the key pair: %v", err)
	}
	fp := first.Fingerprint()
	first.Close()
	if st, err := os.Stat(opts.KeyFile); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("key file: %v, %v; want mode 0600", st, err)
	}

	second, err := Start(opts)
	if err != nil {
		t.Fatalf("Start loading the key pair: %v", err)
	}
	defer second.Close()
	if got := second.Fingerprint(); fp == "" || got != fp {
		t.Fatalf("fingerprint after restart = %q, want %q", got, fp)
	}
}
