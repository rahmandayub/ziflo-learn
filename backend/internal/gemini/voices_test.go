package gemini

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestVoicesClientListPrebuiltAndCache(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("x-goog-api-key") != "AIzaTestKey123456" {
			t.Fatalf("unexpected api key header: %q", r.Header.Get("x-goog-api-key"))
		}
		if r.URL.Query().Get("type") != "prebuilt" {
			t.Fatalf("expected type=prebuilt, got %q", r.URL.Query().Get("type"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"voices": [
				{
					"id": "Kore",
					"name": "voices/Kore",
					"displayName": "Kore",
					"languageCode": "en-US",
					"accent": "American",
					"gender": "female",
					"description": "Crisp conversational voice"
				}
			],
			"nextPageToken": "page-2"
		}`))
	}))
	defer srv.Close()

	vc := &VoicesClient{
		endpoint:   srv.URL,
		httpClient: srv.Client(),
		ttl:        time.Minute,
		cache:      make(map[string]cachedVoicesEntry),
	}

	res1, err := vc.ListPrebuilt(context.Background(), "AIzaTestKey123456", VoicesFilter{LanguageCode: "en-US"})
	if err != nil {
		t.Fatalf("ListPrebuilt failed: %v", err)
	}
	if len(res1.Voices) != 1 || res1.Voices[0].VoiceName != "Kore" || res1.Voices[0].Accent != "American" {
		t.Fatalf("unexpected voices result: %+v", res1)
	}
	if res1.NextPageToken != "page-2" {
		t.Fatalf("expected nextPageToken page-2, got %q", res1.NextPageToken)
	}

	// Second call with identical filter must hit cache.
	_, err = vc.ListPrebuilt(context.Background(), "AIzaTestKey123456", VoicesFilter{LanguageCode: "en-US"})
	if err != nil {
		t.Fatalf("ListPrebuilt cached call failed: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 upstream HTTP call due to cache, got %d", hits.Load())
	}
}
