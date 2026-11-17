package auth

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"ziflo/backend/internal/db"
	"ziflo/backend/migrations"
)

var usageTestDBSeq atomic.Int64

// usageTestStore opens the throwaway Postgres, creates an isolated database
// for this test (parallel `go test ./...` runs other packages against the
// same server), migrates it, and returns a store. Same skip/fail contract as
// the other auth store tests: skip when ZIFLO_TEST_DATABASE_URL is unset off
// CI, fail when it is unset on CI.
func usageTestStore(t *testing.T) *Store {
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
	dbName := fmt.Sprintf("ziflo_t10_%d_%d", time.Now().UnixNano(), usageTestDBSeq.Add(1))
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

func usageTestUser(t *testing.T, s *Store, ctx context.Context) User {
	t.Helper()
	n := testEmailSeq.Add(1)
	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	u, err := s.CreateUser(ctx, fmt.Sprintf("usage-%d@example.com", n), hash, "Usage User")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	return *u
}

func TestChargeCallIsAtomicUnderConcurrency(t *testing.T) {
	ctx := context.Background()
	s := usageTestStore(t)
	u := usageTestUser(t, s, ctx)
	day := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)

	// Limit 1: two concurrent ChargeCall must yield exactly one success and
	// one ErrQuotaExceeded — the check and the increment are one statement.
	type result struct {
		usage Usage
		err   error
	}
	results := make(chan result, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			usg, err := s.ChargeCall(ctx, u.ID, day, 1, 240)
			results <- result{usg, err}
		}()
	}
	wg.Wait()
	close(results)

	var ok, quota int
	for r := range results {
		switch {
		case r.err == nil:
			ok++
			if r.usage.DailyCalls != 1 || r.usage.DailyMinutes != 1 {
				t.Fatalf("charged usage = %+v, want {DailyCalls:1 DailyMinutes:1}", r.usage)
			}
		case errors.Is(r.err, ErrQuotaExceeded):
			quota++
		default:
			t.Fatalf("ChargeCall concurrent = %v, want nil or ErrQuotaExceeded", r.err)
		}
	}
	if ok != 1 || quota != 1 {
		t.Fatalf("concurrent limit=1: ok=%d quota=%d, want exactly 1 and 1", ok, quota)
	}
}

func TestQuotaPinnedAcrossUTCMidnight(t *testing.T) {
	ctx := context.Background()
	s := usageTestStore(t)
	u := usageTestUser(t, s, ctx)
	day := time.Date(2026, 11, 17, 23, 50, 0, 0, time.UTC)

	// Charge on day D: one call, first minute up front.
	charged, err := s.ChargeCall(ctx, u.ID, day, 50, 240)
	if err != nil {
		t.Fatalf("ChargeCall: %v", err)
	}
	if charged.DailyCalls != 1 || charged.DailyMinutes != 1 {
		t.Fatalf("charged = %+v, want {DailyCalls:1 DailyMinutes:1}", charged)
	}

	// A heartbeat pinned to D (even if wall-clock has crossed UTC midnight)
	// still increments D and admits the minute.
	ok, err := s.HeartbeatMinute(ctx, u.ID, day, 240)
	if err != nil {
		t.Fatalf("HeartbeatMinute pinned: %v", err)
	}
	if !ok {
		t.Fatal("HeartbeatMinute pinned to D = false, want true (quota remains)")
	}
	got, err := s.Usage(ctx, u.ID, day, 50, 240)
	if err != nil {
		t.Fatalf("Usage D: %v", err)
	}
	if got.DailyCalls != 1 || got.DailyMinutes != 2 {
		t.Fatalf("Usage D = %+v, want {DailyCalls:1 DailyMinutes:2}", got)
	}

	// A lookup for D+1 shows a clean slate: no new-row miss at midnight.
	next, err := s.Usage(ctx, u.ID, day.Add(24*time.Hour), 50, 240)
	if err != nil {
		t.Fatalf("Usage D+1: %v", err)
	}
	if next.DailyCalls != 0 || next.DailyMinutes != 0 {
		t.Fatalf("Usage D+1 = %+v, want zeros", next)
	}
	if next.CallsLeft != 50 || next.MinutesLeft != 240 {
		t.Fatalf("Usage D+1 left = %+v, want full budgets", next)
	}
}

func TestHeartbeatNeverOvershoots(t *testing.T) {
	ctx := context.Background()
	s := usageTestStore(t)
	u := usageTestUser(t, s, ctx)
	day := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)

	// Seed a row with only 30s left under a 240-minute cap.
	const limitSeconds = int64(240 * 60)
	if _, err := s.pool.Exec(ctx,
		`insert into call_usage (user_id, day, calls, call_seconds) values ($1, $2::date, 3, $3)`,
		u.ID.String(), day.UTC().Format("2006-01-02"), limitSeconds-30); err != nil {
		t.Fatalf("seed usage row: %v", err)
	}

	ok, err := s.HeartbeatMinute(ctx, u.ID, day, 240)
	if err != nil {
		t.Fatalf("HeartbeatMinute: %v", err)
	}
	if ok {
		t.Fatal("HeartbeatMinute with 30s left = true, want false (never overshoot)")
	}
	var seconds int64
	if err := s.pool.QueryRow(ctx,
		`select call_seconds from call_usage where user_id=$1 and day=$2::date`,
		u.ID.String(), day.UTC().Format("2006-01-02")).Scan(&seconds); err != nil {
		t.Fatalf("read call_seconds: %v", err)
	}
	if seconds != limitSeconds-30 {
		t.Fatalf("call_seconds = %d, want %d (unchanged)", seconds, limitSeconds-30)
	}
}

func TestRefundIsIdempotent(t *testing.T) {
	ctx := context.Background()
	s := usageTestStore(t)
	u := usageTestUser(t, s, ctx)
	day := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)

	if _, err := s.ChargeCall(ctx, u.ID, day, 50, 240); err != nil {
		t.Fatalf("ChargeCall: %v", err)
	}
	if err := s.RefundCall(ctx, u.ID, day); err != nil {
		t.Fatalf("first RefundCall: %v", err)
	}
	afterFirst, err := s.Usage(ctx, u.ID, day, 50, 240)
	if err != nil {
		t.Fatalf("Usage after refund: %v", err)
	}
	if afterFirst.DailyCalls != 0 || afterFirst.DailyMinutes != 0 {
		t.Fatalf("Usage after refund = %+v, want zeros", afterFirst)
	}
	// A second refund is a no-op: the counters clamp at zero, never negative.
	if err := s.RefundCall(ctx, u.ID, day); err != nil {
		t.Fatalf("second RefundCall: %v", err)
	}
	afterSecond, err := s.Usage(ctx, u.ID, day, 50, 240)
	if err != nil {
		t.Fatalf("Usage after second refund: %v", err)
	}
	if afterSecond.DailyCalls != 0 || afterSecond.DailyMinutes != 0 {
		t.Fatalf("Usage after second refund = %+v, want zeros (no double refund)", afterSecond)
	}
}

func TestRefundGuardDecrementsExactlyOnce(t *testing.T) {
	ctx := context.Background()
	s := usageTestStore(t)
	day := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)

	// History > 1: the GREATEST clamp alone would let a duplicate refund
	// over-decrement (2 -> 0). The guard must stop the second attempt.
	u := usageTestUser(t, s, ctx)
	for i := 0; i < 2; i++ {
		if _, err := s.ChargeCall(ctx, u.ID, day, 50, 240); err != nil {
			t.Fatalf("ChargeCall %d: %v", i, err)
		}
	}
	var g RefundGuard
	if ran, err := g.Do(ctx, s, u.ID, day); err != nil || !ran {
		t.Fatalf("first guard Do = (%v, %v), want (true, nil)", ran, err)
	}
	if ran, err := g.Do(ctx, s, u.ID, day); err != nil || ran {
		t.Fatalf("second guard Do = (%v, %v), want (false, nil)", ran, err)
	}
	got, err := s.Usage(ctx, u.ID, day, 50, 240)
	if err != nil {
		t.Fatalf("Usage: %v", err)
	}
	if got.DailyCalls != 1 || got.DailyMinutes != 1 {
		t.Fatalf("Usage after guarded double refund = %+v, want one charge left", got)
	}

	// Concurrent attempts still run exactly once.
	u2 := usageTestUser(t, s, ctx)
	if _, err := s.ChargeCall(ctx, u2.ID, day, 50, 240); err != nil {
		t.Fatalf("ChargeCall u2: %v", err)
	}
	var g2 RefundGuard
	type result struct {
		ran bool
		err error
	}
	results := make(chan result, 8)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ran, err := g2.Do(ctx, s, u2.ID, day)
			results <- result{ran, err}
		}()
	}
	wg.Wait()
	close(results)
	var ran int
	for r := range results {
		if r.err != nil {
			t.Fatalf("concurrent guard Do err = %v, want nil", r.err)
		}
		if r.ran {
			ran++
		}
	}
	if ran != 1 {
		t.Fatalf("concurrent guard ran %d times, want exactly 1", ran)
	}
	got2, err := s.Usage(ctx, u2.ID, day, 50, 240)
	if err != nil {
		t.Fatalf("Usage u2: %v", err)
	}
	if got2.DailyCalls != 0 || got2.DailyMinutes != 0 {
		t.Fatalf("Usage u2 = %+v, want zeros (one refund landed)", got2)
	}
}

func TestWarningUsesTheSmallerRemainingBudget(t *testing.T) {
	// maxCall=900, minutesLeft=2 => warning after min(840, 120-60)=60s.
	if got := WarningAfter(900, 2); got != 60*time.Second {
		t.Fatalf("WarningAfter(900, 2) = %v, want 60s", got)
	}
	// The other direction: the call cap binds, not the daily budget.
	if got := WarningAfter(120, 10); got != 60*time.Second {
		t.Fatalf("WarningAfter(120, 10) = %v, want 60s (min(60, 540))", got)
	}
}
