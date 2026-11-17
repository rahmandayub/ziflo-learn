package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Corrections HTTP surface (design §7): GET/PUT/POST /me/corrections and
// DELETE /me/corrections/{id} with body caps (1 MiB bulk, 16 KiB single)
// and 409 already_migrated / correction_limit mapping.

func registerCorrectionCookie(t *testing.T, h http.Handler, email string) *http.Cookie {
	t.Helper()
	rr := doAuthRequest(t, h, http.MethodPost, "/auth/register",
		`{"email":"`+email+`","password":"correct horse battery staple"}`, nil, true)
	if rr.Code != http.StatusCreated {
		t.Fatalf("register %s = %d, want 201 (body %q)", email, rr.Code, rr.Body.String())
	}
	return sessionCookieFrom(t, rr)
}

func TestCorrectionsHTTPFlow(t *testing.T) {
	_, h := authTestSetup(t)
	cookie := registerCorrectionCookie(t, h, "corr-flow@example.com")

	// Empty list first.
	rr := doAuthRequest(t, h, http.MethodGet, "/me/corrections", "", cookie, false)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET empty = %d, want 200 (body %q)", rr.Code, rr.Body.String())
	}
	var list struct {
		Corrections []map[string]any `json:"corrections"`
	}
	if err := json.NewDecoder(rr.Body).Decode(&list); err != nil {
		t.Fatalf("GET empty body: %v", err)
	}
	if len(list.Corrections) != 0 {
		t.Fatalf("GET empty corrections = %d, want 0", len(list.Corrections))
	}

	// Single POST, then the normalized duplicate: still one row.
	post := func(body string) *httptest.ResponseRecorder {
		return doAuthRequest(t, h, http.MethodPost, "/me/corrections", body, cookie, true)
	}
	if rr := post(`{"original":" café ","corrected":"cafe"}`); rr.Code != http.StatusOK {
		t.Fatalf("POST = %d, want 200 (body %q)", rr.Code, rr.Body.String())
	}
	if rr := post(`{"original":"café","corrected":"cafe"}`); rr.Code != http.StatusOK {
		t.Fatalf("POST normalized dupe = %d, want 200 (body %q)", rr.Code, rr.Body.String())
	}
	rr = doAuthRequest(t, h, http.MethodGet, "/me/corrections", "", cookie, false)
	list.Corrections = nil
	if err := json.NewDecoder(rr.Body).Decode(&list); err != nil {
		t.Fatalf("GET body: %v", err)
	}
	if len(list.Corrections) != 1 {
		t.Fatalf("GET after normalized re-POST = %d rows, want 1", len(list.Corrections))
	}
	id, _ := list.Corrections[0]["id"].(string)
	if id == "" {
		t.Fatal("GET item has no id")
	}

	// Bulk PUT migrates; a second PUT is 409 already_migrated.
	put := func(body string) *httptest.ResponseRecorder {
		return doAuthRequest(t, h, http.MethodPut, "/me/corrections", body, cookie, true)
	}
	if rr := put(`{"items":[{"original":"bulk","corrected":"bulk!"}]}`); rr.Code != http.StatusOK {
		t.Fatalf("PUT = %d, want 200 (body %q)", rr.Code, rr.Body.String())
	}
	if rr := put(`{"items":[{"original":"other","corrected":"other!"}]}`); rr.Code != http.StatusConflict {
		t.Fatalf("second PUT = %d, want 409 (body %q)", rr.Code, rr.Body.String())
	} else if got := errorCode(t, rr); got != "already_migrated" {
		t.Fatalf("second PUT code = %q, want already_migrated", got)
	}

	// Delete the single-synced row; the list shrinks by one.
	rr = doAuthRequest(t, h, http.MethodDelete, "/me/corrections/"+id, "", cookie, true)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("DELETE = %d, want 204 (body %q)", rr.Code, rr.Body.String())
	}
	rr = doAuthRequest(t, h, http.MethodGet, "/me/corrections", "", cookie, false)
	list.Corrections = nil
	if err := json.NewDecoder(rr.Body).Decode(&list); err != nil {
		t.Fatalf("GET after delete body: %v", err)
	}
	if len(list.Corrections) != 1 {
		t.Fatalf("GET after delete = %d rows, want 1 (bulk row survives)", len(list.Corrections))
	}
}

func TestCorrectionsHTTPValidation(t *testing.T) {
	_, h := authTestSetup(t)
	cookie := registerCorrectionCookie(t, h, "corr-valid@example.com")

	// Over-long single POST is 400, never a raw CHECK 500.
	big := strings.Repeat("x", 501)
	rr := doAuthRequest(t, h, http.MethodPost, "/me/corrections",
		`{"original":"`+big+`","corrected":"y"}`, cookie, true)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("POST over-long = %d, want 400 (body %q)", rr.Code, rr.Body.String())
	}
	if got := errorCode(t, rr); got != "validation_failed" {
		t.Fatalf("POST over-long code = %q, want validation_failed", got)
	}

	// Malformed JSON is 400 validation_failed.
	rr = doAuthRequest(t, h, http.MethodPost, "/me/corrections", `{"original":`, cookie, true)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("POST malformed = %d, want 400", rr.Code)
	}

	// 201-item bulk PUT is 400 validation_failed.
	var sb strings.Builder
	sb.WriteString(`{"items":[`)
	for i := 0; i < 201; i++ {
		if i > 0 {
			sb.WriteString(",")
		}
		sb.WriteString(`{"original":"bulk-` + strings.Repeat("a", 10) + `","corrected":"x"}`)
	}
	sb.WriteString(`]}`)
	rr = doAuthRequest(t, h, http.MethodPut, "/me/corrections", sb.String(), cookie, true)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("PUT 201 items = %d, want 400 (body %q)", rr.Code, rr.Body.String())
	}
	if got := errorCode(t, rr); got != "validation_failed" {
		t.Fatalf("PUT 201 items code = %q, want validation_failed", got)
	}

	// Bulk body over the 1 MiB cap is 400 validation_failed.
	huge := `{"items":[{"original":"` + strings.Repeat("z", 1024*1024+1) + `","corrected":"x"}]}`
	rr = doAuthRequest(t, h, http.MethodPut, "/me/corrections", huge, cookie, true)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("PUT oversize = %d, want 400", rr.Code)
	}
	if got := errorCode(t, rr); got != "validation_failed" {
		t.Fatalf("PUT oversize code = %q, want validation_failed", got)
	}

	// Unknown id deletes 404; malformed ids are 400.
	rr = doAuthRequest(t, h, http.MethodDelete, "/me/corrections/00000000-0000-0000-0000-000000000000", "", cookie, true)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("DELETE missing = %d, want 404 (body %q)", rr.Code, rr.Body.String())
	}
	rr = doAuthRequest(t, h, http.MethodDelete, "/me/corrections/not-a-uuid", "", cookie, true)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("DELETE malformed id = %d, want 400", rr.Code)
	}
	if got := errorCode(t, rr); got != "validation_failed" {
		t.Fatalf("DELETE malformed id code = %q, want validation_failed", got)
	}

	// Mutating routes still require the CSRF header.
	rr = doAuthRequest(t, h, http.MethodPost, "/me/corrections", `{"original":"a","corrected":"b"}`, cookie, false)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("POST without X-Requested-With = %d, want 403", rr.Code)
	}

	// Unauthenticated reads are 401 auth_required.
	rr = doAuthRequest(t, h, http.MethodGet, "/me/corrections", "", nil, false)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("GET without session = %d, want 401", rr.Code)
	}
	if got := errorCode(t, rr); got != "auth_required" {
		t.Fatalf("GET without session code = %q, want auth_required", got)
	}
}
