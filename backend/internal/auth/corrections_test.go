package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"ziflo/backend/internal/db"
	"ziflo/backend/migrations"
)

var correctionsTestDBSeq atomic.Int64

// correctionsTestStore opens the throwaway Postgres, creates an isolated
// database for this test (parallel `go test ./...` runs other packages
// against the same server), migrates it, and returns a store. Same skip/fail
// contract as the other auth store tests: skip when
// ZIFLO_TEST_DATABASE_URL is unset off CI, fail when it is unset on CI.
func correctionsTestStore(t *testing.T) *Store {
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
	dbName := fmt.Sprintf("ziflo_t9_%d_%d", time.Now().UnixNano(), correctionsTestDBSeq.Add(1))
	quoted := pgx.Identifier{dbName}.Sanitize()
	if _, err := admin.Exec(ctx, `create database `+quoted); err != nil {
		admin.Close()
		t.Fatalf("create database: %v", err)
	}
	poolCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		admin.Close()
		t.Fatalf("parse DSN: %v", err)
	}
	poolCfg.ConnConfig.Database = dbName
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		admin.Close()
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(func() {
		pool.Close()
		dropCtx, dropCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer dropCancel()
		if _, err := admin.Exec(dropCtx, `drop database `+quoted); err != nil {
			t.Logf("drop database %s: %v", dbName, err)
		}
		admin.Close()
	})
	if err := db.Migrate(ctx, pool, migrations.FS); err != nil {
		t.Fatalf("db.Migrate: %v", err)
	}
	return NewStore(pool)
}

func correctionsTestUser(t *testing.T, s *Store, ctx context.Context) User {
	t.Helper()
	n := testEmailSeq.Add(1)
	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	u, err := s.CreateUser(ctx, fmt.Sprintf("corr-%d@example.com", n), hash, "Corr User")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	return *u
}

func TestSingleUpsertIsIdempotentOnNormalizedHash(t *testing.T) {
	ctx := context.Background()
	s := correctionsTestStore(t)
	u := correctionsTestUser(t, s, ctx)

	first, err := s.UpsertCorrection(ctx, u.ID, Correction{
		Original:  " café ",
		Corrected: "cafe",
	})
	if err != nil {
		t.Fatalf("first UpsertCorrection: %v", err)
	}
	// Same words, NFC combining form without padding: normalizes identically.
	second, err := s.UpsertCorrection(ctx, u.ID, Correction{
		Original:  "café",
		Corrected: "cafe",
	})
	if err != nil {
		t.Fatalf("second UpsertCorrection: %v", err)
	}
	if first.ID != second.ID {
		t.Fatalf("upsert ids differ: %v vs %v, want one row", first.ID, second.ID)
	}
	if n, err := s.CountCorrections(ctx, u.ID); err != nil || n != 1 {
		t.Fatalf("CountCorrections = %d, %v; want 1", n, err)
	}
	if second.Original != "café" {
		t.Fatalf("stored original = %q, want NFC-trimmed %q", second.Original, "café")
	}
}

func TestBulkMigrationRollsBackOnFailure(t *testing.T) {
	ctx := context.Background()
	s := correctionsTestStore(t)
	u := correctionsTestUser(t, s, ctx)

	bad := Correction{Original: "ok", Corrected: "ok"}
	invalid := Correction{Original: strings.Repeat("x", 501), Corrected: "ok"}
	if err := s.MigrateCorrections(ctx, u.ID, []Correction{bad, invalid}); !errors.Is(err, ErrInvalidCorrection) {
		t.Fatalf("MigrateCorrections with over-long item = %v, want ErrInvalidCorrection", err)
	}
	// Nothing persisted: no rows AND no marker, so a retry can succeed.
	if n, err := s.CountCorrections(ctx, u.ID); err != nil || n != 0 {
		t.Fatalf("CountCorrections after failed migrate = %d, %v; want 0", n, err)
	}
	if migrated, err := s.IsCorrectionsMigrated(ctx, u.ID); err != nil || migrated {
		t.Fatalf("IsCorrectionsMigrated after failed migrate = %v, %v; want false", migrated, err)
	}
	if err := s.MigrateCorrections(ctx, u.ID, []Correction{
		{Original: "one", Corrected: "one!"},
		{Original: "two", Corrected: "two!"},
	}); err != nil {
		t.Fatalf("retry MigrateCorrections: %v", err)
	}
	if n, err := s.CountCorrections(ctx, u.ID); err != nil || n != 2 {
		t.Fatalf("CountCorrections after retry = %d, %v; want 2", n, err)
	}
	if migrated, err := s.IsCorrectionsMigrated(ctx, u.ID); err != nil || !migrated {
		t.Fatalf("IsCorrectionsMigrated after retry = %v, %v; want true", migrated, err)
	}
}

func TestSecondBulkMigrationReturnsAlreadyMigrated(t *testing.T) {
	ctx := context.Background()
	s := correctionsTestStore(t)
	u := correctionsTestUser(t, s, ctx)

	if err := s.MigrateCorrections(ctx, u.ID, []Correction{{Original: "a", Corrected: "b"}}); err != nil {
		t.Fatalf("first MigrateCorrections: %v", err)
	}
	if err := s.MigrateCorrections(ctx, u.ID, []Correction{{Original: "totally", Corrected: "different"}}); !errors.Is(err, ErrAlreadyMigrated) {
		t.Fatalf("second MigrateCorrections = %v, want ErrAlreadyMigrated", err)
	}
	if n, err := s.CountCorrections(ctx, u.ID); err != nil || n != 1 {
		t.Fatalf("CountCorrections = %d, %v; want 1 (second bulk inserted nothing)", n, err)
	}
}

func TestCorrectionCapRejectsNotEvicts(t *testing.T) {
	ctx := context.Background()
	s := correctionsTestStore(t)
	u := correctionsTestUser(t, s, ctx)

	for i := 0; i < MaxCorrectionsPerUser; i++ {
		if _, err := s.UpsertCorrection(ctx, u.ID, Correction{
			Original:  fmt.Sprintf("original-%04d", i),
			Corrected: fmt.Sprintf("corrected-%04d", i),
		}); err != nil {
			t.Fatalf("fill upsert %d: %v", i, err)
		}
	}
	if n, err := s.CountCorrections(ctx, u.ID); err != nil || n != MaxCorrectionsPerUser {
		t.Fatalf("CountCorrections = %d, %v; want %d", n, err, MaxCorrectionsPerUser)
	}
	if _, err := s.UpsertCorrection(ctx, u.ID, Correction{Original: "one too many", Corrected: "x"}); !errors.Is(err, ErrCorrectionLimit) {
		t.Fatalf("over-cap UpsertCorrection = %v, want ErrCorrectionLimit", err)
	}
	if n, err := s.CountCorrections(ctx, u.ID); err != nil || n != MaxCorrectionsPerUser {
		t.Fatalf("CountCorrections after rejected POST = %d, %v; want %d (nothing evicted)", n, err, MaxCorrectionsPerUser)
	}
	// Updating an existing row at the cap is still allowed.
	if _, err := s.UpsertCorrection(ctx, u.ID, Correction{
		Original:    "original-0000",
		Corrected:   "corrected-0000",
		Explanation: "now with an explanation",
	}); err != nil {
		t.Fatalf("update-at-cap UpsertCorrection: %v", err)
	}
	if n, err := s.CountCorrections(ctx, u.ID); err != nil || n != MaxCorrectionsPerUser {
		t.Fatalf("CountCorrections after update = %d, %v; want %d", n, err, MaxCorrectionsPerUser)
	}
}

func TestDeleteNeverResurrectsViaBulk(t *testing.T) {
	ctx := context.Background()
	s := correctionsTestStore(t)
	u := correctionsTestUser(t, s, ctx)

	a, err := s.UpsertCorrection(ctx, u.ID, Correction{Original: "doomed", Corrected: "doomed!"})
	if err != nil {
		t.Fatalf("seed UpsertCorrection: %v", err)
	}
	if err := s.MigrateCorrections(ctx, u.ID, []Correction{{Original: "keeper", Corrected: "keeper!"}}); err != nil {
		t.Fatalf("MigrateCorrections: %v", err)
	}
	if err := s.DeleteCorrection(ctx, u.ID, a.ID); err != nil {
		t.Fatalf("DeleteCorrection: %v", err)
	}
	// A stale second bulk PUT must report AlreadyMigrated, never re-insert.
	stale := []Correction{{Original: "doomed", Corrected: "doomed!"}, {Original: "keeper", Corrected: "keeper!"}}
	if err := s.MigrateCorrections(ctx, u.ID, stale); !errors.Is(err, ErrAlreadyMigrated) {
		t.Fatalf("stale MigrateCorrections = %v, want ErrAlreadyMigrated", err)
	}
	got, err := s.ListCorrections(ctx, u.ID)
	if err != nil {
		t.Fatalf("ListCorrections: %v", err)
	}
	if len(got) != 1 || got[0].Original != "keeper" {
		t.Fatalf("ListCorrections = %+v, want only the keeper (no resurrection)", got)
	}
}

func TestCorrectionValidationRejectsBeforeSQL(t *testing.T) {
	ctx := context.Background()
	s := correctionsTestStore(t)
	u := correctionsTestUser(t, s, ctx)

	cases := map[string]Correction{
		"empty original":        {Original: "   ", Corrected: "x"},
		"empty corrected":       {Original: "x", Corrected: "  "},
		"original over 500":     {Original: strings.Repeat("o", 501), Corrected: "x"},
		"corrected over 500":    {Original: "x", Corrected: strings.Repeat("c", 501)},
		"explanation over 2000": {Original: "x", Corrected: "y", Explanation: strings.Repeat("e", 2001)},
		"extra over 2048":       {Original: "x", Corrected: "y", Extra: []byte(`"` + strings.Repeat("e", 2048) + `"`)},
		"extra invalid JSON":    {Original: "x", Corrected: "y", Extra: []byte(`{oops`)},
	}
	for name, c := range cases {
		if _, err := s.UpsertCorrection(ctx, u.ID, c); !errors.Is(err, ErrInvalidCorrection) {
			t.Errorf("%s: UpsertCorrection = %v, want ErrInvalidCorrection (never a raw 500)", name, err)
		}
	}
	many := make([]Correction, MaxBulkCorrections+1)
	for i := range many {
		many[i] = Correction{Original: fmt.Sprintf("bulk-%d", i), Corrected: "x"}
	}
	if err := s.MigrateCorrections(ctx, u.ID, many); !errors.Is(err, ErrInvalidCorrection) {
		t.Errorf("201-item bulk: MigrateCorrections = %v, want ErrInvalidCorrection", err)
	}
	if n, err := s.CountCorrections(ctx, u.ID); err != nil || n != 0 {
		t.Errorf("CountCorrections after validation failures = %d, %v; want 0", n, err)
	}
	if migrated, err := s.IsCorrectionsMigrated(ctx, u.ID); err != nil || migrated {
		t.Errorf("IsCorrectionsMigrated after validation failures = %v, %v; want false", migrated, err)
	}
}

func TestDeleteCorrectionMissing(t *testing.T) {
	ctx := context.Background()
	s := correctionsTestStore(t)
	u := correctionsTestUser(t, s, ctx)

	if err := s.DeleteCorrection(ctx, u.ID, uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteCorrection missing = %v, want ErrNotFound", err)
	}
}

// A SQL CHECK failure (23514, e.g. a near-limit extra that passes the Go
// byte check but trips pg_column_size) maps to ErrInvalidCorrection — 400,
// never a raw 500. Other errors pass through untouched.
func TestMapCheckViolation(t *testing.T) {
	check := &pgconn.PgError{Code: "23514", ConstraintName: "saved_corrections_extra_check"}
	if err := mapCheckViolation("op", check); !errors.Is(err, ErrInvalidCorrection) {
		t.Fatalf("23514 maps to %v, want ErrInvalidCorrection", err)
	}
	other := &pgconn.PgError{Code: "23502"}
	if err := mapCheckViolation("op", other); errors.Is(err, ErrInvalidCorrection) {
		t.Fatalf("23502 maps to %v, want passthrough (stay loud)", err)
	}
}
