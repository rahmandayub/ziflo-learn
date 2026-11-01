package obs

import (
	"net/http"
)

// Handler serves the registry in Prometheus text format (OBS-4).
//
// This endpoint is not authenticated: mount it behind a network policy or an
// internal-only listener. It exposes operational counters, never payloads.
func Handler(r *Registry) http.Handler {
	if r == nil {
		r = NoopRegistry()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet && req.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		if req.Method == http.MethodHead {
			return
		}
		_ = r.Render(w)
	})
}
