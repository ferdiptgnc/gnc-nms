// Package testutil holds helpers shared by integration tests.
package testutil

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gncnms/internal/db"
)

// AdminURL is the maintenance database URL used to create per-test databases.
func AdminURL() string {
	if v := os.Getenv("GNC_TEST_PG"); v != "" {
		return v
	}
	return "postgres://postgres@127.0.0.1:5433/postgres?sslmode=disable"
}

// NewDB creates a fresh migrated database for one test and drops it on cleanup.
// The test is skipped when PostgreSQL is unreachable.
func NewDB(t testing.TB) *pgxpool.Pool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	admin, err := pgx.Connect(ctx, AdminURL())
	if err != nil {
		t.Skipf("postgres unavailable (%v); run scripts/dev-db.sh", err)
	}
	name := fmt.Sprintf("gnc_test_%d", rand.Int64N(1<<40))
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	cfg, _ := pgx.ParseConfig(AdminURL())
	url := fmt.Sprintf("postgres://%s@%s:%d/%s?sslmode=disable", cfg.User, cfg.Host, cfg.Port, name)
	pool, err := db.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = admin.Exec(c, "DROP DATABASE "+name+" WITH (FORCE)")
		_ = admin.Close(c)
	})
	return pool
}
