package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Clients is the repository of connected clients seen on devices.
type Clients struct{ pool *pgxpool.Pool }

// ClientSeen is one client in a list read from a device.
type ClientSeen struct {
	MAC, IP, Name string // MAC normalised; IP "" when unknown
	Detail        map[string]any
	ExpiresAt     *time.Time
}

// ClientSync is one successful read of one source on one device.
type ClientSync struct {
	TenantID, DeviceID int64
	Source             string
	Seen               []ClientSeen
	At                 time.Time
	Complete           bool // false: the list was cut short, unseen rows keep their state
}

// ClientSource is the run state of one source on one device.
type ClientSource struct {
	Source    string     `json:"source" db:"source"`
	LastRunAt time.Time  `json:"last_run_at" db:"last_run_at"`
	LastOKAt  *time.Time `json:"last_ok_at" db:"last_ok_at"`
	LastError string     `json:"last_error" db:"last_error"`
}

// Sync stores a list read from a device and marks the source as succeeded. A
// MAC listed twice keeps its first entry. It is unscoped (collector only).
func (r *Clients) Sync(ctx context.Context, in ClientSync) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		// macs must not be nil: "mac <> ALL(NULL)" would disconnect nothing.
		macs := make([]string, 0, len(in.Seen))
		done := make(map[string]bool, len(in.Seen))
		for _, c := range in.Seen {
			if done[c.MAC] {
				continue
			}
			done[c.MAC] = true
			macs = append(macs, c.MAC)
			detail := c.Detail
			if detail == nil {
				detail = map[string]any{}
			}
			if _, err := tx.Exec(ctx, `INSERT INTO clients
				(tenant_id, device_id, source, mac, ip, name, detail, expires_at, first_seen, last_seen, connected)
				VALUES($1,$2,$3,$4,NULLIF($5,'')::inet,$6,$7,$8,$9,$9,true)
				ON CONFLICT (device_id, source, mac) DO UPDATE SET ip=EXCLUDED.ip, name=EXCLUDED.name,
				detail=EXCLUDED.detail, expires_at=EXCLUDED.expires_at, last_seen=EXCLUDED.last_seen, connected=true`,
				in.TenantID, in.DeviceID, in.Source, c.MAC, c.IP, c.Name, detail, c.ExpiresAt, in.At); err != nil {
				return err
			}
		}
		if in.Complete {
			if _, err := tx.Exec(ctx, `UPDATE clients SET connected=false
				WHERE device_id=$1 AND source=$2 AND connected AND mac <> ALL($3)`,
				in.DeviceID, in.Source, macs); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO client_sources(device_id, source, tenant_id, last_run_at, last_ok_at, last_error)
			VALUES($1,$2,$3,$4,$4,'')
			ON CONFLICT (device_id, source) DO UPDATE SET last_run_at=EXCLUDED.last_run_at,
			last_ok_at=EXCLUDED.last_ok_at, last_error=''`,
			in.DeviceID, in.Source, in.TenantID, in.At)
		return err
	})
}

// Failed records a failed read of a source. Client rows and the last success
// are left as they were. It is unscoped (collector only).
func (r *Clients) Failed(ctx context.Context, tenantID, deviceID int64, source, msg string, at time.Time) error {
	_, err := r.pool.Exec(ctx, `INSERT INTO client_sources(device_id, source, tenant_id, last_run_at, last_error)
		VALUES($1,$2,$3,$4,$5)
		ON CONFLICT (device_id, source) DO UPDATE SET last_run_at=EXCLUDED.last_run_at, last_error=EXCLUDED.last_error`,
		deviceID, source, tenantID, at, msg)
	return err
}

// Sources returns the run state of a device's sources. It is unscoped; callers
// check the device.
func (r *Clients) Sources(ctx context.Context, deviceID int64) ([]ClientSource, error) {
	return many[ClientSource](r.pool.Query(ctx,
		"SELECT source, last_run_at, last_ok_at, last_error FROM client_sources WHERE device_id=$1 ORDER BY source", deviceID))
}
