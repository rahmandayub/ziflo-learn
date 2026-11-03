package gemini

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/joho/godotenv"
)

func TestLiveAPITemperatureSupport(t *testing.T) {
	if os.Getenv("ZIFLO_LIVE_EVAL") != "1" {
		t.Skip("skipping live test without ZIFLO_LIVE_EVAL=1")
	}
	_ = godotenv.Load("../../.env")
	apiKey := os.Getenv("GEMINI_API_KEY")
	if apiKey == "" {
		t.Fatal("GEMINI_API_KEY not set")
	}

	endpoint := fmt.Sprintf(LiveWSEndpoint, url.QueryEscape(apiKey))
	conn, _, err := websocket.DefaultDialer.Dial(endpoint, nil)
	if err != nil {
		t.Fatalf("dial failed: %v", err)
	}
	defer conn.Close()

	temp := 0.2
	setup := BidiSetupMessage{
		Setup: SetupConfig{
			Model: CanonicalModel,
			GenerationConfig: &GenerationConfig{
				ResponseModalities: []string{"AUDIO"},
				Temperature:        &temp,
			},
		},
	}
	if err := conn.WriteJSON(setup); err != nil {
		t.Fatalf("setup write failed: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err = awaitSetup(ctx, conn)
	if err != nil {
		t.Fatalf("setup with temperature failed: %v", err)
	}
	t.Log("Live API accepted setup with temperature=0.2 successfully!")
}

