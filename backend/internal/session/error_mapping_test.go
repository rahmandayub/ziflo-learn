package session

// Phase 3 lock-in: distinct upstream codes, generic fallback intact,
// and the neutral `unavailable` state untouched (pipeline-empty only).

import (
	"errors"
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

// The Live API rejects a bad key with a close frame (1007 "invalid payload
// data") carrying "API key not valid", not only with a handshake 401. Missing
// this mapping made a wrong key read as an outage and sent the session into a
// reconnect loop with the same rejected key.
func TestCloseFrameInvalidKeyClassifiesAsInvalidKey(t *testing.T) {
	err := errors.New(`websocket: close 1007 (invalid payload data): API key not valid. Please pass a valid API key.`)
	if got := gemini.ClassifyProviderError(err); got != gemini.ProviderErrorInvalidKey {
		t.Fatalf("class = %q, want invalid_key", got)
	}
}

// A refused key is terminal: the session must not start a transparent
// reconnect with credentials the provider already rejected.
func TestCredentialsRejectedStopsReconnect(t *testing.T) {
	sess, received := newSessionWithClient(t)
	if sess.credentialsRejectedNow() {
		t.Fatal("a fresh session must not start in the rejected state")
	}
	sess.handleTransportError(errors.New("websocket: close 1007 (invalid payload data): API key not valid. Please pass a valid API key."))
	if !sess.credentialsRejectedNow() {
		t.Fatal("an invalid-key close must mark the credentials rejected")
	}
	msg := waitError(t, received)
	if msg.Code != "upstream_invalid_key" {
		t.Fatalf("code = %q, want upstream_invalid_key", msg.Code)
	}
}
