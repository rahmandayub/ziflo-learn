package gemini

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"ziflo/backend/internal/obs"
)

// PrebuiltVoice is a normalized Gemini 4 Live prebuilt voice from GET /v1beta/voices.
type PrebuiltVoice struct {
	ID           string `json:"id"`
	VoiceName    string `json:"voice_name"`
	DisplayName  string `json:"display_name"`
	LanguageCode string `json:"language_code"`
	Accent       string `json:"accent"`
	Gender       string `json:"gender"`
	Description  string `json:"description,omitempty"`
}

// VoicesFilter bounds query parameters forwarded to GET /v1beta/voices.
type VoicesFilter struct {
	LanguageCode string
	Accent       string
	Gender       string
	Search       string
	PageSize     int
	PageToken    string
}

// VoicesListResult is the normalized list returned to the frontend.
type VoicesListResult struct {
	Voices        []PrebuiltVoice `json:"voices"`
	NextPageToken string          `json:"next_page_token,omitempty"`
}

type cachedVoicesEntry struct {
	result    VoicesListResult
	expiresAt time.Time
}

// VoicesClient queries GET /v1beta/voices?type=prebuilt and caches prebuilt results in memory.
type VoicesClient struct {
	endpoint   string
	httpClient *http.Client
	ttl        time.Duration

	mu    sync.RWMutex
	cache map[string]cachedVoicesEntry
}

// NewVoicesClient constructs a VoicesClient targeting the Gemini v1beta Voices API.
func NewVoicesClient() *VoicesClient {
	return &VoicesClient{
		endpoint:   VoicesRESTEndpoint,
		httpClient: &http.Client{Timeout: 10 * time.Second},
		ttl:        15 * time.Minute,
		cache:      make(map[string]cachedVoicesEntry),
	}
}

func (f VoicesFilter) cacheKey() string {
	return strings.Join([]string{
		strings.ToLower(strings.TrimSpace(f.LanguageCode)),
		strings.ToLower(strings.TrimSpace(f.Accent)),
		strings.ToLower(strings.TrimSpace(f.Gender)),
		strings.ToLower(strings.TrimSpace(f.Search)),
		fmt.Sprintf("%d", f.PageSize),
		strings.TrimSpace(f.PageToken),
	}, "|")
}

// ListPrebuilt fetches prebuilt voices from /v1beta/voices using the caller's API key.
func (vc *VoicesClient) ListPrebuilt(ctx context.Context, apiKey string, filter VoicesFilter) (VoicesListResult, error) {
	if strings.TrimSpace(apiKey) == "" {
		return VoicesListResult{}, fmt.Errorf("voices: api key required")
	}

	key := filter.cacheKey()
	vc.mu.RLock()
	if entry, ok := vc.cache[key]; ok && time.Now().Before(entry.expiresAt) {
		vc.mu.RUnlock()
		return entry.result, nil
	}
	vc.mu.RUnlock()

	u, err := url.Parse(vc.endpoint)
	if err != nil {
		return VoicesListResult{}, fmt.Errorf("voices: invalid endpoint: %w", err)
	}
	q := u.Query()
	q.Set("type", "prebuilt")
	if v := strings.TrimSpace(filter.LanguageCode); v != "" {
		q.Set("language_code", v)
	}
	if v := strings.TrimSpace(filter.Accent); v != "" {
		q.Set("accent", v)
	}
	if v := strings.TrimSpace(filter.Gender); v != "" {
		q.Set("gender", v)
	}
	if v := strings.TrimSpace(filter.Search); v != "" {
		q.Set("search", v)
	}
	if filter.PageSize > 0 {
		q.Set("page_size", fmt.Sprintf("%d", filter.PageSize))
	}
	if v := strings.TrimSpace(filter.PageToken); v != "" {
		q.Set("page_token", v)
	}
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return VoicesListResult{}, fmt.Errorf("voices: build request: %w", err)
	}
	req.Header.Set("x-goog-api-key", apiKey)
	req.Header.Set("Accept", "application/json")

	resp, err := vc.httpClient.Do(req)
	if err != nil {
		return VoicesListResult{}, fmt.Errorf("voices: request failed: %s", obs.RedactSecrets(err.Error()))
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return VoicesListResult{}, fmt.Errorf("voices: read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return VoicesListResult{}, &ApiError{
			Code: resp.StatusCode,
			Msg:  fmt.Sprintf("voices api returned HTTP %d", resp.StatusCode),
		}
	}

	var raw struct {
		Voices []struct {
			ID           string   `json:"id"`
			Name         string   `json:"name"`
			DisplayName  string   `json:"displayName"`
			LanguageCode string   `json:"languageCode"`
			Languages    []string `json:"languageCodes"`
			Accent       string   `json:"accent"`
			Gender       string   `json:"gender"`
			Description  string   `json:"description"`
		} `json:"voices"`
		NextPageToken string `json:"nextPageToken"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return VoicesListResult{}, fmt.Errorf("voices: decode response: %w", err)
	}

	out := VoicesListResult{
		Voices:        make([]PrebuiltVoice, 0, len(raw.Voices)),
		NextPageToken: raw.NextPageToken,
	}
	for _, v := range raw.Voices {
		voiceName := strings.TrimSpace(v.ID)
		if voiceName == "" {
			voiceName = strings.TrimSpace(v.Name)
		}
		display := strings.TrimSpace(v.DisplayName)
		if display == "" {
			display = voiceName
		}
		lang := strings.TrimSpace(v.LanguageCode)
		if lang == "" && len(v.Languages) > 0 {
			lang = strings.TrimSpace(v.Languages[0])
		}
		out.Voices = append(out.Voices, PrebuiltVoice{
			ID:           voiceName,
			VoiceName:    voiceName,
			DisplayName:  display,
			LanguageCode: lang,
			Accent:       strings.TrimSpace(v.Accent),
			Gender:       strings.TrimSpace(v.Gender),
			Description:  strings.TrimSpace(v.Description),
		})
	}

	vc.mu.Lock()
	vc.cache[key] = cachedVoicesEntry{
		result:    out,
		expiresAt: time.Now().Add(vc.ttl),
	}
	vc.mu.Unlock()

	return out, nil
}
