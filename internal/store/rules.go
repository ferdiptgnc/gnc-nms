package store

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// RuleParams tunes a rule. Threshold units depend on the kind (%, °C, ms,
// errors/min); ForSeconds is how long the condition must hold before firing.
type RuleParams struct {
	Threshold  float64 `json:"threshold"`
	ForSeconds int     `json:"for_seconds"`
	Ports      []int   `json:"ports,omitempty"` // optional ifIndex filter for port rules
	// poller_value: the poller key, the field, the comparison and, for text
	// (enum) comparisons with == or !=, the value compared instead of
	// Threshold.
	Poller string `json:"poller,omitempty"`
	Field  string `json:"field,omitempty"`
	Op     string `json:"op,omitempty"`
	Value  string `json:"value,omitempty"`
}

// RuleScope limits a rule to devices; empty means every device of the tenant.
type RuleScope struct {
	DeviceIDs []int64  `json:"device_ids,omitempty"`
	Tags      []string `json:"tags,omitempty"`
}

// Rule is an alert rule.
type Rule struct {
	ID        int64      `json:"id" db:"id"`
	TenantID  int64      `json:"tenant_id" db:"tenant_id"`
	Name      string     `json:"name" db:"name"`
	Kind      string     `json:"kind" db:"kind"`
	Params    RuleParams `json:"params" db:"params"`
	Severity  string     `json:"severity" db:"severity"`
	Scope     RuleScope  `json:"scope" db:"scope"`
	Enabled   bool       `json:"enabled" db:"enabled"`
	CreatedAt time.Time  `json:"created_at" db:"created_at"`
}

// Rules is the alert rule repository.
type Rules struct{ pool *pgxpool.Pool }

const ruleCols = "id, tenant_id, name, kind, params, severity, scope, enabled, created_at"

func validSeverity(s string) bool { return s == "info" || s == "warning" || s == "critical" }

// Create inserts a rule in a tenant inside the scope. Kind validation is the
// alerting package's job; the store checks name and severity.
func (r *Rules) Create(ctx context.Context, sc Scope, ru Rule) (Rule, error) {
	if !sc.Allows(ru.TenantID) {
		return Rule{}, ErrNotFound
	}
	ru.Name = strings.TrimSpace(ru.Name)
	if ru.Name == "" || ru.Kind == "" || !validSeverity(ru.Severity) {
		return Rule{}, ErrInvalid
	}
	return one[Rule](r.pool.Query(ctx, `INSERT INTO alert_rules(tenant_id, name, kind, params, severity, scope, enabled)
		VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING `+ruleCols,
		ru.TenantID, ru.Name, ru.Kind, ru.Params, ru.Severity, ru.Scope, ru.Enabled))
}

// Get returns a rule inside the scope.
func (r *Rules) Get(ctx context.Context, sc Scope, id int64) (Rule, error) {
	all, ids := sc.args()
	return one[Rule](r.pool.Query(ctx, "SELECT "+ruleCols+" FROM alert_rules WHERE id=$1 AND ($2::bool OR tenant_id = ANY($3))", id, all, ids))
}

// List returns rules inside the scope.
func (r *Rules) List(ctx context.Context, sc Scope) ([]Rule, error) {
	all, ids := sc.args()
	return many[Rule](r.pool.Query(ctx, "SELECT "+ruleCols+" FROM alert_rules WHERE ($1::bool OR tenant_id = ANY($2)) ORDER BY tenant_id, id", all, ids))
}

// Update changes a rule inside the scope (tenant cannot change).
func (r *Rules) Update(ctx context.Context, sc Scope, ru Rule) (Rule, error) {
	cur, err := r.Get(ctx, sc, ru.ID)
	if err != nil {
		return Rule{}, err
	}
	ru.Name = strings.TrimSpace(ru.Name)
	if ru.Name == "" || ru.Kind == "" || !validSeverity(ru.Severity) {
		return Rule{}, ErrInvalid
	}
	return one[Rule](r.pool.Query(ctx, `UPDATE alert_rules SET name=$2, kind=$3, params=$4, severity=$5, scope=$6, enabled=$7
		WHERE id=$1 RETURNING `+ruleCols, cur.ID, ru.Name, ru.Kind, ru.Params, ru.Severity, ru.Scope, ru.Enabled))
}

// Delete removes a rule inside the scope.
func (r *Rules) Delete(ctx context.Context, sc Scope, id int64) error {
	all, ids := sc.args()
	tag, err := r.pool.Exec(ctx, "DELETE FROM alert_rules WHERE id=$1 AND ($2::bool OR tenant_id = ANY($3))", id, all, ids)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// Enabled returns a tenant's enabled rules (alert engine only).
func (r *Rules) Enabled(ctx context.Context, tenantID int64) ([]Rule, error) {
	return many[Rule](r.pool.Query(ctx, "SELECT "+ruleCols+" FROM alert_rules WHERE tenant_id=$1 AND enabled ORDER BY id", tenantID))
}
