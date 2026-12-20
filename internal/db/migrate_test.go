package db_test

import (
	"context"
	"path/filepath"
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
	files, err := filepath.Glob("migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("migration files: %v %v", files, err)
	}
	if n != len(files) {
		t.Fatalf("schema_migrations rows = %d, want %d (one per file)", n, len(files))
	}
}
