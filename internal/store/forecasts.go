package store

import (
	"context"
	"encoding/json"
	"math"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// DayValues is a series with one value per day; NaN marks a day without data.
// JSON has no NaN, so those days are null, in the database and in the API.
type DayValues []float64

// MarshalJSON writes NaN and ±Inf as null.
func (v DayValues) MarshalJSON() ([]byte, error) {
	out := make([]*float64, len(v))
	for i := range v {
		if !math.IsNaN(v[i]) && !math.IsInf(v[i], 0) {
			out[i] = &v[i]
		}
	}
	return json.Marshal(out)
}

// UnmarshalJSON reads null as NaN.
func (v *DayValues) UnmarshalJSON(b []byte) error {
	var in []*float64
	if err := json.Unmarshal(b, &in); err != nil {
		return err
	}
	*v = make(DayValues, len(in))
	for i, p := range in {
		if p == nil {
			(*v)[i] = math.NaN()
		} else {
			(*v)[i] = *p
		}
	}
	return nil
}

// Forecast is one series expected to cross its threshold. TenantName, Hostname,
// PortName and PortAlias are filled by List only.
type Forecast struct {
	ID          int64     `json:"id" db:"id"`
	TenantID    int64     `json:"tenant_id" db:"tenant_id"`
	TenantName  string    `json:"tenant_name" db:"tenant_name"`
	DeviceID    int64     `json:"device_id" db:"device_id"`
	Hostname    string    `json:"hostname" db:"hostname"`
	Kind        string    `json:"kind" db:"kind"`       // pool | port | memory
	Subject     string    `json:"subject" db:"subject"` // pool name, "ifindex:<n>" or ""
	Current     float64   `json:"current" db:"current"`
	SlopePerDay float64   `json:"slope_per_day" db:"slope_per_day"`
	Threshold   float64   `json:"threshold" db:"threshold"`
	CrossesAt   time.Time `json:"crosses_at" db:"crosses_at"`
	R2          float64   `json:"r2" db:"r2"`
	Points      DayValues `json:"points" db:"points"`
	ComputedAt  time.Time `json:"computed_at" db:"computed_at"`
	// PortName and PortAlias are empty when the item is not a port or the
	// port row is gone.
	PortName  string `json:"-" db:"port_name"`
	PortAlias string `json:"-" db:"port_alias"`
}

// Forecasts is the capacity forecast repository.
type Forecasts struct{ pool *pgxpool.Pool }

// Replace swaps a tenant's forecasts for items in one transaction, which also
// records the run as the tenant's last success (forecast job only). The rows belong to tenantID whatever the items say.
func (r *Forecasts) Replace(ctx context.Context, tenantID int64, items []Forecast) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, "DELETE FROM capacity_forecasts WHERE tenant_id=$1", tenantID); err != nil {
		return err
	}
	for _, f := range items {
		if _, err := tx.Exec(ctx, `INSERT INTO capacity_forecasts(tenant_id, device_id, kind, subject, current,
			slope_per_day, threshold, crosses_at, r2, points, computed_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
			tenantID, f.DeviceID, f.Kind, f.Subject, f.Current, f.SlopePerDay, f.Threshold, f.CrossesAt, f.R2,
			f.Points, f.ComputedAt); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO forecast_runs(tenant_id, ok_at) VALUES($1, now())
		ON CONFLICT (tenant_id) DO UPDATE SET ok_at = now()`, tenantID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// MarkFailed records a failed run of a tenant (forecast job only).
func (r *Forecasts) MarkFailed(ctx context.Context, tenantID int64, errText string) error {
	_, err := r.pool.Exec(ctx, `INSERT INTO forecast_runs(tenant_id, failed_at, error) VALUES($1, now(), $2)
		ON CONFLICT (tenant_id) DO UPDATE SET failed_at = now(), error = $2`, tenantID, errText)
	return err
}

// RunStatus says how current the forecasts of a scope are.
type RunStatus struct {
	// OKAt is the oldest last success among the tenants in scope; nil when one
	// of them never succeeded or the scope holds no tenant.
	OKAt *time.Time
	// Failed reports that some tenant's last failure is newer than its last
	// success.
	Failed bool
}

// RunStatus returns the run status of the tenants inside the scope.
func (r *Forecasts) RunStatus(ctx context.Context, sc Scope) (RunStatus, error) {
	all, ids := sc.args()
	var st RunStatus
	err := r.pool.QueryRow(ctx, `SELECT CASE WHEN count(*) = count(r.ok_at) THEN min(r.ok_at) END,
		COALESCE(bool_or(r.failed_at IS NOT NULL AND (r.ok_at IS NULL OR r.failed_at > r.ok_at)), false)
		FROM tenants t
		LEFT JOIN forecast_runs r ON r.tenant_id = t.id
		WHERE $1::bool OR t.id = ANY($2)`, all, ids).Scan(&st.OKAt, &st.Failed)
	return st, err
}

// List returns forecasts inside the scope, soonest crossing first. An empty
// kind means every kind.
func (r *Forecasts) List(ctx context.Context, sc Scope, kind string, limit int) ([]Forecast, error) {
	all, ids := sc.args()
	return many[Forecast](r.pool.Query(ctx, `SELECT f.id, f.tenant_id, t.name AS tenant_name, f.device_id, d.hostname,
		f.kind, f.subject, f.current, f.slope_per_day, f.threshold, f.crosses_at, f.r2, f.points, f.computed_at,
		COALESCE(p.name, '') AS port_name, COALESCE(p.alias, '') AS port_alias
		FROM capacity_forecasts f
		JOIN tenants t ON t.id = f.tenant_id
		JOIN devices d ON d.id = f.device_id
		LEFT JOIN ports p ON f.kind = 'port' AND p.device_id = f.device_id AND f.subject = 'ifindex:' || p.if_index
		WHERE ($1::bool OR f.tenant_id = ANY($2)) AND ($3 = '' OR f.kind = $3)
		ORDER BY f.crosses_at, f.id LIMIT $4`, all, ids, kind, limit))
}
