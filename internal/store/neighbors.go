package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// NeighborRow is what one collection learned about one neighbour. Every Remote
// text field is what the reporting device sent.
type NeighborRow struct {
	Protocol        string `json:"protocol" db:"protocol"` // lldp | cdp | mndp
	LocalPortID     *int64 `json:"local_port_id" db:"local_port_id"`
	LocalPortName   string `json:"local_port_name" db:"local_port_name"`
	RemoteChassisID string `json:"remote_chassis_id" db:"remote_chassis_id"`
	RemoteSysName   string `json:"remote_sys_name" db:"remote_sys_name"`
	RemotePort      string `json:"remote_port" db:"remote_port"`
	RemotePortDescr string `json:"remote_port_descr" db:"remote_port_descr"`
	RemoteMgmtIP    string `json:"remote_mgmt_ip" db:"remote_mgmt_ip"`
	RemotePlatform  string `json:"remote_platform" db:"remote_platform"`
	// RemoteDeviceID and RemotePortID are the monitored device and port the
	// neighbour was matched to.
	RemoteDeviceID *int64 `json:"remote_device_id" db:"remote_device_id"`
	RemotePortID   *int64 `json:"remote_port_id" db:"remote_port_id"`
}

// Neighbor is a stored neighbour. DeviceID, TenantID and Hostname are those of
// the reporting device.
type Neighbor struct {
	ID       int64 `json:"id" db:"id"`
	TenantID int64 `json:"tenant_id" db:"tenant_id"`
	DeviceID int64 `json:"device_id" db:"device_id"`
	NeighborRow
	FirstSeen time.Time `json:"first_seen" db:"first_seen"`
	LastSeen  time.Time `json:"last_seen" db:"last_seen"`
	Hostname  string    `json:"hostname" db:"hostname"`
	// RemoteDeviceName and RemoteTenantID are empty when unmatched. They are
	// not scoped: the caller must hide a remote outside its user's scope.
	RemoteDeviceName string `json:"remote_device_name" db:"remote_device_name"`
	RemoteTenantID   int64  `json:"-" db:"remote_tenant_id"`
	// Missing: not seen by the reporting device's last complete collection.
	Missing bool `json:"missing" db:"missing"`
}

// Neighbors is the neighbour repository.
type Neighbors struct{ pool *pgxpool.Pool }

const neighborSelect = `SELECT n.id, n.tenant_id, n.device_id, n.protocol, n.local_port_id, n.local_port_name,
	n.remote_chassis_id, n.remote_sys_name, n.remote_port, n.remote_port_descr, n.remote_mgmt_ip, n.remote_platform,
	n.remote_device_id, n.remote_port_id, n.first_seen, n.last_seen, d.hostname,
	COALESCE(rd.hostname, '') AS remote_device_name, COALESCE(rd.tenant_id, 0) AS remote_tenant_id,
	COALESCE(n.last_seen < d.neighbors_at, false) AS missing
	FROM neighbors n
	JOIN devices d ON d.id = n.device_id
	LEFT JOIN devices rd ON rd.id = n.remote_device_id `

// Save stores what one collection of a device saw at the given time (collector
// only). Rows not in it are left alone. complete says that every table of the
// device was read in full: only then do the rows not seen turn missing.
func (r *Neighbors) Save(ctx context.Context, deviceID, tenantID int64, rows []NeighborRow, at time.Time, complete bool) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		for _, n := range rows {
			// The subselects turn a link to a port or device that has been
			// removed meanwhile into NULL.
			if _, err := tx.Exec(ctx, `INSERT INTO neighbors(tenant_id, device_id, protocol, local_port_id, local_port_name,
				remote_chassis_id, remote_sys_name, remote_port, remote_port_descr, remote_mgmt_ip, remote_platform,
				remote_device_id, remote_port_id, first_seen, last_seen)
				VALUES($1,$2,$3, (SELECT id FROM ports WHERE id=$4), $5,$6,$7,$8,$9,$10,$11,
				(SELECT id FROM devices WHERE id=$12), (SELECT id FROM ports WHERE id=$13), $14, $14)
				ON CONFLICT (device_id, protocol, local_port_name, remote_chassis_id, remote_port) DO UPDATE SET
				tenant_id=EXCLUDED.tenant_id, local_port_id=EXCLUDED.local_port_id, remote_sys_name=EXCLUDED.remote_sys_name,
				remote_port_descr=EXCLUDED.remote_port_descr, remote_mgmt_ip=EXCLUDED.remote_mgmt_ip,
				remote_platform=EXCLUDED.remote_platform, remote_device_id=EXCLUDED.remote_device_id,
				remote_port_id=EXCLUDED.remote_port_id, last_seen=EXCLUDED.last_seen`,
				tenantID, deviceID, n.Protocol, n.LocalPortID, n.LocalPortName, n.RemoteChassisID, n.RemoteSysName,
				n.RemotePort, n.RemotePortDescr, n.RemoteMgmtIP, n.RemotePlatform, n.RemoteDeviceID, n.RemotePortID,
				at); err != nil {
				return err
			}
		}
		if !complete {
			return nil
		}
		_, err := tx.Exec(ctx, "UPDATE devices SET neighbors_at=$2 WHERE id=$1", deviceID, at)
		return err
	})
}

// ForDevice returns what a device inside the scope reported, and the rows of
// other devices inside the scope that were matched to it.
func (r *Neighbors) ForDevice(ctx context.Context, sc Scope, deviceID int64) ([]Neighbor, error) {
	all, ids := sc.args()
	var ok bool
	if err := r.pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM devices WHERE id=$1 AND ($2::bool OR tenant_id = ANY($3)))",
		deviceID, all, ids).Scan(&ok); err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNotFound
	}
	return many[Neighbor](r.pool.Query(ctx, neighborSelect+`
		WHERE (n.device_id=$1 OR n.remote_device_id=$1) AND ($2::bool OR d.tenant_id = ANY($3))
		ORDER BY n.device_id <> $1, d.hostname, n.local_port_name, n.remote_sys_name, n.id`, deviceID, all, ids))
}

// ForScope returns the rows reported by devices inside the scope.
func (r *Neighbors) ForScope(ctx context.Context, sc Scope) ([]Neighbor, error) {
	all, ids := sc.args()
	return many[Neighbor](r.pool.Query(ctx, neighborSelect+`
		WHERE $1::bool OR d.tenant_id = ANY($2)
		ORDER BY n.device_id, n.local_port_name, n.remote_sys_name, n.id`, all, ids))
}

// Purge deletes the rows last seen before the given time.
func (r *Neighbors) Purge(ctx context.Context, before time.Time) (int64, error) {
	tag, err := r.pool.Exec(ctx, "DELETE FROM neighbors WHERE last_seen < $1", before)
	return tag.RowsAffected(), err
}
