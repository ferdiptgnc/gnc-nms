package store

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"gncnms/internal/snmpx"
)

// PollerField is one value a poller collects. For a table, OID is relative to
// the table entry; for a scalar it is absolute. Formula fields have no OID.
type PollerField struct {
	Name    string            `json:"name"`
	OID     string            `json:"oid,omitempty"`
	Type    string            `json:"type"`
	Unit    string            `json:"unit,omitempty"`
	Enum    map[string]string `json:"enum,omitempty"`
	Formula string            `json:"formula,omitempty"`
	MIB     string            `json:"mib,omitempty"` // display only
	Hidden  bool              `json:"hidden,omitempty"`
	// Index reads the value from the row index instead of an OID: a 1-based
	// sub-identifier range such as "7" or "1-6" (tables only).
	Index string `json:"index,omitempty"`
}

// PollerDefinition says what a poller reads and what becomes a time series.
type PollerDefinition struct {
	Table        string        `json:"table,omitempty"`
	Fields       []PollerField `json:"fields"`
	Label        string        `json:"label,omitempty"`
	Graph        []string      `json:"graph,omitempty"`
	Count        bool          `json:"count,omitempty"`
	MaxRows      int           `json:"max_rows,omitempty"`
	FeedsClients string        `json:"feeds_clients,omitempty"`
}

// PollerScope assigns a poller to devices. An empty scope assigns nothing.
type PollerScope struct {
	All            bool     `json:"all,omitempty"`
	Vendors        []string `json:"vendors,omitempty"`
	Models         []string `json:"models,omitempty"`
	OS             []string `json:"os,omitempty"`
	Tags           []string `json:"tags,omitempty"`
	DeviceIDs      []int64  `json:"device_ids,omitempty"`
	ExcludeTenants []int64  `json:"exclude_tenants,omitempty"`
}

// Poller is a custom SNMP poller definition.
type Poller struct {
	ID              int64            `json:"id" db:"id"`
	TenantID        *int64           `json:"tenant_id" db:"tenant_id"`
	Key             string           `json:"key" db:"key"`
	Name            string           `json:"name" db:"name"`
	Kind            string           `json:"kind" db:"kind"`
	Definition      PollerDefinition `json:"definition" db:"definition"`
	Scope           PollerScope      `json:"scope" db:"scope"`
	IntervalSeconds int              `json:"interval_seconds" db:"interval_seconds"`
	Enabled         bool             `json:"enabled" db:"enabled"`
	Builtin         bool             `json:"builtin" db:"builtin"`
	PackVersion     int              `json:"pack_version" db:"pack_version"`
	CreatedBy       *int64           `json:"created_by" db:"created_by"`
	UpdatedBy       *int64           `json:"updated_by" db:"updated_by"`
	CreatedAt       time.Time        `json:"created_at" db:"created_at"`
	UpdatedAt       time.Time        `json:"updated_at" db:"updated_at"`
}

// PollerRow is the latest value of every field for one SNMP index.
type PollerRow struct {
	Index  string         `json:"idx"`
	Values map[string]any `json:"values"`
}

// PollerState is the result of the last run of a poller on a device.
type PollerState struct {
	DeviceID   int64      `json:"device_id" db:"device_id"`
	PollerID   int64      `json:"poller_id" db:"poller_id"`
	LastRunAt  time.Time  `json:"last_run_at" db:"last_run_at"`
	LastOKAt   *time.Time `json:"last_ok_at" db:"last_ok_at"`
	LastError  string     `json:"last_error" db:"last_error"`
	DurationMs int        `json:"duration_ms" db:"duration_ms"`
	Rows       int        `json:"rows" db:"rows"`
	Limited    bool       `json:"limited" db:"limited"`
}

// PollerSnapshot is what one poller last saw on a device.
type PollerSnapshot struct {
	PollerID  int64
	Rows      []PollerRow
	UpdatedAt time.Time
	State     *PollerState
}

// Pollers is the custom poller repository. Pollers belong to GNC, not to a
// tenant, so only staff-facing callers reach the definition methods; tenant
// data (rows, state) is read through DeviceSnapshot with a Scope.
type Pollers struct{ pool *pgxpool.Pool }

const pollerCols = `id, tenant_id, key, name, kind, definition, scope, interval_seconds, enabled, builtin,
	pack_version, created_by, updated_by, created_at, updated_at`

// fkMissing maps a foreign key violation (the device or poller is gone) to ErrNotFound.
func fkMissing(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23503" {
		return ErrNotFound
	}
	return err
}

// Create inserts a poller. Shape validation is the custompoll package's job;
// the database enforces key format, kind and interval bounds.
func (r *Pollers) Create(ctx context.Context, p Poller) (Poller, error) {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return Poller{}, ErrInvalid
	}
	out, err := one[Poller](r.pool.Query(ctx, `INSERT INTO pollers(tenant_id, key, name, kind, definition, scope,
		interval_seconds, enabled, builtin, pack_version, created_by, updated_by)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$11) RETURNING `+pollerCols,
		p.TenantID, p.Key, p.Name, p.Kind, p.Definition, p.Scope, p.IntervalSeconds, p.Enabled, p.Builtin,
		p.PackVersion, p.CreatedBy))
	return out, invalidOnCheck(conflict(fkMissing(err)))
}

// Get returns one poller.
func (r *Pollers) Get(ctx context.Context, id int64) (Poller, error) {
	return one[Poller](r.pool.Query(ctx, "SELECT "+pollerCols+" FROM pollers WHERE id=$1", id))
}

// List returns every poller.
func (r *Pollers) List(ctx context.Context) ([]Poller, error) {
	return many[Poller](r.pool.Query(ctx, "SELECT "+pollerCols+" FROM pollers ORDER BY name, id"))
}

// Enabled returns the enabled pollers (scheduler only).
func (r *Pollers) Enabled(ctx context.Context) ([]Poller, error) {
	return many[Poller](r.pool.Query(ctx, "SELECT "+pollerCols+" FROM pollers WHERE enabled ORDER BY id"))
}

// Update changes a non-builtin poller. Disabling it clears its rows and state.
func (r *Pollers) Update(ctx context.Context, p Poller) (Poller, error) {
	cur, err := r.Get(ctx, p.ID)
	if err != nil {
		return Poller{}, err
	}
	if cur.Builtin {
		return Poller{}, ErrInvalid
	}
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return Poller{}, ErrInvalid
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Poller{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	out, err := one[Poller](tx.Query(ctx, `UPDATE pollers SET key=$2, name=$3, kind=$4, definition=$5, scope=$6,
		interval_seconds=$7, enabled=$8, updated_by=$9, updated_at=now() WHERE id=$1 RETURNING `+pollerCols,
		p.ID, p.Key, p.Name, p.Kind, p.Definition, p.Scope, p.IntervalSeconds, p.Enabled, p.UpdatedBy))
	if err != nil {
		return Poller{}, invalidOnCheck(conflict(fkMissing(err)))
	}
	if !out.Enabled {
		if err := clearPollerData(ctx, tx, p.ID); err != nil {
			return Poller{}, err
		}
	}
	return out, tx.Commit(ctx)
}

// UpgradeBuiltin rewrites a builtin poller from a newer pack: name, kind,
// definition, scope, interval and pack version change; id and enabled stay.
// ErrNotFound when the row is missing or not builtin.
func (r *Pollers) UpgradeBuiltin(ctx context.Context, p Poller) (Poller, error) {
	out, err := one[Poller](r.pool.Query(ctx, `UPDATE pollers SET name=$2, kind=$3, definition=$4, scope=$5,
		interval_seconds=$6, pack_version=$7, updated_at=now() WHERE id=$1 AND builtin RETURNING `+pollerCols,
		p.ID, strings.TrimSpace(p.Name), p.Kind, p.Definition, p.Scope, p.IntervalSeconds, p.PackVersion))
	return out, invalidOnCheck(err)
}

// WithRows reports, per device, the pollers that stored rows there: rows
// now, or a successful run with rows since the poller's data was last
// cleared (a table that emptied keeps its poller listed).
func (r *Pollers) WithRows(ctx context.Context, deviceIDs []int64) (map[int64]map[int64]bool, error) {
	out := map[int64]map[int64]bool{}
	if len(deviceIDs) == 0 {
		return out, nil
	}
	rows, err := r.pool.Query(ctx, `SELECT device_id, poller_id FROM poller_state WHERE device_id = ANY($1) AND had_rows
		UNION SELECT device_id, poller_id FROM poller_rows WHERE device_id = ANY($1)`, deviceIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var d, p int64
		if err := rows.Scan(&d, &p); err != nil {
			return nil, err
		}
		if out[d] == nil {
			out[d] = map[int64]bool{}
		}
		out[d][p] = true
	}
	return out, rows.Err()
}

type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func clearPollerData(ctx context.Context, x execer, pollerID int64) error {
	if _, err := x.Exec(ctx, "DELETE FROM poller_rows WHERE poller_id=$1", pollerID); err != nil {
		return err
	}
	_, err := x.Exec(ctx, "DELETE FROM poller_state WHERE poller_id=$1", pollerID)
	return err
}

// InUse reports whether renaming the poller would orphan something keyed
// by its key: a run's state on some device, or a poller_value alert rule.
func (r *Pollers) InUse(ctx context.Context, id int64, key string) (bool, error) {
	var used bool
	err := r.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM poller_state WHERE poller_id=$1)
		OR EXISTS (SELECT 1 FROM alert_rules WHERE kind='poller_value' AND params->>'poller' = $2)`, id, key).Scan(&used)
	return used, err
}

// SetEnabled turns a poller (builtin included) on or off. Turning it off
// clears its rows and state.
func (r *Pollers) SetEnabled(ctx context.Context, id int64, on bool) (Poller, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Poller{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	out, err := one[Poller](tx.Query(ctx, "UPDATE pollers SET enabled=$2, updated_at=now() WHERE id=$1 RETURNING "+pollerCols, id, on))
	if err != nil {
		return Poller{}, err
	}
	if !on {
		if err := clearPollerData(ctx, tx, id); err != nil {
			return Poller{}, err
		}
	}
	return out, tx.Commit(ctx)
}

// Delete removes a non-builtin poller with its rows and state.
func (r *Pollers) Delete(ctx context.Context, id int64) error {
	cur, err := r.Get(ctx, id)
	if err != nil {
		return err
	}
	if cur.Builtin {
		return ErrInvalid
	}
	tag, err := r.pool.Exec(ctx, "DELETE FROM pollers WHERE id=$1 AND NOT builtin", id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ReplaceRows makes rows the complete latest state of (device, poller):
// indexes not in rows are deleted. Nothing is written for a disabled or
// deleted poller; a deleted device yields ErrNotFound.
func (r *Pollers) ReplaceRows(ctx context.Context, tenantID, deviceID, pollerID int64, rows []PollerRow, at time.Time) error {
	idx := make([]string, 0, len(rows))
	for _, row := range rows {
		idx = append(idx, row.Index)
	}
	payload, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var exists bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM devices WHERE id=$1)", deviceID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	if _, err := tx.Exec(ctx, `DELETE FROM poller_rows WHERE device_id=$1 AND poller_id=$2
		AND (NOT (idx = ANY($3)) OR NOT EXISTS (SELECT 1 FROM pollers WHERE id=$2 AND enabled))`,
		deviceID, pollerID, idx); err != nil {
		return err
	}
	if len(rows) > 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO poller_rows(device_id, poller_id, idx, tenant_id, data, updated_at)
			SELECT $1, $2, e->>'idx', $3, COALESCE(e->'values', '{}'::jsonb), $5
			FROM jsonb_array_elements($4::jsonb) e
			WHERE EXISTS (SELECT 1 FROM pollers WHERE id=$2 AND enabled)
			ON CONFLICT (device_id, poller_id, idx) DO UPDATE
			SET data=EXCLUDED.data, updated_at=EXCLUDED.updated_at, tenant_id=EXCLUDED.tenant_id`,
			deviceID, pollerID, tenantID, string(payload), at); err != nil {
			return fkMissing(err)
		}
	}
	return fkMissing(tx.Commit(ctx))
}

// SaveState records the last run; a run with rows also marks the pair as
// having had rows (see WithRows). Nothing is written for a disabled or
// deleted poller; a deleted device yields ErrNotFound.
func (r *Pollers) SaveState(ctx context.Context, s PollerState) error {
	tag, err := r.pool.Exec(ctx, `INSERT INTO poller_state(device_id, poller_id, last_run_at, last_ok_at, last_error, duration_ms, rows, limited, had_rows)
		SELECT $1,$2,$3,$4,$5,$6,$7,$8,$7 > 0 WHERE EXISTS (SELECT 1 FROM pollers WHERE id=$2 AND enabled)
		ON CONFLICT (device_id, poller_id) DO UPDATE SET last_run_at=EXCLUDED.last_run_at,
			last_ok_at=COALESCE(EXCLUDED.last_ok_at, poller_state.last_ok_at), last_error=EXCLUDED.last_error,
			duration_ms=EXCLUDED.duration_ms, rows=EXCLUDED.rows, limited=EXCLUDED.limited,
			had_rows=poller_state.had_rows OR EXCLUDED.had_rows`,
		s.DeviceID, s.PollerID, s.LastRunAt, s.LastOKAt, s.LastError, s.DurationMs, s.Rows, s.Limited)
	if err != nil {
		return fkMissing(err)
	}
	if tag.RowsAffected() == 0 {
		var exists bool
		if err := r.pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM devices WHERE id=$1)", s.DeviceID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
	}
	return nil
}

// States returns the last run of a poller on every device.
func (r *Pollers) States(ctx context.Context, pollerID int64) ([]PollerState, error) {
	return many[PollerState](r.pool.Query(ctx, `SELECT device_id, poller_id, last_run_at, last_ok_at, last_error,
		duration_ms, rows, limited FROM poller_state WHERE poller_id=$1 ORDER BY device_id`, pollerID))
}

type pollerRowRec struct {
	PollerID  int64          `db:"poller_id"`
	Idx       string         `db:"idx"`
	Data      map[string]any `db:"data"`
	UpdatedAt time.Time      `db:"updated_at"`
}

// DeviceSnapshot returns what every poller last saw on a device inside the
// scope, ordered by poller id with rows in OID order.
func (r *Pollers) DeviceSnapshot(ctx context.Context, sc Scope, deviceID int64) ([]PollerSnapshot, error) {
	all, ids := sc.args()
	var exists bool
	if err := r.pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM devices WHERE id=$1 AND ($2::bool OR tenant_id = ANY($3)))",
		deviceID, all, ids).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrNotFound
	}
	recs, err := many[pollerRowRec](r.pool.Query(ctx, "SELECT poller_id, idx, data, updated_at FROM poller_rows WHERE device_id=$1", deviceID))
	if err != nil {
		return nil, err
	}
	states, err := many[PollerState](r.pool.Query(ctx, `SELECT device_id, poller_id, last_run_at, last_ok_at, last_error,
		duration_ms, rows, limited FROM poller_state WHERE device_id=$1`, deviceID))
	if err != nil {
		return nil, err
	}
	byPoller := map[int64]*PollerSnapshot{}
	get := func(id int64) *PollerSnapshot {
		if s, ok := byPoller[id]; ok {
			return s
		}
		s := &PollerSnapshot{PollerID: id, Rows: []PollerRow{}}
		byPoller[id] = s
		return s
	}
	for _, rec := range recs {
		s := get(rec.PollerID)
		s.Rows = append(s.Rows, PollerRow{Index: rec.Idx, Values: rec.Data})
		if rec.UpdatedAt.After(s.UpdatedAt) {
			s.UpdatedAt = rec.UpdatedAt
		}
	}
	for i := range states {
		s := get(states[i].PollerID)
		s.State = &states[i]
		if s.UpdatedAt.IsZero() {
			s.UpdatedAt = states[i].LastRunAt
		}
	}
	out := make([]PollerSnapshot, 0, len(byPoller))
	for _, s := range byPoller {
		sort.Slice(s.Rows, func(i, j int) bool { return snmpx.CompareOID(s.Rows[i].Index, s.Rows[j].Index) < 0 })
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PollerID < out[j].PollerID })
	return out, nil
}
