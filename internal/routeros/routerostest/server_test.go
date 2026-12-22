package routerostest

import (
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/go-routeros/routeros/v3/proto"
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

// A print with .proplist answers only the listed properties, as a router
// does; Sentences records what was asked, the password hidden.
func TestProplist(t *testing.T) {
	srv, err := Start(Options{Plain: true, User: "u", Password: "rahasia",
		Pools: []map[string]string{{"name": "pool-tamu", "ranges": "10.20.0.10-10.20.0.20", "comment": "tamu"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	c, err := net.Dial("tcp", srv.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	r, w := proto.NewReader(c), proto.NewWriter(c)
	run := func(words ...string) []*proto.Sentence {
		t.Helper()
		if err := send(w, words...); err != nil {
			t.Fatal(err)
		}
		var out []*proto.Sentence
		for {
			sen, err := r.ReadSentence()
			if err != nil {
				t.Fatal(err)
			}
			if out = append(out, sen); sen.Word != "!re" {
				return out
			}
		}
	}
	run("/login", "=name=u", "=password=rahasia")
	if got := run("/ip/pool/print", "=.proplist=name,ranges"); len(got) != 2 || len(got[0].Map) != 2 || got[0].Map["name"] != "pool-tamu" || got[0].Map["ranges"] == "" {
		t.Fatalf("with proplist: %+v", got[0])
	}
	if got := run("/ip/pool/print"); len(got[0].Map) != 3 {
		t.Fatalf("without proplist: %+v", got[0])
	}
	want := [][]string{{"/login", "=name=u", "=password=…"}, {"/ip/pool/print", "=.proplist=name,ranges"}, {"/ip/pool/print"}}
	if got := srv.Sentences(); !slices.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Fatalf("sentences = %q, want %q", got, want)
	}
}
