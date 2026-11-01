// backend/internal/gemini/activity_test.go
package gemini

import (
	"encoding/json"
	"strings"
	"testing"
)

// The root cause of mid-hold replies was Gemini's automatic VAD ending the
// turn on any pause. The fix is only correct if the setup payload actually
// carries realtimeInputConfig.automaticActivityDetection.disabled = true.
func TestSetupDisablesAutomaticActivityDetection(t *testing.T) {
	client := NewClient("dummy-key", "models/gemini-3.8-live", "Aoede", ClientCallbacks{})
	msg := client.buildSetupMessage("English", "Intermediate", "", "Kai", "", "")

	if msg.Setup.RealtimeInputConfig == nil {
		t.Fatal("setup must include realtimeInputConfig (auto-VAD must be explicitly disabled)")
	}
	aad := msg.Setup.RealtimeInputConfig.AutomaticActivityDetection
	if aad == nil {
		t.Fatal("setup must include realtimeInputConfig.automaticActivityDetection")
	}
	if !aad.Disabled {
		t.Error("automaticActivityDetection.disabled must be true for manual VAD")
	}

	raw, err := json.Marshal(msg)
	if err != nil {
		t.Fatalf("Failed to marshal setup message: %v", err)
	}
	// `disabled` must survive the omitempty rules: a false-valued bool would be
	// dropped from the wire and silently re-enable auto-VAD.
	if !containsJSON(raw, `"automaticActivityDetection":{"disabled":true}`) {
		t.Errorf("wire payload must disable auto-VAD, got: %s", raw)
	}
}

// audioStreamEnd conflicts with manual VAD: the docs say it is not sent when
// automatic activity detection is disabled, and activityEnd marks the end.
func TestSetupPayloadHasNoAudioStreamEnd(t *testing.T) {
	client := NewClient("dummy-key", "models/gemini-3.8-live", "Aoede", ClientCallbacks{})
	raw, err := json.Marshal(client.buildSetupMessage("English", "Intermediate", "", "Kai", "", ""))
	if err != nil {
		t.Fatalf("Failed to marshal setup message: %v", err)
	}
	if containsJSON(raw, "audioStreamEnd") {
		t.Errorf("setup must not reference audioStreamEnd, got: %s", raw)
	}
}

// RealtimeInput must not even be able to serialize audioStreamEnd any more.
func TestRealtimeInputSerializesActivitySignals(t *testing.T) {
	start, err := json.Marshal(BidiRealtimeInputMessage{
		RealtimeInput: RealtimeInput{ActivityStart: &struct{}{}},
	})
	if err != nil {
		t.Fatalf("Failed to marshal activityStart: %v", err)
	}
	if string(start) != `{"realtimeInput":{"activityStart":{}}}` {
		t.Errorf("Unexpected activityStart payload: %s", start)
	}

	end, err := json.Marshal(BidiRealtimeInputMessage{
		RealtimeInput: RealtimeInput{ActivityEnd: &struct{}{}},
	})
	if err != nil {
		t.Fatalf("Failed to marshal activityEnd: %v", err)
	}
	if string(end) != `{"realtimeInput":{"activityEnd":{}}}` {
		t.Errorf("Unexpected activityEnd payload: %s", end)
	}
}

// Audio chunks must keep their existing shape: the fix must not disturb audio.
func TestAudioChunkPayloadUnchanged(t *testing.T) {
	raw, err := json.Marshal(BidiRealtimeInputMessage{
		RealtimeInput: RealtimeInput{
			Audio: &Blob{MimeType: "audio/pcm;rate=16000", Data: "AAAA"},
		},
	})
	if err != nil {
		t.Fatalf("Failed to marshal audio chunk: %v", err)
	}
	expected := `{"realtimeInput":{"audio":{"mimeType":"audio/pcm;rate=16000","data":"AAAA"}}}`
	if string(raw) != expected {
		t.Errorf("Expected %s, got %s", expected, raw)
	}
}

func containsJSON(haystack []byte, needle string) bool {
	return strings.Contains(string(haystack), needle)
}
