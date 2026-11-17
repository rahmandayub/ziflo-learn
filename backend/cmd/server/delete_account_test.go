package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"ziflo/backend/internal/auth"
	"ziflo/backend/internal/db"
	"ziflo/backend/migrations"
)

// Account-deletion HTTP surface (design §7/§8): DELETE /me/account with the
// 10-minute fresh-login gate, password re-confirmation through the same
// limiter+sempahore family as login, CloseByUser on live calls, and cascades.

var deleteTestDBSeq atomic.Int64

// deleteTestSetup is authTestSetup plus the raw pool, so a test can age a
// session's authenticated_at or assert cascade rows directly. Same isolated
// per-test database pattern and skip/fail contract as the other cmd/server
// suites.
func deleteTestSetup(t *testing.T) (*pgxpool.Pool, *auth.Store, http.Handler) {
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
	dbName := fmt.Sprintf("ziflo_t12_%d_%d", time.Now().UnixNano(), deleteTestDBSeq.Add(1))
	quoted := pgx.Identifier{dbName}.Sanitize()
	if _, err := admin.Exec(ctx, `create database `+quoted); err != nil {
		admin.Close()
		t.Fatalf("create database: %v", err)
	}
	poolCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		admin.Close()
		t.Fatalf("parse pool DSN: %v", err)
	}
	poolCfg.ConnConfig.Database = dbName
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
			t.Logf("drop database %s: %v", dbName, err)
		}
		admin.Close()
	})
	if err := db.Migrate(ctx, pool, migrations.FS); err != nil {
		t.Fatalf("db.Migrate: %v", err)
	}
	store := auth.NewStore(pool)
	return pool, store, newHandler(testCfg(), nil, store)
}

func deleteCount(t *testing.T, pool *pgxpool.Pool, query string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("count rows (%s): %v", query, err)
	}
	return n
}

func registerDeleteUser(t *testing.T, h http.Handler, email string) *http.Cookie {
	t.Helper()
	rr := doAuthRequest(t, h, http.MethodPost, "/auth/register",
		`{"email":"`+email+`","password":"correct horse battery staple"}`, nil, true)
	if rr.Code != http.StatusCreated {
		t.Fatalf("register %s = %d, want 201 (body %q)", email, rr.Code, rr.Body.String())
	}
	return sessionCookieFrom(t, rr)
}

// A session whose authenticated_at is older than 10 minutes gets 403
// reauth_required and the account survives; a fresh one deletes the user and
// wipes sessions, preferences, corrections and call_usage by cascade.
func TestDeleteAccountRequiresFreshLogin(t *testing.T) {
	pool, store, h := deleteTestSetup(t)
	cookie := registerDeleteUser(t, h, "delete-fresh@example.com")
	ctx := context.Background()
	uid := userIDByEmail(t, store, "delete-fresh@example.com")

	// Plant cascade-able data before deletion.
	if _, err := store.UpsertPreferences(ctx, uid, auth.DefaultPreferences()); err != nil {
		t.Fatalf("UpsertPreferences: %v", err)
	}
	if _, err := store.UpsertCorrection(ctx, uid, auth.Correction{Original: "teh", Corrected: "the"}); err != nil {
		t.Fatalf("UpsertCorrection: %v", err)
	}
	if _, err := store.ChargeCall(ctx, uid, time.Now().UTC(), 50, 240); err != nil {
		t.Fatalf("ChargeCall: %v", err)
	}

	// Age the session past the confirmation window.
	if _, err := pool.Exec(ctx,
		`update sessions set authenticated_at = now() - interval '11 minutes' where user_id=$1`, uid.String()); err != nil {
		t.Fatalf("age session: %v", err)
	}
	rr := doAuthRequest(t, h, http.MethodDelete, "/me/account",
		`{"password":"correct horse battery staple"}`, cookie, true)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("stale DELETE = %d, want 403 (body %q)", rr.Code, rr.Body.String())
	}
	if got := errorCode(t, rr); got != "reauth_required" {
		t.Fatalf("stale DELETE code = %q, want reauth_required", got)
	}
	if _, err := store.GetUserByID(ctx, uid); err != nil {
		t.Fatalf("user vanished after refused deletion: %v", err)
	}

	// Fresh login: the same request succeeds and every dependent row is gone.
	if _, err := pool.Exec(ctx, `update sessions set authenticated_at = now() where user_id=$1`, uid.String()); err != nil {
		t.Fatalf("refresh session: %v", err)
	}
	rr = doAuthRequest(t, h, http.MethodDelete, "/me/account",
		`{"password":"correct horse battery staple"}`, cookie, true)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("fresh DELETE = %d, want 204 (body %q)", rr.Code, rr.Body.String())
	}
	if _, err := store.GetUserByID(ctx, uid); err == nil {
		t.Fatal("user still exists after deletion")
	}
	for table, query := range map[string]string{
		"sessions":          `select count(*) from sessions where user_id=$1`,
		"user_preferences":  `select count(*) from user_preferences where user_id=$1`,
		"saved_corrections": `select count(*) from saved_corrections where user_id=$1`,
		"call_usage":        `select count(*) from call_usage where user_id=$1`,
	} {
		if n := deleteCount(t, pool, query, uid.String()); n != 0 {
			t.Errorf("cascade left %d %s rows", n, table)
		}
	}
}

func userIDByEmail(t *testing.T, store *auth.Store, email string) uuid.UUID {
	t.Helper()
	u, err := store.GetUserByEmail(context.Background(), email)
	if err != nil {
		t.Fatalf("GetUserByEmail %s: %v", email, err)
	}
	return u.ID
}

// Password re-confirmation uses the login limiter family: five wrong attempts
// read 401, the sixth is 429 rate_limited, and the account survives.
func TestDeleteAccountPasswordPathIsThrottled(t *testing.T) {
	_, _, h := deleteTestSetup(t)
	cookie := registerDeleteUser(t, h, "delete-throttle@example.com")

	bad := `{"password":"definitely wrong password"}`
	for i := 0; i < 5; i++ {
		rr := doAuthRequest(t, h, http.MethodDelete, "/me/account", bad, cookie, true)
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("wrong password %d = %d, want 401 (body %q)", i+1, rr.Code, rr.Body.String())
		}
		if got := errorCode(t, rr); got != "invalid_credentials" {
			t.Fatalf("wrong password %d code = %q, want invalid_credentials", i+1, got)
		}
	}
	rr := doAuthRequest(t, h, http.MethodDelete, "/me/account", bad, cookie, true)
	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("6th wrong password = %d, want 429 (body %q)", rr.Code, rr.Body.String())
	}
	if got := errorCode(t, rr); got != "rate_limited" {
		t.Fatalf("throttle code = %q, want rate_limited", got)
	}
}

// Deleting a user with a live call force-closes its WS via CloseByUser; a
// heartbeat or refund that lands afterwards is logged and ignored, never
// surfaced as an error, and the user is gone for good.
func TestDeleteDuringActiveCallReleasesResources(t *testing.T) {
	cfg := testCfg()
	h := newWSHarness(t, cfg)
	const email = "delete-active-call@example.com"
	cookie := h.register(t, email)
	ctx := context.Background()
	uid := userIDOf(t, h, email)
	day := time.Now().UTC()

	started := make(chan struct{})
	h.deps.dialServe = blockDial(started)
	conn, _, err := h.dialWS(cookie, "https://ok.example.com")
	if err != nil {
		t.Fatalf("dial WS: %v", err)
	}
	defer conn.Close()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("call never started")
	}
	if !h.deps.live.IsActive(uid) {
		t.Fatal("live slot not reserved before deletion")
	}

	req, _ := http.NewRequest(http.MethodDelete, h.srv.URL+"/me/account",
		strings.NewReader(`{"password":"correct horse battery staple"}`))
	req.AddCookie(cookie)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "Ziflo")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("DELETE /me/account: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE /me/account = %d, want 204", resp.StatusCode)
	}

	expectClosedSoon(t, conn, "live call after account deletion")
	if h.deps.live.IsActive(uid) {
		t.Fatal("live slot still reserved after forced close")
	}
	if _, err := h.store.GetUserByID(ctx, uid); err == nil {
		t.Fatal("user still exists after deletion")
	}

	// Late heartbeat and refund from the closed call are absorbed, not
	// surfaced: the account (and its call_usage row) no longer exists.
	outcome, err := h.deps.heartbeatOnce(ctx, uid, day)
	if err != nil || outcome != heartbeatGone {
		t.Fatalf("late heartbeat = (%v, %v), want (heartbeatGone, nil)", outcome, err)
	}
	var refund auth.RefundGuard
	if ran, err := refund.Do(ctx, h.store, uid, day); err != nil {
		t.Fatalf("late refund surfaced %v, want nil (already gone)", err)
	} else if !ran {
		t.Fatal("late refund did not run")
	}
}
