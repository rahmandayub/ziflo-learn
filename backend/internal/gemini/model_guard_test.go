package gemini

import (
	"strings"
	"testing"
)

func TestValidateModelAllowed(t *testing.T) {
	cases := []string{
		"",
		"gemini-4-live",
		"models/gemini-4-live",
		"  gemini-4-live  ",
		"  models/gemini-4-live  ",
	}
	for _, c := range cases {
		m, err := ValidateModel(c)
		if err != nil {
			t.Errorf("ValidateModel(%q) unexpected error: %v", c, err)
		}
		if m != CanonicalModel {
			t.Errorf("ValidateModel(%q) = %q, want %q", c, m, CanonicalModel)
		}
	}
}

func TestValidateModelRejectsDisallowed(t *testing.T) {
	disallowed := []string{
		"gemini-2.5-flash",
		"gemini-3.5-flash",
		"gemini-1.5-pro",
		"gemini-2.0-flash",
		"models/gemini-2.5-flash",
		"models/gemini-1.5-pro",
		"gpt-4o",
		"claude-3-5-sonnet",
		"gemini-3.8-live",
		"gemini-3.8-thinking",
	}
	for _, d := range disallowed {
		_, err := ValidateModel(d)
		if err == nil {
			t.Errorf("ValidateModel(%q) should have failed", d)
		}
		if !strings.Contains(err.Error(), "ONLY gemini-4-live") {
			t.Errorf("ValidateModel(%q) error message = %q, want mention of gemini-4-live", d, err)
		}
	}
}

func TestValidateEndpoint(t *testing.T) {
	valid := "wss://generativelanguage.googleapis.com/ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent?key=AIzaTestKey"
	if err := ValidateEndpoint(valid); err != nil {
		t.Errorf("ValidateEndpoint(%q) unexpected error: %v", valid, err)
	}

	invalid := []string{
		"https://generativelanguage.googleapis.com/v1beta/models/gemini-4-live:generateContent",
		"https://generativelanguage.googleapis.com/v1beta/models/gemini-4-live:streamGenerateContent",
		"wss://otherapi.google.com/ws",
		"http://localhost:8080",
	}
	for _, inv := range invalid {
		if err := ValidateEndpoint(inv); err == nil {
			t.Errorf("ValidateEndpoint(%q) should have failed", inv)
		}
	}
}

func TestAssertAllowedModelPanicsOnBadModel(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Errorf("expected AssertAllowedModel to panic on bad model")
		}
	}()
	AssertAllowedModel("gemini-2.5-flash")
}
