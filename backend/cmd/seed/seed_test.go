package main

import (
	"bytes"
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"ziflo/backend/internal/auth"
	"ziflo/backend/internal/db"
	"ziflo/backend/migrations"
)

// Seeder contract (design §10): env-only password, ZIFLO_ENV=dev explicit,
// CI refusal, idempotent upserts (two users, three corrections each), a
// 24-hour Google-only session whose raw token lands in a 0600 file, never
// stdout.

const testSeedPassword = "correct horse battery staple"

var seederDBSeq int64

// seedTestPool creates an isolated, migrated throwaway database following the
// same per-test pattern as the other packages.
func seedTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("ZIFLO_TEST_DATABASE_URL")
	if dsn == "" {
		if os.Getenv("CI") == "true" {
			t.Fatal("ZIFLO_TEST_DATABASE_URL is required in CI")
		}
		t.Skip("ZIFLO_TEST_DATABASE_URL unset; skipping (non-CI)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	adminCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse DSN: %v", err)
	}
	adminCfg.ConnConfig.Database = "postgres"
	admin, err := pgxpool.NewWithConfig(ctx, adminCfg)
	if err != nil {
		t.Fatalf("admin pool: %v", err)
	}
	name := "ziflo_seed_" + time.Now().Format("20060102150405") + "_" + itoa(seederDBSeq+1)
	seederDBSeq++
	quoted := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(ctx, `create database `+quoted); err != nil {
		admin.Close()
		t.Fatalf("create database: %v", err)
	}
	poolCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		admin.Close()
		t.Fatalf("parse pool DSN: %v", err)
	}
	poolCfg.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		admin.Close()
		t.Fatalf("test pool: %v", err)
	}
	t.Cleanup(func() {
		pool.Close()
		dropCtx, dropCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer dropCancel()
		if _, err := admin.Exec(dropCtx, `drop database `+quoted); err != nil {
			t.Logf("drop database %s: %v", name, err)
		}
		admin.Close()
	})
	if err := db.Migrate(ctx, pool, migrations.FS); err != nil {
		t.Fatalf("db.Migrate: %v", err)
	}
	return pool
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func TestSeederIsIdempotentAndRefusesCI(t *testing.T) {
	// Fail-closed checks need no database at all.
	if err := (Options{Env: "dev", CI: "true", SeedPassword: "pw", DatabaseURL: "x", SessionFile: "x"}).validate(); err == nil {
		t.Fatal("CI=true must be refused")
	}
	if err := (Options{Env: "prod", SeedPassword: "pw", DatabaseURL: "x", SessionFile: "x"}).validate(); err == nil {
		t.Fatal("non-dev ZIFLO_ENV must be refused")
	}
	if err := (Options{Env: "dev", SeedPassword: "", DatabaseURL: "x", SessionFile: "x"}).validate(); err == nil {
		t.Fatal("empty seed password must be refused")
	}

	pool := seedTestPool(t)
	store := auth.NewStore(pool)
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), ".seed-session")
	opts := Options{SeedPassword: testSeedPassword, SessionFile: file}

	// Capture logs around the first run: the raw token must never be printed.
	var logs bytes.Buffer
	orig := log.Writer()
	log.SetOutput(&logs)
	first, err := seedDB(ctx, pool, opts)
	log.SetOutput(orig)
	if err != nil {
		t.Fatalf("first seedDB: %v", err)
	}
	if first.SessionToken == "" {
		t.Fatal("first run returned an empty session token")
	}
	if strings.Contains(logs.String(), first.SessionToken) {
		t.Fatal("seeder printed the raw session token to logs")
	}

	// File is mode 0600 and holds exactly the returned token.
	info, err := os.Stat(file)
	if err != nil {
		t.Fatalf("stat session file: %v", err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("session file mode = %o, want 600", info.Mode().Perm())
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("read session file: %v", err)
	}
	if strings.TrimSpace(string(data)) != first.SessionToken {
		t.Fatal("session file does not hold the raw token")
	}

	// The token resolves to the Google-only seed user's session with a
	// ~24h absolute expiry.
	sess, err := store.LookupSession(ctx, first.SessionToken, time.Now().UTC())
	if err != nil {
		t.Fatalf("LookupSession: %v", err)
	}
	if sess.UserID != first.GoogleUserID {
		t.Fatalf("session user = %s, want google seed %s", sess.UserID, first.GoogleUserID)
	}
	if d := time.Until(sess.AbsoluteExpiresAt); d < 23*time.Hour || d > 24*time.Hour {
		t.Fatalf("absolute expiry in %v, want ~24h", d)
	}
	if d := time.Until(sess.ExpiresAt); d < 23*time.Hour || d > 24*time.Hour {
		t.Fatalf("session expiry in %v, want ~24h", d)
	}

	// Password-only user's hash verifies the env-supplied password.
	var pwHash *string
	if err := pool.QueryRow(ctx, `select password_hash from users where id=$1`, first.PasswordUserID.String()).Scan(&pwHash); err != nil {
		t.Fatalf("read password hash: %v", err)
	}
	if pwHash == nil || !auth.VerifyPassword(*pwHash, testSeedPassword) {
		t.Fatal("password seed hash does not verify ZIFLO_SEED_PASSWORD")
	}
	// Google-only seed has a null password hash.
	var gHash *string
	if err := pool.QueryRow(ctx, `select password_hash from users where id=$1`, first.GoogleUserID.String()).Scan(&gHash); err != nil {
		t.Fatalf("read google hash: %v", err)
	}
	if gHash != nil {
		t.Fatal("google-only seed must have a null password hash")
	}

	assertSeedShape(t, pool, first)

	// Second run: ids stable, still exactly 3 corrections each, no pile-up.
	second, err := seedDB(ctx, pool, opts)
	if err != nil {
		t.Fatalf("second seedDB: %v", err)
	}
	if second.PasswordUserID != first.PasswordUserID || second.GoogleUserID != first.GoogleUserID {
		t.Fatalf("ids changed on re-seed: %s/%s -> %s/%s",
			first.PasswordUserID, first.GoogleUserID, second.PasswordUserID, second.GoogleUserID)
	}
	assertSeedShape(t, pool, second)
}

func assertSeedShape(t *testing.T, pool *pgxpool.Pool, res *Result) {
	t.Helper()
	ctx := context.Background()
	var users int
	if err := pool.QueryRow(ctx, `select count(*) from users`).Scan(&users); err != nil {
		t.Fatalf("count users: %v", err)
	}
	if users != 2 {
		t.Fatalf("users = %d, want 2", users)
	}
	var sessions int
	if err := pool.QueryRow(ctx, `select count(*) from sessions where user_id=$1`, res.GoogleUserID.String()).Scan(&sessions); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if sessions != 1 {
		t.Fatalf("google seed sessions = %d, want 1", sessions)
	}
	store := auth.NewStore(pool)
	for _, id := range []uuid.UUID{res.PasswordUserID, res.GoogleUserID} {
		items, err := store.ListCorrections(ctx, id)
		if err != nil {
			t.Fatalf("ListCorrections %s: %v", id, err)
		}
		if len(items) != 3 {
			t.Fatalf("corrections for %s = %d, want 3", id, len(items))
		}
	}
}

// run is the full entry point: an invalid env is refused before any DB work.
func TestSeederRunRefusesBadEnvBeforeDB(t *testing.T) {
	if _, err := run(context.Background(), Options{
		Env: "prod", CI: "false", SeedPassword: testSeedPassword,
		DatabaseURL: "postgres://invalid", SessionFile: "ignored",
	}); err == nil {
		t.Fatal("run with non-dev env must be refused before DB access")
	}
}
