package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"ziflo/backend/internal/auth"
)

// BYOK HTTP surface: store, read back presence only, replace, delete, and the
// CSRF/validation refusals. Every test runs against the isolated database the
// other cmd/server tests use, with the same test KEK.

// apiKeyFixture registers a user through the real handler and returns their
// cookie, user id, and the handler.
func apiKeyFixture(t *testing.T) (*auth.Store, http.Handler, *http.Cookie) {
	t.Helper()
	store, h := authTestSetup(t)
	rr := doAuthRequest(t, h, http.MethodPost, "/auth/register",
		`{"email":"byok@example.com","password":"correct horse battery staple"}`, nil, true)
	if rr.Code != http.StatusCreated {
		t.Fatalf("register = %d (%s)", rr.Code, rr.Body.String())
	}
	return store, h, sessionCookieFrom(t, rr)
}

func decodeAPIKey(t *testing.T, body string) apiKeyResponse {
	t.Helper()
	var out apiKeyResponse
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("decode api key response: %v (%s)", err, body)
	}
	return out
}

func TestAPIKeyStoredAndNeverReturned(t *testing.T) {
	store, h, cookie := apiKeyFixture(t)

	// Nothing stored yet.
	rr := doAuthRequest(t, h, http.MethodGet, "/me/api-key", "", cookie, false)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET empty = %d", rr.Code)
	}
	if got := decodeAPIKey(t, rr.Body.String()); got.HasKey {
		t.Fatal("GET before storing reported has_key=true")
	}

	const key = "test-fixture-key-not-a-credential-0002"
	rr = doAuthRequest(t, h, http.MethodPut, "/me/api-key", `{"api_key":"`+key+`"}`, cookie, true)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT = %d (%s)", rr.Code, rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), key) {
		t.Fatal("PUT response echoed the key")
	}
	got := decodeAPIKey(t, rr.Body.String())
	if !got.HasKey || got.Last4 != key[len(key)-4:] {
		t.Fatalf("PUT response = %+v", got)
	}

	// GET reports presence and last4 only — never the key.
	rr = doAuthRequest(t, h, http.MethodGet, "/me/api-key", "", cookie, false)
	if strings.Contains(rr.Body.String(), key) {
		t.Fatal("GET echoed the key")
	}
	if got := decodeAPIKey(t, rr.Body.String()); !got.HasKey || got.Last4 != key[len(key)-4:] {
		t.Fatalf("GET after PUT = %+v", got)
	}

	// The stored row is ciphertext, and it opens under the test KEK.
	users, err := store.GetUserByEmail(context.Background(), "byok@example.com")
	if err != nil {
		t.Fatalf("GetUserByEmail: %v", err)
	}
	row, err := store.GetUserAPIKey(context.Background(), users.ID)
	if err != nil {
		t.Fatalf("GetUserAPIKey: %v", err)
	}
	if string(row.Ciphertext) == key || strings.Contains(string(row.Ciphertext), "test-fixture") {
		t.Fatal("plaintext key found at rest")
	}
	box, err := auth.NewSecretBox(testKEK)
	if err != nil {
		t.Fatalf("NewSecretBox: %v", err)
	}
	plain, err := box.Open(row.Nonce, row.Ciphertext, []byte(users.ID.String()))
	if err != nil {
		t.Fatalf("stored key does not open: %v", err)
	}
	if string(plain) != key {
		t.Fatal("stored key round trip mismatch")
	}
}

func TestAPIKeyMeReportsPresence(t *testing.T) {
	_, h, cookie := apiKeyFixture(t)

	rr := doAuthRequest(t, h, http.MethodGet, "/auth/me", "", cookie, false)
	if !strings.Contains(rr.Body.String(), `"has_api_key":false`) {
		t.Fatalf("/auth/me before key = %s", rr.Body.String())
	}
	rr = doAuthRequest(t, h, http.MethodPut, "/me/api-key",
		`{"api_key":"test-fixture-key-not-a-credential-0002"}`, cookie, true)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT = %d", rr.Code)
	}
	rr = doAuthRequest(t, h, http.MethodGet, "/auth/me", "", cookie, false)
	if !strings.Contains(rr.Body.String(), `"has_api_key":true`) {
		t.Fatalf("/auth/me after key = %s", rr.Body.String())
	}
}

func TestAPIKeyReplaceAndDelete(t *testing.T) {
	_, h, cookie := apiKeyFixture(t)
	const first = "test-fixture-key-not-a-credential-0003"
	const second = "test-fixture-key-not-a-credential-0004"
	doAuthRequest(t, h, http.MethodPut, "/me/api-key", `{"api_key":"`+first+`"}`, cookie, true)
	rr := doAuthRequest(t, h, http.MethodPut, "/me/api-key", `{"api_key":"`+second+`"}`, cookie, true)
	if got := decodeAPIKey(t, rr.Body.String()); got.Last4 != second[len(second)-4:] {
		t.Fatalf("replace last4 = %q", got.Last4)
	}
	rr = doAuthRequest(t, h, http.MethodDelete, "/me/api-key", "", cookie, true)
	if rr.Code != http.StatusOK {
		t.Fatalf("DELETE = %d", rr.Code)
	}
	if got := decodeAPIKey(t, rr.Body.String()); got.HasKey {
		t.Fatal("DELETE reported has_key=true")
	}
	// Idempotent.
	rr = doAuthRequest(t, h, http.MethodDelete, "/me/api-key", "", cookie, true)
	if rr.Code != http.StatusOK {
		t.Fatalf("second DELETE = %d", rr.Code)
	}
	rr = doAuthRequest(t, h, http.MethodGet, "/me/api-key", "", cookie, false)
	if got := decodeAPIKey(t, rr.Body.String()); got.HasKey {
		t.Fatal("key survived delete")
	}
}

func TestAPIKeyRequiresCSRFOnMutations(t *testing.T) {
	_, h, cookie := apiKeyFixture(t)
	rr := doAuthRequest(t, h, http.MethodPut, "/me/api-key",
		`{"api_key":"test-fixture-key-not-a-credential-0002"}`, cookie, false)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("PUT without CSRF = %d, want 403", rr.Code)
	}
	rr = doAuthRequest(t, h, http.MethodDelete, "/me/api-key", "", cookie, false)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("DELETE without CSRF = %d, want 403", rr.Code)
	}
}

func TestAPIKeyRequiresSession(t *testing.T) {
	_, h, _ := apiKeyFixture(t)
	for _, tc := range []struct{ method, body string }{
		{http.MethodGet, ""},
		{http.MethodPut, `{"api_key":"test-fixture-key-not-a-credential-0002"}`},
		{http.MethodDelete, ""},
	} {
		rr := doAuthRequest(t, h, tc.method, "/me/api-key", tc.body, nil, true)
		if rr.Code != http.StatusUnauthorized {
			t.Errorf("%s without session = %d, want 401", tc.method, rr.Code)
		}
	}
}

func TestAPIKeyRejectsBadFormat(t *testing.T) {
	_, h, cookie := apiKeyFixture(t)
	for name, body := range map[string]string{
		"short":      `{"api_key":"short"}`,
		"empty":      `{"api_key":""}`,
		"with space": `{"api_key":"AIza TEST FIXTURE 0000000000000000"}`,
		"too long":   `{"api_key":"` + strings.Repeat("A", 201) + `"}`,
		"not json":   `api_key=oops`,
	} {
		rr := doAuthRequest(t, h, http.MethodPut, "/me/api-key", body, cookie, true)
		if rr.Code != http.StatusBadRequest {
			t.Errorf("%s: PUT = %d, want 400 (%s)", name, rr.Code, rr.Body.String())
		}
	}
	// A trailing newline from a paste is trimmed, not rejected.
	rr := doAuthRequest(t, h, http.MethodPut, "/me/api-key",
		`{"api_key":"test-fixture-key-not-a-credential-0002\n"}`, cookie, true)
	if rr.Code != http.StatusOK {
		t.Fatalf("trailing newline rejected: %d (%s)", rr.Code, rr.Body.String())
	}
}
