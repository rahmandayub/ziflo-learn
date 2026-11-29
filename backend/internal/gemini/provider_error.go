package gemini

// Provider error classification for the feedback pipeline.
//
// Lock-in only: this file does not change retry behavior, it pins it.
// The enhancement repair path (AnalyzeEnhancement -> repairEnhancement) fires
// ONLY on a validator violation, never on a transport/provider error. In
// particular a 429 / RESOURCE_EXHAUSTED / rate-limit error must trigger zero
// retries: the caller degrades immediately (see session degradation order)
// instead of re-issuing the call.
//
// There is intentionally no Retry-After handling here: the Live API delivers
// errors as frames on a WebSocket, not HTTP responses with headers, so there
// is no Retry-After to honor. If a future transport surfaces one, this is the
// single place to add it.

import (
	"encoding/json"
	"strings"
)

// ProviderErrorClass is the stable classification of a provider failure.
// The wire codes vary; the class is what the session branches on.
type ProviderErrorClass string

const (
	// ProviderErrorRateLimited covers 429 / RESOURCE_EXHAUSTED / quota /
	// rate-limit prose. Never retried: degrade immediately.
	ProviderErrorRateLimited ProviderErrorClass = "rate_limited"
	// ProviderErrorInvalidKey covers invalid API key / authentication failures.
	ProviderErrorInvalidKey ProviderErrorClass = "invalid_key"
	// ProviderErrorQuotaBilling covers quota/billing rejections that are not
	// throughput pressure (e.g. billing disabled, quota exhausted for the day).
	ProviderErrorQuotaBilling ProviderErrorClass = "quota_or_billing"
	// ProviderErrorModelNotAvailable covers unknown / unsupported model errors.
	ProviderErrorModelNotAvailable ProviderErrorClass = "model_not_available"
	// ProviderErrorOther is everything else (network, timeout, unknown).
	ProviderErrorOther ProviderErrorClass = "other"
)

// ClassifyProviderError maps a provider error frame or Go error to a stable
// class. It accepts the same shapes isRateLimit accepts (structured maps from
// the Live frame decoder, *ApiError, or formatted errors) so harness and
// production agree.
func ClassifyProviderError(err any) ProviderErrorClass {
	var code int
	var status, msg string
	switch e := err.(type) {
	case *ApiError:
		if e == nil {
			return ProviderErrorOther
		}
		code = e.Code
		status = e.Status
		msg = e.Msg
	case ApiError:
		code = e.Code
		status = e.Status
		msg = e.Msg
	case error:
		code = ApiCodeOf(e)
		msg = e.Error()
		status = extractStatus(msg)
	case map[string]any:
		if c, ok := e["code"]; ok {
			switch v := c.(type) {
			case float64:
				code = int(v)
			case int:
				code = v
			}
		}
		status, _ = e["status"].(string)
		msg, _ = e["message"].(string)
		if msg == "" {
			if b, merr := json.Marshal(e); merr == nil {
				msg = string(b)
			}
		}
	default:
		if b, merr := json.Marshal(err); merr == nil {
			msg = string(b)
		}
	}
	lower := strings.ToLower(status + " " + msg)

	// Invalid key / auth first: a 401 with quota prose is still an auth failure.
	//
	// The Live API rejects a bad key in one of two ways depending on where the
	// check happens: an HTTP 401/403 on the upgrade handshake, or a WebSocket
	// close frame (gorilla reports close 1007 "invalid payload data") whose
	// reason carries "API key not valid. Please pass a valid API key." Only the
	// prose is available for the close-frame form, so it must be matched here.
	if code == 401 || code == 403 ||
		strings.Contains(lower, "api key not valid") ||
		strings.Contains(lower, "api key") && (strings.Contains(lower, "invalid") || strings.Contains(lower, "expired") || strings.Contains(lower, "unauthorized")) ||
		strings.Contains(lower, "invalid api key") ||
		strings.Contains(lower, "api_key_invalid") ||
		strings.Contains(lower, "unauthenticated") && strings.Contains(lower, "key") {
		return ProviderErrorInvalidKey
	}
	// Model availability.
	if code == 404 && (strings.Contains(lower, "model") || strings.Contains(lower, "not found")) ||
		strings.Contains(lower, "model not available") ||
		strings.Contains(lower, "unsupported model") {
		return ProviderErrorModelNotAvailable
	}
	// Throughput pressure: never retried.
	if code == 429 ||
		strings.Contains(lower, "resource_exhausted") ||
		strings.Contains(lower, "resource exhausted") ||
		strings.Contains(lower, "rate limit") ||
		strings.Contains(lower, "rate_limit") ||
		strings.Contains(lower, "too many requests") ||
		strings.Contains(lower, "429") ||
		strings.Contains(lower, "exceeded") {
		// Billing-disabled / quota-exhausted prose that is not throughput
		// pressure keeps its own class so the UI can say "check billing"
		// instead of "wait a moment".
		if strings.Contains(lower, "billing") || strings.Contains(lower, "billing disabled") ||
			strings.Contains(lower, "quota exceeded for the day") ||
			strings.Contains(lower, "billing account") {
			return ProviderErrorQuotaBilling
		}
		return ProviderErrorRateLimited
	}
	// Remaining quota/billing wording without a 429.
	if strings.Contains(lower, "billing") ||
		strings.Contains(lower, "quota") && (strings.Contains(lower, "exhausted") || strings.Contains(lower, "disabled")) {
		return ProviderErrorQuotaBilling
	}
	return ProviderErrorOther
}

// IsRateLimitError reports whether err is throughput pressure (429 class).
// Used by the repair guard and by tests proving zero retries on 429.
func IsRateLimitError(err any) bool {
	return ClassifyProviderError(err) == ProviderErrorRateLimited
}

// IsInactivityClose reports whether err represents a routine Gemini Live 1008
// WebSocket close triggered by client inactivity rather than an unexpected drop.
func IsInactivityClose(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "1008") && strings.Contains(lower, "inactivity")
}

// ShouldRetryTransport reports whether a failed enhancement transport call
// may be retried. The answer is always false: the repair path fires only on
// a validator violation (same session, one targeted turn), never on a
// transport/provider error. A 429 in particular must degrade immediately,
// never re-issue. This function exists so the policy is testable, not inferred
// from the absence of a retry loop.
func ShouldRetryTransport(err any) bool {
	return false
}

// extractStatus pulls a STATUS token out of a formatted "gemini error (CODE):
// ..." message when the caller only has the string form.
func extractStatus(s string) string {
	upper := strings.ToUpper(s)
	for _, st := range []string{"RESOURCE_EXHAUSTED", "UNAUTHENTICATED", "PERMISSION_DENIED", "NOT_FOUND", "INTERNAL", "UNAVAILABLE", "INVALID_ARGUMENT"} {
		if strings.Contains(upper, st) {
			return st
		}
	}
	return ""
}
