package main

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestResumeStorePutGetAndExpiry(t *testing.T) {
	store := NewResumeStore(DefaultResumeTTL)
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }

	uid := uuid.New()
	fp := sessionFingerprint("English", "Intermediate", "Aoede", "Kai", "travel")

	store.Put(uid, fp, "tok-123")
	got, ok := store.Get(uid, fp)
	if !ok || got != "tok-123" {
		t.Fatalf("Get before expiry = (%q, %v), want (%q, true)", got, ok, "tok-123")
	}

	// Empty handle must never be stored.
	uidEmpty := uuid.New()
	store.Put(uidEmpty, fp, "")
	if got, ok := store.Get(uidEmpty, fp); ok || got != "" {
		t.Fatalf("Get empty handle = (%q, %v), want (\"\", false)", got, ok)
	}

	// Advance past the 2-hour TTL: entry expires and is evicted.
	now = now.Add(DefaultResumeTTL + time.Second)
	if got, ok := store.Get(uid, fp); ok || got != "" {
		t.Fatalf("Get after TTL = (%q, %v), want (\"\", false)", got, ok)
	}
	store.mu.Lock()
	remaining := len(store.entries)
	store.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("entries remaining after lazy expiry = %d, want 0", remaining)
	}
}

func TestResumeStoreFingerprintMismatchClears(t *testing.T) {
	store := NewResumeStore(DefaultResumeTTL)
	uid := uuid.New()

	fpBase := sessionFingerprint("English", "Intermediate", "Aoede", "Kai", "travel")
	fpPersona := sessionFingerprint("English", "Intermediate", "Aoede", "Elena", "travel")
	fpTopic := sessionFingerprint("English", "Intermediate", "Aoede", "Kai", "food")

	store.Put(uid, fpBase, "tok-abc")
	if got, ok := store.Get(uid, fpPersona); ok || got != "" {
		t.Fatalf("Get with changed persona = (%q, %v), want (\"\", false)", got, ok)
	}
	// Mismatch must delete the stale entry, so even the original fingerprint is gone.
	if got, ok := store.Get(uid, fpBase); ok || got != "" {
		t.Fatalf("Get after mismatch clear = (%q, %v), want (\"\", false)", got, ok)
	}

	store.Put(uid, fpBase, "tok-def")
	if got, ok := store.Get(uid, fpTopic); ok || got != "" {
		t.Fatalf("Get with changed topic = (%q, %v), want (\"\", false)", got, ok)
	}
	if got, ok := store.Get(uid, fpBase); ok || got != "" {
		t.Fatalf("Get after topic mismatch clear = (%q, %v), want (\"\", false)", got, ok)
	}

	// Whitespace-trimmed equality and length-prefixed collision resistance.
	if a, b := sessionFingerprint(" English ", "Intermediate", "Aoede", "Kai", "travel"), fpBase; a != b {
		t.Fatalf("trimmed fingerprint %q != %q", a, b)
	}
	if a, b := sessionFingerprint("ab", "c", "Aoede", "Kai", ""), sessionFingerprint("a", "bc", "Aoede", "Kai", ""); a == b {
		t.Fatalf("length-prefixed fingerprints collided: %q == %q", a, b)
	}
}

func TestResumeStoreDelete(t *testing.T) {
	store := NewResumeStore(DefaultResumeTTL)
	uid1 := uuid.New()
	uid2 := uuid.New()
	fp := sessionFingerprint("English", "Intermediate", "Aoede", "Kai", "travel")

	store.Put(uid1, fp, "tok-1")
	store.Put(uid2, fp, "tok-2")
	store.Delete(uid1)

	if got, ok := store.Get(uid1, fp); ok || got != "" {
		t.Fatalf("Get deleted user = (%q, %v), want (\"\", false)", got, ok)
	}
	if got, ok := store.Get(uid2, fp); !ok || got != "tok-2" {
		t.Fatalf("Get other user = (%q, %v), want (%q, true)", got, ok, "tok-2")
	}
}
