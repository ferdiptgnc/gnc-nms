package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// User is a person who signs in.
type User struct {
	ID           int64     `json:"id" db:"id"`
	Email        string    `json:"email" db:"email"`
	Name         string    `json:"name" db:"name"`
	PasswordHash string    `json:"-" db:"password_hash"`
	Role         string    `json:"role" db:"role"`
	TenantID     *int64    `json:"tenant_id" db:"tenant_id"`
	Locale       string    `json:"locale" db:"locale"`
	CreatedAt    time.Time `json:"created_at" db:"created_at"`
	// AssignedTenants is filled for NOC users.
	AssignedTenants []int64 `json:"assigned_tenants" db:"assigned_tenants"`
}

// Users is the user repository.
type Users struct{ pool *pgxpool.Pool }

const userCols = `u.id, u.email, u.name, u.password_hash, u.role, u.tenant_id, u.locale, u.created_at,
	COALESCE((SELECT array_agg(tenant_id ORDER BY tenant_id) FROM user_tenants ut WHERE ut.user_id=u.id), '{}') AS assigned_tenants`

// Create inserts a user; assigned tenants are stored for NOC users.
func (r *Users) Create(ctx context.Context, u User) (User, error) {
	if u.Locale == "" {
		u.Locale = "id"
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO users(email, name, password_hash, role, tenant_id, locale)
		VALUES(lower($1),$2,$3,$4,$5,$6) RETURNING id`, u.Email, u.Name, u.PasswordHash, u.Role, u.TenantID, u.Locale).Scan(&id); err != nil {
		return User{}, invalidOnCheck(conflict(err))
	}
	for _, t := range u.AssignedTenants {
		if _, err := tx.Exec(ctx, "INSERT INTO user_tenants(user_id, tenant_id) VALUES($1,$2)", id, t); err != nil {
			return User{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return User{}, err
	}
	return r.ByID(ctx, id)
}

// ByID returns a user regardless of scope (authentication paths only).
func (r *Users) ByID(ctx context.Context, id int64) (User, error) {
	return one[User](r.pool.Query(ctx, "SELECT "+userCols+" FROM users u WHERE u.id=$1", id))
}

// ByEmail returns a user by e-mail (case-insensitive).
func (r *Users) ByEmail(ctx context.Context, email string) (User, error) {
	return one[User](r.pool.Query(ctx, "SELECT "+userCols+" FROM users u WHERE u.email=lower($1)", email))
}

// Get returns a user visible in the scope. Staff users (no tenant) are only
// visible to an All scope.
func (r *Users) Get(ctx context.Context, sc Scope, id int64) (User, error) {
	all, ids := sc.args()
	return one[User](r.pool.Query(ctx, "SELECT "+userCols+" FROM users u WHERE u.id=$1 AND ($2::bool OR u.tenant_id = ANY($3))", id, all, ids))
}

// List returns users visible in the scope.
func (r *Users) List(ctx context.Context, sc Scope) ([]User, error) {
	all, ids := sc.args()
	return many[User](r.pool.Query(ctx, "SELECT "+userCols+" FROM users u WHERE ($1::bool OR u.tenant_id = ANY($2)) ORDER BY u.email", all, ids))
}

// Update changes name, role, locale, tenant, assignments and optionally the password hash.
func (r *Users) Update(ctx context.Context, sc Scope, u User) (User, error) {
	if _, err := r.Get(ctx, sc, u.ID); err != nil {
		return User{}, err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `UPDATE users SET name=$2, role=$3, tenant_id=$4, locale=$5,
		password_hash = CASE WHEN $6 = '' THEN password_hash ELSE $6 END WHERE id=$1`,
		u.ID, u.Name, u.Role, u.TenantID, u.Locale, u.PasswordHash); err != nil {
		return User{}, invalidOnCheck(err)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM user_tenants WHERE user_id=$1", u.ID); err != nil {
		return User{}, err
	}
	for _, t := range u.AssignedTenants {
		if _, err := tx.Exec(ctx, "INSERT INTO user_tenants(user_id, tenant_id) VALUES($1,$2)", u.ID, t); err != nil {
			return User{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return User{}, err
	}
	return r.ByID(ctx, u.ID)
}

// Delete removes a user visible in the scope.
func (r *Users) Delete(ctx context.Context, sc Scope, id int64) error {
	all, ids := sc.args()
	tag, err := r.pool.Exec(ctx, "DELETE FROM users WHERE id=$1 AND ($2::bool OR tenant_id = ANY($3))", id, all, ids)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// Count returns the number of users (bootstrap check).
func (r *Users) Count(ctx context.Context) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx, "SELECT count(*) FROM users").Scan(&n)
	return n, err
}
