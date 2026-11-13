package gemini

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDefaultSetupWireJSONOmitsTemperature(t *testing.T) {
	// Assert that default setup wire JSON omits the "temperature" key entirely,
	// preserving the Live API's server-side default unless explicitly configured.
	c := &Client{model: CanonicalModel, voiceName: "Aoede"}

	// 1. Production session setup message (v1 and v2)
	for _, prof := range []string{"", FeedbackProfileV2} {
		c.SetFeedbackProfile(prof)
		setupMsg := c.buildSetupMessage("English", "Intermediate", "", "Kai", "", "casual chat")
		raw, err := json.Marshal(setupMsg)
		if err != nil {
			t.Fatalf("[%s] marshal setup failed: %v", prof, err)
		}
		if strings.Contains(string(raw), `"temperature"`) {
			t.Errorf("[%s] wire JSON must not contain 'temperature' key by default: %s", prof, string(raw))
		}
	}

	// 2. Explicit temperature present when set
	temp := 0.2
	cfgWithTemp := GenerationConfig{
		ResponseModalities: []string{"AUDIO"},
		Temperature:        &temp,
	}
	rawTemp, err := json.Marshal(cfgWithTemp)
	if err != nil {
		t.Fatalf("marshal with temp failed: %v", err)
	}
	if !strings.Contains(string(rawTemp), `"temperature":0.2`) {
		t.Errorf("wire JSON should contain 'temperature':0.2 when set: %s", string(rawTemp))
	}

	// 3. Default GenerationConfig omits temperature
	defaultCfg := GenerationConfig{ResponseModalities: []string{"AUDIO"}}
	rawDefault, err := json.Marshal(defaultCfg)
	if err != nil {
		t.Fatalf("marshal default failed: %v", err)
	}
	if strings.Contains(string(rawDefault), `"temperature"`) {
		t.Errorf("default GenerationConfig must omit 'temperature': %s", string(rawDefault))
	}
}
