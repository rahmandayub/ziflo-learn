package main

import (
	"sync"
	"time"

	"github.com/google/uuid"
	"ziflo/backend/internal/session"
)

// DefaultResumeTTL bounds cross-WebSocket session resumption handles.
const DefaultResumeTTL = 2 * time.Hour

const resumeStorePruneThreshold = 128

type resumeEntry struct {
	handle      string
	fingerprint string
	expiresAt   time.Time
}

// ResumeStore keeps at most one short-lived Gemini session resumption handle
// per authenticated user, scoped by settings fingerprint and TTL.
type ResumeStore struct {
	mu      sync.Mutex
	entries map[uuid.UUID]resumeEntry
	ttl     time.Duration
	now     func() time.Time
}

// NewResumeStore returns an in-memory ResumeStore with the given TTL.
func NewResumeStore(ttl time.Duration) *ResumeStore {
	if ttl <= 0 {
		ttl = DefaultResumeTTL
	}
	return &ResumeStore{
		entries: make(map[uuid.UUID]resumeEntry),
		ttl:     ttl,
		now:     time.Now,
	}
}

// Get returns the stored handle for userID only when unexpired and matching
// fingerprint. Expired or mismatched entries are deleted immediately.
func (s *ResumeStore) Get(userID uuid.UUID, fingerprint string) (string, bool) {
	if s == nil || userID == uuid.Nil {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[userID]
	if !ok {
		return "", false
	}
	if !s.now().Before(entry.expiresAt) || entry.fingerprint != fingerprint {
		delete(s.entries, userID)
		return "", false
	}
	return entry.handle, true
}

// Put stores handle for userID under fingerprint with a fresh TTL. Empty handles
// are ignored.
func (s *ResumeStore) Put(userID uuid.UUID, fingerprint, handle string) {
	if s == nil || userID == uuid.Nil || handle == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if len(s.entries) >= resumeStorePruneThreshold {
		for k, e := range s.entries {
			if !now.Before(e.expiresAt) {
				delete(s.entries, k)
			}
		}
	}
	s.entries[userID] = resumeEntry{
		handle:      handle,
		fingerprint: fingerprint,
		expiresAt:   now.Add(s.ttl),
	}
}

// Delete removes any stored handle for userID.
func (s *ResumeStore) Delete(userID uuid.UUID) {
	if s == nil || userID == uuid.Nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.entries, userID)
}

func sessionFingerprint(lang, level, voice, persona, topic string) string {
	return session.SettingsFingerprint(lang, level, voice, persona, topic)
}
