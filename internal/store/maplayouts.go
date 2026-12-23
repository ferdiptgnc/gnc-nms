package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// MapLayouts stores the hand-arranged node positions of the network map, one
// row per scope key ("all" or "tenant:<id>"). It takes no Scope: the caller
// must check the key against its user and hide positions the user may not see.
type MapLayouts struct{ pool *pgxpool.Pool }

// Get returns the positions saved under key, empty when there are none.
func (r *MapLayouts) Get(ctx context.Context, key string) (map[string][2]float64, error) {
	var pos map[string][2]float64
	err := r.pool.QueryRow(ctx, "SELECT positions FROM map_layouts WHERE scope_key=$1", key).Scan(&pos)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if pos == nil {
		pos = map[string][2]float64{}
	}
	return pos, nil
}

// Put replaces the positions saved under key.
func (r *MapLayouts) Put(ctx context.Context, key string, pos map[string][2]float64, userID int64) error {
	_, err := r.pool.Exec(ctx, `INSERT INTO map_layouts(scope_key, positions, updated_by) VALUES($1,$2,$3)
		ON CONFLICT (scope_key) DO UPDATE SET positions=$2, updated_by=$3, updated_at=now()`, key, pos, userID)
	return err
}
