package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
	if cc := rr.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("shell Cache-Control = %q, want no-store", cc)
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

// A `nuxt generate` build emits one shell per route (signin/index.html,
// app/index.html). Serving the ROOT shell for those paths handed the browser
// the payload for "/", so Nuxt hydration rewrote the address bar to "/" and
// every hard load of a deep link landed on the marketing page.
func staticRouteFixture(t *testing.T) string {
	t.Helper()
	dir := staticFixture(t)
	write := func(rel, body string) {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	write("signin/index.html", "<!doctype html><title>ziflo-signin</title>")
	write("app/index.html", "<!doctype html><title>ziflo-app</title>")
	write("200.html", "<!doctype html><title>ziflo-spa-fallback</title>")
	return dir
}

func TestStaticPrerenderedRouteServesItsOwnShell(t *testing.T) {
	dir := staticRouteFixture(t)
	cases := map[string]string{
		"/signin":  "ziflo-signin",
		"/signin/": "ziflo-signin",
		"/app":     "ziflo-app",
	}
	for target, want := range cases {
		rr := serveStatic(t, dir, target)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s = %d, want 200", target, rr.Code)
		}
		if !strings.Contains(rr.Body.String(), want) {
			t.Fatalf("%s served the wrong document: %q", target, rr.Body.String())
		}
		if strings.Contains(rr.Body.String(), "ziflo-shell") {
			t.Fatalf("%s fell back to the root shell", target)
		}
		if cc := rr.Header().Get("Cache-Control"); cc != "no-store" {
			t.Fatalf("%s Cache-Control = %q, want no-store", target, cc)
		}
	}
}

func TestStaticUnknownRouteUsesSPAFallback(t *testing.T) {
	dir := staticRouteFixture(t)
	rr := serveStatic(t, dir, "/no-such-page")
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "ziflo-spa-fallback") {
		t.Fatalf("/no-such-page = %d %q, want the 200.html fallback", rr.Code, rr.Body.String())
	}
}

func TestStaticUnknownRouteWithoutFallbackUsesRootShell(t *testing.T) {
	dir := staticFixture(t) // no 200.html
	rr := serveStatic(t, dir, "/no-such-page")
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "ziflo-shell") {
		t.Fatalf("/no-such-page = %d %q, want the root shell", rr.Code, rr.Body.String())
	}
}

// A browser that cached a route before a deploy revalidates with
// If-Modified-Since, keyed on the file's mtime. Docker reusing a build layer can
// leave that mtime unchanged while the URL starts serving a different document,
// so a 304 would pin the stale shell forever.
func TestStaticShellIgnoresConditionalRequests(t *testing.T) {
	dir := staticRouteFixture(t)
	h, err := staticHandler(dir)
	if err != nil {
		t.Fatalf("staticHandler: %v", err)
	}
	future := time.Now().UTC().Add(24 * time.Hour).Format(http.TimeFormat)
	for _, target := range []string{"/", "/signin"} {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.Header.Set("If-Modified-Since", future)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s with If-Modified-Since = %d, want 200", target, rr.Code)
		}
		if rr.Body.Len() == 0 {
			t.Fatalf("%s returned an empty body", target)
		}
		if lm := rr.Header().Get("Last-Modified"); lm != "" {
			t.Fatalf("%s still advertises Last-Modified %q", target, lm)
		}
	}
}
