package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"gncnms/internal/store"
)

// SessionTTL is how long a session lasts after its last use.
const SessionTTL = 7 * 24 * time.Hour

// ErrNoSession is returned for unknown, expired or deleted tokens.
var ErrNoSession = errors.New("no valid session")

// Sessions stores login sessions and API tokens as SHA-256 hashes.
type Sessions struct{ pool *pgxpool.Pool }

// NewSessions returns a session store.
func NewSessions(pool *pgxpool.Pool) *Sessions { return &Sessions{pool: pool} }

func newToken() (string, []byte, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	tok := base64.RawURLEncoding.EncodeToString(b)
	return tok, hashToken(tok), nil
}

func hashToken(tok string) []byte {
	h := sha256.Sum256([]byte(tok))
	return h[:]
}

// Create starts a session for a user and returns its token.
func (s *Sessions) Create(ctx context.Context, userID int64) (string, error) {
	tok, h, err := newToken()
	if err != nil {
		return "", err
	}
	_, err = s.pool.Exec(ctx, "INSERT INTO sessions(token_hash, user_id, expires_at) VALUES($1,$2,$3)",
		h, userID, time.Now().Add(SessionTTL))
	return tok, err
}

// Lookup returns the user id of a valid session and slides its expiry.
func (s *Sessions) Lookup(ctx context.Context, tok string) (store.User, error) {
	u, _, err := s.lookup(ctx, tok)
	return u, err
}

// lookup is Lookup that also reports whether the expiry was renewed, which
// happens at most once per hour.
func (s *Sessions) lookup(ctx context.Context, tok string) (store.User, bool, error) {
	h := hashToken(tok)
	var id int64
	var due bool
	err := s.pool.QueryRow(ctx, `SELECT user_id, expires_at < now() + make_interval(secs => $2) - interval '1 hour'
		FROM sessions WHERE token_hash=$1 AND expires_at > now()`, h, SessionTTL.Seconds()).Scan(&id, &due)
	if err != nil {
		return store.User{}, false, ErrNoSession
	}
	if !due {
		return store.User{ID: id}, false, nil
	}
	// The condition is repeated so that of two requests only one renews.
	tag, err := s.pool.Exec(ctx, `UPDATE sessions SET expires_at = now() + make_interval(secs => $2)
		WHERE token_hash=$1 AND expires_at < now() + make_interval(secs => $2) - interval '1 hour'`, h, SessionTTL.Seconds())
	// A failed renewal must not end a session that is still valid.
	if err != nil {
		slog.Warn("auth: renew session", "user", id, "err", err)
		return store.User{ID: id}, false, nil
	}
	return store.User{ID: id}, tag.RowsAffected() > 0, nil
}

// Delete ends a session.
func (s *Sessions) Delete(ctx context.Context, tok string) error {
	_, err := s.pool.Exec(ctx, "DELETE FROM sessions WHERE token_hash=$1", hashToken(tok))
	return err
}

// CreateAPIToken issues a long-lived bearer token for integrations.
func (s *Sessions) CreateAPIToken(ctx context.Context, userID int64, name string) (string, error) {
	tok, h, err := newToken()
	if err != nil {
		return "", err
	}
	_, err = s.pool.Exec(ctx, "INSERT INTO api_tokens(user_id, name, token_hash) VALUES($1,$2,$3)", userID, name, h)
	return "gnc_" + tok, err
}

// LookupAPIToken resolves a bearer token to a user id.
func (s *Sessions) LookupAPIToken(ctx context.Context, tok string) (int64, error) {
	if len(tok) < 4 || tok[:4] != "gnc_" {
		return 0, ErrNoSession
	}
	var id int64
	err := s.pool.QueryRow(ctx, "UPDATE api_tokens SET last_used_at=now() WHERE token_hash=$1 RETURNING user_id",
		hashToken(tok[4:])).Scan(&id)
	if err != nil {
		return 0, ErrNoSession
	}
	return id, nil
}

// EndAllForUser ends every session of a user except the one whose token is
// keep (empty keeps none). Used after a password change or reset.
func (s *Sessions) EndAllForUser(ctx context.Context, userID int64, keep string) error {
	_, err := s.pool.Exec(ctx, "DELETE FROM sessions WHERE user_id=$1 AND token_hash <> $2", userID, hashToken(keep))
	return err
}
