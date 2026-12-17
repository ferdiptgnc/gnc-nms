package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Sensor is a health reading source (cpu, memory, temperature, voltage, sessions).
type Sensor struct {
	ID        int64     `json:"id" db:"id"`
	TenantID  int64     `json:"tenant_id" db:"tenant_id"`
	DeviceID  int64     `json:"device_id" db:"device_id"`
	Kind      string    `json:"kind" db:"kind"`
	Idx       string    `json:"idx" db:"idx"`
	Descr     string    `json:"descr" db:"descr"`
	Unit      string    `json:"unit" db:"unit"`
	Value     float64   `json:"value" db:"value"`
	UpdatedAt time.Time `json:"updated_at" db:"updated_at"`
}

// Sensors is the sensor repository.
type Sensors struct{ pool *pgxpool.Pool }

const sensorCols = "id, tenant_id, device_id, kind, idx, descr, unit, value, updated_at"

// Upsert replaces the device's sensor list.
func (r *Sensors) Upsert(ctx context.Context, tenantID, deviceID int64, sensors []Sensor) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	keys := make([]string, 0, len(sensors))
	for _, s := range sensors {
		keys = append(keys, s.Kind+"|"+s.Idx)
		if _, err := tx.Exec(ctx, `INSERT INTO sensors(tenant_id, device_id, kind, idx, descr, unit, value, updated_at)
			VALUES($1,$2,$3,$4,$5,$6,$7, now())
			ON CONFLICT (device_id, kind, idx) DO UPDATE SET descr=EXCLUDED.descr, unit=EXCLUDED.unit,
			  value=EXCLUDED.value, updated_at=now()`,
			tenantID, deviceID, s.Kind, s.Idx, s.Descr, s.Unit, s.Value); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, "DELETE FROM sensors WHERE device_id=$1 AND NOT ((kind || '|' || idx) = ANY($2))", deviceID, keys); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ListByDevice returns a device's sensors inside the scope.
func (r *Sensors) ListByDevice(ctx context.Context, sc Scope, deviceID int64) ([]Sensor, error) {
	all, ids := sc.args()
	return many[Sensor](r.pool.Query(ctx, "SELECT "+sensorCols+` FROM sensors
		WHERE device_id=$1 AND ($2::bool OR tenant_id = ANY($3)) ORDER BY kind, idx`, deviceID, all, ids))
}
