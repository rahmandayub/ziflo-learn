package gemini

import (
	"errors"
	"fmt"
	"strings"
)

// Single source of truth for the model name and endpoint.
//
// HARD CONSTRAINT: The ONLY model allowed anywhere in Ziflo is gemini-4-live
// through the Live API (WebSocket / BidiGenerateContent). No generative/REST
// models (such as flash or pro) and no generateContent endpoints are permitted.
const (
	ModelBaseName      = "gemini-4-live"
	CanonicalModel     = "models/gemini-4-live"
	LiveWSEndpoint     = "wss://generativelanguage.googleapis.com/ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent?key=%s"
	VoicesRESTEndpoint = "https://generativelanguage.googleapis.com/v1beta/voices"
)

var (
	ErrInvalidModel    = errors.New("invalid model: ONLY gemini-4-live via Live WebSocket API is allowed")
	ErrInvalidEndpoint = errors.New("invalid endpoint: ONLY Live WebSocket (BidiGenerateContent) endpoint is allowed")
)

// ValidateModel checks that the model is strictly gemini-4-live (with or without "models/" prefix).
// It returns CanonicalModel ("models/gemini-4-live") or an error.
func ValidateModel(model string) (string, error) {
	trimmed := strings.TrimSpace(model)
	if trimmed == "" || trimmed == ModelBaseName || trimmed == CanonicalModel {
		return CanonicalModel, nil
	}
	return "", fmt.Errorf("%w (got %q)", ErrInvalidModel, model)
}

// AssertAllowedModel validates the model and panics if it is not gemini-4-live.
func AssertAllowedModel(model string) string {
	canonical, err := ValidateModel(model)
	if err != nil {
		panic(err)
	}
	return canonical
}

// ValidateEndpoint checks that the dial URL matches the Live WebSocket endpoint.
func ValidateEndpoint(endpointURL string) error {
	if !strings.HasPrefix(endpointURL, "wss://generativelanguage.googleapis.com/ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent") {
		return fmt.Errorf("%w (got %q)", ErrInvalidEndpoint, endpointURL)
	}
	return nil
}
