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
// same name. Everything else falls through to a file, or to index.html so a
// client-side route works on a hard refresh.

import (
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// staticHandler serves files from dir and falls back to index.html for paths
// that are not files. It refuses to traverse outside dir.
func staticHandler(dir string) (http.HandlerFunc, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	index := filepath.Join(abs, "index.html")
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
		if info, err := os.Stat(full); err != nil || info.IsDir() {
			// SPA route (or a missing asset): send the shell, but never for a
			// path that looks like a file request — a missing .png must 404,
			// not return HTML that the browser then fails to decode.
			if strings.Contains(path.Base(clean), ".") {
				http.NotFound(w, r)
				return
			}
			serveIndex(w, r, index)
			return
		}
		fs.ServeHTTP(w, r)
	}, nil
}

func serveIndex(w http.ResponseWriter, r *http.Request, index string) {
	// The shell must never be cached: it names hashed asset bundles that change
	// every deploy.
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, index)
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
