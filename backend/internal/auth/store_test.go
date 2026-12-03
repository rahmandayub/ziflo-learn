package auth

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"ziflo/backend/internal/db"
	"ziflo/backend/migrations"
)

var testEmailSeq atomic.Int64

func testStore(t *testing.T) *Store {
	t.Helper()
	dsn := os.Getenv("ZIFLO_TEST_DATABASE_URL")
	if dsn == "" {
		if os.Getenv("CI") == "true" {
			t.Fatal("ZIFLO_TEST_DATABASE_URL is required in CI")
		}
		t.Skip("ZIFLO_TEST_DATABASE_URL unset; skipping (non-CI)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, err := db.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(ctx, pool, migrations.FS); err != nil {
		t.Fatalf("db.Migrate: %v", err)
	}
	if _, err := pool.Exec(ctx, `truncate users cascade`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	return NewStore(pool)
}

func testUser(t *testing.T, s *Store, ctx context.Context) *User {
	t.Helper()
	n := testEmailSeq.Add(1)
	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	u, err := s.CreateUser(ctx, fmt.Sprintf("task4-%d@example.com", n), hash, "Task Four")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	return u
}

func TestSessionLookupRejectsExpired(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	now := time.Now().UTC().Truncate(time.Second)
	u := testUser(t, s, ctx)

	raw, sess, err := s.CreateSession(ctx, u.ID, now)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if !sess.ExpiresAt.Equal(now.Add(30 * 24 * time.Hour)) {
		t.Fatalf("expires_at = %v, want now+30d", sess.ExpiresAt)
	}
	if !sess.AbsoluteExpiresAt.Equal(now.Add(90 * 24 * time.Hour)) {
		t.Fatalf("absolute_expires_at = %v, want now+90d", sess.AbsoluteExpiresAt)
	}

	// Sliding expiry untouched: 31 days out is gone.
	if _, err := s.LookupSession(ctx, raw, now.Add(31*24*time.Hour)); err != ErrNotFound {
		t.Fatalf("LookupSession(now+31d) = %v, want ErrNotFound", err)
	}

	// Touch at now+20d slides expiry to min(touch+30d, absolute) = now+50d.
	touched, err := s.TouchSession(ctx, sess.ID, now.Add(20*24*time.Hour))
	if err != nil {
		t.Fatalf("TouchSession: %v", err)
	}
	if !touched.ExpiresAt.Equal(now.Add(50 * 24 * time.Hour)) {
		t.Fatalf("touched expires_at = %v, want now+50d", touched.ExpiresAt)
	}
	if !touched.AbsoluteExpiresAt.Equal(sess.AbsoluteExpiresAt) {
		t.Fatalf("touch moved the absolute cap: %v", touched.AbsoluteExpiresAt)
	}
	if _, err := s.LookupSession(ctx, raw, now.Add(40*24*time.Hour)); err != nil {
		t.Fatalf("LookupSession(now+40d) after touch = %v, want nil", err)
	}

	// Touch at now+65d would slide to now+95d but the 90d cap holds.
	capped, err := s.TouchSession(ctx, sess.ID, now.Add(65*24*time.Hour))
	if err != nil {
		t.Fatalf("TouchSession near cap: %v", err)
	}
	if !capped.ExpiresAt.Equal(now.Add(90 * 24 * time.Hour)) {
		t.Fatalf("capped expires_at = %v, want now+90d (never past the cap)", capped.ExpiresAt)
	}

	// Just inside the absolute cap the session still resolves...
	if _, err := s.LookupSession(ctx, raw, now.Add(89*24*time.Hour)); err != nil {
		t.Fatalf("LookupSession(now+89d) = %v, want nil", err)
	}
	// ...and past it the session is gone.
	if _, err := s.LookupSession(ctx, raw, now.Add(91*24*time.Hour)); err != ErrNotFound {
		t.Fatalf("LookupSession(now+91d) = %v, want ErrNotFound", err)
	}
}

func TestLinkGoogleClearsPasswordAndRevokesSessions(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	now := time.Now().UTC().Truncate(time.Second)
	u := testUser(t, s, ctx)
	if !u.HasPassword {
		t.Fatal("new password user reports HasPassword=false")
	}

	raw, _, err := s.CreateSession(ctx, u.ID, now)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if _, err := s.LookupSession(ctx, raw, now); err != nil {
		t.Fatalf("LookupSession before link = %v, want nil", err)
	}

	linked, err := s.LinkGoogle(ctx, u.ID, "google-sub-123")
	if err != nil {
		t.Fatalf("LinkGoogle: %v", err)
	}
	if linked.HasPassword {
		t.Fatal("linked user still reports HasPassword=true")
	}
	if !linked.HasGoogle {
		t.Fatal("linked user reports HasGoogle=false")
	}

	// Every pre-link session is dead.
	if _, err := s.LookupSession(ctx, raw, now); err != ErrNotFound {
		t.Fatalf("LookupSession after link = %v, want ErrNotFound", err)
	}
}

func TestSessionStoresOnlyTokenHash(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	now := time.Now().UTC().Truncate(time.Second)
	u := testUser(t, s, ctx)

	raw, _, err := s.CreateSession(ctx, u.ID, now)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if len(raw) < 43 {
		t.Fatalf("raw token too short: %q", raw)
	}
	want := HashToken(raw)

	var stored []byte
	if err := s.pool.QueryRow(ctx, `select token_hash from sessions where token_hash=$1`, want).Scan(&stored); err != nil {
		t.Fatalf("session row missing by token hash: %v", err)
	}
	if !bytes.Equal(stored, want) {
		t.Fatal("stored token_hash != HashToken(raw)")
	}

	// The raw token bytes appear nowhere as a stored hash.
	var n int
	if err := s.pool.QueryRow(ctx, `select count(*) from sessions where token_hash=$1`, []byte(raw)).Scan(&n); err != nil {
		t.Fatalf("raw-token probe: %v", err)
	}
	if n != 0 {
		t.Fatalf("raw token found in sessions table (%d rows)", n)
	}
}

func TestStoreUsersAndPreferencesRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	u := testUser(t, s, ctx)

	byEmail, err := s.GetUserByEmail(ctx, u.Email)
	if err != nil {
		t.Fatalf("GetUserByEmail: %v", err)
	}
	if byEmail.ID != u.ID {
		t.Fatalf("GetUserByEmail id = %v, want %v", byEmail.ID, u.ID)
	}
	byID, err := s.GetUserByID(ctx, u.ID)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}
	if byID.Email != u.Email {
		t.Fatalf("GetUserByID email = %q, want %q", byID.Email, u.Email)
	}

	if _, err := s.CreateUser(ctx, u.Email, "hash", "Dupe"); err != ErrDuplicateEmail {
		t.Fatalf("duplicate CreateUser = %v, want ErrDuplicateEmail", err)
	}
	if _, err := s.GetUserByEmail(ctx, "nobody@example.com"); err != ErrNotFound {
		t.Fatalf("GetUserByEmail missing = %v, want ErrNotFound", err)
	}

	// Preferences default, then upsert round-trip.
	prefs, err := s.GetPreferences(ctx, u.ID)
	if err != nil {
		t.Fatalf("GetPreferences default: %v", err)
	}
	if prefs.TargetLanguage != "English" || prefs.Level != "Intermediate" || prefs.Accent != "en-US" || prefs.Voice != "Aoede" || prefs.Character != "Maya" || prefs.StyleSuggestions {
		t.Fatalf("unexpected defaults: %+v", prefs)
	}
	got, err := s.UpsertPreferences(ctx, u.ID, Preferences{
		TargetLanguage: "Spanish", Level: "Beginner", Accent: "en-US", Voice: "Aoede",
		Character: "Maya", StyleSuggestions: true,
	})
	if err != nil {
		t.Fatalf("UpsertPreferences: %v", err)
	}
	if got.TargetLanguage != "Spanish" || !got.StyleSuggestions {
		t.Fatalf("upsert result not echoed: %+v", got)
	}
	again, err := s.GetPreferences(ctx, u.ID)
	if err != nil {
		t.Fatalf("GetPreferences after upsert: %v", err)
	}
	if *again != *got {
		t.Fatalf("preferences mismatch: %+v vs %+v", again, got)
	}

	// Revoke + delete close out the lifecycle.
	now := time.Now().UTC().Truncate(time.Second)
	raw, _, err := s.CreateSession(ctx, u.ID, now)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if err := s.RevokeUserSessions(ctx, u.ID); err != nil {
		t.Fatalf("RevokeUserSessions: %v", err)
	}
	if _, err := s.LookupSession(ctx, raw, now); err != ErrNotFound {
		t.Fatalf("LookupSession after revoke-all = %v, want ErrNotFound", err)
	}
	if err := s.DeleteUser(ctx, u.ID); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}
	if _, err := s.GetUserByID(ctx, u.ID); err != ErrNotFound {
		t.Fatalf("GetUserByID after delete = %v, want ErrNotFound", err)
	}
}

func TestGoogleUserLifecycle(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)

	g, err := s.CreateGoogleUser(ctx, "g@example.com", "sub-1", "G User", "https://example.com/a.png")
	if err != nil {
		t.Fatalf("CreateGoogleUser: %v", err)
	}
	if g.HasPassword || !g.HasGoogle {
		t.Fatalf("google user flags wrong: %+v", g)
	}
	if g.AvatarURL != "https://example.com/a.png" {
		t.Fatalf("avatar not stored: %q", g.AvatarURL)
	}
	if _, err := s.CreateGoogleUser(ctx, "g@example.com", "sub-2", "Dupe", ""); err != ErrDuplicateEmail {
		t.Fatalf("duplicate google email = %v, want ErrDuplicateEmail", err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	raw, sess, err := s.CreateSession(ctx, g.ID, now)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if sess.UserID != g.ID {
		t.Fatalf("session user = %v, want %v", sess.UserID, g.ID)
	}
	if err := s.RevokeSession(ctx, sess.ID); err != nil {
		t.Fatalf("RevokeSession: %v", err)
	}
	if _, err := s.LookupSession(ctx, raw, now); err != ErrNotFound {
		t.Fatalf("LookupSession after revoke = %v, want ErrNotFound", err)
	}
	if _, err := s.LookupSession(ctx, "bogus-token", now); err != ErrNotFound {
		t.Fatalf("LookupSession bogus = %v, want ErrNotFound", err)
	}
}
