package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"gncnms/internal/secret"
	"gncnms/internal/snmpx"
)

// Credential is a named SNMP credential set. Auth secrets are only filled by
// Reveal; List and Get return Auth with only Version and User set.
type Credential struct {
	ID        int64      `json:"id" db:"id"`
	TenantID  int64      `json:"tenant_id" db:"tenant_id"`
	Name      string     `json:"name" db:"name"`
	Version   string     `json:"version" db:"version"`
	Auth      snmpx.Auth `json:"-" db:"-"`
	CreatedAt time.Time  `json:"created_at" db:"created_at"`
}

// Credentials is the SNMP credential repository.
type Credentials struct {
	pool *pgxpool.Pool
	box  *secret.Box
}

const credCols = "id, tenant_id, name, version, created_at"

// Create seals the Auth and stores it.
func (r *Credentials) Create(ctx context.Context, sc Scope, c Credential) (Credential, error) {
	if !sc.Allows(c.TenantID) {
		return Credential{}, ErrNotFound
	}
	if c.Name == "" || (c.Auth.Version != "1" && c.Auth.Version != "2c" && c.Auth.Version != "3") {
		return Credential{}, ErrInvalid
	}
	raw, err := json.Marshal(c.Auth)
	if err != nil {
		return Credential{}, err
	}
	sealed, err := r.box.Seal(raw)
	if err != nil {
		return Credential{}, err
	}
	return one[Credential](r.pool.Query(ctx,
		"INSERT INTO snmp_credentials(tenant_id, name, version, secret_enc) VALUES($1,$2,$3,$4) RETURNING "+credCols,
		c.TenantID, c.Name, c.Auth.Version, sealed))
}

// Get returns a credential in the scope without secrets.
func (r *Credentials) Get(ctx context.Context, sc Scope, id int64) (Credential, error) {
	all, ids := sc.args()
	return one[Credential](r.pool.Query(ctx,
		"SELECT "+credCols+" FROM snmp_credentials WHERE id=$1 AND ($2::bool OR tenant_id = ANY($3))", id, all, ids))
}

// List returns credentials in the scope without secrets.
func (r *Credentials) List(ctx context.Context, sc Scope) ([]Credential, error) {
	all, ids := sc.args()
	return many[Credential](r.pool.Query(ctx,
		"SELECT "+credCols+" FROM snmp_credentials WHERE ($1::bool OR tenant_id = ANY($2)) ORDER BY tenant_id, name", all, ids))
}

// Delete removes a credential in the scope.
func (r *Credentials) Delete(ctx context.Context, sc Scope, id int64) error {
	all, ids := sc.args()
	tag, err := r.pool.Exec(ctx, "DELETE FROM snmp_credentials WHERE id=$1 AND ($2::bool OR tenant_id = ANY($3))", id, all, ids)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// Reveal decrypts a credential for the poller. It is unscoped on purpose and
// must never be reachable from an HTTP handler.
func (r *Credentials) Reveal(ctx context.Context, id int64) (snmpx.Auth, error) {
	var sealed string
	if err := r.pool.QueryRow(ctx, "SELECT secret_enc FROM snmp_credentials WHERE id=$1", id).Scan(&sealed); err != nil {
		return snmpx.Auth{}, notFound(err)
	}
	raw, err := r.box.Open(sealed)
	if err != nil {
		return snmpx.Auth{}, err
	}
	var a snmpx.Auth
	return a, json.Unmarshal(raw, &a)
}
