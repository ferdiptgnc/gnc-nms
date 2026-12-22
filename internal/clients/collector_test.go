package clients

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"math"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"gncnms/internal/metrics"
	"gncnms/internal/routeros"
	"gncnms/internal/secret"
	"gncnms/internal/status"
	"gncnms/internal/store"
	"gncnms/internal/testutil"
)

type fakeRouter struct {
	leases   []routeros.Lease
	pools    []routeros.Pool
	used     map[string]int
	poolsErr error
}

func (f *fakeRouter) Leases(context.Context) ([]routeros.Lease, error) { return f.leases, nil }
func (f *fakeRouter) Pools(context.Context) ([]routeros.Pool, error)   { return f.pools, f.poolsErr }
func (f *fakeRouter) PoolsUsed(context.Context) (map[string]int, error) {
	return f.used, nil
}
func (f *fakeRouter) Close() error { return nil }

type memWriter struct {
	mu      sync.Mutex
	samples []metrics.Sample
	err     error
}

func (w *memWriter) Write(_ context.Context, s []metrics.Sample) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.samples = append(w.samples, s...)
	return w.err
}

var now = time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)

type env struct {
	st     *store.Store
	c      *Collector
	w      *memWriter
	tenant store.Tenant
	cred   store.APICredential
	dev    store.Device

	router *fakeRouter
	fp     string
	err    error
	onDial func()

	mu    sync.Mutex
	dials []routeros.Config
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	box, _ := secret.New(make([]byte, 32))
	e := &env{st: store.New(testutil.NewDB(t), box), w: &memWriter{}, router: &fakeRouter{}}
	var err error
	if e.tenant, err = e.st.Tenants.Create(ctx, store.Tenant{Name: "PT Alpha", Slug: "alpha"}); err != nil {
		t.Fatal(err)
	}
	e.cred = e.credential(t, "api", store.TLSPinned)
	e.dev = e.device(t, "10.0.0.1", &e.cred.ID, status.Up, false)
	e.c = &Collector{Store: e.st, Writer: e.w, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now: func() time.Time { return now },
		Dial: func(_ context.Context, cfg routeros.Config) (Router, string, error) {
			e.mu.Lock()
			e.dials = append(e.dials, cfg)
			e.mu.Unlock()
			if e.onDial != nil {
				e.onDial()
			}
			if e.err != nil {
				return nil, "", e.err
			}
			return e.router, e.fp, nil
		}}
	return e
}

func (e *env) scope() store.Scope { return store.Scope{TenantIDs: []int64{e.tenant.ID}} }

func (e *env) credential(t *testing.T, name, mode string) store.APICredential {
	t.Helper()
	c, err := e.st.APICredentials.Create(context.Background(), e.scope(), store.APICredential{
		TenantID: e.tenant.ID, Name: name, TLSMode: mode, User: "nms-" + name, Password: "rahasia-" + name})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (e *env) device(t *testing.T, ip string, cred *int64, st string, disabled bool) store.Device {
	t.Helper()
	ctx := context.Background()
	d, err := e.st.Devices.Create(ctx, e.scope(), store.Device{TenantID: e.tenant.ID, IP: ip, APICredentialID: cred, Disabled: disabled})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.Devices.SaveStatus(ctx, d.ID, store.StatusUpdate{Status: st, PolledAt: now}); err != nil {
		t.Fatal(err)
	}
	return e.reload(t, d.ID)
}

func (e *env) reload(t *testing.T, id int64) store.Device {
	t.Helper()
	d, err := e.st.Devices.ByID(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func (e *env) collect(t *testing.T) {
	t.Helper()
	if err := e.c.CollectDevice(context.Background(), e.reload(t, e.dev.ID)); err != nil {
		t.Fatal(err)
	}
}

func (e *env) count(t *testing.T, where string) int {
	t.Helper()
	var n int
	if err := e.st.Pool().QueryRow(context.Background(), "SELECT count(*) FROM clients WHERE "+where).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (e *env) sources(t *testing.T) []store.ClientSource {
	t.Helper()
	s, err := e.st.Clients.Sources(context.Background(), e.dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func lease(mac string) routeros.Lease {
	return routeros.Lease{IP: "10.0.0.50", MAC: mac, Status: "bound", Server: "dhcp1"}
}

func TestCollectBoundLeasesOnly(t *testing.T) {
	e := newEnv(t)
	bound := lease("3C:22:FB:1A:2B:3C")
	bound.Name, bound.ExpiresAfter = "laptop-keuangan", 6*time.Hour+12*time.Minute
	waiting := lease("3C:22:FB:1A:2B:3D")
	waiting.Name, waiting.Status = "hp-tamu", "waiting"
	e.router.leases = []routeros.Lease{bound, waiting, lease("")}
	e.collect(t)

	if n := e.count(t, "true"); n != 1 {
		t.Fatalf("%d rows", n)
	}
	var source, mac, name, ip, server string
	var expires time.Time
	if err := e.st.Pool().QueryRow(context.Background(),
		"SELECT source, mac, name, host(ip), detail->>'server', expires_at FROM clients").
		Scan(&source, &mac, &name, &ip, &server, &expires); err != nil {
		t.Fatal(err)
	}
	if source != "dhcp" || mac != "3c:22:fb:1a:2b:3c" || name != "laptop-keuangan" || ip != "10.0.0.50" ||
		server != "dhcp1" || !expires.Equal(now.Add(6*time.Hour+12*time.Minute)) {
		t.Fatalf("row = %s %s %s %s %s %s", source, mac, name, ip, server, expires)
	}
}

// Bytes a router may send that PostgreSQL would refuse must not lose the list.
func TestCollectToleratesBadRouterText(t *testing.T) {
	e := newEnv(t)
	l := lease("3C:22:FB:1A:2B:3C")
	l.Name, l.Server, l.IP = "kamar\xe9\x00", "dhcp\xff", "bukan-ip"
	e.router.leases = []routeros.Lease{l}
	e.collect(t)
	if n := e.count(t, "name='kamar' AND ip IS NULL AND detail->>'server'='dhcp'"); n != 1 {
		t.Fatalf("%d rows", n)
	}
}

func TestCollectUsesCredential(t *testing.T) {
	e := newEnv(t)
	e.collect(t)
	cfg := e.dials[0]
	if cfg.Addr != "10.0.0.1:8729" || cfg.User != "nms-api" || cfg.Password != "rahasia-api" || cfg.Plain || cfg.Timeout != 15*time.Second {
		t.Fatalf("cfg = %+v", cfg)
	}
	plain := e.credential(t, "polos", store.TLSPlain)
	d := e.device(t, "10.0.0.2", &plain.ID, status.Up, false)
	if err := e.c.CollectDevice(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	if cfg := e.dials[1]; cfg.Addr != "10.0.0.2:8728" || !cfg.Plain || cfg.User != "nms-polos" {
		t.Fatalf("cfg = %+v", cfg)
	}
}

func TestCollectPinsFirstCertificate(t *testing.T) {
	e := newEnv(t)
	e.fp = strings.Repeat("a", 64)
	e.collect(t)
	if pin := e.reload(t, e.dev.ID).APICertSHA256; pin != e.fp {
		t.Fatalf("pin = %q", pin)
	}
	e.collect(t)
	if e.dials[0].Pin != "" || e.dials[1].Pin != e.fp {
		t.Fatalf("pins = %q, %q", e.dials[0].Pin, e.dials[1].Pin)
	}
}

func TestCollectFailureKeepsClients(t *testing.T) {
	e := newEnv(t)
	e.router.leases = []routeros.Lease{lease("3C:22:FB:1A:2B:3C")}
	e.collect(t)
	e.err = routeros.ErrCertChanged
	if err := e.c.CollectDevice(context.Background(), e.dev); !errors.Is(err, routeros.ErrCertChanged) {
		t.Fatalf("err = %v", err)
	}
	if n := e.count(t, "connected"); n != 1 {
		t.Fatalf("%d connected rows", n)
	}
	if s := e.sources(t); len(s) != 1 || s[0].Source != "dhcp" || s[0].LastError != "Sertifikat router berubah" {
		t.Fatalf("sources = %+v", s)
	}
}

// routeros reports a cancelled ctx as an i/o timeout: a shutdown must not be
// stored as a failure of the router.
func TestCollectCancelledIsNotAFailure(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	e.onDial, e.err = cancel, errors.New("read tcp: i/o timeout")
	if err := e.c.CollectDevice(ctx, e.dev); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if s := e.sources(t); len(s) != 0 {
		t.Fatalf("sources = %+v", s)
	}
}

func TestCollectPoolSamples(t *testing.T) {
	e := newEnv(t)
	e.router.pools = []routeros.Pool{{Name: "pool-tamu", Size: 11}, {Name: "pool-kantor", Size: 245}, {Name: "pool-kosong"}}
	e.router.used = map[string]int{"pool-tamu": 10, "pool-kantor": 4}
	var got []PoolOutcome
	e.c.OnPools = func(o PoolOutcome) { got = append(got, o) }
	e.collect(t)

	want := []struct {
		name string
		v    float64
	}{{"pool-tamu", 90.909}, {"pool-kantor", 1.633}}
	if len(e.w.samples) != len(want) {
		t.Fatalf("samples = %+v", e.w.samples)
	}
	for i, s := range e.w.samples {
		if s.Name != "gnc_dhcp_pool_used_percent" || !s.TS.Equal(now) || len(s.Labels) != 3 ||
			s.Labels["tenant"] != strconv.FormatInt(e.tenant.ID, 10) || s.Labels["device"] != strconv.FormatInt(e.dev.ID, 10) ||
			s.Labels["pool"] != want[i].name || math.Abs(s.Value-want[i].v) > 0.001 {
			t.Fatalf("sample %d = %+v", i, s)
		}
	}
	if len(got) != 1 || got[0].Device.ID != e.dev.ID || !got[0].At.Equal(now) || len(got[0].Pools) != 2 {
		t.Fatalf("OnPools = %+v", got)
	}
	if p := got[0].Pools[0]; p.Name != "pool-tamu" || p.Used != 10 || p.Size != 11 {
		t.Fatalf("pool = %+v", p)
	}
	if p := got[0].Pools[1]; p.Name != "pool-kantor" || p.Used != 4 || p.Size != 245 {
		t.Fatalf("pool = %+v", p)
	}
}

func TestCollectPoolFailureIsRecorded(t *testing.T) {
	e := newEnv(t)
	e.router.leases = []routeros.Lease{lease("3C:22:FB:1A:2B:3C")}
	e.router.poolsErr = errors.New("routeros: /ip/pool/print: no such command")
	if err := e.c.CollectDevice(context.Background(), e.dev); !errors.Is(err, e.router.poolsErr) {
		t.Fatalf("err = %v", err)
	}
	s := e.sources(t)
	if len(s) != 1 || s[0].LastError != e.router.poolsErr.Error() || s[0].LastOKAt == nil || e.count(t, "connected") != 1 {
		t.Fatalf("sources = %+v", s)
	}
}

// The copy a pass loaded may be old by the time the device is free: pin, IP and
// credential must come from the database.
func TestCollectUsesCurrentDeviceRecord(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	old := e.dev // pin "", 10.0.0.1, credential "api"
	other := e.credential(t, "baru", store.TLSPinned)
	d := old
	d.IP, d.APICredentialID = "10.0.0.9", &other.ID
	if _, err := e.st.Devices.Update(ctx, e.scope(), d); err != nil {
		t.Fatal(err)
	}
	pin := strings.Repeat("b", 64)
	if err := e.st.Devices.SetAPIPin(ctx, old.ID, pin); err != nil {
		t.Fatal(err)
	}
	if err := e.c.CollectDevice(ctx, old); err != nil {
		t.Fatal(err)
	}
	if cfg := e.dials[0]; cfg.Pin != pin || cfg.Addr != "10.0.0.9:8729" || cfg.User != "nms-baru" {
		t.Fatalf("cfg = %+v", cfg)
	}
}

func TestCollectSkipsDeviceNoLongerEligible(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	gone := e.device(t, "10.0.0.2", &e.cred.ID, status.Up, false)
	if err := e.st.Devices.Delete(ctx, e.scope(), gone.ID); err != nil {
		t.Fatal(err)
	}
	down := e.device(t, "10.0.0.3", &e.cred.ID, status.Up, false)
	if err := e.st.Devices.SaveStatus(ctx, down.ID, store.StatusUpdate{Status: status.Down, PolledAt: now}); err != nil {
		t.Fatal(err)
	}
	disabled := e.device(t, "10.0.0.4", &e.cred.ID, status.Up, false)
	d := disabled
	d.Disabled = true
	if _, err := e.st.Devices.Update(ctx, e.scope(), d); err != nil {
		t.Fatal(err)
	}
	for _, old := range []store.Device{gone, down, disabled} {
		if err := e.c.CollectDevice(ctx, old); err != nil {
			t.Fatalf("CollectDevice(%s) = %v", old.IP, err)
		}
	}
	if len(e.dials) != 0 {
		t.Fatalf("dialled: %+v", e.dials)
	}
}

// A metrics store failure is ours, not the router's: it is not recorded on the
// source.
func TestCollectWriteFailureIsNotASourceError(t *testing.T) {
	e := newEnv(t)
	e.router.leases = []routeros.Lease{lease("3C:22:FB:1A:2B:3C")}
	e.router.pools = []routeros.Pool{{Name: "pool-tamu", Size: 11}}
	e.w.err = errors.New("victoriametrics: 503")
	var logged strings.Builder
	e.c.Log = slog.New(slog.NewTextHandler(&logged, nil))
	called := 0
	e.c.OnPools = func(PoolOutcome) { called++ }
	e.collect(t)
	s := e.sources(t)
	if len(s) != 1 || s[0].LastError != "" || s[0].LastOKAt == nil || !s[0].LastOKAt.Equal(now) {
		t.Fatalf("sources = %+v", s)
	}
	if e.count(t, "connected") != 1 || called != 1 {
		t.Fatalf("connected=%d OnPools=%d", e.count(t, "connected"), called)
	}
	if !strings.Contains(logged.String(), "level=WARN") || !strings.Contains(logged.String(), "victoriametrics: 503") {
		t.Fatalf("log = %q", logged.String())
	}
}

func TestCollectorPassEligibility(t *testing.T) {
	e := newEnv(t)
	e.device(t, "10.0.0.2", nil, status.Up, false)
	disabled := e.device(t, "10.0.0.3", &e.cred.ID, status.Up, true)
	down := e.device(t, "10.0.0.4", &e.cred.ID, status.Down, false)
	unreachable := e.device(t, "10.0.0.5", &e.cred.ID, status.Unreachable, false)
	var got map[int64]bool
	e.c.OnPass = func(m map[int64]bool) { got = m }
	e.c.Pass(context.Background())
	if len(e.dials) != 1 || e.dials[0].Addr != "10.0.0.1:8729" {
		t.Fatalf("dials = %+v", e.dials)
	}
	want := map[int64]bool{e.dev.ID: true, down.ID: true, unreachable.ID: true}
	if !maps.Equal(got, want) {
		t.Fatalf("OnPass = %v, want %v", got, want)
	}

	// CollectNow dials only an eligible device, and is silent otherwise.
	for _, id := range []int64{disabled.ID, down.ID, unreachable.ID, 999999} {
		if err := e.c.CollectNow(context.Background(), id); err != nil {
			t.Fatalf("CollectNow(%d) = %v", id, err)
		}
	}
	if len(e.dials) != 1 {
		t.Fatalf("dialled an ineligible device: %+v", e.dials)
	}
	if err := e.c.CollectNow(context.Background(), e.dev.ID); err != nil || len(e.dials) != 2 {
		t.Fatalf("CollectNow = %v, %d dials", err, len(e.dials))
	}
}

func TestCollectorRunPassesAtStartAndStops(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	passed := make(chan struct{}, 1)
	e.c.OnPass = func(map[int64]bool) { passed <- struct{}{} }
	done := make(chan struct{})
	go func() { e.c.Run(ctx); close(done) }()
	for _, ch := range []chan struct{}{passed, done} {
		select {
		case <-ch:
		case <-time.After(10 * time.Second):
			t.Fatal("timed out")
		}
		cancel()
	}
}
