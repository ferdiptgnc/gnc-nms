package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Period is a span in which a device held one confirmed status. EndedAt is nil
// while the period is open; DeviceID is nil once the device is deleted.
type Period struct {
	ID        int64      `db:"id"`
	TenantID  int64      `db:"tenant_id"`
	DeviceID  *int64     `db:"device_id"`
	Hostname  string     `db:"hostname"`
	Status    string     `db:"status"`
	Reason    string     `db:"reason"`
	StartedAt time.Time  `db:"started_at"`
	EndedAt   *time.Time `db:"ended_at"`
}

// Periods is the status period repository. Writes come from the recorder and
// are unscoped; Range is limited to the tenants the caller passes.
type Periods struct{ pool *pgxpool.Pool }

// Transition records that the device holds status from at. It does nothing when
// the open period already has that status. An at that reaches into recorded
// history (clock step, results out of order) is moved to the end of that
// history, so periods never invert or overlap.
func (r *Periods) Transition(ctx context.Context, tenantID, deviceID int64, hostname, status, reason string, at time.Time) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		// Locking the device row serialises writers, including the first
		// period, when there is no period row to lock yet.
		if _, err := tx.Exec(ctx, "SELECT 1 FROM devices WHERE id=$1 FOR NO KEY UPDATE", deviceID); err != nil {
			return err
		}
		var open string
		err := tx.QueryRow(ctx, "SELECT status FROM device_status_periods WHERE device_id=$1 AND ended_at IS NULL", deviceID).Scan(&open)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if open == status {
			return nil
		}
		if _, err := tx.Exec(ctx, closeOpenPeriod, deviceID, at); err != nil {
			return err
		}
		// GREATEST skips the NULL max of a device without history.
		var start time.Time
		if err := tx.QueryRow(ctx, "SELECT GREATEST($2::timestamptz, max(ended_at)) FROM device_status_periods WHERE device_id=$1",
			deviceID, at).Scan(&start); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO device_status_periods(tenant_id, device_id, hostname, status, reason, started_at)
			VALUES($1,$2,$3,$4,$5,$6)`, tenantID, deviceID, hostname, status, reason, start)
		return err
	})
}

// closeOpenPeriod ends device $1's open period at $2, but not before its start.
const closeOpenPeriod = "UPDATE device_status_periods SET ended_at=GREATEST($2, started_at) WHERE device_id=$1 AND ended_at IS NULL"

// Close ends the device's open period, if any.
func (r *Periods) Close(ctx context.Context, deviceID int64, at time.Time) error {
	_, err := r.pool.Exec(ctx, closeOpenPeriod, deviceID, at)
	return err
}

// OpenStatus returns the status of the device's open period; ok is false when
// there is none.
func (r *Periods) OpenStatus(ctx context.Context, deviceID int64) (status string, ok bool, err error) {
	err = r.pool.QueryRow(ctx, "SELECT status FROM device_status_periods WHERE device_id=$1 AND ended_at IS NULL", deviceID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	return status, err == nil, err
}

// Range returns the tenants' periods overlapping [from, to). The hostname is the
// device's current one; a deleted device reports the stored copy.
func (r *Periods) Range(ctx context.Context, tenantIDs []int64, from, to time.Time) ([]Period, error) {
	return many[Period](r.pool.Query(ctx, `SELECT p.id, p.tenant_id, p.device_id, COALESCE(d.hostname, p.hostname) AS hostname,
			p.status, p.reason, p.started_at, p.ended_at
		FROM device_status_periods p LEFT JOIN devices d ON d.id = p.device_id
		WHERE p.tenant_id = ANY($1) AND COALESCE(p.ended_at, 'infinity') > $2 AND p.started_at < $3
		ORDER BY p.tenant_id, p.device_id, p.started_at, p.id`, tenantIDs, from, to))
}

// Empty reports whether no period has been recorded yet.
func (r *Periods) Empty(ctx context.Context) (bool, error) {
	var empty bool
	err := r.pool.QueryRow(ctx, "SELECT NOT EXISTS (SELECT 1 FROM device_status_periods)").Scan(&empty)
	return empty, err
}

// Backfill builds periods from the status events of an empty table and returns
// how many it wrote. Each event ends the device's previous period; the last one
// stays open, except for a disabled device, which is never polled again: it ends
// at the last poll. No status event is logged while a device flaps, so
// flapping_start ends the period and opens none: that spell stays unmonitored.
// Events carry no status reason, so it stays empty.
func (r *Periods) Backfill(ctx context.Context) (int, error) {
	tag, err := r.pool.Exec(ctx, `INSERT INTO device_status_periods(tenant_id, device_id, hostname, status, started_at, ended_at)
		SELECT tenant_id, device_id, hostname,
			CASE kind WHEN 'became_up' THEN 'up' WHEN 'became_down' THEN 'down' ELSE 'unreachable' END,
			created_at,
			COALESCE(next_at,
				-- GREATEST skips NULL: never polled ends at its own start
				CASE WHEN disabled THEN GREATEST(last_polled_at, created_at) END)
		FROM (SELECT e.id, e.tenant_id, e.device_id, e.kind, e.created_at, d.hostname, d.disabled, d.last_polled_at,
				lead(e.created_at) OVER (PARTITION BY e.device_id ORDER BY e.created_at, e.id) AS next_at
			FROM events e JOIN devices d ON d.id = e.device_id
			WHERE e.kind IN ('became_up','became_down','unreachable','flapping_start')) x
		WHERE kind <> 'flapping_start'
		ORDER BY device_id, created_at, id`)
	return int(tag.RowsAffected()), err
}

// Purge deletes periods and monitor gaps that ended before the cutoff and
// returns how many rows went.
func (r *Periods) Purge(ctx context.Context, before time.Time) (int64, error) {
	var n int64
	err := r.pool.QueryRow(ctx, `WITH p AS (DELETE FROM device_status_periods WHERE ended_at < $1 RETURNING 1),
		g AS (DELETE FROM monitor_gaps WHERE ended_at < $1 RETURNING 1)
		SELECT (SELECT count(*) FROM p) + (SELECT count(*) FROM g)`, before).Scan(&n)
	return n, err
}
