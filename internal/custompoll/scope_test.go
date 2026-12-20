package custompoll

import (
	"testing"

	"gncnms/internal/store"
)

func TestMatches(t *testing.T) {
	d := store.Device{ID: 12, TenantID: 7, Vendor: "MikroTik", Model: "CCR2004-16G-2S+", Tags: []string{"hotspot", "core"}}
	cases := []struct {
		name string
		sc   store.PollerScope
		want bool
	}{
		{"empty", store.PollerScope{}, false},
		{"all", store.PollerScope{All: true}, true},
		{"vendor case-insensitive", store.PollerScope{Vendors: []string{"mikrotik"}}, true},
		{"other vendor", store.PollerScope{Vendors: []string{"Cisco"}}, false},
		{"model glob", store.PollerScope{Models: []string{"CCR2004*"}}, true},
		{"model glob miss", store.PollerScope{Models: []string{"RB4011*"}}, false},
		{"tag", store.PollerScope{Tags: []string{"hotspot"}}, true},
		{"tag miss", store.PollerScope{Tags: []string{"edge"}}, false},
		{"device id", store.PollerScope{DeviceIDs: []int64{3, 12}}, true},
		{"device id miss", store.PollerScope{DeviceIDs: []int64{3}}, false},
		{"exclude wins over all", store.PollerScope{All: true, ExcludeTenants: []int64{7}}, false},
		{"exclude wins over device id", store.PollerScope{DeviceIDs: []int64{12}, ExcludeTenants: []int64{7}}, false},
		{"exclude other tenant", store.PollerScope{All: true, ExcludeTenants: []int64{8}}, true},
	}
	for _, c := range cases {
		if got := Matches(c.sc, d); got != c.want {
			t.Errorf("%s: Matches = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestCrossTenant(t *testing.T) {
	if CrossTenant(store.PollerScope{DeviceIDs: []int64{1, 2}}) {
		t.Error("device_ids only must not be cross-tenant")
	}
	if CrossTenant(store.PollerScope{}) {
		t.Error("empty scope must not be cross-tenant")
	}
	for _, sc := range []store.PollerScope{{All: true}, {Vendors: []string{"MikroTik"}}, {Models: []string{"CCR*"}}, {Tags: []string{"x"}}} {
		if !CrossTenant(sc) {
			t.Errorf("%+v must be cross-tenant", sc)
		}
	}
}
