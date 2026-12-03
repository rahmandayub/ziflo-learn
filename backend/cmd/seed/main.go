package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"ziflo/backend/internal/auth"
	"ziflo/backend/internal/config"
	"ziflo/backend/internal/db"
	"ziflo/backend/migrations"
)

// Dev seeder (design §10). Non-interactive and fail-closed: it refuses unless
// ZIFLO_ENV is explicitly "dev", CI is not "true", and ZIFLO_SEED_PASSWORD is
// present (never a committed literal). It upserts two users, default
// preferences and three sample corrections each, then mints a 24-hour
// Google-only session whose raw token is written to a 0600 file — never stdout.

const (
	defaultSessionFile = ".seed-session"
	seedSessionTTL     = 24 * time.Hour

	passwordEmail = "dev@ziflo.local"
	googleEmail   = "dev.google@ziflo.local"
	googleSub     = "local-dev-seed"
)

// Options is the seeder's fully resolved configuration. validate is the
// fail-closed gate every entry point passes through before touching the DB.
type Options struct {
	DatabaseURL  string
	SeedPassword string
	Env          string
	CI           string
	SessionFile  string
}

// Result reports the stable user ids and the minted Google-only session.
type Result struct {
	PasswordUserID uuid.UUID
	GoogleUserID   uuid.UUID
	SessionID      uuid.UUID
	SessionToken   string
}

// validate enforces the three fail-closed preconditions (design §10). A
// password literal in code would trip check-no-keys.sh, so the only accepted
// password source is the environment.
func (o Options) validate() error {
	if o.Env != "dev" {
		return fmt.Errorf("seed: ZIFLO_ENV must be exactly %q (got %q)", "dev", o.Env)
	}
	if strings.EqualFold(strings.TrimSpace(o.CI), "true") {
		return fmt.Errorf("seed: refusing to run when CI=true (session token must never reach CI logs)")
	}
	if o.SeedPassword == "" {
		return fmt.Errorf("seed: ZIFLO_SEED_PASSWORD is required (no password literal is committed)")
	}
	if o.DatabaseURL == "" {
		return fmt.Errorf("seed: ZIFLO_DATABASE_URL is required")
	}
	if o.SessionFile == "" {
		return fmt.Errorf("seed: session file path is required")
	}
	return nil
}

// run is the full entry point: validate first, then open/migrate the DB, then
// seed. An invalid environment is rejected before any DB connection is made.
func run(ctx context.Context, o Options) (*Result, error) {
	if err := o.validate(); err != nil {
		return nil, err
	}
	pool, err := db.Open(ctx, o.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("seed: database: %w", err)
	}
	defer pool.Close()
	mctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := db.Migrate(mctx, pool, migrations.FS); err != nil {
		return nil, fmt.Errorf("seed: migrate: %w", err)
	}
	return seedDB(ctx, pool, o)
}

// seedDB performs the idempotent upserts and writes the session token file.
// It is exported to this package's tests, which pass an isolated migrated DB.
func seedDB(ctx context.Context, pool *pgxpool.Pool, o Options) (*Result, error) {
	store := auth.NewStore(pool)

	hash, err := auth.HashPassword(o.SeedPassword)
	if err != nil {
		return nil, fmt.Errorf("seed: hash password: %w", err)
	}
	pid, err := upsertPasswordUser(ctx, pool, hash)
	if err != nil {
		return nil, err
	}
	gid, err := upsertGoogleUser(ctx, pool)
	if err != nil {
		return nil, err
	}

	for _, id := range []uuid.UUID{pid, gid} {
		if _, err := store.UpsertPreferences(ctx, id, auth.DefaultPreferences()); err != nil {
			return nil, fmt.Errorf("seed: preferences for %s: %w", id, err)
		}
		for _, c := range sampleCorrections() {
			if _, err := store.UpsertCorrection(ctx, id, c); err != nil {
				return nil, fmt.Errorf("seed: correction for %s: %w", id, err)
			}
		}
	}

	// One fresh 24-hour session for the Google-only seed. Revoke any prior
	// seed sessions so repeated runs never pile up valid tokens.
	if err := store.RevokeUserSessions(ctx, gid); err != nil {
		return nil, fmt.Errorf("seed: revoke old sessions: %w", err)
	}
	raw, tokenHash, err := auth.NewSessionToken()
	if err != nil {
		return nil, fmt.Errorf("seed: session token: %w", err)
	}
	now := time.Now().UTC()
	expires := now.Add(seedSessionTTL)
	var idStr string
	if err := pool.QueryRow(ctx,
		`insert into sessions (token_hash, user_id, authenticated_at, expires_at, absolute_expires_at)
		 values ($1, $2, $3, $4, $5) returning id`,
		tokenHash, gid.String(), now, expires, expires).Scan(&idStr); err != nil {
		return nil, fmt.Errorf("seed: insert session: %w", err)
	}
	sid, err := uuid.Parse(idStr)
	if err != nil {
		return nil, fmt.Errorf("seed: parse session id: %w", err)
	}
	if err := writeTokenFile(o.SessionFile, raw); err != nil {
		return nil, err
	}

	log.Printf("[SEED] ok: users %s (password) and %s (google); session token written to %s (mode 0600)",
		pid, gid, o.SessionFile)
	return &Result{
		PasswordUserID: pid,
		GoogleUserID:   gid,
		SessionID:      sid,
		SessionToken:   raw,
	}, nil
}

// upsertPasswordUser inserts or refreshes the password-only seed and returns
// its stable id (upsert by citext email). Marked verified so dev login does
// not show the email-confirmation banner.
func upsertPasswordUser(ctx context.Context, pool *pgxpool.Pool, hash string) (uuid.UUID, error) {
	var idStr string
	err := pool.QueryRow(ctx,
		`insert into users (email, password_hash, name, email_verified_at) values ($1, $2, $3, now())
		 on conflict (email) do update set password_hash=excluded.password_hash, name=excluded.name,
		   email_verified_at=coalesce(users.email_verified_at, now())
		 returning id`, passwordEmail, hash, "Dev User").Scan(&idStr)
	if err != nil {
		return uuid.Nil, fmt.Errorf("seed: upsert password user: %w", err)
	}
	id, err := uuid.Parse(idStr)
	if err != nil {
		return uuid.Nil, fmt.Errorf("seed: parse password user id: %w", err)
	}
	return id, nil
}

// upsertGoogleUser inserts or refreshes the Google-only seed (null password
// hash, fixed google_sub) and returns its stable id.
func upsertGoogleUser(ctx context.Context, pool *pgxpool.Pool) (uuid.UUID, error) {
	var idStr string
	err := pool.QueryRow(ctx,
		`insert into users (email, google_sub, name, avatar_url, email_verified_at) values ($1, $2, $3, '', now())
		 on conflict (email) do update set google_sub=excluded.google_sub,
		   password_hash=null, name=excluded.name, avatar_url='',
		   email_verified_at=coalesce(users.email_verified_at, now())
		 returning id`, googleEmail, googleSub, "Dev Google User").Scan(&idStr)
	if err != nil {
		return uuid.Nil, fmt.Errorf("seed: upsert google user: %w", err)
	}
	id, err := uuid.Parse(idStr)
	if err != nil {
		return uuid.Nil, fmt.Errorf("seed: parse google user id: %w", err)
	}
	return id, nil
}

// sampleCorrections returns the three fixed demo corrections (design §10).
// Every write path still runs the shared normalization/hashing in the store.
func sampleCorrections() []auth.Correction {
	return []auth.Correction{
		{Original: "I are happy", Corrected: "I am happy", Explanation: "Use 'am' with 'I'.", Category: "grammar"},
		{Original: "She don't like it", Corrected: "She doesn't like it", Explanation: "Third-person singular takes 'doesn't'.", Category: "grammar"},
		{Original: "He go to school", Corrected: "He goes to school", Explanation: "Add -s for third-person singular.", Category: "grammar"},
	}
}

// writeTokenFile writes the raw session token to path with mode 0600. It
// truncates any existing file and re-applies 0600 so a prior looser mode can
// never survive a re-seed. The token is never written to stdout.
func writeTokenFile(path, token string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return fmt.Errorf("seed: open session file: %w", err)
	}
	if _, err := f.WriteString(token + "\n"); err != nil {
		_ = f.Close()
		return fmt.Errorf("seed: write session file: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("seed: close session file: %w", err)
	}
	if err := os.Chmod(path, 0600); err != nil {
		return fmt.Errorf("seed: chmod session file: %w", err)
	}
	return nil
}

func main() {
	cfg := config.LoadConfig()
	o := Options{
		DatabaseURL:  cfg.DatabaseURL,
		SeedPassword: cfg.SeedPassword,
		Env:          cfg.Env,
		CI:           os.Getenv("CI"),
		SessionFile:  defaultSessionFile,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if _, err := run(ctx, o); err != nil {
		log.Fatalf("[SEED] %v", err)
	}
}
