package gemini

import "testing"

// Substring matching on free-text topic collides:
// "bossa nova" contains "boss", "friendly customer service" contains
// "friend", "informal chat" contains "formal". These must NOT route to
// the professional/friend buckets; they must hit the permissive fallback
// (all registers acceptable, incl. blunt) so no forced rewrite occurs.
func TestSubstringCollisions(t *testing.T) {
	cases := []struct {
		scenario string
		formal   string
		// expected accept set size: fallback has 5 (incl blunt),
		// boss bucket has 2 (formal, polite), friend bucket has 4, etc.
		wantFallback bool
	}{
		{"discussing bossa nova music", "", true},
		{"friendly customer service feedback", "", false}, // must be customer-service bucket, not friend
		{"informal chat about weekend", "", true},          // informal != formal
		{"discussing quantum computing on Mars", "conversational", true},
	}
	for _, tc := range cases {
		got := AcceptableRegisters(tc.scenario, tc.formal)
		if tc.wantFallback {
			if len(got) != 5 || !got["blunt"] || !got["casual"] || !got["formal"] {
				t.Errorf("scenario %q: expected permissive fallback (5 regs incl blunt), got %v", tc.scenario, got)
			}
		} else {
			// friendly customer service must be polite/neutral only (no blunt, no casual)
			if tc.scenario == "friendly customer service feedback" {
				if got["blunt"] || got["casual"] {
					t.Errorf("collision: %q routed to friend bucket %v, want customer-service {polite,neutral}", tc.scenario, got)
				}
				if !got["polite"] || !got["neutral"] {
					t.Errorf("customer-service bucket missing polite/neutral: %v", got)
				}
			}
		}
	}
	// Explicit blunt permissiveness: unknown scenario must accept blunt.
	if !IsRegisterAcceptable("blunt", "discussing quantum computing on Mars", "conversational") {
		t.Errorf("fallback must accept blunt (no forced rewrite for blunt)")
	}
	for _, reg := range []string{"casual", "neutral", "polite", "formal", "blunt"} {
		if !IsRegisterAcceptable(reg, "discussing bossa nova", "") {
			t.Errorf("bossa nova must accept %q via fallback", reg)
		}
	}
}
