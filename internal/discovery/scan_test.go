package discovery

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"gncnms/internal/secret"
	"gncnms/internal/snmpx"
	"gncnms/internal/store"
	"gncnms/internal/testutil"
	"gncnms/internal/vendor"
)

func TestDiscoveryRejectsLargeCIDR(t *testing.T) {
	for _, bad := range []string{"10.0.0.0/8", "10.0.0.0/19", "abc", "", "10.0.0.300/24", "2001:db8::/64"} {
		if _, err := ParseCIDR(bad); err == nil {
			t.Errorf("ParseCIDR(%q) accepted", bad)
		}
	}
	got, err := ParseCIDR("10.0.0.0/20")
	if err != nil || len(got) != 4094 {
		t.Fatalf("/20: %d addrs, err %v; want 4094", len(got), err)
	}
	if got[0] != netip.MustParseAddr("10.0.0.1") || got[len(got)-1] != netip.MustParseAddr("10.0.15.254") {
		t.Fatalf("/20 range %v..%v", got[0], got[len(got)-1])
	}
	// host bits set are tolerated (masked), single IPs and /31 keep every address
	if got, _ := ParseCIDR("192.168.1.77/24"); len(got) != 254 {
		t.Fatalf("masked /24: %d", len(got))
	}
	if got, _ := ParseCIDR("192.168.1.9"); len(got) != 1 || got[0] != netip.MustParseAddr("192.168.1.9") {
		t.Fatalf("single ip: %v", got)
	}
	if got, _ := ParseCIDR("10.1.1.0/31"); len(got) != 2 {
		t.Fatalf("/31: %v", got)
	}
}

// probeOnly answers for the given hosts when the community is "right".
func probeOnly(hosts ...string) ProbeFunc {
	return func(_ context.Context, ip netip.Addr, a snmpx.Auth) (vendor.System, error) {
		if a.Community == "right" && slices.Contains(hosts, ip.String()) {
			return vendor.System{Name: "sw-" + ip.String(), Descr: "RouterOS", ObjectID: ".1.3.6.1.4.1.14988.1"}, nil
		}
		return vendor.System{}, errors.New("timeout")
	}
}

func TestDiscoveryFindsResponders(t *testing.T) {
	creds := []snmpx.Auth{{Version: "2c", Community: "wrong"}, {Version: "2c", Community: "right"}}
	var mu sync.Mutex
	var found []Found
	n, err := Run(context.Background(), store.DiscoveryJob{CIDR: "192.168.1.0/28"}, creds,
		probeOnly("192.168.1.5", "192.168.1.9"), func(f Found) {
			mu.Lock()
			found = append(found, f)
			mu.Unlock()
		})
	if err != nil || n != 2 || len(found) != 2 {
		t.Fatalf("n=%d found=%v err=%v", n, found, err)
	}
	slices.SortFunc(found, func(a, b Found) int { return a.IP.Compare(b.IP) })
	if found[0].IP.String() != "192.168.1.5" || found[1].IP.String() != "192.168.1.9" {
		t.Fatalf("found %v", found)
	}
	if found[0].CredentialIndex != 1 || found[0].SysName != "sw-192.168.1.5" || found[0].SysObjectID == "" {
		t.Fatalf("found[0] = %+v", found[0])
	}
}

func TestDiscoveryConcurrencyBounded(t *testing.T) {
	var cur, peak atomic.Int64
	probe := func(ctx context.Context, ip netip.Addr, a snmpx.Auth) (vendor.System, error) {
		c := cur.Add(1)
		for {
			p := peak.Load()
			if c <= p || peak.CompareAndSwap(p, c) {
				break
			}
		}
		defer cur.Add(-1)
		return vendor.System{}, errors.New("timeout")
	}
	if _, err := Run(context.Background(), store.DiscoveryJob{CIDR: "10.0.0.0/22"}, []snmpx.Auth{{Community: "x"}}, probe, func(Found) {}); err != nil {
		t.Fatal(err)
	}
	if peak.Load() > Concurrency {
		t.Fatalf("peak concurrency %d > %d", peak.Load(), Concurrency)
	}
}

func TestDiscoveryDedup(t *testing.T) {
	ctx := context.Background()
	box, _ := secret.New(make([]byte, 32))
	st := store.New(testutil.NewDB(t), box)
	ten, err := st.Tenants.Create(ctx, store.Tenant{Name: "PT Alpha", Slug: "alpha"})
	if err != nil {
		t.Fatal(err)
	}
	sc := store.Scope{TenantIDs: []int64{ten.ID}}
	cred, err := st.Credentials.Create(ctx, sc, store.Credential{TenantID: ten.ID, Name: "default", Auth: snmpx.Auth{Version: "2c", Community: "right"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Devices.Create(ctx, sc, store.Device{TenantID: ten.ID, Hostname: "existing", IP: "10.9.0.5"}, store.WriteOpts{}); err != nil {
		t.Fatal(err)
	}
	job, err := st.Discovery.Create(ctx, sc, store.DiscoveryJob{TenantID: ten.ID, CIDR: "10.9.0.0/29", CredentialIDs: []int64{cred.ID}})
	if err != nil {
		t.Fatal(err)
	}
	r := &Runner{Store: st, Probe: probeOnly("10.9.0.5", "10.9.0.6")}
	for i := 0; i < 2; i++ { // running twice must not duplicate anything
		if err := r.Execute(ctx, job); err != nil {
			t.Fatal(err)
		}
	}
	devs, err := st.Devices.List(ctx, sc, store.DeviceFilter{})
	if err != nil || len(devs) != 2 {
		t.Fatalf("devices %d err %v; want 2", len(devs), err)
	}
	var added store.Device
	for _, d := range devs {
		if d.IP == "10.9.0.6" {
			added = d
		}
	}
	if added.SysName != "sw-10.9.0.6" || added.Hostname != "sw-10.9.0.6" || added.SNMPCredentialID == nil || *added.SNMPCredentialID != cred.ID {
		t.Fatalf("added device %+v", added)
	}
	got, err := st.Discovery.Get(ctx, sc, job.ID)
	if err != nil || got.Status != "done" || got.Found != 2 || got.Created != 0 || got.FinishedAt == nil {
		t.Fatalf("job after second run %+v err %v", got, err)
	}
}

func TestDiscoveryJobCredentialsMustShareTenant(t *testing.T) {
	ctx := context.Background()
	box, _ := secret.New(make([]byte, 32))
	st := store.New(testutil.NewDB(t), box)
	a, _ := st.Tenants.Create(ctx, store.Tenant{Name: "A", Slug: "a"})
	b, _ := st.Tenants.Create(ctx, store.Tenant{Name: "B", Slug: "b"})
	credB, err := st.Credentials.Create(ctx, store.Scope{All: true}, store.Credential{TenantID: b.ID, Name: "b", Auth: snmpx.Auth{Version: "2c", Community: "x"}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.Discovery.Create(ctx, store.Scope{All: true}, store.DiscoveryJob{TenantID: a.ID, CIDR: "10.0.0.0/30", CredentialIDs: []int64{credB.ID}})
	if !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("cross-tenant credential accepted: %v", err)
	}
	if _, err := st.Discovery.Create(ctx, store.Scope{TenantIDs: []int64{b.ID}}, store.DiscoveryJob{TenantID: a.ID, CIDR: "10.0.0.0/30"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("out-of-scope create: %v", err)
	}
}
