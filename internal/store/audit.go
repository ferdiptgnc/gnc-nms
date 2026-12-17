package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// AuditEntry is one recorded change.
type AuditEntry struct {
	ID        int64     `json:"id" db:"id"`
	UserID    *int64    `json:"user_id" db:"user_id"`
	TenantID  *int64    `json:"tenant_id" db:"tenant_id"`
	Action    string    `json:"action" db:"action"`
	Target    string    `json:"target" db:"target"`
	CreatedAt time.Time `json:"created_at" db:"created_at"`
	UserEmail *string   `json:"user_email" db:"user_email"`
}

// Audit is the audit log repository.
type Audit struct{ pool *pgxpool.Pool }

// Add appends an entry.
func (r *Audit) Add(ctx context.Context, userID, tenantID *int64, action, target string) error {
	_, err := r.pool.Exec(ctx, "INSERT INTO audit_log(user_id, tenant_id, action, target) VALUES($1,$2,$3,$4)", userID, tenantID, action, target)
	return err
}

// List returns the newest entries inside the scope; entries without a tenant
// (platform changes) are only visible to an All scope.
func (r *Audit) List(ctx context.Context, sc Scope, limit int) ([]AuditEntry, error) {
	all, ids := sc.args()
	return many[AuditEntry](r.pool.Query(ctx, `SELECT a.id, a.user_id, a.tenant_id, a.action, a.target, a.created_at, u.email AS user_email
		FROM audit_log a LEFT JOIN users u ON u.id=a.user_id
		WHERE ($1::bool OR a.tenant_id = ANY($2)) ORDER BY a.id DESC LIMIT $3`, all, ids, limit))
}
