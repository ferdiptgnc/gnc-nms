package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Alert is one firing, acknowledged or resolved alert.
type Alert struct {
	ID             int64      `json:"id" db:"id"`
	TenantID       int64      `json:"tenant_id" db:"tenant_id"`
	RuleID         *int64     `json:"rule_id" db:"rule_id"`
	DeviceID       *int64     `json:"device_id" db:"device_id"`
	PortID         *int64     `json:"port_id" db:"port_id"`
	Subject        string     `json:"subject" db:"subject"`
	State          string     `json:"state" db:"state"` // firing | acknowledged | resolved
	Severity       string     `json:"severity" db:"severity"`
	Title          string     `json:"title" db:"title"`
	Details        string     `json:"details" db:"details"`
	StartedAt      time.Time  `json:"started_at" db:"started_at"`
	AckedBy        *int64     `json:"acked_by" db:"acked_by"`
	AckedAt        *time.Time `json:"acked_at" db:"acked_at"`
	ResolvedAt     *time.Time `json:"resolved_at" db:"resolved_at"`
	LastNotifiedAt *time.Time `json:"last_notified_at" db:"last_notified_at"`
	DeviceName     *string    `json:"device_name" db:"device_name"`
	TenantName     string     `json:"tenant_name" db:"tenant_name"`
	AckedByEmail   *string    `json:"acked_by_email" db:"acked_by_email"`
	AckedByName    *string    `json:"acked_by_name" db:"acked_by_name"`
	// Kind is the rule's kind, or the one the subject starts with once the
	// rule is deleted.
	Kind string `json:"kind" db:"kind"`
	// Target is set by the API from the title: the port, sensor or pool.
	Target string `json:"target" db:"-"`
	// HeldDevices and HeldHidden are set by the API on open device_down
	// alerts: the unreachable devices behind the down one, and how many of
	// them are outside the caller's scope.
	HeldDevices []HeldDevice `json:"held_devices" db:"-"`
	HeldHidden  int          `json:"held_hidden" db:"-"`
}

// AlertFilter narrows Alerts.List.
type AlertFilter struct {
	Open     bool   // firing or acknowledged
	State    string // exact state, ignored when Open
	DeviceID int64
	Limit    int // default 200
}

// Alerts is the alert repository.
type Alerts struct{ pool *pgxpool.Pool }

const alertSelect = `SELECT a.id, a.tenant_id, a.rule_id, a.device_id, a.port_id, a.subject, a.state, a.severity, a.title,
	a.details, a.started_at, a.acked_by, a.acked_at, a.resolved_at, a.last_notified_at,
	d.hostname AS device_name, t.name AS tenant_name, u.email AS acked_by_email, u.name AS acked_by_name,
	COALESCE(ru.kind, split_part(a.subject, ':', 1)) AS kind
	FROM alerts a JOIN tenants t ON t.id=a.tenant_id LEFT JOIN devices d ON d.id=a.device_id LEFT JOIN users u ON u.id=a.acked_by
	LEFT JOIN alert_rules ru ON ru.id=a.rule_id `

// Open inserts a firing alert unless one is already open for (rule, subject).
// created is false when an open alert already existed.
func (r *Alerts) Open(ctx context.Context, a Alert) (Alert, bool, error) {
	var id int64
	err := r.pool.QueryRow(ctx, `INSERT INTO alerts(tenant_id, rule_id, device_id, port_id, subject, state, severity, title, details, started_at)
		VALUES($1,$2,$3,$4,$5,'firing',$6,$7,$8,$9)
		ON CONFLICT (rule_id, subject) WHERE state <> 'resolved' DO NOTHING RETURNING id`,
		a.TenantID, a.RuleID, a.DeviceID, a.PortID, a.Subject, a.Severity, a.Title, a.Details, a.StartedAt).Scan(&id)
	if err != nil {
		if notFound(err) == ErrNotFound {
			err = r.pool.QueryRow(ctx, "SELECT id FROM alerts WHERE rule_id=$1 AND subject=$2 AND state <> 'resolved'", a.RuleID, a.Subject).Scan(&id)
			if err != nil {
				return Alert{}, false, err
			}
			got, err := r.byID(ctx, id)
			return got, false, err
		}
		return Alert{}, false, err
	}
	got, err := r.byID(ctx, id)
	return got, true, err
}

func (r *Alerts) byID(ctx context.Context, id int64) (Alert, error) {
	return one[Alert](r.pool.Query(ctx, alertSelect+"WHERE a.id=$1", id))
}

// Resolve closes an alert (alert engine only). It reports whether it was open.
func (r *Alerts) Resolve(ctx context.Context, id int64, at time.Time) (bool, error) {
	tag, err := r.pool.Exec(ctx, "UPDATE alerts SET state='resolved', resolved_at=$2 WHERE id=$1 AND state <> 'resolved'", id, at)
	return tag.RowsAffected() == 1, err
}

// MarkNotified records the last notification time.
func (r *Alerts) MarkNotified(ctx context.Context, id int64, at time.Time) error {
	_, err := r.pool.Exec(ctx, "UPDATE alerts SET last_notified_at=$2 WHERE id=$1", id, at)
	return err
}

// OpenAll returns every open alert (engine start-up only).
func (r *Alerts) OpenAll(ctx context.Context) ([]Alert, error) {
	return many[Alert](r.pool.Query(ctx, alertSelect+"WHERE a.state <> 'resolved' ORDER BY a.id"))
}

// Get returns an alert inside the scope.
func (r *Alerts) Get(ctx context.Context, sc Scope, id int64) (Alert, error) {
	all, ids := sc.args()
	return one[Alert](r.pool.Query(ctx, alertSelect+"WHERE a.id=$1 AND ($2::bool OR a.tenant_id = ANY($3))", id, all, ids))
}

// List returns alerts inside the scope, newest first.
func (r *Alerts) List(ctx context.Context, sc Scope, f AlertFilter) ([]Alert, error) {
	all, ids := sc.args()
	if f.Limit <= 0 || f.Limit > 1000 {
		f.Limit = 200
	}
	return many[Alert](r.pool.Query(ctx, alertSelect+`WHERE ($1::bool OR a.tenant_id = ANY($2))
		AND (NOT $3 OR a.state <> 'resolved') AND ($3 OR $4 = '' OR a.state = $4) AND ($5 = 0 OR a.device_id = $5)
		ORDER BY a.started_at DESC, a.id DESC LIMIT $6`, all, ids, f.Open, f.State, f.DeviceID, f.Limit))
}

// Ack acknowledges a firing alert inside the scope.
func (r *Alerts) Ack(ctx context.Context, sc Scope, id, userID int64) (Alert, error) {
	cur, err := r.Get(ctx, sc, id)
	if err != nil {
		return Alert{}, err
	}
	if cur.State != "firing" {
		return Alert{}, ErrInvalid
	}
	if _, err := r.pool.Exec(ctx, "UPDATE alerts SET state='acknowledged', acked_by=$2, acked_at=now() WHERE id=$1 AND state='firing'", id, userID); err != nil {
		return Alert{}, err
	}
	return r.Get(ctx, sc, id)
}

// OpenBySeverity counts open alerts per severity inside the scope.
func (r *Alerts) OpenBySeverity(ctx context.Context, sc Scope) (map[string]int, error) {
	all, ids := sc.args()
	rows, err := r.pool.Query(ctx, "SELECT severity, count(*) FROM alerts WHERE state <> 'resolved' AND ($1::bool OR tenant_id = ANY($2)) GROUP BY severity", all, ids)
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
