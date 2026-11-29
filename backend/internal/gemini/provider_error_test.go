package gemini

// Lock-in tests for the Phase 1 retry policy.
//
// These tests prove the negative: a 429 / RESOURCE_EXHAUSTED / rate-limit
// error triggers ZERO retries. The validator repair path fires only on a
// ValidateEnhancement violation (same session, one targeted turn), never on a
// transport error. If a future change adds a transport retry, these tests fail.

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestRateLimitNeverRetries(t *testing.T) {
	rateLimited := []any{
		&ApiError{Code: 429, Status: "RESOURCE_EXHAUSTED", Msg: "quota exceeded"},
		&ApiError{Code: 429, Status: "RESOURCE_EXHAUSTED", Msg: "rate limit reached"},
		map[string]any{"code": 429, "status": "RESOURCE_EXHAUSTED", "message": "quota exceeded"},
		map[string]any{"message": "Rate limit reached for requests"},
		map[string]any{"message": "You exceeded your current quota"},
		map[string]any{"code": float64(429)},
	}
	for i, err := range rateLimited {
		if !IsRateLimitError(err) {
			t.Errorf("case %d: expected rate-limit classification, got %q", i, ClassifyProviderError(err))
		}
		if ShouldRetryTransport(err) {
			t.Errorf("case %d: 429 must trigger zero retries", i)
		}
	}
}

func TestNonRateLimitTransportAlsoNeverRetries(t *testing.T) {
	// Even non-429 transport errors must not re-issue the enhancement call:
	// the repair path is validator-only by design.
	others := []any{
		&ApiError{Code: 500, Status: "INTERNAL", Msg: "boom"},
		map[string]any{"code": 400, "message": "invalid argument"},
		map[string]any{},
		nil,
	}
	for i, err := range others {
		if ShouldRetryTransport(err) {
			t.Errorf("case %d: transport errors must never retry (validator-only repair)", i)
		}
	}
}

func TestClassifyProviderErrorMapping(t *testing.T) {
	cases := []struct {
		name string
		err  any
		want ProviderErrorClass
	}{
		{"rate limit 429", &ApiError{Code: 429, Status: "RESOURCE_EXHAUSTED", Msg: "quota"}, ProviderErrorRateLimited},
		{"rate limit prose", map[string]any{"message": "Too many requests"}, ProviderErrorRateLimited},
		{"invalid key 401", &ApiError{Code: 401, Status: "UNAUTHENTICATED", Msg: "API key invalid"}, ProviderErrorInvalidKey},
		{"invalid key prose", map[string]any{"message": "API key invalid"}, ProviderErrorInvalidKey},
		{"billing disabled", map[string]any{"message": "Billing disabled for project"}, ProviderErrorQuotaBilling},
		{"model not found", &ApiError{Code: 404, Status: "NOT_FOUND", Msg: "model not found"}, ProviderErrorModelNotAvailable},
		{"genuine error", map[string]any{"code": 400, "message": "invalid argument"}, ProviderErrorOther},
	}
	for _, c := range cases {
		if got := ClassifyProviderError(c.err); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// The setup payload must never carry toolConfig: it is undocumented and
// measured as having no effect. If a future change adds it, this test fails
// and forces an explicit decision.
func TestSetupMessageCarriesNoToolConfig(t *testing.T) {
	for _, profile := range []string{"", FeedbackProfileV2} {
		c := &Client{model: "models/gemini-3.8-live"}
		c.SetFeedbackProfile(profile)
		msg := c.buildSetupMessage("English", "Intermediate", "", "Kai", "", "ordering coffee")
		raw, err := json.Marshal(msg)
		if err != nil {
			t.Fatalf("marshal setup: %v", err)
		}
		if strings.Contains(string(raw), "toolConfig") {
			t.Errorf("profile %q: setup payload must not contain toolConfig: %s", profile, raw)
		}
	}
}

func TestIsInactivityClose(t *testing.T) {
	if !IsInactivityClose(errors.New("websocket: close 1008 (policy violation): Session closed due to client inactivity.")) {
		t.Fatal("expected 1008 inactivity close to return true")
	}
	if IsInactivityClose(errors.New("websocket: close 1007 (invalid payload data): API key not valid.")) {
		t.Fatal("1007 invalid key must not classify as inactivity")
	}
	if IsInactivityClose(errors.New("websocket: close 1008 (policy violation): Requested entity was not found.")) {
		t.Fatal("non-inactivity 1008 must not classify as inactivity")
	}
	if IsInactivityClose(nil) {
		t.Fatal("nil error must return false")
	}
}
