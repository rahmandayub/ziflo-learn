// backend/internal/obs/metrics_test.go
package obs

import (
	"strings"
	"sync"
	"testing"
)

// render is the surface Prometheus scrapes (OBS-4).
func render(t *testing.T, r *Registry) string {
	t.Helper()
	var b strings.Builder
	if err := r.Render(&b); err != nil {
		t.Fatalf("render failed: %v", err)
	}
	return b.String()
}

func TestCounterRendersWithTypeAndHelp(t *testing.T) {
	r := NewRegistry()
	c := r.NewCounter("ziflo_sessions_opened_total", "Sessions opened.")
	c.Inc()
	c.Inc()

	out := render(t, r)
	for _, want := range []string{
		"# HELP ziflo_sessions_opened_total Sessions opened.",
		"# TYPE ziflo_sessions_opened_total counter",
		"ziflo_sessions_opened_total 2",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestGaugeSupportsNegativeDelta(t *testing.T) {
	r := NewRegistry()
	g := r.NewGauge("ziflo_sessions_active", "Live sessions.")
	g.Add(1)
	g.Add(1)
	g.Add(-1)

	out := render(t, r)
	if !strings.Contains(out, "# TYPE ziflo_sessions_active gauge") {
		t.Errorf("missing gauge type:\n%s", out)
	}
	if !strings.Contains(out, "ziflo_sessions_active 1") {
		t.Errorf("expected gauge value 1:\n%s", out)
	}
}

// A histogram must emit cumulative buckets, a +Inf bucket, _sum and _count.
func TestHistogramRendersBucketsSumAndCount(t *testing.T) {
	r := NewRegistry()
	h := r.NewHistogram("ziflo_turn_latency_seconds", "End to first audio.", []float64{0.5, 1, 2})
	h.Observe(0.3)
	h.Observe(0.9)
	h.Observe(1.5)

	out := render(t, r)
	if !strings.Contains(out, "# TYPE ziflo_turn_latency_seconds histogram") {
		t.Fatalf("missing histogram type:\n%s", out)
	}
	// Cumulative: le=0.5 -> 1, le=1 -> 2, le=2 -> 3, +Inf -> 3.
	for _, want := range []string{
		`ziflo_turn_latency_seconds_bucket{le="0.5"} 1`,
		`ziflo_turn_latency_seconds_bucket{le="1"} 2`,
		`ziflo_turn_latency_seconds_bucket{le="2"} 3`,
		`ziflo_turn_latency_seconds_bucket{le="+Inf"} 3`,
		`ziflo_turn_latency_seconds_count 3`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "ziflo_turn_latency_seconds_sum 2.7") {
		t.Errorf("expected sum 2.7:\n%s", out)
	}
}

func TestLabelsRenderAndEscape(t *testing.T) {
	r := NewRegistry()
	c := r.NewCounter("ziflo_gemini_errors_total", "Provider errors.")
	c.Inc("code", "429")
	c.Inc("code", "500")
	c.Inc("code", `we"ird`)

	out := render(t, r)
	if !strings.Contains(out, `ziflo_gemini_errors_total{code="429"} 1`) {
		t.Errorf("missing labelled sample:\n%s", out)
	}
	if !strings.Contains(out, `{code="we\"ird"} 1`) {
		t.Errorf("quotes must be escaped:\n%s", out)
	}
}

// Histogram samples with labels must combine labels and le on bucket lines.
func TestHistogramWithLabels(t *testing.T) {
	r := NewRegistry()
	h := r.NewHistogram("ziflo_ws_frames_total", "Frames.", []float64{1})
	h.Observe(0.5, "dir", "in")
	h.Observe(2, "dir", "in")

	out := render(t, r)
	if !strings.Contains(out, `ziflo_ws_frames_total_bucket{dir="in",le="1"} 1`) {
		t.Errorf("bucket must carry both label and le:\n%s", out)
	}
	if !strings.Contains(out, `ziflo_ws_frames_total_bucket{dir="in",le="+Inf"} 2`) {
		t.Errorf("expected +Inf bucket with labels:\n%s", out)
	}
}

// OBS-3: label cardinality must be bounded by construction, so the same
// label set must not accumulate duplicate series.
func TestSameLabelSetReusesOneSeries(t *testing.T) {
	r := NewRegistry()
	c := r.NewCounter("ziflo_x_total", "x")
	c.Inc("k", "v")
	c.Inc("k", "v")

	out := render(t, r)
	if strings.Count(out, `ziflo_x_total{k="v"}`) != 1 {
		t.Errorf("expected one series, got:\n%s", out)
	}
	if !strings.Contains(out, `ziflo_x_total{k="v"} 2`) {
		t.Errorf("expected the series to accumulate:\n%s", out)
	}
}

// Output must be deterministic so diffs and scrapes are stable.
func TestRenderIsDeterministic(t *testing.T) {
	r := NewRegistry()
	r.NewCounter("ziflo_b_total", "b").Inc()
	r.NewCounter("ziflo_a_total", "a").Inc()

	first := render(t, r)
	for i := 0; i < 5; i++ {
		if got := render(t, r); got != first {
			t.Fatalf("render not deterministic:\n%s\n---\n%s", first, got)
		}
	}
	if strings.Index(first, "ziflo_a_total") > strings.Index(first, "ziflo_b_total") {
		t.Error("metrics must render in sorted order")
	}
}

// The noop registry must satisfy the same interfaces so tests inject it (DEC-5).
func TestNoopRegistryIsSilentAndSafe(t *testing.T) {
	r := NoopRegistry()
	r.NewCounter("a_total", "a").Inc()
	r.NewGauge("b", "b").Add(-1)
	r.NewHistogram("c", "c", []float64{1}).Observe(5)

	out := render(t, r)
	if strings.TrimSpace(out) != "" {
		t.Errorf("noop registry must render nothing, got: %s", out)
	}
}

// Metrics are incremented from many goroutines (per-session, per-turn).
func TestConcurrentUpdatesAreSafe(t *testing.T) {
	r := NewRegistry()
	c := r.NewCounter("ziflo_c_total", "c")
	h := r.NewHistogram("ziflo_h", "h", []float64{1})

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				c.Inc("k", "v")
				h.Observe(0.5, "k", "v")
			}
		}()
	}
	wg.Wait()

	out := render(t, r)
	if !strings.Contains(out, `ziflo_c_total{k="v"} 5000`) {
		t.Errorf("expected 5000 increments:\n%s", out)
	}
	if !strings.Contains(out, `ziflo_h_count{k="v"} 5000`) {
		t.Errorf("expected 5000 observations:\n%s", out)
	}
}
