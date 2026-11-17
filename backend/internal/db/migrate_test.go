package db

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"ziflo/backend/migrations"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("ZIFLO_TEST_DATABASE_URL")
	if dsn == "" {
		if os.Getenv("CI") == "true" {
			t.Fatal("ZIFLO_TEST_DATABASE_URL is required in CI")
		}
		t.Skip("ZIFLO_TEST_DATABASE_URL unset; skipping (non-CI)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, err := Open(ctx, dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestMigrateCreatesAuthTables(t *testing.T) {
	ctx := context.Background()
	pool := testPool(t)
	if err := Migrate(ctx, pool, migrations.FS); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"users", "sessions", "user_preferences", "saved_corrections", "corrections_migrated", "call_usage", "schema_migrations"} {
		var n int
		if err := pool.QueryRow(ctx, `select count(*) from information_schema.tables where table_name=$1`, table).Scan(&n); err != nil {
			t.Fatalf("table check %s: %v", table, err)
		}
		if n != 1 {
			t.Fatalf("missing %s", table)
		}
	}
	// Cascade: deleting the user removes the usage row.
	var userID string
	if err := pool.QueryRow(ctx, `insert into users (email) values ('cascade.' || extract(epoch from now())::bigint || '@example.com') returning id`).Scan(&userID); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	if _, err := pool.Exec(ctx, `insert into call_usage (user_id, day, calls, call_seconds) values ($1, current_date, 1, 60)`, userID); err != nil {
		t.Fatalf("insert call_usage: %v", err)
	}
	if _, err := pool.Exec(ctx, `delete from users where id=$1`, userID); err != nil {
		t.Fatalf("delete user: %v", err)
	}
	var n int
	if err := pool.QueryRow(ctx, `select count(*) from call_usage where user_id=$1`, userID).Scan(&n); err != nil {
		t.Fatalf("cascade check: %v", err)
	}
	if n != 0 {
		t.Fatalf("cascade failed: %d call_usage rows remain after user delete", n)
	}
	// Second Migrate call is a no-op (schema_migrations holds 0001).
	if err := Migrate(ctx, pool, migrations.FS); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}
	var versions int
	if err := pool.QueryRow(ctx, `select count(*) from schema_migrations where version like '0001%'`).Scan(&versions); err != nil {
		t.Fatalf("schema_migrations check: %v", err)
	}
	if versions != 1 {
		t.Fatalf("expected exactly one 0001 migration row, got %d", versions)
	}
}
