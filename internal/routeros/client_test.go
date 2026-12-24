package routeros_test

import (
	"bufio"
	"errors"
	"fmt"
	"maps"
	"net"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-routeros/routeros/v3/proto"

	"gncnms/internal/routeros"
	"gncnms/internal/routeros/routerostest"
)

const (
	testUser     = "gnc-nms"
	testPassword = "rahasia-123"
)

func startFake(t *testing.T, opts routerostest.Options) *routerostest.Server {
	t.Helper()
	opts.User, opts.Password = testUser, testPassword
	srv, err := routerostest.Start(opts)
	if err != nil {
		t.Fatalf("start fake router: %v", err)
	}
	t.Cleanup(func() { srv.Close() })
	return srv
}

func configFor(srv *routerostest.Server) routeros.Config {
	return routeros.Config{Addr: srv.Addr(), User: testUser, Password: testPassword, Timeout: 5 * time.Second}
}

func mustDial(t *testing.T, cfg routeros.Config) (*routeros.Conn, string) {
	t.Helper()
	conn, fp, err := routeros.Dial(t.Context(), cfg)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn, fp
}

// silentListener accepts TCP connections and holds them open; serve, when
// not nil, runs on each accepted connection.
func silentListener(t *testing.T, serve func(net.Conn)) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var held []net.Conn
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			held = append(held, c)
			mu.Unlock()
			if serve != nil {
				go serve(c)
			}
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range held {
			c.Close()
		}
	})
	return ln.Addr().String()
}

// within fails the test unless fn returns within limit, and returns fn's error.
func within(t *testing.T, limit time.Duration, what string, fn func() error) error {
	t.Helper()
	done := make(chan error, 1)
	start := time.Now()
	go func() { done <- fn() }()
	select {
	case err := <-done:
		if elapsed := time.Since(start); elapsed >= limit {
			t.Fatalf("%s took %v, want under %v", what, elapsed, limit)
		}
		return err
	case <-time.After(limit):
		t.Fatalf("%s did not return within %v", what, limit)
		return nil
	}
}

var lowerHex64 = regexp.MustCompile(`^[0-9a-f]{64}$`)

func TestDialPinsFirstCertificate(t *testing.T) {
	srv := startFake(t, routerostest.Options{})

	_, fp := mustDial(t, configFor(srv))
	if fp != srv.Fingerprint() {
		t.Fatalf("fingerprint = %q, want the router's %q", fp, srv.Fingerprint())
	}
	if !lowerHex64.MatchString(fp) {
		t.Fatalf("fingerprint %q is not 64 lowercase hex characters", fp)
	}

	cfg := configFor(srv)
	cfg.Pin = fp
	if _, again := mustDial(t, cfg); again != fp {
		t.Fatalf("pinned dial fingerprint = %q, want %q", again, fp)
	}
}

func TestDialRejectsChangedCertificate(t *testing.T) {
	srv := startFake(t, routerostest.Options{})
	old := srv.Fingerprint()
	if err := srv.RotateCert(); err != nil {
		t.Fatalf("RotateCert: %v", err)
	}
	if srv.Fingerprint() == old {
		t.Fatal("RotateCert kept the same certificate")
	}
	before := len(srv.Commands())

	cfg := configFor(srv)
	cfg.Pin = old
	conn, fp, err := routeros.Dial(t.Context(), cfg)
	if err == nil {
		conn.Close()
		t.Fatal("Dial succeeded against a changed certificate")
	}
	if !errors.Is(err, routeros.ErrCertChanged) {
		t.Fatalf("err = %v, want ErrCertChanged", err)
	}
	if !strings.Contains(err.Error(), "Sertifikat router berubah") {
		t.Fatalf("err text %q lacks %q", err.Error(), "Sertifikat router berubah")
	}
	if fp != "" {
		t.Fatalf("fingerprint = %q on a rejected dial, want empty", fp)
	}
	if slices.Contains(srv.Commands()[before:], "/login") {
		t.Fatal("the client sent /login (and so the password) to a router with a changed certificate")
	}
}

func TestPlainOnlyWhenChosen(t *testing.T) {
	plain := startFake(t, routerostest.Options{Plain: true})
	if plain.Fingerprint() != "" {
		t.Fatalf("plain router fingerprint = %q, want empty", plain.Fingerprint())
	}
	cfg := configFor(plain)
	if conn, _, err := routeros.Dial(t.Context(), cfg); err == nil {
		conn.Close()
		t.Fatal("Dial without Plain succeeded against a plain router")
	}
	cfg.Plain = true
	if _, fp := mustDial(t, cfg); fp != "" {
		t.Fatalf("plain dial fingerprint = %q, want empty", fp)
	}

	secure := startFake(t, routerostest.Options{})
	if _, fp := mustDial(t, configFor(secure)); fp == "" {
		t.Fatal("TLS dial returned no fingerprint")
	}
}

func TestOnlyFourReadCommands(t *testing.T) {
	typ := reflect.TypeFor[*routeros.Conn]()
	var methods []string
	for i := range typ.NumMethod() {
		methods = append(methods, typ.Method(i).Name)
	}
	if want := []string{"Close", "Leases", "Neighbors", "Pools", "PoolsUsed"}; !slices.Equal(methods, want) {
		t.Fatalf("exported methods of *Conn = %v, want %v", methods, want)
	}

	srv := startFake(t, routerostest.Options{})
	conn, _ := mustDial(t, configFor(srv))
	if _, err := conn.Leases(t.Context()); err != nil {
		t.Fatalf("Leases: %v", err)
	}
	if _, err := conn.Pools(t.Context()); err != nil {
		t.Fatalf("Pools: %v", err)
	}
	if _, err := conn.PoolsUsed(t.Context()); err != nil {
		t.Fatalf("PoolsUsed: %v", err)
	}
	if _, err := conn.Neighbors(t.Context()); err != nil {
		t.Fatalf("Neighbors: %v", err)
	}
	want := []string{"/login", "/ip/dhcp-server/lease/print", "/ip/pool/print", "/ip/pool/used/print", "/ip/neighbor/print"}
	if got := srv.Commands(); !slices.Equal(got, want) {
		t.Fatalf("commands = %q, want %q", got, want)
	}
	// Each asks only for the properties it reads.
	wantWords := [][]string{
		{"/ip/dhcp-server/lease/print", "=.proplist=active-address,address,active-mac-address,mac-address,host-name,comment,status,server,expires-after"},
		{"/ip/pool/print", "=.proplist=name,ranges"},
		{"/ip/pool/used/print", "=.proplist=pool"},
		{"/ip/neighbor/print", "=.proplist=interface,address,mac-address,identity,platform,interface-name,discovered-by"},
	}
	if got := srv.Sentences()[1:]; !slices.EqualFunc(got, wantWords, slices.Equal[[]string]) {
		t.Fatalf("sentences = %q, want %q", got, wantWords)
	}
}

func TestLeaseFieldFallbacks(t *testing.T) {
	srv := startFake(t, routerostest.Options{Leases: []map[string]string{
		{
			"active-address": "10.10.1.23", "address": "10.10.1.200",
			"active-mac-address": "3C:22:FB:1A:2B:3C", "mac-address": "00:00:00:00:00:01",
			"host-name": "laptop-keuangan", "status": "bound", "expires-after": "6h12m", "server": "dhcp1",
		},
		{"address": "10.10.1.88", "mac-address": "5C:CF:7F:00:00:01", "comment": "hp-tamu", "status": "waiting"},
	}})
	conn, _ := mustDial(t, configFor(srv))

	got, err := conn.Leases(t.Context())
	if err != nil {
		t.Fatalf("Leases: %v", err)
	}
	want := []routeros.Lease{
		{IP: "10.10.1.23", MAC: "3C:22:FB:1A:2B:3C", Name: "laptop-keuangan", Status: "bound", Server: "dhcp1", ExpiresAfter: 6*time.Hour + 12*time.Minute},
		{IP: "10.10.1.88", MAC: "5C:CF:7F:00:00:01", Name: "hp-tamu", Status: "waiting"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("leases =\n%+v\nwant\n%+v", got, want)
	}
}

func TestPoolsAndUsed(t *testing.T) {
	var used []map[string]string
	for i := range 10 {
		used = append(used, map[string]string{"pool": "pool-tamu", "address": fmt.Sprintf("10.20.0.%d", 10+i)})
	}
	for i := range 4 {
		used = append(used, map[string]string{"pool": "pool-kantor", "address": fmt.Sprintf("10.30.0.%d", 10+i)})
	}
	srv := startFake(t, routerostest.Options{
		Pools: []map[string]string{{"name": "pool-tamu", "ranges": "10.20.0.10-10.20.0.20"}},
		Used:  used,
	})
	conn, _ := mustDial(t, configFor(srv))

	pools, err := conn.Pools(t.Context())
	if err != nil {
		t.Fatalf("Pools: %v", err)
	}
	if want := []routeros.Pool{{Name: "pool-tamu", Size: 11}}; !slices.Equal(pools, want) {
		t.Fatalf("pools = %+v, want %+v", pools, want)
	}
	counts, err := conn.PoolsUsed(t.Context())
	if err != nil {
		t.Fatalf("PoolsUsed: %v", err)
	}
	if want := map[string]int{"pool-tamu": 10, "pool-kantor": 4}; !maps.Equal(counts, want) {
		t.Fatalf("used = %v, want %v", counts, want)
	}
}

func TestWrongPasswordIsNotCertError(t *testing.T) {
	srv := startFake(t, routerostest.Options{})
	cfg := configFor(srv)
	cfg.Password = "bukan-sandinya"
	conn, _, err := routeros.Dial(t.Context(), cfg)
	if err == nil {
		conn.Close()
		t.Fatal("Dial succeeded with a wrong password")
	}
	if errors.Is(err, routeros.ErrCertChanged) {
		t.Fatalf("wrong password reported as a certificate change: %v", err)
	}
}

func TestDialHonoursTimeout(t *testing.T) {
	addr := silentListener(t, nil)
	for _, plain := range []bool{false, true} {
		t.Run(fmt.Sprintf("plain=%v", plain), func(t *testing.T) {
			cfg := routeros.Config{Addr: addr, User: testUser, Password: testPassword, Plain: plain, Timeout: 300 * time.Millisecond}
			err := within(t, 2*time.Second, "Dial", func() error {
				conn, _, err := routeros.Dial(t.Context(), cfg)
				if err == nil {
					conn.Close()
				}
				return err
			})
			if err == nil {
				t.Fatal("Dial succeeded against a router that never answers")
			}
		})
	}
}

func TestCommandHonoursTimeout(t *testing.T) {
	// The router accepts the login, then answers the next command only
	// after the client has given up on it.
	late := make(chan struct{})
	addr := silentListener(t, func(c net.Conn) {
		r, w := proto.NewReader(c), proto.NewWriter(c)
		if _, err := r.ReadSentence(); err != nil { // /login
			return
		}
		w.BeginSentence()
		w.WriteWord("!done")
		if w.EndSentence() != nil {
			return
		}
		if _, err := r.ReadSentence(); err != nil {
			return
		}
		<-late
		w.BeginSentence()
		w.WriteWord("!re")
		w.WriteWord("=name=stale")
		w.WriteWord("=ranges=10.0.0.1")
		w.EndSentence()
		w.BeginSentence()
		w.WriteWord("!done")
		w.EndSentence()
	})
	cfg := routeros.Config{Addr: addr, User: testUser, Password: testPassword, Plain: true, Timeout: 300 * time.Millisecond}
	conn, _ := mustDial(t, cfg)

	err := within(t, 2*time.Second, "Leases", func() error {
		_, err := conn.Leases(t.Context())
		return err
	})
	if err == nil {
		t.Fatal("Leases succeeded against a router that never answers")
	}

	// The reply to the abandoned command arrives now; the next command must
	// not mistake it for its own.
	close(late)
	if pools, err := conn.Pools(t.Context()); err == nil {
		t.Fatalf("Pools after a timed-out command = %+v, want an error", pools)
	}
}

// writeSentence sends one sentence the way a router does.
func writeSentence(w proto.Writer, words ...string) error {
	w.BeginSentence()
	for _, word := range words {
		w.WriteWord(word)
	}
	return w.EndSentence()
}

// answerLogin reads /login and accepts it.
func answerLogin(c net.Conn) (proto.Reader, proto.Writer, bool) {
	r, w := proto.NewReader(c), proto.NewWriter(c)
	if _, err := r.ReadSentence(); err != nil {
		return nil, nil, false
	}
	return r, w, writeSentence(w, "!done") == nil
}

const tooLarge = "Balasan router terlalu besar"

// A length prefix of 4 GiB in the reply to /login, before any pin protects
// anything, must be refused before the client allocates it.
func TestDialRefusesHugeWordWithoutAllocating(t *testing.T) {
	addr := silentListener(t, func(c net.Conn) {
		if _, err := proto.NewReader(c).ReadSentence(); err != nil { // /login
			return
		}
		c.Write([]byte{0xF0, 0xFF, 0xFF, 0xFF, 0xFF})
	})
	cfg := routeros.Config{Addr: addr, User: testUser, Password: testPassword, Plain: true, Timeout: 5 * time.Second}
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	err := within(t, 2*time.Second, "Dial", func() error {
		conn, _, err := routeros.Dial(t.Context(), cfg)
		if err == nil {
			conn.Close()
		}
		return err
	})
	runtime.ReadMemStats(&after)
	if err == nil || !strings.Contains(err.Error(), tooLarge) {
		t.Fatalf("err = %v, want %q", err, tooLarge)
	}
	if grew := after.TotalAlloc - before.TotalAlloc; grew >= 16<<20 {
		t.Fatalf("Dial allocated %d MiB for a hostile reply", grew>>20)
	}
}

// One word may hold at most 64 KiB; the connection closes itself after a
// longer one, as after any other I/O error.
func TestWordLimit(t *testing.T) {
	for _, tc := range []struct {
		size int
		ok   bool
	}{{64 << 10, true}, {64<<10 + 1, false}} {
		t.Run(strconv.Itoa(tc.size), func(t *testing.T) {
			addr := silentListener(t, func(c net.Conn) {
				r, w, ok := answerLogin(c)
				if !ok {
					return
				}
				for {
					if _, err := r.ReadSentence(); err != nil {
						return
					}
					name := "=name=" + strings.Repeat("a", tc.size-len("=name="))
					if writeSentence(w, "!re", name, "=ranges=10.0.0.1-10.0.0.2") != nil || writeSentence(w, "!done") != nil {
						return
					}
				}
			})
			cfg := routeros.Config{Addr: addr, User: testUser, Password: testPassword, Plain: true, Timeout: 5 * time.Second}
			conn, _ := mustDial(t, cfg)
			pools, err := conn.Pools(t.Context())
			if tc.ok {
				if err != nil || len(pools) != 1 || len(pools[0].Name) != tc.size-len("=name=") || pools[0].Size != 2 {
					t.Fatalf("Pools = %d pools, %v", len(pools), err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tooLarge) {
				t.Fatalf("err = %v, want %q", err, tooLarge)
			}
			if err := within(t, time.Second, "Pools after a refused reply", func() error {
				_, err := conn.Pools(t.Context())
				return err
			}); err == nil {
				t.Fatal("the connection still runs commands after a refused reply")
			}
		})
	}
}

// One command's reply may hold at most 32 MiB, however it is split into words.
func TestReplyBudget(t *testing.T) {
	addr := silentListener(t, func(c net.Conn) {
		r, w, ok := answerLogin(c)
		if !ok {
			return
		}
		if _, err := r.ReadSentence(); err != nil {
			return
		}
		word := "=host-name=" + strings.Repeat("a", 60000)
		for sent := 0; sent <= 33<<20; sent += len(word) {
			if writeSentence(w, "!re", word) != nil {
				return
			}
		}
		writeSentence(w, "!done")
	})
	cfg := routeros.Config{Addr: addr, User: testUser, Password: testPassword, Plain: true, Timeout: 10 * time.Second}
	conn, _ := mustDial(t, cfg)
	leases, err := conn.Leases(t.Context())
	if err == nil || !strings.Contains(err.Error(), tooLarge) {
		t.Fatalf("Leases = %d leases, %v; want %q", len(leases), err, tooLarge)
	}
}

// The re-review's reproduction over a real connection: 8-byte "!re =a"
// sentences up to 32 MiB. Every word is short, but the library's heap grows
// per sentence; the reply is refused long before it is large.
func TestReplyBudgetCountsSentences(t *testing.T) {
	if routeros.RaceEnabled {
		t.Skip("volume test: too slow under -race (see skipVolumeUnderRace)")
	}
	addr := silentListener(t, func(c net.Conn) {
		if _, _, ok := answerLogin(c); !ok {
			return
		}
		if _, err := proto.NewReader(c).ReadSentence(); err != nil {
			return
		}
		bw := bufio.NewWriterSize(c, 1<<16)
		sentence := []byte{3, '!', 'r', 'e', 2, '=', 'a', 0}
		for sent := 0; sent+len(sentence) <= 32<<20-7; sent += len(sentence) {
			if _, err := bw.Write(sentence); err != nil {
				return
			}
		}
		bw.Write([]byte{5, '!', 'd', 'o', 'n', 'e', 0})
		bw.Flush()
	})
	cfg := routeros.Config{Addr: addr, User: testUser, Password: testPassword, Plain: true, Timeout: 30 * time.Second}
	conn, _ := mustDial(t, cfg)
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	leases, err := conn.Leases(t.Context())
	runtime.GC()
	runtime.ReadMemStats(&after)
	if err == nil || !strings.Contains(err.Error(), tooLarge) {
		t.Fatalf("Leases = %d leases, %v; want %q", len(leases), err, tooLarge)
	}
	allocated := after.TotalAlloc - before.TotalAlloc
	live := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	t.Logf("refused: allocated %.1f MiB, live heap after GC %+.1f MiB", float64(allocated)/(1<<20), float64(live)/(1<<20))
	if allocated >= 128<<20 || live >= 16<<20 {
		t.Fatalf("allocated %d MiB, live %d MiB", allocated>>20, live>>20)
	}
}

// 20 000 leases as the fake router sends them fit one reply.
func TestTwentyThousandLeasesFit(t *testing.T) {
	if routeros.RaceEnabled {
		t.Skip("volume test: too slow under -race (see skipVolumeUnderRace)")
	}
	rows := make([]map[string]string, 20000)
	for i := range rows {
		ip := fmt.Sprintf("10.%d.%d.%d", i>>16&0xff, i>>8&0xff, i&0xff)
		mac := fmt.Sprintf("3C:22:FB:%02X:%02X:%02X", i>>16&0xff, i>>8&0xff, i&0xff)
		rows[i] = map[string]string{"active-address": ip, "active-mac-address": mac, "address": ip, "mac-address": mac,
			"host-name": fmt.Sprintf("laptop-keuangan-%d", i), "comment": fmt.Sprintf("kamar-%d", i),
			"status": "bound", "expires-after": "23h59m59s", "server": "dhcp-kantor",
			"last-seen": "1m", "client-id": "1:3c:22:fb:1a:2b:3c", "radius": "false", "dynamic": "true"}
	}
	srv := startFake(t, routerostest.Options{Leases: rows})
	conn, _ := mustDial(t, configFor(srv))
	leases, err := conn.Leases(t.Context())
	if err != nil || len(leases) != 20000 {
		t.Fatalf("Leases = %d leases, %v", len(leases), err)
	}
	if l := leases[19999]; l.IP != "10.0.78.31" || l.Name != "laptop-keuangan-19999" || l.Status != "bound" || l.ExpiresAfter != 24*time.Hour-time.Second {
		t.Fatalf("last lease = %+v", l)
	}
}

func TestNeighbors(t *testing.T) {
	row := map[string]string{"interface": "ether1", "address": "10.0.0.2", "mac-address": "00:1A:2B:3C:4D:5E",
		"identity": "sw", "platform": "MikroTik", "interface-name": "ether2", "discovered-by": "mndp"}
	extra := maps.Clone(row)
	extra["version"] = "7.16" // not asked for
	srv := startFake(t, routerostest.Options{Neighbors: []map[string]string{extra}})
	conn, _ := mustDial(t, configFor(srv))
	got, err := conn.Neighbors(t.Context())
	if err != nil {
		t.Fatalf("Neighbors: %v", err)
	}
	if len(got) != 1 || !maps.Equal(got[0], row) {
		t.Fatalf("got %v", got)
	}
	want := []string{"/ip/neighbor/print", "=.proplist=interface,address,mac-address,identity,platform,interface-name,discovered-by"}
	if last := srv.Sentences()[len(srv.Sentences())-1]; !slices.Equal(last, want) {
		t.Fatalf("sentence %v", last)
	}
}
