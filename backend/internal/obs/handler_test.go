// backend/internal/obs/handler_test.go
package obs

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// /metrics must speak the Prometheus text content type so a scraper parses it.
func TestHandlerServesPrometheusContentType(t *testing.T) {
	r := NewRegistry()
	r.NewCounter("ziflo_x_total", "x").Inc()
	h := Handler(r)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	ct := rec.Header().Get("Content-Type")
	if !strings.Contains(ct, "text/plain") {
		t.Errorf("unexpected content type: %q", ct)
	}
	if !strings.Contains(rec.Body.String(), "ziflo_x_total 1") {
		t.Errorf("metric missing from body: %s", rec.Body.String())
	}
}

// The scrape path must be cheap and must not mutate state.
func TestHandlerIsReadOnly(t *testing.T) {
	r := NewRegistry()
	r.NewCounter("ziflo_y_total", "y").Inc()
	h := Handler(r)

	for i := 0; i < 3; i++ {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
		if !strings.Contains(rec.Body.String(), "ziflo_y_total 1") {
			t.Fatalf("scrape changed the value on pass %d: %s", i, rec.Body.String())
		}
	}
}

// Only GET is meaningful; other methods must not be served as a scrape.
func TestHandlerRejectsNonGet(t *testing.T) {
	h := Handler(NewRegistry())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/metrics", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("expected 405, got %d", rec.Code)
	}
}
