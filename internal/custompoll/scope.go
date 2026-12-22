package custompoll

import (
	"path"
	"slices"
	"strings"

	"gncnms/internal/store"
)

// Matches reports whether a scope assigns a poller to the device. A device
// matches any of vendors, models (glob, case-insensitive), OS, tags or device
// ids, unless its tenant is excluded. An empty scope matches nothing.
func Matches(sc store.PollerScope, d store.Device) bool {
	if slices.Contains(sc.ExcludeTenants, d.TenantID) {
		return false
	}
	if sc.All || slices.Contains(sc.DeviceIDs, d.ID) {
		return true
	}
	for _, v := range sc.Vendors {
		if strings.EqualFold(v, d.Vendor) {
			return true
		}
	}
	model := strings.ToLower(d.Model)
	for _, m := range sc.Models {
		if ok, _ := path.Match(strings.ToLower(m), model); ok && model != "" {
			return true
		}
	}
	for _, o := range sc.OS {
		if d.OS != "" && strings.EqualFold(o, d.OS) {
			return true
		}
	}
	for _, t := range sc.Tags {
		if slices.Contains(d.Tags, t) {
			return true
		}
	}
	return false
}

// CrossTenant reports whether a scope can reach devices of several tenants
// (only platform_admin may set such a scope).
func CrossTenant(sc store.PollerScope) bool {
	return sc.All || len(sc.Vendors) > 0 || len(sc.Models) > 0 || len(sc.OS) > 0 || len(sc.Tags) > 0
}
