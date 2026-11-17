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
	store := auth.NewStore(pool)
	return store, newHandler(testCfg(), nil, store)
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

	// Concurrent duplicates must converge on 201-once/rest-400, never 500.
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
			if rr.Code == http.StatusBadRequest {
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
	var created, rejected int
	for res := range results {
		switch res.status {
		case http.StatusCreated:
			created++
		case http.StatusBadRequest:
			rejected++
			if res.code != "validation_failed" {
				t.Errorf("concurrent register code = %q, want validation_failed", res.code)
			}
		default:
			t.Errorf("concurrent register = %d, want only 201 or 400 (never 500)", res.status)
		}
	}
	if created != 1 || rejected != racers-1 {
		t.Fatalf("concurrent register: %d created + %d rejected, want 1 + %d", created, rejected, racers-1)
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
