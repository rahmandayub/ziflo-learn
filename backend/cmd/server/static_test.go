package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Single-origin staging: the SPA is served by the same Go process as the API.
// These tests pin the routing rules that keep API routes authoritative and the
// file server inside its directory.

func staticFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "_nuxt"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	write := func(rel, body string) {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	write("index.html", "<!doctype html><title>ziflo-shell</title>")
	write("_nuxt/app.js", "console.log('app')")
	write("robots.txt", "User-agent: *")
	return dir
}

func serveStatic(t *testing.T, dir, target string) *httptest.ResponseRecorder {
	t.Helper()
	h, err := staticHandler(dir)
	if err != nil {
		t.Fatalf("staticHandler: %v", err)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, target, nil))
	return rr
}

func TestStaticServesFiles(t *testing.T) {
	dir := staticFixture(t)
	rr := serveStatic(t, dir, "/_nuxt/app.js")
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "console.log") {
		t.Fatalf("/_nuxt/app.js = %d %q", rr.Code, rr.Body.String())
	}
	if got := rr.Header().Get("X-Content-Type-Options"); got != "" {
		// Header hardening is applied by withSecurityHeaders in the real
		// mux; the handler itself must not pretend to set it per file.
		t.Logf("unexpected header from handler: %q", got)
	}
}

func TestStaticRootServesShellWithoutCaching(t *testing.T) {
	dir := staticFixture(t)
	rr := serveStatic(t, dir, "/")
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "ziflo-shell") {
		t.Fatalf("/ = %d %q", rr.Code, rr.Body.String())
	}
	if cc := rr.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("shell Cache-Control = %q, want no-cache", cc)
	}
}

func TestStaticClientRouteFallsBackToShell(t *testing.T) {
	dir := staticFixture(t)
	for _, target := range []string{"/app", "/signin", "/app/some/deep/link"} {
		rr := serveStatic(t, dir, target)
		if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "ziflo-shell") {
			t.Fatalf("%s = %d %q, want the shell", target, rr.Code, rr.Body.String())
		}
	}
}

func TestStaticMissingAssetIs404NotHTML(t *testing.T) {
	dir := staticFixture(t)
	rr := serveStatic(t, dir, "/_nuxt/missing.png")
	if rr.Code != http.StatusNotFound {
		t.Fatalf("missing asset = %d, want 404 (HTML for an asset breaks the page)", rr.Code)
	}
}

func TestStaticRejectsTraversal(t *testing.T) {
	dir := staticFixture(t)
	secret := filepath.Join(filepath.Dir(dir), "secret.txt")
	if err := os.WriteFile(secret, []byte("nope"), 0o600); err != nil {
		t.Fatalf("write secret: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(secret) })

	rr := serveStatic(t, dir, "/../secret.txt")
	if strings.Contains(rr.Body.String(), "nope") {
		t.Fatal("path traversal served a file outside the static root")
	}
}

func TestStaticRejectsMutations(t *testing.T) {
	dir := staticFixture(t)
	h, err := staticHandler(dir)
	if err != nil {
		t.Fatalf("staticHandler: %v", err)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/", nil))
	if rr.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST / = %d, want 405", rr.Code)
	}
}

// The static catch-all must never shadow the API.
func TestAPIWinsOverStatic(t *testing.T) {
	dir := staticFixture(t)
	cfg := testCfg()
	cfg.StaticDir = dir
	cfg.DatabaseURL = "postgres://unit-test"
	h := newHandler(cfg, nil, nil)

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/health", nil))
	if !strings.Contains(rr.Body.String(), "ziflo-backend") {
		t.Fatalf("/health served the SPA shell: %q", rr.Body.String())
	}

	// A client route still gets the shell.
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/app", nil))
	if !strings.Contains(rr.Body.String(), "ziflo-shell") {
		t.Fatalf("/app = %q, want the SPA shell", rr.Body.String())
	}
}
