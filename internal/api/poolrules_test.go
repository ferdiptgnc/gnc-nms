package api

import (
	"testing"

	"gncnms/internal/auth"
)

func TestPoolRuleAPI(t *testing.T) {
	e := newEnv(t)
	_, ta := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	_, noc := e.user("noc@gnc.example", auth.RoleNOC, nil, e.tA.ID)
	rule := func(threshold float64) map[string]any {
		return map[string]any{"tenant_id": e.tA.ID, "name": "Pool DHCP", "kind": "dhcp_pool_usage", "severity": "warning",
			"enabled": true, "params": map[string]any{"threshold": threshold}, "scope": map[string]any{}}
	}
	if code, b := e.do(ta, "POST", "/api/v1/rules", rule(90)); code != 201 {
		t.Fatalf("tenant admin: %d %s", code, b)
	}
	if code, b := e.do(noc, "POST", "/api/v1/rules", rule(90)); code != 403 {
		t.Fatalf("noc: %d %s", code, b)
	}
	if code, b := e.do(ta, "POST", "/api/v1/rules", rule(150)); code != 400 {
		t.Fatalf("threshold 150: %d %s", code, b)
	}
}
