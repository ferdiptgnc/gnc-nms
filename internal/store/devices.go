package store

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Device is a monitored network element.
type Device struct {
	ID               int64           `json:"id" db:"id"`
	TenantID         int64           `json:"tenant_id" db:"tenant_id"`
	Hostname         string          `json:"hostname" db:"hostname"`
	IP               string          `json:"ip" db:"ip"`
	SNMPCredentialID *int64          `json:"snmp_credential_id" db:"snmp_credential_id"`
	SNMPPort         int             `json:"snmp_port" db:"snmp_port"`
	ParentID         *int64          `json:"parent_id" db:"parent_id"`
	Vendor           string          `json:"vendor" db:"vendor"`
	OS               string          `json:"os" db:"os"`
	Model            string          `json:"model" db:"model"`
	Version          string          `json:"version" db:"version"`
	Serial           string          `json:"serial" db:"serial"`
	SysName          string          `json:"sys_name" db:"sys_name"`
	SysDescr         string          `json:"sys_descr" db:"sys_descr"`
	SysObjectID      string          `json:"sys_object_id" db:"sys_object_id"`
	Location         string          `json:"location" db:"location"`
	Status           string          `json:"status" db:"status"`
	StatusReason     string          `json:"status_reason" db:"status_reason"`
	StatusState      json.RawMessage `json:"-" db:"status_state"`
	LastPolledAt     *time.Time      `json:"last_polled_at" db:"last_polled_at"`
	LastPollMs       int             `json:"last_poll_ms" db:"last_poll_ms"`
	UptimeS          int64           `json:"uptime_s" db:"uptime_s"`
	ICMPRTTms        float64         `json:"icmp_rtt_ms" db:"icmp_rtt_ms"`
	ICMPLoss         float64         `json:"icmp_loss" db:"icmp_loss"`
	Disabled         bool            `json:"disabled" db:"disabled"`
	Tags             []string        `json:"tags" db:"tags"`
	CreatedAt        time.Time       `json:"created_at" db:"created_at"`
	TenantName       string          `json:"tenant_name" db:"tenant_name"`
	TenantDownAfter  int             `json:"-" db:"tenant_down_after"`
	APICredentialID  *int64          `json:"api_credential_id" db:"api_credential_id"`
	// APICertSHA256 is the pinned API certificate; only SetAPIPin and ResetAPIPin write it.
	APICertSHA256 string `json:"api_cert_sha256" db:"api_cert_sha256"`
	// LLDPChassisID is the chassis ID the device announces over LLDP.
	LLDPChassisID string `json:"lldp_chassis_id" db:"lldp_chassis_id"`
	// ParentTenantID is read-only, for masking a parent outside the caller's scope.
	ParentTenantID *int64 `json:"-" db:"parent_tenant_id"`
	// ParentOutsideScope is set by the API when it hides ParentID.
	ParentOutsideScope bool `json:"parent_outside_scope" db:"-"`
}

// WriteOpts relaxes rules for callers that are allowed to.
type WriteOpts struct {
	CrossTenantParent bool // the parent may belong to another tenant
}

// HeldDevice is an unreachable device behind a down one.
type HeldDevice struct {
	ID       int64  `json:"id"`
	Hostname string `json:"hostname"`
	TenantID int64  `json:"-"`
}

// DeviceFilter narrows Devices.List.
type DeviceFilter struct {
	Status   string
	Query    string // matches hostname, ip, sys_name, vendor (case-insensitive)
	TenantID int64  // optional, still intersected with the scope
}

// DeviceIdentity is what SNMP tells us about a device.
type DeviceIdentity struct {
	Vendor, OS, Model, Version, Serial, SysName, SysDescr, SysObjectID, Location string
}

// StatusUpdate is written after each poll.
type StatusUpdate struct {
	Status   string
	Reason   string
	State    json.RawMessage
	PolledAt time.Time
	PollMs   int
	UptimeS  int64
	RTTms    float64
	Loss     float64
	Identity *DeviceIdentity // nil when SNMP did not answer
}

// Devices is the device repository.
type Devices struct{ pool *pgxpool.Pool }

const deviceCols = `d.id, d.tenant_id, d.hostname, d.ip, d.snmp_credential_id, d.snmp_port, d.parent_id, d.vendor, d.os, d.model,
	d.version, d.serial, d.sys_name, d.sys_descr, d.sys_object_id, d.location, d.status, d.status_reason,
	d.status_state, d.last_polled_at, d.last_poll_ms, d.uptime_s, d.icmp_rtt_ms, d.icmp_loss, d.disabled, d.tags,
	d.created_at, t.name AS tenant_name, t.down_after AS tenant_down_after,
	d.api_credential_id, d.api_cert_sha256, d.lldp_chassis_id,
	(SELECT p.tenant_id FROM devices p WHERE p.id = d.parent_id) AS parent_tenant_id`

const deviceFrom = " FROM devices d JOIN tenants t ON t.id = d.tenant_id "

// checkParent checks a parent link that is being set on d.
func (r *Devices) checkParent(ctx context.Context, d Device, opt WriteOpts) error {
	if d.ParentID == nil {
		return nil
	}
	var ok bool
	if err := r.pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM devices WHERE id=$1 AND (tenant_id=$2 OR $3::bool) AND id <> $4)",
		*d.ParentID, d.TenantID, opt.CrossTenantParent, d.ID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrInvalid
	}
	// UNION ends the walk even on a loop that is already stored.
	var cycle bool
	if err := r.pool.QueryRow(ctx, `WITH RECURSIVE up(id, parent_id) AS (
			SELECT id, parent_id FROM devices WHERE id = $1
			UNION SELECT d.id, d.parent_id FROM devices d JOIN up ON d.id = up.parent_id)
		SELECT EXISTS(SELECT 1 FROM up WHERE id = $2)`, *d.ParentID, d.ID).Scan(&cycle); err != nil {
		return err
	}
	if cycle {
		return ErrParentCycle
	}
	return nil
}

func (r *Devices) checkRefs(ctx context.Context, d Device) error {
	if d.SNMPCredentialID != nil {
		var ok bool
		if err := r.pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM snmp_credentials WHERE id=$1 AND tenant_id=$2)",
			*d.SNMPCredentialID, d.TenantID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrInvalid
		}
	}
	if d.APICredentialID != nil {
		var ok bool
		if err := r.pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM api_credentials WHERE id=$1 AND tenant_id=$2)",
			*d.APICredentialID, d.TenantID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrInvalid
		}
	}
	return nil
}

// Create inserts a device into a tenant inside the scope.
func (r *Devices) Create(ctx context.Context, sc Scope, d Device, opt WriteOpts) (Device, error) {
	if !sc.Allows(d.TenantID) {
		return Device{}, ErrNotFound
	}
	d.Hostname, d.IP = strings.TrimSpace(d.Hostname), strings.TrimSpace(d.IP)
	if d.IP == "" {
		return Device{}, ErrInvalid
	}
	if d.Hostname == "" {
		d.Hostname = d.IP
	}
	if d.Tags == nil {
		d.Tags = []string{}
	}
	if d.SNMPPort == 0 {
		d.SNMPPort = 161
	}
	if err := r.checkParent(ctx, d, opt); err != nil {
		return Device{}, err
	}
	if err := r.checkRefs(ctx, d); err != nil {
		return Device{}, err
	}
	var id int64
	if err := r.pool.QueryRow(ctx, `INSERT INTO devices(tenant_id, hostname, ip, snmp_credential_id, parent_id, location, disabled, tags, snmp_port,
		sys_name, sys_descr, sys_object_id, api_credential_id)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) RETURNING id`,
		d.TenantID, d.Hostname, d.IP, d.SNMPCredentialID, d.ParentID, d.Location, d.Disabled, d.Tags, d.SNMPPort,
		d.SysName, d.SysDescr, d.SysObjectID, d.APICredentialID).Scan(&id); err != nil {
		return Device{}, conflict(err)
	}
	return r.Get(ctx, sc, id)
}

// Get returns a device inside the scope.
func (r *Devices) Get(ctx context.Context, sc Scope, id int64) (Device, error) {
	all, ids := sc.args()
	return one[Device](r.pool.Query(ctx, "SELECT "+deviceCols+deviceFrom+
		"WHERE d.id=$1 AND ($2::bool OR d.tenant_id = ANY($3))", id, all, ids))
}

// List returns devices inside the scope matching the filter.
func (r *Devices) List(ctx context.Context, sc Scope, f DeviceFilter) ([]Device, error) {
	all, ids := sc.args()
	q := "%" + strings.ToLower(strings.TrimSpace(f.Query)) + "%"
	return many[Device](r.pool.Query(ctx, "SELECT "+deviceCols+deviceFrom+`
		WHERE ($1::bool OR d.tenant_id = ANY($2))
		  AND ($3 = '' OR d.status = $3)
		  AND ($4 = 0 OR d.tenant_id = $4)
		  AND (lower(d.hostname) LIKE $5 OR d.ip LIKE $5 OR lower(d.sys_name) LIKE $5 OR lower(d.vendor) LIKE $5)
		ORDER BY t.name, d.hostname`, all, ids, f.Status, f.TenantID, q))
}

// Search returns at most limit devices inside the scope whose hostname, IP or
// sysName contains q.
func (r *Devices) Search(ctx context.Context, sc Scope, q string, limit int) ([]Device, error) {
	all, ids := sc.args()
	return many[Device](r.pool.Query(ctx, "SELECT "+deviceCols+deviceFrom+`
		WHERE ($1::bool OR d.tenant_id = ANY($2))
		  AND (d.hostname ILIKE '%' || $3 || '%' ESCAPE '\' OR d.ip ILIKE '%' || $3 || '%' ESCAPE '\'
		    OR d.sys_name ILIKE '%' || $3 || '%' ESCAPE '\')
		ORDER BY d.hostname, d.id LIMIT $4`, all, ids, likeEscaper.Replace(q), limit))
}

// Update changes the editable fields of a device inside the scope. A parent
// that does not change is not checked again.
func (r *Devices) Update(ctx context.Context, sc Scope, d Device, opt WriteOpts) (Device, error) {
	cur, err := r.Get(ctx, sc, d.ID)
	if err != nil {
		return Device{}, err
	}
	d.TenantID = cur.TenantID
	if d.Tags == nil {
		d.Tags = []string{}
	}
	if d.SNMPPort == 0 {
		d.SNMPPort = 161
	}
	if idChanged(cur.ParentID, d.ParentID) {
		if err := r.checkParent(ctx, d, opt); err != nil {
			return Device{}, err
		}
	}
	if err := r.checkRefs(ctx, d); err != nil {
		return Device{}, err
	}
	if _, err := r.pool.Exec(ctx, `UPDATE devices SET hostname=$2, ip=$3, snmp_credential_id=$4, parent_id=$5,
		location=$6, disabled=$7, tags=$8, snmp_port=$9, api_credential_id=$10 WHERE id=$1`,
		d.ID, d.Hostname, d.IP, d.SNMPCredentialID, d.ParentID, d.Location, d.Disabled, d.Tags, d.SNMPPort, d.APICredentialID); err != nil {
		return Device{}, conflict(err)
	}
	return r.Get(ctx, sc, d.ID)
}

func idChanged(a, b *int64) bool {
	return (a == nil) != (b == nil) || (a != nil && *a != *b)
}

// Delete removes a device inside the scope. In the same transaction it closes
// the open status period and stores the final hostname in the history: once
// device_id is nulled, neither can be done.
func (r *Devices) Delete(ctx context.Context, sc Scope, id int64) error {
	all, ids := sc.args()
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		// The row lock keeps Periods.Transition from opening a period between
		// these updates and the delete.
		tag, err := tx.Exec(ctx, "SELECT 1 FROM devices WHERE id=$1 AND ($2::bool OR tenant_id = ANY($3)) FOR UPDATE", id, all, ids)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if _, err := tx.Exec(ctx, "UPDATE device_status_periods SET hostname=(SELECT hostname FROM devices WHERE id=$1) WHERE device_id=$1", id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE device_status_periods SET ended_at=GREATEST(now(), started_at) WHERE device_id=$1 AND ended_at IS NULL", id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "DELETE FROM devices WHERE id=$1", id)
		return err
	})
}

// SetAPIPin records the API certificate hash of a device that has none yet. It
// is unscoped (collector only).
func (r *Devices) SetAPIPin(ctx context.Context, id int64, sha string) error {
	_, err := r.pool.Exec(ctx, "UPDATE devices SET api_cert_sha256=$2 WHERE id=$1 AND api_cert_sha256=''", id, sha)
	return err
}

// SetLLDPChassis records the chassis ID a device announces over LLDP. It is
// unscoped (collector only).
func (r *Devices) SetLLDPChassis(ctx context.Context, id int64, chassis string) error {
	_, err := r.pool.Exec(ctx, "UPDATE devices SET lldp_chassis_id=$2 WHERE id=$1", id, chassis)
	return err
}

// ResetAPIPin forgets the pinned certificate of a device inside the scope.
func (r *Devices) ResetAPIPin(ctx context.Context, sc Scope, id int64) error {
	all, ids := sc.args()
	tag, err := r.pool.Exec(ctx, "UPDATE devices SET api_cert_sha256='' WHERE id=$1 AND ($2::bool OR tenant_id = ANY($3))", id, all, ids)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// AllActive returns every enabled device across tenants (poller only).
func (r *Devices) AllActive(ctx context.Context) ([]Device, error) {
	return many[Device](r.pool.Query(ctx, "SELECT "+deviceCols+deviceFrom+"WHERE NOT d.disabled ORDER BY d.id"))
}

// ByID returns a device regardless of scope (poller only).
func (r *Devices) ByID(ctx context.Context, id int64) (Device, error) {
	return one[Device](r.pool.Query(ctx, "SELECT "+deviceCols+deviceFrom+"WHERE d.id=$1", id))
}

// HeldBehind returns, per root, the unreachable devices anywhere below it in
// the parent tree. It is unscoped: the caller must hide devices outside its
// user's scope.
func (r *Devices) HeldBehind(ctx context.Context, rootIDs []int64) (map[int64][]HeldDevice, error) {
	// UNION ends the walk even on a loop that is already stored.
	rows, err := r.pool.Query(ctx, `WITH RECURSIVE down(root, id) AS (
			SELECT parent_id, id FROM devices WHERE parent_id = ANY($1)
			UNION SELECT down.root, d.id FROM devices d JOIN down ON d.parent_id = down.id)
		SELECT down.root, d.id, d.hostname, d.tenant_id FROM down JOIN devices d ON d.id = down.id
		WHERE d.status = 'unreachable' AND NOT d.disabled AND d.id <> down.root
		ORDER BY down.root, d.hostname, d.id`, rootIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]HeldDevice{}
	for rows.Next() {
		var root int64
		var h HeldDevice
		if err := rows.Scan(&root, &h.ID, &h.Hostname, &h.TenantID); err != nil {
			return nil, err
		}
		out[root] = append(out[root], h)
	}
	return out, rows.Err()
}

// SaveStatus persists the outcome of one poll.
func (r *Devices) SaveStatus(ctx context.Context, id int64, u StatusUpdate) error {
	if u.State == nil {
		u.State = json.RawMessage("{}")
	}
	_, err := r.pool.Exec(ctx, `UPDATE devices SET status=$2, status_reason=$3, status_state=$4, last_polled_at=$5,
		last_poll_ms=$6, uptime_s=$7, icmp_rtt_ms=$8, icmp_loss=$9 WHERE id=$1`,
		id, u.Status, u.Reason, u.State, u.PolledAt, u.PollMs, u.UptimeS, u.RTTms, u.Loss)
	if err != nil || u.Identity == nil {
		return err
	}
	i := u.Identity
	_, err = r.pool.Exec(ctx, `UPDATE devices SET vendor=$2, os=$3, model=$4, version=$5, serial=$6, sys_name=$7,
		sys_descr=$8, sys_object_id=$9, location=CASE WHEN location='' THEN $10 ELSE location END,
		hostname=CASE WHEN hostname=ip::text AND $7<>'' THEN $7 ELSE hostname END WHERE id=$1`,
		id, i.Vendor, i.OS, i.Model, i.Version, i.Serial, i.SysName, i.SysDescr, i.SysObjectID, i.Location)
	return err
}

// ExistsIP reports whether a tenant already monitors an IP (discovery dedup).
func (r *Devices) ExistsIP(ctx context.Context, tenantID int64, ip string) (bool, error) {
	var ok bool
	err := r.pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM devices WHERE tenant_id=$1 AND ip=$2)", tenantID, ip).Scan(&ok)
	return ok, err
}

// StatusCounts returns the number of devices per status inside the scope.
func (r *Devices) StatusCounts(ctx context.Context, sc Scope) (map[string]int, error) {
	all, ids := sc.args()
	rows, err := r.pool.Query(ctx, "SELECT status, count(*) FROM devices WHERE ($1::bool OR tenant_id = ANY($2)) GROUP BY status", all, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var s string
		var n int
		if err := rows.Scan(&s, &n); err != nil {
			return nil, err
		}
		out[s] = n
	}
	return out, rows.Err()
}
