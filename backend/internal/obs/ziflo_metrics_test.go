// backend/internal/obs/ziflo_metrics_test.go
package obs

import (
	"strings"
	"testing"
)

// The product metrics in OBS-5 must exist by name, because dashboards and
// alerts are written against them.
func TestZifloMetricsAreRegistered(t *testing.T) {
	m := NewZifloMetrics(NewRegistry())
	if m == nil {
		t.Fatal("NewZifloMetrics must return a handle")
	}

	var b strings.Builder
	m.Registry().Render(&b)
	out := b.String()

	for _, name := range []string{
		"ziflo_sessions_active",
		"ziflo_sessions_opened_total",
		"ziflo_session_duration_seconds",
		"ziflo_turn_latency_seconds",
		"ziflo_turn_started_total",
		"ziflo_turn_completed_total",
		"ziflo_turn_silent_total",
		"ziflo_turn_suppressed_total",
		"ziflo_interrupted_suspect_total",
		"ziflo_gemini_reconnects_total",
		"ziflo_gemini_errors_total",
		"ziflo_audio_chunks_dropped_total",
	} {
		if !strings.Contains(out, "# TYPE "+name) {
			t.Errorf("metric %s not registered:\n%s", name, out)
		}
	}
}

// Label cardinality must stay bounded (OBS-3): the drop-reason metric takes a
// closed reason set, and unknown reasons must not create new series.
func TestDropReasonIsBounded(t *testing.T) {
	m := NewZifloMetrics(NewRegistry())
	m.AudioChunkDropped("text_mode")
	m.AudioChunkDropped("not_a_known_reason")
	m.AudioChunkDropped("not_a_known_reason")

	var b strings.Builder
	m.Registry().Render(&b)
	out := b.String()

	if !strings.Contains(out, `reason="text_mode"`) {
		t.Errorf("known reason missing:\n%s", out)
	}
	if strings.Contains(out, "not_a_known_reason") {
		t.Errorf("unknown reason created an unbounded series:\n%s", out)
	}
	if !strings.Contains(out, `reason="other"`) {
		t.Errorf("unknown reasons must fold into 'other':\n%s", out)
	}
}

// Recording a turn must drive both the counter and the latency histogram.
func TestTurnRecordedUpdatesLatency(t *testing.T) {
	m := NewZifloMetrics(NewRegistry())
	m.TurnStarted()
	m.TurnLatency(1.25)

	var b strings.Builder
	m.Registry().Render(&b)
	out := b.String()

	if !strings.Contains(out, "ziflo_turn_started_total 1") {
		t.Errorf("turn start not counted:\n%s", out)
	}
	if !strings.Contains(out, "ziflo_turn_latency_seconds_count 1") {
		t.Errorf("latency not observed:\n%s", out)
	}
	if !strings.Contains(out, "ziflo_turn_latency_seconds_sum 1.25") {
		t.Errorf("latency sum wrong:\n%s", out)
	}
}

// A silent turn drives the safety-net counter, so the silent-turn ratio
// (silent / started) is computable from the scrape endpoint.
func TestSilentTurnIsCounted(t *testing.T) {
	m := NewZifloMetrics(NewRegistry())
	m.TurnStarted()
	m.TurnSilent()

	var b strings.Builder
	m.Registry().Render(&b)
	out := b.String()

	if !strings.Contains(out, "ziflo_turn_silent_total 1") {
		t.Errorf("silent turn not counted:\n%s", out)
	}
}

// A nil metrics handle must be safe to call: sessions are constructed in tests
// and by embedders without one.
func TestNilMetricsIsSafe(t *testing.T) {
	var m *ZifloMetrics
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("nil metrics must be safe: %v", r)
		}
	}()
	m.TurnStarted()
	m.TurnLatency(1)
	m.TurnSilent()
	m.AudioChunkDropped("text_mode")
	m.SessionOpened()
	m.SessionClosed(3.5)
	m.GeminiReconnect()
	m.GeminiError("429")
}
