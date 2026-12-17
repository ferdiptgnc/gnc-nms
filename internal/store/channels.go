package store

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"gncnms/internal/secret"
)

// Channel is a notification channel. Config (tokens, passwords) is sealed at
// rest and never returned by scoped reads.
type Channel struct {
	ID        int64           `json:"id" db:"id"`
	TenantID  int64           `json:"tenant_id" db:"tenant_id"`
	Kind      string          `json:"kind" db:"kind"`
	Name      string          `json:"name" db:"name"`
	Config    json.RawMessage `json:"-" db:"-"`
	Enabled   bool            `json:"enabled" db:"enabled"`
	CreatedAt time.Time       `json:"created_at" db:"created_at"`
}

// Channels is the notification channel repository.
type Channels struct {
	pool *pgxpool.Pool
	box  *secret.Box
}

const chanCols = "id, tenant_id, kind, name, enabled, created_at"

// Create seals the config and stores the channel. Config validation is the
// notify package's job.
func (r *Channels) Create(ctx context.Context, sc Scope, c Channel) (Channel, error) {
	if !sc.Allows(c.TenantID) {
		return Channel{}, ErrNotFound
	}
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" || len(c.Config) == 0 {
		return Channel{}, ErrInvalid
	}
	sealed, err := r.box.Seal(c.Config)
	if err != nil {
		return Channel{}, err
	}
	out, err := one[Channel](r.pool.Query(ctx, "INSERT INTO notification_channels(tenant_id, kind, name, config_enc, enabled) VALUES($1,$2,$3,$4,$5) RETURNING "+chanCols,
		c.TenantID, c.Kind, c.Name, sealed, c.Enabled))
	return out, invalidOnCheck(err)
}

// Get returns a channel inside the scope without its config.
func (r *Channels) Get(ctx context.Context, sc Scope, id int64) (Channel, error) {
	all, ids := sc.args()
	return one[Channel](r.pool.Query(ctx, "SELECT "+chanCols+" FROM notification_channels WHERE id=$1 AND ($2::bool OR tenant_id = ANY($3))", id, all, ids))
}

// List returns channels inside the scope without configs.
func (r *Channels) List(ctx context.Context, sc Scope) ([]Channel, error) {
	all, ids := sc.args()
	return many[Channel](r.pool.Query(ctx, "SELECT "+chanCols+" FROM notification_channels WHERE ($1::bool OR tenant_id = ANY($2)) ORDER BY tenant_id, name", all, ids))
}

// Update renames, enables/disables and, when Config is set, replaces the config.
func (r *Channels) Update(ctx context.Context, sc Scope, c Channel) (Channel, error) {
	cur, err := r.Get(ctx, sc, c.ID)
	if err != nil {
		return Channel{}, err
	}
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		return Channel{}, ErrInvalid
	}
	if len(c.Config) > 0 {
		sealed, err := r.box.Seal(c.Config)
		if err != nil {
			return Channel{}, err
		}
		if _, err := r.pool.Exec(ctx, "UPDATE notification_channels SET config_enc=$2 WHERE id=$1", cur.ID, sealed); err != nil {
			return Channel{}, err
		}
	}
	return one[Channel](r.pool.Query(ctx, "UPDATE notification_channels SET name=$2, enabled=$3 WHERE id=$1 RETURNING "+chanCols, cur.ID, c.Name, c.Enabled))
}

// Delete removes a channel inside the scope.
func (r *Channels) Delete(ctx context.Context, sc Scope, id int64) error {
	all, ids := sc.args()
	tag, err := r.pool.Exec(ctx, "DELETE FROM notification_channels WHERE id=$1 AND ($2::bool OR tenant_id = ANY($3))", id, all, ids)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// Reveal returns one channel with its decrypted config (system use: test
// sends and the notifier). Unscoped: callers check scope first.
func (r *Channels) Reveal(ctx context.Context, id int64) (Channel, error) {
	var c Channel
	var sealed string
	err := r.pool.QueryRow(ctx, "SELECT id, tenant_id, kind, name, enabled, created_at, config_enc FROM notification_channels WHERE id=$1", id).
		Scan(&c.ID, &c.TenantID, &c.Kind, &c.Name, &c.Enabled, &c.CreatedAt, &sealed)
	if err != nil {
		return Channel{}, notFound(err)
	}
	raw, err := r.box.Open(sealed)
	if err != nil {
		return Channel{}, err
	}
	c.Config = raw
	return c, nil
}

// EnabledForTenant returns a tenant's enabled channels with decrypted configs
// (notifier only).
func (r *Channels) EnabledForTenant(ctx context.Context, tenantID int64) ([]Channel, error) {
	rows, err := r.pool.Query(ctx, "SELECT id FROM notification_channels WHERE tenant_id=$1 AND enabled ORDER BY id", tenantID)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	out := make([]Channel, 0, len(ids))
	for _, id := range ids {
		c, err := r.Reveal(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}
