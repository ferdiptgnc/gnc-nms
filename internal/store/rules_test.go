package store_test

import (
	"context"
	"errors"
	"testing"

	"gncnms/internal/store"
)

func TestRuleTemplateUnique(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, b := twoTenants(t, s)
	all := store.Scope{All: true}
	rule := func(tid int64) store.Rule {
		return store.Rule{TenantID: tid, Name: "Sinyal SFP lemah", Kind: "poller_value", Severity: "warning", Enabled: true,
			Params:   store.RuleParams{Poller: "mikrotik.optical", Field: "rx_dbm", Op: "<", Threshold: -25},
			Template: "mikrotik.optical.weak"}
	}
	first, err := s.Rules.Create(ctx, all, rule(a.ID))
	if err != nil {
		t.Fatal(err)
	}
	if first.Template != "mikrotik.optical.weak" {
		t.Fatalf("template not stored: %+v", first)
	}
	if _, err := s.Rules.Create(ctx, all, rule(a.ID)); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("second rule from the same template: err=%v, want ErrConflict", err)
	}
	if _, err := s.Rules.Create(ctx, all, rule(b.ID)); err != nil {
		t.Fatalf("same template in another tenant: %v", err)
	}
	// Rules without a template never collide.
	for range 2 {
		plain := rule(a.ID)
		plain.Template = ""
		if _, err := s.Rules.Create(ctx, all, plain); err != nil {
			t.Fatalf("plain rule: %v", err)
		}
	}
	// Update never changes the template.
	up := first
	up.Template, up.Enabled = "", false
	got, err := s.Rules.Update(ctx, all, up)
	if err != nil || got.Template != "mikrotik.optical.weak" || got.Enabled {
		t.Fatalf("update: %+v %v", got, err)
	}
	by, err := s.Rules.ByTemplate(ctx, a.ID)
	if err != nil || len(by) != 1 || by["mikrotik.optical.weak"].ID != first.ID {
		t.Fatalf("by template: %+v %v", by, err)
	}
}
