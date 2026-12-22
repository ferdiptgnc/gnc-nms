package store

import (
	"context"
	"math"
	"strings"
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

// Client is one stored client row as shown to users.
type Client struct {
	ID         int64          `json:"id" db:"id"`
	TenantID   int64          `json:"tenant_id" db:"tenant_id"`
	DeviceID   int64          `json:"device_id" db:"device_id"`
	Source     string         `json:"source" db:"source"`
	MAC        string         `json:"mac" db:"mac"`
	IP         string         `json:"ip" db:"ip"` // "" when unknown
	Name       string         `json:"name" db:"name"`
	Detail     map[string]any `json:"detail" db:"detail"`
	ExpiresAt  *time.Time     `json:"expires_at" db:"expires_at"`
	FirstSeen  time.Time      `json:"first_seen" db:"first_seen"`
	LastSeen   time.Time      `json:"last_seen" db:"last_seen"`
	Connected  bool           `json:"connected" db:"connected"`
	DeviceName string         `json:"device_name" db:"device_name"` // hostname, else the device IP
	TenantName string         `json:"tenant_name" db:"tenant_name"`
}

// ClientQuery narrows Clients.Search. Zero values do not filter.
type ClientQuery struct {
	Q, Source string
	Connected *bool
	DeviceID  int64
	Limit     int // 0 means 500
}

var (
	likeEscaper  = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	macSeparator = strings.NewReplacer(":", "", "-", "", ".", "")
)

// macFragment returns q as the hex digits of a part of a MAC, or "" when q
// cannot be one.
func macFragment(q string) string {
	h := strings.ToLower(macSeparator.Replace(q))
	if strings.Trim(h, "0123456789abcdef") != "" {
		return ""
	}
	return h
}

// Search returns the clients in the scope that match q: connected first, then
// newest last_seen. q.Q matches part of the name, the start of the IP, or
// part of the MAC in any of its usual notations.
func (r *Clients) Search(ctx context.Context, sc Scope, q ClientQuery) ([]Client, error) {
	all, ids := sc.args()
	text := strings.TrimSpace(q.Q)
	limit := q.Limit
	if limit == 0 {
		limit = 500
	}
	return many[Client](r.pool.Query(ctx, `SELECT c.id, c.tenant_id, c.device_id, c.source, c.mac,
			COALESCE(host(c.ip),'') AS ip, c.name, c.detail, c.expires_at, c.first_seen, c.last_seen, c.connected,
			COALESCE(NULLIF(d.hostname,''), d.ip) AS device_name, t.name AS tenant_name
		FROM clients c JOIN devices d ON d.id=c.device_id JOIN tenants t ON t.id=c.tenant_id
		WHERE ($1::bool OR c.tenant_id = ANY($2))
		AND ($3::text='' OR lower(c.name) LIKE '%' || lower($3) || '%' ESCAPE '\'
			OR host(c.ip) LIKE $3 || '%' ESCAPE '\'
			OR ($4::text<>'' AND replace(c.mac, ':', '') LIKE '%' || $4 || '%'))
		AND ($5::text='' OR c.source=$5)
		AND ($6::bool IS NULL OR c.connected=$6)
		AND ($7::bigint=0 OR c.device_id=$7)
		ORDER BY c.connected DESC, c.last_seen DESC, c.id LIMIT $8`,
		all, ids, likeEscaper.Replace(text), macFragment(text), q.Source, q.Connected, q.DeviceID, limit))
}

// Purge deletes clients last seen before the given time and returns how many.
// It is unscoped (retention job only).
func (r *Clients) Purge(ctx context.Context, before time.Time) (int64, error) {
	tag, err := r.pool.Exec(ctx, "DELETE FROM clients WHERE last_seen < $1", before)
	return tag.RowsAffected(), err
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

// ClientPool is the use of one DHCP pool of a device, as last read.
type ClientPool struct {
	Name      string    `json:"name" db:"name"`
	Used      int       `json:"used" db:"used"`
	Size      int       `json:"size" db:"size"`
	Percent   float64   `json:"percent" db:"percent"` // computed on read
	UpdatedAt time.Time `json:"-" db:"updated_at"`
}

// SetPools replaces a device's pools with those of one read. A name listed
// twice keeps its first entry. It is unscoped (collector only).
func (r *Clients) SetPools(ctx context.Context, deviceID int64, pools []ClientPool, at time.Time) error {
	names, used, size := make([]string, len(pools)), make([]int32, len(pools)), make([]int32, len(pools))
	for i, p := range pools {
		// A router can claim any size ("0.0.0.0/0" twice); the columns are INT.
		names[i], used[i], size[i] = p.Name, int32(min(p.Used, math.MaxInt32)), int32(min(p.Size, math.MaxInt32))
	}
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "DELETE FROM client_pools WHERE device_id=$1", deviceID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO client_pools(device_id, name, used, size, updated_at)
			SELECT $1, p.name, p.used, p.size, $5 FROM unnest($2::text[], $3::int[], $4::int[]) AS p(name, used, size)
			ON CONFLICT (device_id, name) DO NOTHING`, deviceID, names, used, size, at)
		return err
	})
}

// Pools returns a device's pools by name. It is unscoped; callers check the
// device.
func (r *Clients) Pools(ctx context.Context, deviceID int64) ([]ClientPool, error) {
	return many[ClientPool](r.pool.Query(ctx, `SELECT name, used, size,
			CASE WHEN size > 0 THEN used * 100.0 / size ELSE 0 END::float8 AS percent, updated_at
		FROM client_pools WHERE device_id=$1 ORDER BY name`, deviceID))
}
