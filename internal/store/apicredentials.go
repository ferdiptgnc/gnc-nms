package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"gncnms/internal/secret"
)

// TLS modes of a device API connection.
const TLSPinned, TLSPlain = "tls_pinned", "plain"

// APICredential is a named device API login. User and Password are only filled
// by Reveal.
type APICredential struct {
	ID        int64     `json:"id" db:"id"`
	TenantID  int64     `json:"tenant_id" db:"tenant_id"`
	Name      string    `json:"name" db:"name"`
	Kind      string    `json:"kind" db:"kind"` // "routeros"
	Port      int       `json:"port" db:"port"`
	TLSMode   string    `json:"tls_mode" db:"tls_mode"` // TLSPinned | TLSPlain
	CreatedAt time.Time `json:"created_at" db:"created_at"`
	User      string    `json:"-" db:"-"`
	Password  string    `json:"-" db:"-"`
}

// APICredentials is the device API credential repository.
type APICredentials struct {
	pool *pgxpool.Pool
	box  *secret.Box
}

// apiSecret is the sealed part of an APICredential.
type apiSecret struct {
	User     string `json:"user"`
	Password string `json:"password"`
}

const apiCredCols = "id, tenant_id, name, kind, port, tls_mode, created_at"

// Create seals the login and stores it. An empty Kind, TLSMode or Port takes
// the default.
func (r *APICredentials) Create(ctx context.Context, sc Scope, c APICredential) (APICredential, error) {
	if !sc.Allows(c.TenantID) {
		return APICredential{}, ErrNotFound
	}
	if c.Kind == "" {
		c.Kind = "routeros"
	}
	if c.TLSMode == "" {
		c.TLSMode = TLSPinned
	}
	if c.Port == 0 {
		c.Port = 8729
		if c.TLSMode == TLSPlain {
			c.Port = 8728
		}
	}
	if c.Name == "" || c.User == "" || c.Password == "" || c.Kind != "routeros" ||
		(c.TLSMode != TLSPinned && c.TLSMode != TLSPlain) || c.Port < 1 || c.Port > 65535 {
		return APICredential{}, ErrInvalid
	}
	raw, err := json.Marshal(apiSecret{User: c.User, Password: c.Password})
	if err != nil {
		return APICredential{}, err
	}
	sealed, err := r.box.Seal(raw)
	if err != nil {
		return APICredential{}, err
	}
	return one[APICredential](r.pool.Query(ctx,
		"INSERT INTO api_credentials(tenant_id, name, kind, secret_enc, port, tls_mode) VALUES($1,$2,$3,$4,$5,$6) RETURNING "+apiCredCols,
		c.TenantID, c.Name, c.Kind, sealed, c.Port, c.TLSMode))
}

// Get returns a credential in the scope without secrets.
func (r *APICredentials) Get(ctx context.Context, sc Scope, id int64) (APICredential, error) {
	all, ids := sc.args()
	return one[APICredential](r.pool.Query(ctx,
		"SELECT "+apiCredCols+" FROM api_credentials WHERE id=$1 AND ($2::bool OR tenant_id = ANY($3))", id, all, ids))
}

// List returns credentials in the scope without secrets.
func (r *APICredentials) List(ctx context.Context, sc Scope) ([]APICredential, error) {
	all, ids := sc.args()
	return many[APICredential](r.pool.Query(ctx,
		"SELECT "+apiCredCols+" FROM api_credentials WHERE ($1::bool OR tenant_id = ANY($2)) ORDER BY tenant_id, name", all, ids))
}

// Delete removes a credential in the scope.
func (r *APICredentials) Delete(ctx context.Context, sc Scope, id int64) error {
	all, ids := sc.args()
	tag, err := r.pool.Exec(ctx, "DELETE FROM api_credentials WHERE id=$1 AND ($2::bool OR tenant_id = ANY($3))", id, all, ids)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// Reveal returns a credential with its login decrypted, for the collector. It
// is unscoped on purpose and must never be reachable from an HTTP handler.
func (r *APICredentials) Reveal(ctx context.Context, id int64) (APICredential, error) {
	var c APICredential
	var sealed string
	if err := r.pool.QueryRow(ctx, "SELECT "+apiCredCols+", secret_enc FROM api_credentials WHERE id=$1", id).Scan(
		&c.ID, &c.TenantID, &c.Name, &c.Kind, &c.Port, &c.TLSMode, &c.CreatedAt, &sealed); err != nil {
		return APICredential{}, notFound(err)
	}
	raw, err := r.box.Open(sealed)
	if err != nil {
		return APICredential{}, err
	}
	var sec apiSecret
	if err := json.Unmarshal(raw, &sec); err != nil {
		return APICredential{}, err
	}
	c.User, c.Password = sec.User, sec.Password
	return c, nil
}
