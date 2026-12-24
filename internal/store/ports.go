package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Port is a network interface of a device.
type Port struct {
	ID           int64      `json:"id" db:"id"`
	TenantID     int64      `json:"tenant_id" db:"tenant_id"`
	DeviceID     int64      `json:"device_id" db:"device_id"`
	IfIndex      int        `json:"if_index" db:"if_index"`
	Name         string     `json:"name" db:"name"`
	Alias        string     `json:"alias" db:"alias"`
	Descr        string     `json:"descr" db:"descr"`
	Type         int        `json:"type" db:"type"`
	SpeedBps     int64      `json:"speed_bps" db:"speed_bps"`
	AdminStatus  int        `json:"admin_status" db:"admin_status"`
	OperStatus   int        `json:"oper_status" db:"oper_status"`
	MAC          string     `json:"mac" db:"mac"`
	InBps        float64    `json:"in_bps" db:"in_bps"`
	OutBps       float64    `json:"out_bps" db:"out_bps"`
	LastChangeAt *time.Time `json:"last_change_at" db:"last_change_at"`
	UpdatedAt    time.Time  `json:"updated_at" db:"updated_at"`
	DeviceName   string     `json:"device_name" db:"device_name"`
}

// Ports is the port repository.
type Ports struct{ pool *pgxpool.Pool }

const portCols = `p.id, p.tenant_id, p.device_id, p.if_index, p.name, p.alias, p.descr, p.type, p.speed_bps,
	p.admin_status, p.oper_status, p.mac, p.in_bps, p.out_bps, p.last_change_at, p.updated_at, d.hostname AS device_name`

// Upsert replaces the device's port list: rows not in ports are deleted.
// last_change_at moves when oper_status changes.
func (r *Ports) Upsert(ctx context.Context, tenantID, deviceID int64, ports []Port) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	keep := make([]int32, 0, len(ports))
	for _, p := range ports {
		keep = append(keep, int32(p.IfIndex))
		if _, err := tx.Exec(ctx, `INSERT INTO ports(tenant_id, device_id, if_index, name, alias, descr, type, speed_bps,
			admin_status, oper_status, mac, in_bps, out_bps, last_change_at, updated_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13, now(), now())
			ON CONFLICT (device_id, if_index) DO UPDATE SET name=EXCLUDED.name, alias=EXCLUDED.alias, descr=EXCLUDED.descr,
			  type=EXCLUDED.type, speed_bps=EXCLUDED.speed_bps, admin_status=EXCLUDED.admin_status, mac=EXCLUDED.mac,
			  in_bps=EXCLUDED.in_bps, out_bps=EXCLUDED.out_bps,
			  last_change_at = CASE WHEN ports.oper_status <> EXCLUDED.oper_status THEN now() ELSE ports.last_change_at END,
			  oper_status=EXCLUDED.oper_status, updated_at=now()`,
			tenantID, deviceID, p.IfIndex, p.Name, p.Alias, p.Descr, p.Type, p.SpeedBps, p.AdminStatus, p.OperStatus,
			p.MAC, p.InBps, p.OutBps); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, "DELETE FROM ports WHERE device_id=$1 AND NOT (if_index = ANY($2))", deviceID, keep); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ListByDevice returns a device's ports inside the scope, ordered by ifIndex.
func (r *Ports) ListByDevice(ctx context.Context, sc Scope, deviceID int64) ([]Port, error) {
	all, ids := sc.args()
	return many[Port](r.pool.Query(ctx, "SELECT "+portCols+` FROM ports p JOIN devices d ON d.id=p.device_id
		WHERE p.device_id=$1 AND ($2::bool OR p.tenant_id = ANY($3)) ORDER BY p.if_index`, deviceID, all, ids))
}

// All returns every port across tenants (background jobs only).
func (r *Ports) All(ctx context.Context) ([]Port, error) {
	return many[Port](r.pool.Query(ctx, "SELECT "+portCols+` FROM ports p JOIN devices d ON d.id=p.device_id
		ORDER BY p.device_id, p.if_index`))
}

// ByIDs returns the ports with the given IDs across tenants: the caller must
// not use a port outside its user's scope.
func (r *Ports) ByIDs(ctx context.Context, ids []int64) ([]Port, error) {
	return many[Port](r.pool.Query(ctx, "SELECT "+portCols+` FROM ports p JOIN devices d ON d.id=p.device_id
		WHERE p.id = ANY($1) ORDER BY p.id`, ids))
}

// Top returns the busiest ports in the scope by max(in,out) bps.
func (r *Ports) Top(ctx context.Context, sc Scope, limit int) ([]Port, error) {
	all, ids := sc.args()
	return many[Port](r.pool.Query(ctx, "SELECT "+portCols+` FROM ports p JOIN devices d ON d.id=p.device_id
		WHERE ($1::bool OR p.tenant_id = ANY($2)) ORDER BY GREATEST(p.in_bps, p.out_bps) DESC LIMIT $3`, all, ids, limit))
}

// Busiest returns the up ports in the scope that use the largest share of
// their speed. Ports of unknown speed are left out.
func (r *Ports) Busiest(ctx context.Context, sc Scope, limit int) ([]Port, error) {
	all, ids := sc.args()
	return many[Port](r.pool.Query(ctx, "SELECT "+portCols+` FROM ports p JOIN devices d ON d.id=p.device_id
		WHERE ($1::bool OR p.tenant_id = ANY($2)) AND p.speed_bps > 0 AND p.oper_status = 1
		ORDER BY GREATEST(p.in_bps, p.out_bps) / p.speed_bps DESC, p.id LIMIT $3`, all, ids, limit))
}
