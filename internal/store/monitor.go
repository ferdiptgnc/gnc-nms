package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Monitor records when GNC NMS itself was monitoring (system data, unscoped).
type Monitor struct{ pool *pgxpool.Pool }

// Beat records that monitoring is alive at now. When the previous beat is older
// than maxGap, the silence is stored as a gap and gap is true.
func (r *Monitor) Beat(ctx context.Context, now time.Time, maxGap time.Duration) (gap bool, err error) {
	err = pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var prev time.Time
		err := tx.QueryRow(ctx, "SELECT beat_at FROM monitor_heartbeat WHERE id=1 FOR UPDATE").Scan(&prev)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil && now.Sub(prev) > maxGap {
			if _, err := tx.Exec(ctx, "INSERT INTO monitor_gaps(started_at, ended_at) VALUES($1,$2)", prev, now); err != nil {
				return err
			}
			gap = true
		}
		_, err = tx.Exec(ctx, `INSERT INTO monitor_heartbeat(id, beat_at) VALUES(1,$1)
			ON CONFLICT (id) DO UPDATE SET beat_at = EXCLUDED.beat_at`, now)
		return err
	})
	return gap && err == nil, err
}

// Gaps returns the gaps overlapping [from, to) as {start, end} pairs.
func (r *Monitor) Gaps(ctx context.Context, from, to time.Time) ([][2]time.Time, error) {
	rows, err := r.pool.Query(ctx, `SELECT started_at, ended_at FROM monitor_gaps
		WHERE started_at < $2 AND ended_at > $1 ORDER BY started_at, id`, from, to)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) ([2]time.Time, error) {
		var g [2]time.Time
		err := row.Scan(&g[0], &g[1])
		return g, err
	})
}
