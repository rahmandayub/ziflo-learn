package main

// Static SPA serving for single-origin staging deploys.
//
// In development Nuxt serves the app and proxies /auth, /me and /ws to this
// server. A staging image has no Nuxt process: it ships the pre-rendered
// build (.output/public) and this server serves it next to the API. One origin
// keeps the session cookie, /ws/live and the API same-site, so no CORS rule and
// no SameSite=None escape hatch is needed.
//
// The route table is registered first and matched first: /auth/*, /me/*,
// /ws/live, /health, /ready and /metrics always win over a static file of the
// same name. Everything else falls through to a file, to the prerendered shell
// for that route, or to the SPA fallback so a client-side route works on a hard
// refresh.

import (
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// staticHandler serves files from dir and falls back to index.html for paths
// that are not files. It refuses to traverse outside dir.
func staticHandler(dir string) (http.HandlerFunc, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	index := filepath.Join(abs, "index.html")
	// `nuxt generate` emits 200.html as the SPA fallback: it carries no route
	// payload, so an unknown path renders the router's 404 instead of hydrating
	// as "/" and rewriting the address bar. Older/dev builds may not have it.
	spaFallback := filepath.Join(abs, "200.html")
	if info, err := os.Stat(spaFallback); err != nil || info.IsDir() {
		spaFallback = index
	}
	fs := http.FileServer(http.Dir(abs))
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		// Clean and re-root the request path so ".." can never escape dir.
		clean := path.Clean("/" + strings.TrimPrefix(r.URL.Path, "/"))
		if clean == "/" {
			serveIndex(w, r, index)
			return
		}
		full := filepath.Join(abs, filepath.FromSlash(clean))
		if !strings.HasPrefix(full, abs+string(os.PathSeparator)) {
			http.NotFound(w, r)
			return
		}
		info, statErr := os.Stat(full)
		// A prerendered route is a directory holding its own index.html
		// (signin/index.html, app/index.html). Serving the ROOT shell for those
		// paths hands the browser the payload for "/", and Nuxt hydration then
		// rewrites the address bar to "/" — every hard load of a deep link
		// landed on the landing page.
		if statErr == nil && info.IsDir() {
			if routeShell, ok := routeIndexFor(full); ok {
				serveIndex(w, r, routeShell)
				return
			}
		}
		if statErr != nil || info.IsDir() {
			// SPA route (or a missing asset): send the fallback shell, but never
			// for a path that looks like a file request — a missing .png must
			// 404, not return HTML that the browser then fails to decode.
			if strings.Contains(path.Base(clean), ".") {
				http.NotFound(w, r)
				return
			}
			serveIndex(w, r, spaFallback)
			return
		}
		fs.ServeHTTP(w, r)
	}, nil
}

// routeIndexFor reports the prerendered shell inside a route directory, if the
// build emitted one. A missing or unreadable index.html means the route has no
// shell of its own, and the caller falls back to the shared SPA shell.
func routeIndexFor(dir string) (string, bool) {
	shell := filepath.Join(dir, "index.html")
	info, err := os.Stat(shell)
	if err != nil || info.IsDir() {
		return "", false
	}
	return shell, true
}

func serveIndex(w http.ResponseWriter, r *http.Request, shell string) {
	// A stale shell is a wrong document, not merely an old asset: it pins the
	// route payload, so a cached copy of "/" served at /signin makes Nuxt
	// rewrite the address bar to "/". Revalidation cannot save it either —
	// Last-Modified is the file's mtime, and a rebuild leaves that unchanged
	// when Docker reuses the build layer, so If-Modified-Since answers 304 for
	// a body that is no longer served at that URL. no-store plus a zero modtime
	// makes every navigation take the file that is actually on disk.
	f, err := os.Open(shell)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, info.Name(), time.Time{}, f)
}

// logStaticDir states what is being served so a staging log answers "is this
// the SPA build or the API only?" without inspecting the container.
func logStaticDir(cfg string) {
	if cfg == "" {
		log.Println("[SERVER] Static SPA serving disabled (ZIFLO_STATIC_DIR unset): API only")
		return
	}
	log.Printf("[SERVER] Serving SPA from %s", cfg)
}
