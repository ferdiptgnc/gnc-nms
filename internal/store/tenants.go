package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Tenant is one GNC customer.
type Tenant struct {
	ID        int64     `json:"id" db:"id"`
	Name      string    `json:"name" db:"name"`
	Slug      string    `json:"slug" db:"slug"`
	DownAfter int       `json:"down_after" db:"down_after"`
	CreatedAt time.Time `json:"created_at" db:"created_at"`
}

// Tenants is the tenant repository. Tenant management is platform-admin only,
// so it is not scope-filtered except for List.
type Tenants struct{ pool *pgxpool.Pool }

const tenantCols = "id, name, slug, down_after, created_at"

// Create inserts a tenant. DownAfter defaults to 3.
func (r *Tenants) Create(ctx context.Context, t Tenant) (Tenant, error) {
	if t.DownAfter == 0 {
		t.DownAfter = 3
	}
	if t.Name == "" || t.Slug == "" {
		return Tenant{}, ErrInvalid
	}
	out, err := one[Tenant](r.pool.Query(ctx,
		"INSERT INTO tenants(name, slug, down_after) VALUES($1,$2,$3) RETURNING "+tenantCols, t.Name, t.Slug, t.DownAfter))
	return out, invalidOnCheck(conflict(err))
}

// Get returns a tenant inside the scope.
func (r *Tenants) Get(ctx context.Context, sc Scope, id int64) (Tenant, error) {
	all, ids := sc.args()
	return one[Tenant](r.pool.Query(ctx,
		"SELECT "+tenantCols+" FROM tenants WHERE id=$1 AND ($2::bool OR id = ANY($3))", id, all, ids))
}

// List returns tenants inside the scope ordered by name.
func (r *Tenants) List(ctx context.Context, sc Scope) ([]Tenant, error) {
	all, ids := sc.args()
	return many[Tenant](r.pool.Query(ctx,
		"SELECT "+tenantCols+" FROM tenants WHERE ($1::bool OR id = ANY($2)) ORDER BY name", all, ids))
}

// Search returns at most limit tenants inside the scope whose name contains q.
func (r *Tenants) Search(ctx context.Context, sc Scope, q string, limit int) ([]Tenant, error) {
	all, ids := sc.args()
	return many[Tenant](r.pool.Query(ctx, "SELECT "+tenantCols+` FROM tenants
		WHERE ($1::bool OR id = ANY($2)) AND name ILIKE '%' || $3 || '%' ESCAPE '\'
		ORDER BY name, id LIMIT $4`, all, ids, likeEscaper.Replace(q), limit))
}

// Update changes name and down_after.
func (r *Tenants) Update(ctx context.Context, t Tenant) (Tenant, error) {
	out, err := one[Tenant](r.pool.Query(ctx,
		"UPDATE tenants SET name=$2, down_after=$3 WHERE id=$1 RETURNING "+tenantCols, t.ID, t.Name, t.DownAfter))
	return out, invalidOnCheck(err)
}

// Delete removes a tenant and, by cascade, all its data.
func (r *Tenants) Delete(ctx context.Context, id int64) error {
	tag, err := r.pool.Exec(ctx, "DELETE FROM tenants WHERE id=$1", id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
