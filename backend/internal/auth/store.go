package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Session lifetimes (design §7): 30-day sliding refresh with a 90-day
// absolute cap that sliding never extends.
const (
	sessionSlidingTTL  = 30 * 24 * time.Hour
	sessionAbsoluteTTL = 90 * 24 * time.Hour
)

// reclaimGrace is how long an unverified account owns its address before a new
// registration may replace it. Long enough to absorb a double submit, short
// enough that a squatter cannot sit on a mailbox for long.
const reclaimGrace = "60 seconds"

// ErrNotFound is returned when a user, session, or credential row does not
// exist or is no longer valid (expired sessions read as not found).
var ErrNotFound = errors.New("auth: not found")

// ErrDuplicateEmail maps the users unique violations (email citext, and
// google_sub on link/create): without email verification the registration
// path reports every collision as a generic duplicate.
var ErrDuplicateEmail = errors.New("auth: duplicate email")

// Store is the Postgres-backed user/session/preferences store. Later tasks
// add HTTP/OAuth/corrections/usage methods on this type.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore returns a Store over pool (opened and migrated by internal/db).
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Ping verifies the backing pool is reachable. /ready uses it so readiness
// reflects DB availability while /health stays DB-free.
func (s *Store) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

// userColumns projects a users row onto the User shape: hashes stay in the
// row, only their presence is exposed.
const userColumns = `id, email, password_hash is not null, google_sub is not null, name, avatar_url, email_verified_at is not null, created_at`

func scanUser(row pgx.Row) (*User, error) {
	var u User
	var id string
	if err := row.Scan(&id, &u.Email, &u.HasPassword, &u.HasGoogle, &u.Name, &u.AvatarURL, &u.EmailVerified, &u.CreatedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("auth: scan user: %w", err)
	}
	uid, err := uuid.Parse(id)
	if err != nil {
		return nil, fmt.Errorf("auth: parse user id: %w", err)
	}
	u.ID = uid
	return &u, nil
}

func scanSession(row pgx.Row) (*Session, error) {
	var s Session
	var id, userID string
	if err := row.Scan(&id, &userID, &s.AuthenticatedAt, &s.ExpiresAt, &s.AbsoluteExpiresAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("auth: scan session: %w", err)
	}
	sid, err := uuid.Parse(id)
	if err != nil {
		return nil, fmt.Errorf("auth: parse session id: %w", err)
	}
	uid, err := uuid.Parse(userID)
	if err != nil {
		return nil, fmt.Errorf("auth: parse session user id: %w", err)
	}
	s.ID, s.UserID = sid, uid
	return &s, nil
}

// mapDuplicate converts a unique violation (23505) into ErrDuplicateEmail.
func mapDuplicate(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrDuplicateEmail
	}
	return err
}

// CreateUser inserts a password user. An empty passwordHash stores NULL
// (caller decides whether that is valid); email collisions — including
// concurrent-registration races — return ErrDuplicateEmail.
//
// An unverified account does not own its address: until someone clicks the
// verification link, the row is a claim, not a fact. Registering the same email
// again therefore replaces it (cascading away its sessions and tokens), so
// squatting a mailbox cannot lock the real owner out permanently. A verified
// account is never displaced, which is what makes the replacement safe.
func (s *Store) CreateUser(ctx context.Context, email, passwordHash, name string) (*User, error) {
	u, err := s.insertUser(ctx, email, passwordHash, name)
	if !errors.Is(err, ErrDuplicateEmail) {
		return u, err
	}
	existing, lookupErr := s.GetUserByEmail(ctx, email)
	if lookupErr != nil {
		// Raced away between the failed insert and this read: report the
		// collision and let the caller answer generically.
		return nil, ErrDuplicateEmail
	}
	if existing.EmailVerified {
		return nil, ErrDuplicateEmail
	}
	// Conditional delete, twice guarded:
	//   - only an unverified row may go, so a user who verifies in this window
	//     survives and the retry collides instead of displacing them;
	//   - only after a grace window, so a double-submitted form cannot delete
	//     the account it just created (which would kill the first response's
	//     session and silently log the user out).
	tag, delErr := s.pool.Exec(ctx,
		`delete from users
		  where id=$1 and email_verified_at is null
		    and created_at < now() - $2::interval`,
		existing.ID.String(), reclaimGrace)
	if delErr != nil {
		return nil, fmt.Errorf("auth: replace unverified user: %w", delErr)
	}
	if tag.RowsAffected() == 0 {
		return nil, ErrDuplicateEmail
	}
	return s.insertUser(ctx, email, passwordHash, name)
}

// insertUser is the single insert both the first attempt and the replacement
// retry use, so the two paths cannot drift.
func (s *Store) insertUser(ctx context.Context, email, passwordHash, name string) (*User, error) {
	var hash any
	if passwordHash != "" {
		hash = passwordHash
	}
	row := s.pool.QueryRow(ctx,
		`insert into users (email, password_hash, name) values ($1, $2, $3)
		 returning `+userColumns, email, hash, name)
	u, err := scanUser(row)
	if err != nil {
		return nil, mapDuplicate(fmt.Errorf("auth: create user: %w", err))
	}
	return u, nil
}

// GetUserByEmail resolves a user by email (citext: case-insensitive).
func (s *Store) GetUserByEmail(ctx context.Context, email string) (*User, error) {
	return scanUser(s.pool.QueryRow(ctx,
		`select `+userColumns+` from users where email=$1`, email))
}

// GetUserByID resolves a user by id.
func (s *Store) GetUserByID(ctx context.Context, id uuid.UUID) (*User, error) {
	return scanUser(s.pool.QueryRow(ctx,
		`select `+userColumns+` from users where id=$1`, id.String()))
}

// CreateGoogleUser inserts a Google-only account (null password_hash).
func (s *Store) CreateGoogleUser(ctx context.Context, email, googleSub, name, avatarURL string) (*User, error) {
	row := s.pool.QueryRow(ctx,
		`insert into users (email, google_sub, name, avatar_url) values ($1, $2, $3, $4)
		 returning `+userColumns, email, googleSub, name, avatarURL)
	u, err := scanUser(row)
	if err != nil {
		return nil, mapDuplicate(fmt.Errorf("auth: create google user: %w", err))
	}
	return u, nil
}

// LinkGoogle attaches googleSub to an existing user, clears its password
// hash, and deletes every session row of that user in one transaction: the
// verified Google owner takes over and any password-era sessions die with
// the link (design §7). A google_sub already linked elsewhere, or a missing
// user, aborts the transaction.
func (s *Store) LinkGoogle(ctx context.Context, userID uuid.UUID, googleSub string) (*User, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("auth: link google begin: %w", err)
	}
	defer tx.Rollback(ctx)
	u, err := scanUser(tx.QueryRow(ctx,
		`update users set google_sub=$2, password_hash=null where id=$1
		 returning `+userColumns, userID.String(), googleSub))
	if err != nil {
		return nil, mapDuplicate(fmt.Errorf("auth: link google: %w", err))
	}
	if _, err := tx.Exec(ctx, `delete from sessions where user_id=$1`, userID.String()); err != nil {
		return nil, fmt.Errorf("auth: link google revoke sessions: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("auth: link google commit: %w", err)
	}
	return u, nil
}

// DeleteUser deletes the user; sessions, preferences, corrections, and usage
// rows cascade in the schema. Missing users return ErrNotFound.
func (s *Store) DeleteUser(ctx context.Context, userID uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `delete from users where id=$1`, userID.String())
	if err != nil {
		return fmt.Errorf("auth: delete user: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// GetPasswordHash returns the stored argon2id hash for the login verify path.
// Google-only accounts (null hash) return "", nil; missing users ErrNotFound.
func (s *Store) GetPasswordHash(ctx context.Context, userID uuid.UUID) (string, error) {
	var hash *string
	if err := s.pool.QueryRow(ctx,
		`select password_hash from users where id=$1`, userID.String()).Scan(&hash); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("auth: get password hash: %w", err)
	}
	if hash == nil {
		return "", nil
	}
	return *hash, nil
}

// CreateSession mints a 256-bit token, stores only its SHA-256 hash, and
// returns the raw token (handed to the client cookie exactly once) with the
// session row: expires_at = now+30d, absolute_expires_at = now+90d,
// authenticated_at = now.
func (s *Store) CreateSession(ctx context.Context, userID uuid.UUID, now time.Time) (string, *Session, error) {
	raw, hash, err := NewSessionToken()
	if err != nil {
		return "", nil, err
	}
	expires := now.Add(sessionSlidingTTL)
	absolute := now.Add(sessionAbsoluteTTL)
	sess, err := scanSession(s.pool.QueryRow(ctx,
		`insert into sessions (token_hash, user_id, authenticated_at, expires_at, absolute_expires_at)
		 values ($1, $2, $3, $4, $5)
		 returning id, user_id, authenticated_at, expires_at, absolute_expires_at`,
		hash, userID.String(), now, expires, absolute))
	if err != nil {
		return "", nil, fmt.Errorf("auth: create session: %w", err)
	}
	return raw, sess, nil
}

// LookupSession resolves the session holding HashToken(raw). Both expiries
// must be in the future; expired, revoked, or unknown tokens read as
// ErrNotFound (never distinguished, so existence is not leaked).
func (s *Store) LookupSession(ctx context.Context, raw string, now time.Time) (*Session, error) {
	return scanSession(s.pool.QueryRow(ctx,
		`select id, user_id, authenticated_at, expires_at, absolute_expires_at from sessions
		 where token_hash=$1 and expires_at > $2 and absolute_expires_at > $2`,
		HashToken(raw), now))
}

// TouchSession slides expiry to min(now+30d, absolute_expires_at): the
// absolute cap is never refreshed. Returns the updated row.
func (s *Store) TouchSession(ctx context.Context, sessionID uuid.UUID, now time.Time) (*Session, error) {
	return scanSession(s.pool.QueryRow(ctx,
		`update sessions set expires_at = least($2::timestamptz + interval '30 days', absolute_expires_at)
		 where id=$1
		 returning id, user_id, authenticated_at, expires_at, absolute_expires_at`,
		sessionID.String(), now))
}

// RevokeSession deletes one session row. It is idempotent: an already
// expired or cleaned-up session is still a successful logout.
func (s *Store) RevokeSession(ctx context.Context, sessionID uuid.UUID) error {
	if _, err := s.pool.Exec(ctx, `delete from sessions where id=$1`, sessionID.String()); err != nil {
		return fmt.Errorf("auth: revoke session: %w", err)
	}
	return nil
}

// RevokeUserSessions deletes every session of a user (link/delete paths).
// Zero rows is not an error.
func (s *Store) RevokeUserSessions(ctx context.Context, userID uuid.UUID) error {
	if _, err := s.pool.Exec(ctx, `delete from sessions where user_id=$1`, userID.String()); err != nil {
		return fmt.Errorf("auth: revoke user sessions: %w", err)
	}
	return nil
}

// GetPreferences returns the user's row, or DefaultPreferences when none was
// ever upserted.
func (s *Store) GetPreferences(ctx context.Context, userID uuid.UUID) (*Preferences, error) {
	var p Preferences
	err := s.pool.QueryRow(ctx,
		`select target_language, level, accent, voice, character_name, style_suggestions
		 from user_preferences where user_id=$1`, userID.String()).
		Scan(&p.TargetLanguage, &p.Level, &p.Accent, &p.Voice, &p.Character, &p.StyleSuggestions)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			d := DefaultPreferences()
			return &d, nil
		}
		return nil, fmt.Errorf("auth: get preferences: %w", err)
	}
	return &p, nil
}

// UpsertPreferences inserts or replaces the user's preference row and
// returns the stored values.
func (s *Store) UpsertPreferences(ctx context.Context, userID uuid.UUID, p Preferences) (*Preferences, error) {
	var out Preferences
	err := s.pool.QueryRow(ctx,
		`insert into user_preferences
		   (user_id, target_language, level, accent, voice, character_name, style_suggestions, updated_at)
		 values ($1, $2, $3, $4, $5, $6, $7, now())
		 on conflict (user_id) do update set
		   target_language=excluded.target_language, level=excluded.level,
		   accent=excluded.accent, voice=excluded.voice, character_name=excluded.character_name,
		   style_suggestions=excluded.style_suggestions, updated_at=now()
		 returning target_language, level, accent, voice, character_name, style_suggestions`,
		userID.String(), p.TargetLanguage, p.Level, p.Accent, p.Voice, p.Character, p.StyleSuggestions).
		Scan(&out.TargetLanguage, &out.Level, &out.Accent, &out.Voice, &out.Character, &out.StyleSuggestions)
	if err != nil {
		return nil, fmt.Errorf("auth: upsert preferences: %w", err)
	}
	return &out, nil
}
