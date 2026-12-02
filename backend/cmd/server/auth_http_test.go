package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"ziflo/backend/internal/auth"
	"ziflo/backend/internal/db"
	"ziflo/backend/migrations"
)

var authTestDBSeq atomic.Int64

// authTestSetup opens the throwaway Postgres, creates an isolated database
// for this test (parallel `go test ./...` runs other packages against the
// same server and they truncate the shared tables), migrates it, and returns
// a store plus a full handler. Same skip/fail contract as the internal/auth
// store tests: skip when ZIFLO_TEST_DATABASE_URL is unset off CI, fail when
// it is unset on CI.
func authTestSetup(t *testing.T) (*auth.Store, http.Handler) {
	t.Helper()
	store := authTestStore(t)
	return store, newHandler(testCfg(), nil, store)
}

// authTestStore is authTestSetup without the handler: tests that build their
// own handler (to inject a mail sender) need the migrated store only.
func authTestStore(t *testing.T) *auth.Store {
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
	dbName := fmt.Sprintf("ziflo_t5_%d_%d", time.Now().UnixNano(), authTestDBSeq.Add(1))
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
		t.Fatalf("db.Open: %v", err)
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
	return auth.NewStore(pool)
}

func doAuthRequest(t *testing.T, h http.Handler, method, path, body string, cookie *http.Cookie, csrf bool) *httptest.ResponseRecorder {
	t.Helper()
	return serveAuthRequest(h, method, path, body, cookie, csrf)
}

// serveAuthRequest is the *testing.T-free core of doAuthRequest: worker
// goroutines must use this (never doAuthRequest), because testing.T methods
// other than non-failing reads are confined to the test goroutine.
func serveAuthRequest(h http.Handler, method, path, body string, cookie *http.Cookie, csrf bool) *httptest.ResponseRecorder {
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if csrf {
		req.Header.Set("X-Requested-With", "Ziflo")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func sessionCookieFrom(t *testing.T, rr *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rr.Result().Cookies() {
		if c.Name == "ziflo_session" {
			return c
		}
	}
	t.Fatal("response has no ziflo_session cookie")
	return nil
}

func errorCode(t *testing.T, rr *httptest.ResponseRecorder) string {
	t.Helper()
	var payload map[string]any
	if err := json.NewDecoder(rr.Body).Decode(&payload); err != nil {
		t.Fatalf("error body is not JSON: %v", err)
	}
	code, _ := payload["code"].(string)
	return code
}

func TestRegisterLoginLogout(t *testing.T) {
	_, h := authTestSetup(t)

	rr := doAuthRequest(t, h, http.MethodPost, "/auth/register",
		`{"email":"flow@example.com","password":"correct horse battery staple","name":"Flow"}`, nil, true)
	if rr.Code != http.StatusCreated {
		t.Fatalf("register = %d, want 201 (body %q)", rr.Code, rr.Body.String())
	}
	cookie := sessionCookieFrom(t, rr)
	if !cookie.HttpOnly {
		t.Fatal("session cookie missing HttpOnly")
	}
	if cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("session cookie SameSite = %v, want Lax", cookie.SameSite)
	}

	rr = doAuthRequest(t, h, http.MethodGet, "/auth/me", "", cookie, false)
	if rr.Code != http.StatusOK {
		t.Fatalf("me = %d, want 200 (body %q)", rr.Code, rr.Body.String())
	}
	var me struct {
		User struct {
			Email string `json:"email"`
		} `json:"user"`
	}
	if err := json.NewDecoder(rr.Body).Decode(&me); err != nil {
		t.Fatalf("me body: %v", err)
	}
	if me.User.Email != "flow@example.com" {
		t.Fatalf("me email = %q, want flow@example.com", me.User.Email)
	}

	rr = doAuthRequest(t, h, http.MethodPost, "/auth/logout", "", cookie, true)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("logout = %d, want 204 (body %q)", rr.Code, rr.Body.String())
	}

	rr = doAuthRequest(t, h, http.MethodGet, "/auth/me", "", cookie, false)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("me after logout = %d, want 401", rr.Code)
	}
	if got := errorCode(t, rr); got != "auth_required" {
		t.Fatalf("me after logout code = %q, want auth_required", got)
	}
}

// The FE namespaces its localStorage by user.id. /auth/me must expose the
// stable UUID (not just email) so an email change cannot orphan or cross-wire
// cached corrections.
func TestMeReturnsStableUserID(t *testing.T) {
	store, h := authTestSetup(t)

	rr := doAuthRequest(t, h, http.MethodPost, "/auth/register",
		`{"email":"stable-id@example.com","password":"correct horse battery staple"}`, nil, true)
	if rr.Code != http.StatusCreated {
		t.Fatalf("register = %d, want 201 (body %q)", rr.Code, rr.Body.String())
	}
	cookie := sessionCookieFrom(t, rr)

	want, err := store.GetUserByEmail(context.Background(), "stable-id@example.com")
	if err != nil {
		t.Fatalf("GetUserByEmail: %v", err)
	}

	rr = doAuthRequest(t, h, http.MethodGet, "/auth/me", "", cookie, false)
	if rr.Code != http.StatusOK {
		t.Fatalf("me = %d, want 200 (body %q)", rr.Code, rr.Body.String())
	}
	var me struct {
		User struct {
			ID    string `json:"id"`
			Email string `json:"email"`
		} `json:"user"`
	}
	if err := json.NewDecoder(rr.Body).Decode(&me); err != nil {
		t.Fatalf("me body: %v", err)
	}
	if me.User.ID != want.ID.String() {
		t.Fatalf("me user.id = %q, want stable UUID %q", me.User.ID, want.ID.String())
	}
	if me.User.Email != "stable-id@example.com" {
		t.Fatalf("me user.email = %q, want stable-id@example.com", me.User.Email)
	}
}

func TestRegisterDuplicateIsGeneric(t *testing.T) {
	_, h := authTestSetup(t)

	body := `{"email":"dupe@example.com","password":"correct horse battery staple"}`
	rr := doAuthRequest(t, h, http.MethodPost, "/auth/register", body, nil, true)
	if rr.Code != http.StatusCreated {
		t.Fatalf("first register = %d, want 201", rr.Code)
	}
	rr = doAuthRequest(t, h, http.MethodPost, "/auth/register", body, nil, true)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("second register = %d, want 400", rr.Code)
	}
	if got := errorCode(t, rr); got != "validation_failed" {
		t.Fatalf("second register code = %q, want validation_failed", got)
	}

	// Concurrent duplicates must converge on 201-once, never 500. Losers read
	// 400 validation_failed (unique-violation mapped generic, Task 5) or 429
	// rate_limited when the 6 racers exceed the argon2 semaphore cap of 4
	// (Task 6 backpressure: excess demand is rejected, never queued). The
	// 429-vs-400 split is timing-dependent, so only the 201-once invariant,
	// the code-per-status pairing, and never-500 are pinned.
	// Workers never touch testing.T: each posts its outcome to a buffered
	// channel and every assertion runs on the test goroutine after wg.Wait.
	const racers = 6
	raceBody := `{"email":"race@example.com","password":"correct horse battery staple"}`
	type raceResult struct {
		status int
		code   string
	}
	results := make(chan raceResult, racers)
	var wg sync.WaitGroup
	for range racers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rr := serveAuthRequest(h, http.MethodPost, "/auth/register", raceBody, nil, true)
			res := raceResult{status: rr.Code}
			if rr.Code == http.StatusBadRequest || rr.Code == http.StatusTooManyRequests {
				var payload map[string]any
				if err := json.NewDecoder(rr.Body).Decode(&payload); err == nil {
					res.code, _ = payload["code"].(string)
				}
			}
			results <- res
		}()
	}
	wg.Wait()
	close(results)
	var created, rejected, throttled int
	for res := range results {
		switch res.status {
		case http.StatusCreated:
			created++
		case http.StatusBadRequest:
			rejected++
			if res.code != "validation_failed" {
				t.Errorf("concurrent register code = %q, want validation_failed", res.code)
			}
		case http.StatusTooManyRequests:
			throttled++
			if res.code != "rate_limited" {
				t.Errorf("concurrent register code = %q, want rate_limited", res.code)
			}
		default:
			t.Errorf("concurrent register = %d, want only 201, 400 or 429 (never 500)", res.status)
		}
	}
	if created != 1 || rejected+throttled != racers-1 {
		t.Fatalf("concurrent register: %d created + %d rejected + %d throttled, want 1 + %d",
			created, rejected, throttled, racers-1)
	}
}

func TestLoginUnknownEmailRunsDummyVerify(t *testing.T) {
	_, h := authTestSetup(t)

	var calls atomic.Int64
	orig := dummyVerify
	dummyVerify = func(string) { calls.Add(1) }
	defer func() { dummyVerify = orig }()

	rr := doAuthRequest(t, h, http.MethodPost, "/auth/login",
		`{"email":"nobody@example.com","password":"correct horse battery staple"}`, nil, true)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("login unknown email = %d, want 401", rr.Code)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("dummyVerify calls = %d, want 1", got)
	}
}

func TestCSRFHeaderRequired(t *testing.T) {
	_, h := authTestSetup(t)

	rr := doAuthRequest(t, h, http.MethodPost, "/auth/register",
		`{"email":"csrf@example.com","password":"correct horse battery staple"}`, nil, true)
	if rr.Code != http.StatusCreated {
		t.Fatalf("register = %d, want 201", rr.Code)
	}
	cookie := sessionCookieFrom(t, rr)

	rr = doAuthRequest(t, h, http.MethodPost, "/auth/logout", "", cookie, false)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("logout without X-Requested-With = %d, want 403", rr.Code)
	}

	rr = doAuthRequest(t, h, http.MethodPost, "/auth/logout", "", cookie, true)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("logout with X-Requested-With = %d, want 204", rr.Code)
	}
}

// Unconfigured Google env vars answer 503 oauth_not_configured through the
// full handler (testCfg sets no ZIFLO_GOOGLE_*); email+password is unaffected.
func TestGoogleRoutesUnconfiguredThroughHandler(t *testing.T) {
	_, h := authTestSetup(t)

	for _, path := range []string{"/auth/google/start", "/auth/google/callback?state=x&code=y"} {
		rr := doAuthRequest(t, h, http.MethodGet, path, "", nil, false)
		if rr.Code != http.StatusServiceUnavailable {
			t.Fatalf("GET %s = %d, want 503 (body %q)", path, rr.Code, rr.Body.String())
		}
		if got := errorCode(t, rr); got != "oauth_not_configured" {
			t.Fatalf("GET %s code = %q, want oauth_not_configured", path, got)
		}
	}
}

// The register bucket is enforced through the handler: with a limit of 1
// per hour the second registration from the same IP is 429 rate_limited
// (generic copy, JSON shape), not a validation or server error.
func TestRegisterRateLimited(t *testing.T) {
	store, _ := authTestSetup(t)
	cfg := testCfg()
	cfg.RegisterPerIPPerHour = 1
	h := newHandler(cfg, nil, store)

	first := `{"email":"rl1@example.com","password":"correct horse battery staple"}`
	if rr := doAuthRequest(t, h, http.MethodPost, "/auth/register", first, nil, true); rr.Code != http.StatusCreated {
		t.Fatalf("first register = %d, want 201 (body %q)", rr.Code, rr.Body.String())
	}
	second := `{"email":"rl2@example.com","password":"correct horse battery staple"}`
	rr := doAuthRequest(t, h, http.MethodPost, "/auth/register", second, nil, true)
	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("second register = %d, want 429 (body %q)", rr.Code, rr.Body.String())
	}
	if got := errorCode(t, rr); got != "rate_limited" {
		t.Fatalf("register 429 code = %q, want rate_limited", got)
	}
}

// The per-(IP,email) failure bucket is enforced through the handler: 5
// failed logins read 401 invalid_credentials (copy unchanged), the 6th is
// 429 rate_limited without ever reaching the password check.
func TestLoginFailureLockout(t *testing.T) {
	store, _ := authTestSetup(t)
	h := newHandler(testCfg(), nil, store)

	reg := `{"email":"lock@example.com","password":"correct horse battery staple"}`
	if rr := doAuthRequest(t, h, http.MethodPost, "/auth/register", reg, nil, true); rr.Code != http.StatusCreated {
		t.Fatalf("register = %d, want 201 (body %q)", rr.Code, rr.Body.String())
	}
	bad := `{"email":"lock@example.com","password":"wrong password wrong!!"}`
	for i := 0; i < 5; i++ {
		rr := doAuthRequest(t, h, http.MethodPost, "/auth/login", bad, nil, true)
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("failure %d = %d, want 401", i+1, rr.Code)
		}
		if got := errorCode(t, rr); got != "invalid_credentials" {
			t.Fatalf("failure %d code = %q, want invalid_credentials", i+1, got)
		}
	}
	rr := doAuthRequest(t, h, http.MethodPost, "/auth/login", bad, nil, true)
	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("6th failure = %d, want 429", rr.Code)
	}
	if got := errorCode(t, rr); got != "rate_limited" {
		t.Fatalf("lockout code = %q, want rate_limited", got)
	}
}

// A successful login clears the pair's failure history through the handler:
// 3 failures, a success, then 4 more failures are all answered (401/200)
// instead of locking at 5 cumulative.
func TestLoginSuccessResetsFailures(t *testing.T) {
	store, _ := authTestSetup(t)
	h := newHandler(testCfg(), nil, store)

	const good = `{"email":"reset@example.com","password":"correct horse battery staple"}`
	if rr := doAuthRequest(t, h, http.MethodPost, "/auth/register", good, nil, true); rr.Code != http.StatusCreated {
		t.Fatalf("register = %d, want 201 (body %q)", rr.Code, rr.Body.String())
	}
	const bad = `{"email":"reset@example.com","password":"wrong password wrong!!"}`
	for i := 0; i < 3; i++ {
		if rr := doAuthRequest(t, h, http.MethodPost, "/auth/login", bad, nil, true); rr.Code != http.StatusUnauthorized {
			t.Fatalf("pre-success failure %d = %d, want 401", i+1, rr.Code)
		}
	}
	if rr := doAuthRequest(t, h, http.MethodPost, "/auth/login", good, nil, true); rr.Code != http.StatusOK {
		t.Fatalf("correct login = %d, want 200 (body %q)", rr.Code, rr.Body.String())
	}
	// Four post-success failures must all read 401: without the reset the
	// 6th cumulative failure would already be 429.
	for i := 0; i < 4; i++ {
		rr := doAuthRequest(t, h, http.MethodPost, "/auth/login", bad, nil, true)
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("post-success failure %d = %d, want 401 (reset broken?)", i+1, rr.Code)
		}
		if got := errorCode(t, rr); got != "invalid_credentials" {
			t.Fatalf("post-success failure %d code = %q, want invalid_credentials", i+1, got)
		}
	}
}
