package session

// The 429-despite-admission tripwire: a 429 that arrives while the per-key
// bucket still has room means the ceiling/safety estimates are wrong and
// must be retuned. A 429 on a full bucket is expected backpressure and is
// not counted.

import (
	"strings"
	"testing"

	"ziflo/backend/internal/gemini"
	"ziflo/backend/internal/obs"
)

func renderMetrics(t *testing.T, sess *Session) string {
	t.Helper()
	var sb strings.Builder
	if err := sess.metrics.Registry().Render(&sb); err != nil {
		t.Fatalf("render metrics: %v", err)
	}
	return sb.String()
}

func TestRateLimitedDespiteAdmissionCountsWhenBucketHasRoom(t *testing.T) {
	sess, _ := newSessionWithClient(t)
	sess.SetMetrics(obs.NewZifloMetrics(obs.NewRegistry()))
	lim := gemini.NewPerKeyLimiter(gemini.RateLimitConfig{})
	sess.SetLimiter(lim)
	sess.keyHash = "despite-admission-room"
	// Bucket is empty: the limiter believes admission is safe.
	sess.handleApiError(&gemini.ApiError{Code: 429, Status: "RESOURCE_EXHAUSTED", Msg: "quota"})
	out := renderMetrics(t, sess)
	if !strings.Contains(out, "ziflo_rate_limited_despite_admission_total 1") {
		t.Errorf("expected the despite-admission tripwire to fire, got:\n%s", out)
	}
}

func TestRateLimitedOnFullBucketIsNotCounted(t *testing.T) {
	sess, _ := newSessionWithClient(t)
	sess.SetMetrics(obs.NewZifloMetrics(obs.NewRegistry()))
	lim := gemini.NewPerKeyLimiter(gemini.RateLimitConfig{})
	sess.SetLimiter(lim)
	sess.keyHash = "despite-admission-full"
	// Fill the bucket so the limiter itself would deny: expected
	// backpressure, not a calibration signal.
	for i := 0; i < 15; i++ {
		lim.Record(sess.keyHash, 4000, false)
	}
	if lim.WouldAdmitEnhancement(sess.keyHash) {
		t.Fatal("test setup is wrong: a full bucket must deny")
	}
	sess.handleApiError(&gemini.ApiError{Code: 429, Status: "RESOURCE_EXHAUSTED", Msg: "quota"})
	out := renderMetrics(t, sess)
	if strings.Contains(out, "ziflo_rate_limited_despite_admission_total 1") {
		t.Errorf("a 429 on a full bucket must not fire the tripwire, got:\n%s", out)
	}
}
