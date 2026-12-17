package db_test

import (
	"context"
	"testing"

	"gncnms/internal/db"
	"gncnms/internal/testutil"
)

func TestMigrateIdempotent(t *testing.T) {
	pool := testutil.NewDB(t) // already migrated once
	ctx := context.Background()
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	var n int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM schema_migrations").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("schema_migrations rows = %d, want 1", n)
	}
}
