package poller

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gncnms/internal/metrics"
	"gncnms/internal/secret"
	"gncnms/internal/snmpx"
	"gncnms/internal/status"
	"gncnms/internal/store"
	"gncnms/internal/testutil"
)

type fakePing struct {
	rtt, loss float64
	err       error
}

func (f fakePing) Ping(context.Context, string, int) (float64, float64, error) {
	return f.rtt, f.loss, f.err
}

func ciscoAgent() *snmpx.Fake {
	return snmpx.NewFake(map[string]snmpx.Value{
		".1.3.6.1.2.1.1.1.0":               snmpx.Str("Cisco IOS XE Software, Version 17.03.04"),
		".1.3.6.1.2.1.1.2.0":               snmpx.OID(".1.3.6.1.4.1.9.1.1745"),
		".1.3.6.1.2.1.1.3.0":               snmpx.Uint(123400),
		".1.3.6.1.2.1.1.5.0":               snmpx.Str("core-sw-01"),
		".1.3.6.1.2.1.1.6.0":               snmpx.Str("DC Jakarta"),
		".1.3.6.1.2.1.2.2.1.2.3":           snmpx.Str("Gi1/0/3"),
		".1.3.6.1.2.1.2.2.1.5.3":           snmpx.Uint(1000000000),
		".1.3.6.1.2.1.2.2.1.7.3":           snmpx.Int(1),
		".1.3.6.1.2.1.2.2.1.8.3":           snmpx.Int(1),
		".1.3.6.1.2.1.2.2.1.13.3":          snmpx.Uint(7),
		".1.3.6.1.2.1.2.2.1.19.3":          snmpx.Uint(9),
		".1.3.6.1.2.1.31.1.1.1.6.3":        snmpx.Uint(1_000_000),
		".1.3.6.1.2.1.31.1.1.1.10.3":       snmpx.Uint(2_000_000),
		".1.3.6.1.4.1.9.9.109.1.1.1.1.8.1": snmpx.Uint(23),
	})
}

func fakeDial(c snmpx.Client) DialFunc {
	return func(string, snmpx.Auth, time.Duration) (snmpx.Client, error) { return c, nil }
}

func TestPollDeviceFake(t *testing.T) {
	d := store.Device{ID: 5, TenantID: 2, IP: "10.0.0.1", SNMPPort: 161}
	auth := &snmpx.Auth{Version: "2c", Community: "public"}
	r := PollDevice(context.Background(), d, auth, fakeDial(ciscoAgent()), fakePing{rtt: 1.5})
	if !r.ICMPOK || !r.SNMPOK || r.Identity.Vendor != "cisco" || r.Identity.OS != "iosxe" || r.Sys.Name != "core-sw-01" {
		t.Fatalf("result %+v", r)
	}
	if len(r.Ifaces) != 1 || !r.Ifaces[0].HC || len(r.Readings) != 1 {
		t.Fatalf("ifaces/readings %+v %+v", r.Ifaces, r.Readings)
	}
	var sawIf, sawRTT bool
	discards := map[string]float64{}
	for _, s := range Samples(r) {
		if s.Labels["tenant"] != "2" || s.Labels["device"] != "5" {
			t.Fatalf("sample without tenant/device: %+v", s)
		}
		if s.Name == "gnc_if_in_octets_total" && s.Labels["ifindex"] == "3" && s.Value == 1_000_000 {
			sawIf = true
		}
		if (s.Name == "gnc_if_in_discards_total" || s.Name == "gnc_if_out_discards_total") && s.Labels["ifindex"] == "3" {
			discards[s.Name] = s.Value
		}
		if s.Name == "gnc_icmp_rtt_ms" && s.Value == 1.5 {
			sawRTT = true
		}
	}
	if !sawIf || !sawRTT {
		t.Fatal("expected interface and rtt samples")
	}
	if discards["gnc_if_in_discards_total"] != 7 || discards["gnc_if_out_discards_total"] != 9 {
		t.Fatalf("discard samples: %v", discards)
	}
}

func TestPollDevicePingOnly(t *testing.T) {
	d := store.Device{ID: 1, TenantID: 1, IP: "10.0.0.9"}
	r := PollDevice(context.Background(), d, nil, nil, fakePing{err: errors.New("timeout")})
	if r.ICMPOK || r.SNMPOK || r.Err == "" {
		t.Fatalf("result %+v", r)
	}
}

type memWriter struct {
	mu sync.Mutex
	n  int
}

func (w *memWriter) Write(_ context.Context, s []metrics.Sample) error {
	w.mu.Lock()
	w.n += len(s)
	w.mu.Unlock()
	return nil
}

func newStore(t *testing.T) *store.Store {
	box, _ := secret.New(make([]byte, 32))
	return store.New(testutil.NewDB(t), box)
}

func TestSchedulerConcurrency(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	ten, _ := st.Tenants.Create(ctx, store.Tenant{Name: "T", Slug: "t"})
	for i := 0; i < 100; i++ {
		ip := fmt.Sprintf("10.1.%d.%d", i/250, i%250+1)
		if _, err := st.Devices.Create(ctx, store.Scope{All: true}, store.Device{TenantID: ten.ID, IP: ip}, store.WriteOpts{}); err != nil {
			t.Fatal(err)
		}
	}
	var polled atomic.Int64
	s := NewScheduler(Deps{Store: st, Writer: &memWriter{}, Poll: func(ctx context.Context, d store.Device, a *snmpx.Auth) Result {
		time.Sleep(50 * time.Millisecond)
		polled.Add(1)
		return Result{DeviceID: d.ID, TenantID: d.TenantID, At: time.Now(), ICMPOK: true}
	}}, time.Minute, 20)
	start := time.Now()
	s.RunCycle(ctx)
	if el := time.Since(start); el > 2*time.Second || polled.Load() != 100 {
		t.Fatalf("cycle took %v, polled %d", el, polled.Load())
	}
}

func TestSchedulerPersists(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	ten, _ := st.Tenants.Create(ctx, store.Tenant{Name: "T", Slug: "t"})
	cred, _ := st.Credentials.Create(ctx, store.Scope{All: true}, store.Credential{TenantID: ten.ID, Name: "c", Auth: snmpx.Auth{Version: "2c", Community: "public"}})
	d, _ := st.Devices.Create(ctx, store.Scope{All: true}, store.Device{TenantID: ten.ID, IP: "10.0.0.1", SNMPCredentialID: &cred.ID}, store.WriteOpts{})
	w := &memWriter{}
	var got []Outcome
	s := NewScheduler(Deps{Store: st, Writer: w, Dial: fakeDial(ciscoAgent()), Ping: fakePing{rtt: 2}}, time.Minute, 4)
	s.OnResult = func(o Outcome) { got = append(got, o) }
	s.RunCycle(ctx)

	dev, _ := st.Devices.Get(ctx, store.Scope{All: true}, d.ID)
	if dev.Status != status.Up || dev.Vendor != "cisco" || dev.SysName != "core-sw-01" || dev.LastPolledAt == nil || dev.Location != "DC Jakarta" {
		t.Fatalf("device not persisted: %+v", dev)
	}
	ports, _ := st.Ports.ListByDevice(ctx, store.Scope{All: true}, d.ID)
	sensors, _ := st.Sensors.ListByDevice(ctx, store.Scope{All: true}, d.ID)
	if len(ports) != 1 || ports[0].Name != "Gi1/0/3" || len(sensors) != 1 || sensors[0].Value != 23 {
		t.Fatalf("ports %+v sensors %+v", ports, sensors)
	}
	if w.n == 0 || len(got) != 1 || got[0].State.Status != status.Up {
		t.Fatalf("samples %d outcomes %+v", w.n, got)
	}
}
