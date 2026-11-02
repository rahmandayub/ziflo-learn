package session

// Phase 3 lock-in: distinct upstream codes, generic fallback intact,
// and the neutral `unavailable` state untouched (pipeline-empty only).

import (
	"testing"
	"time"

	"ziflo/backend/internal/gemini"
)

func TestInvalidKeyMapsToDistinctCode(t *testing.T) {
	sess, received := newSessionWithClient(t)
	sess.handleApiError(&gemini.ApiError{Code: 401, Status: "UNAUTHENTICATED", Msg: "API key invalid"})
	msg := waitError(t, received)
	if msg.Code != "upstream_invalid_key" {
		t.Errorf("got %q, want upstream_invalid_key", msg.Code)
	}
}

func TestQuotaBillingMapsToDistinctCode(t *testing.T) {
	sess, received := newSessionWithClient(t)
	sess.handleApiError(&gemini.ApiError{Code: 429, Status: "RESOURCE_EXHAUSTED", Msg: "Billing disabled for project"})
	// Billing wording wins over generic 429: check-billing, not wait-a-moment.
	msg := waitError(t, received)
	if msg.Code != "upstream_quota_or_billing" {
		t.Errorf("got %q, want upstream_quota_or_billing", msg.Code)
	}
}

func TestModelNotAvailableMapsToDistinctCode(t *testing.T) {
	sess, received := newSessionWithClient(t)
	sess.handleApiError(&gemini.ApiError{Code: 404, Status: "NOT_FOUND", Msg: "model not found"})
	msg := waitError(t, received)
	if msg.Code != "upstream_model_not_available" {
		t.Errorf("got %q, want upstream_model_not_available", msg.Code)
	}
}

func TestRateLimitStaysNoticeNotFatal(t *testing.T) {
	sess, received := newSessionWithClient(t)
	sess.handleApiError(&gemini.ApiError{Code: 429, Status: "RESOURCE_EXHAUSTED", Msg: "quota exceeded"})
	msg := waitError(t, received)
	if msg.Code != "upstream_rate_limited" {
		t.Errorf("got %q, want upstream_rate_limited", msg.Code)
	}
}

func waitError(t *testing.T, ch <-chan gemini.ServerMessage) gemini.ServerMessage {
	t.Helper()
	select {
	case msg := <-ch:
		return msg
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for the error frame")
		return gemini.ServerMessage{}
	}
}
