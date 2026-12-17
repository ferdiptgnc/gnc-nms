package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Event is one line of the event log.
type Event struct {
	ID         int64     `json:"id" db:"id"`
	TenantID   int64     `json:"tenant_id" db:"tenant_id"`
	DeviceID   *int64    `json:"device_id" db:"device_id"`
	Kind       string    `json:"kind" db:"kind"`
	Message    string    `json:"message" db:"message"`
	CreatedAt  time.Time `json:"created_at" db:"created_at"`
	DeviceName *string   `json:"device_name" db:"device_name"`
}

// Events is the event log repository.
type Events struct{ pool *pgxpool.Pool }

// Add appends an event (system writer, unscoped).
func (r *Events) Add(ctx context.Context, tenantID int64, deviceID *int64, kind, message string) error {
	_, err := r.pool.Exec(ctx, "INSERT INTO events(tenant_id, device_id, kind, message) VALUES($1,$2,$3,$4)",
		tenantID, deviceID, kind, message)
	return err
}

// List returns recent events in the scope, optionally for one device.
func (r *Events) List(ctx context.Context, sc Scope, deviceID int64, limit int) ([]Event, error) {
	all, ids := sc.args()
	return many[Event](r.pool.Query(ctx, `SELECT e.id, e.tenant_id, e.device_id, e.kind, e.message, e.created_at, d.hostname AS device_name
		FROM events e LEFT JOIN devices d ON d.id=e.device_id
		WHERE ($1::bool OR e.tenant_id = ANY($2)) AND ($3 = 0 OR e.device_id = $3)
		ORDER BY e.created_at DESC, e.id DESC LIMIT $4`, all, ids, deviceID, limit))
}
