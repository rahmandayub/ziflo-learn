package auth

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Corrections sync (design §6, §7): single-item upsert ignores the one-shot
// migration marker; bulk PUT is one transaction that sets the marker and
// inserts every item or rolls both back. Every write path normalizes
// (TrimSpace + NFC) before hashing AND storing, so the stored text always
// agrees with the uniqueness key. Hashes are SHA-256 over the normalized
// UTF-8 bytes, computed in Go (the PG16 spike showed generated
// sha256(convert_to(...)) columns are rejected as non-immutable).

// ErrAlreadyMigrated reports a second bulk PUT: the marker row already
// exists, so nothing is inserted. Handlers map it to 409 already_migrated.
var ErrAlreadyMigrated = errors.New("auth: already migrated")

// ErrCorrectionLimit reports a new item over the 500-per-user cap: the item
// is rejected, never evicting older data. Handlers map it to 409
// correction_limit (non-retryable in the FE pending queue).
var ErrCorrectionLimit = errors.New("auth: correction limit reached")

// ErrInvalidCorrection reports a Go-side validation failure (field lengths,
// extra size, JSON shape, bulk size). Handlers map it to 400
// validation_failed; the SQL CHECKs are a safety net, never the user path.
var ErrInvalidCorrection = errors.New("auth: invalid correction")

// Correction caps (design §7): 500 saved rows per user, 200 items per bulk
// request, 500/500/2000 characters on original/corrected/explanation, and
// 2048 serialized bytes on extra.
const (
	MaxCorrectionsPerUser = 500
	MaxBulkCorrections    = 200
	maxOriginalRunes      = 500
	maxCorrectedRunes     = 500
	maxExplanationRunes   = 2000
	maxExtraBytes         = 2048
)

// Correction is one saved correction row. ID and SavedAt are server-assigned
// on write; Extra defaults to '{}' when empty.
type Correction struct {
	ID            uuid.UUID
	Original      string
	Corrected     string
	Explanation   string
	ExplanationID string
	Category      string
	Extra         json.RawMessage
	SavedAt       time.Time
}

// IsCorrectionsMigrated reports whether the one-shot localStorage bulk
// upload marker is set for userID. This read exists so /auth/me can report
// correctionsMigrated without the bulk-write path.
func (s *Store) IsCorrectionsMigrated(ctx context.Context, userID uuid.UUID) (bool, error) {
	var n int
	if err := s.pool.QueryRow(ctx,
		`select count(*) from corrections_migrated where user_id=$1`,
		userID.String()).Scan(&n); err != nil {
		return false, fmt.Errorf("auth: corrections migrated check: %w", err)
	}
	return n > 0, nil
}

// ValidateCorrection rejects out-of-shape input in Go before any SQL runs,
// so callers never surface a raw CHECK violation (500).
func ValidateCorrection(c Correction) error {
	if utf8.RuneCountInString(NormalizeText(c.Original)) == 0 ||
		utf8.RuneCountInString(NormalizeText(c.Original)) > maxOriginalRunes {
		return fmt.Errorf("%w: original must be 1-%d characters", ErrInvalidCorrection, maxOriginalRunes)
	}
	if utf8.RuneCountInString(NormalizeText(c.Corrected)) == 0 ||
		utf8.RuneCountInString(NormalizeText(c.Corrected)) > maxCorrectedRunes {
		return fmt.Errorf("%w: corrected must be 1-%d characters", ErrInvalidCorrection, maxCorrectedRunes)
	}
	if utf8.RuneCountInString(c.Explanation) > maxExplanationRunes {
		return fmt.Errorf("%w: explanation must be at most %d characters", ErrInvalidCorrection, maxExplanationRunes)
	}
	if len(c.Extra) > maxExtraBytes {
		return fmt.Errorf("%w: extra must be at most %d bytes", ErrInvalidCorrection, maxExtraBytes)
	}
	if len(c.Extra) > 0 && string(c.Extra) != "null" && !json.Valid(c.Extra) {
		return fmt.Errorf("%w: extra must be valid JSON", ErrInvalidCorrection)
	}
	return nil
}

// correctionHashes returns the SHA-256 uniqueness key over the normalized
// original and corrected UTF-8 bytes. The only hash computation path.
func correctionHashes(original, corrected string) (origHash, corrHash []byte) {
	oh := sha256.Sum256([]byte(NormalizeText(original)))
	ch := sha256.Sum256([]byte(NormalizeText(corrected)))
	return oh[:], ch[:]
}

// normalizeExtra maps empty/null extra to the '{}' column default.
func normalizeExtra(raw json.RawMessage) []byte {
	if len(raw) == 0 || string(raw) == "null" {
		return []byte("{}")
	}
	return []byte(raw)
}

const correctionColumns = `id, original, corrected, explanation, explanation_id, category, extra, saved_at`

func scanCorrection(row pgx.Row) (Correction, error) {
	var c Correction
	var id string
	var explanationID, category *string
	var extra []byte
	if err := row.Scan(&id, &c.Original, &c.Corrected, &c.Explanation, &explanationID, &category, &extra, &c.SavedAt); err != nil {
		return Correction{}, err
	}
	uid, err := uuid.Parse(id)
	if err != nil {
		return Correction{}, fmt.Errorf("auth: parse correction id: %w", err)
	}
	c.ID = uid
	if explanationID != nil {
		c.ExplanationID = *explanationID
	}
	if category != nil {
		c.Category = *category
	}
	c.Extra = append(json.RawMessage(nil), extra...)
	return c, nil
}

// mapCheckViolation converts a SQL CHECK failure (23514) into
// ErrInvalidCorrection so near-limit values that pass the Go byte check but
// trip pg_column_size (compressed-datum sizing, design §6) still answer 400,
// never a raw 500. All other errors pass through untouched: NOT NULL or
// unique violations indicate a code bug, not user input, and must stay loud.
func mapCheckViolation(op string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23514" {
		return fmt.Errorf("%w: %s", ErrInvalidCorrection, pgErr.ConstraintName)
	}
	return fmt.Errorf("auth: %s: %w", op, err)
}

// existingHashKeys loads the stored (original_hash, corrected_hash) pairs
// for the user into a set, for the bulk cap's distinct-new-pair math.
func existingHashKeys(rows pgx.Rows) (map[string]struct{}, error) {
	seen := make(map[string]struct{})
	for rows.Next() {
		var oh, ch []byte
		if err := rows.Scan(&oh, &ch); err != nil {
			rows.Close()
			return nil, err
		}
		seen[string(oh)+"\x00"+string(ch)] = struct{}{}
	}
	rows.Close()
	return seen, rows.Err()
}

// nullIfEmpty stores empty optionals as NULL so "" and NULL never diverge.
func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// ListCorrections returns all corrections for the user, newest first.
func (s *Store) ListCorrections(ctx context.Context, userID uuid.UUID) ([]Correction, error) {
	rows, err := s.pool.Query(ctx,
		`select `+correctionColumns+` from saved_corrections
		 where user_id=$1 order by saved_at desc, id desc`, userID.String())
	if err != nil {
		return nil, fmt.Errorf("auth: list corrections: %w", err)
	}
	defer rows.Close()
	out := []Correction{}
	for rows.Next() {
		c, err := scanCorrection(rows)
		if err != nil {
			return nil, fmt.Errorf("auth: scan correction: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("auth: list corrections: %w", err)
	}
	return out, nil
}

// CountCorrections returns the number of saved rows for the user.
func (s *Store) CountCorrections(ctx context.Context, userID uuid.UUID) (int, error) {
	var n int
	if err := s.pool.QueryRow(ctx,
		`select count(*) from saved_corrections where user_id=$1`,
		userID.String()).Scan(&n); err != nil {
		return 0, fmt.Errorf("auth: count corrections: %w", err)
	}
	return n, nil
}

// UpsertCorrection inserts or updates one correction, idempotent on the
// (user_id, original_hash, corrected_hash) key: repeated saves of
// canonically-equal text produce one row. A genuinely new item over the
// 500-per-user cap is rejected with ErrCorrectionLimit (never evicting);
// updating an existing row at the cap is allowed. The migration marker is
// ignored: post-login sync always reaches the server.
func (s *Store) UpsertCorrection(ctx context.Context, userID uuid.UUID, c Correction) (Correction, error) {
	if err := ValidateCorrection(c); err != nil {
		return Correction{}, err
	}
	original := NormalizeText(c.Original)
	corrected := NormalizeText(c.Corrected)
	origHash, corrHash := correctionHashes(original, corrected)
	extra := normalizeExtra(c.Extra)
	uid := userID.String()

	// Fast path: the pair already exists — update the payload in place (the
	// key columns already hold the normalized text) with no cap check.
	updated, err := scanCorrection(s.pool.QueryRow(ctx,
		`update saved_corrections set
		   explanation=$4, explanation_id=$5, category=$6, extra=$7, saved_at=now()
		 where user_id=$1 and original_hash=$2 and corrected_hash=$3
		 returning `+correctionColumns,
		uid, origHash, corrHash, c.Explanation, nullIfEmpty(c.ExplanationID), nullIfEmpty(c.Category), extra))
	if err == nil {
		return updated, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Correction{}, mapCheckViolation("upsert correction update", err)
	}

	// New pair: enforce the cap before inserting.
	var n int
	if err := s.pool.QueryRow(ctx,
		`select count(*) from saved_corrections where user_id=$1`, uid).Scan(&n); err != nil {
		return Correction{}, fmt.Errorf("auth: upsert correction count: %w", err)
	}
	if n >= MaxCorrectionsPerUser {
		return Correction{}, ErrCorrectionLimit
	}
	// The ON CONFLICT clause covers a lost insert race (the loser converges
	// on the winner's row instead of erroring); the cap may overshoot by
	// racers, accepted for the single-instance target.
	inserted, err := scanCorrection(s.pool.QueryRow(ctx,
		`insert into saved_corrections
		   (user_id, original, corrected, explanation, explanation_id, category,
		    original_hash, corrected_hash, extra)
		 values ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		 on conflict (user_id, original_hash, corrected_hash) do update set
		   explanation=excluded.explanation, explanation_id=excluded.explanation_id,
		   category=excluded.category, extra=excluded.extra, saved_at=now()
		 returning `+correctionColumns,
		uid, original, corrected, c.Explanation, nullIfEmpty(c.ExplanationID), nullIfEmpty(c.Category),
		origHash, corrHash, extra))
	if err != nil {
		return Correction{}, mapCheckViolation("upsert correction insert", err)
	}
	return inserted, nil
}

// MigrateCorrections is the one-shot bulk upload: ONE transaction inserts
// the corrections_migrated marker (ON CONFLICT DO NOTHING + affected-row
// check → ErrAlreadyMigrated when absent) and then every item. Any failure —
// validation, cap, or SQL — rolls back BOTH the items and the marker, so a
// user is never marked migrated without their data. Go validation runs
// inside the transaction after the marker insert so the rollback covers it.
func (s *Store) MigrateCorrections(ctx context.Context, userID uuid.UUID, items []Correction) error {
	if len(items) > MaxBulkCorrections {
		return fmt.Errorf("%w: at most %d items per request", ErrInvalidCorrection, MaxBulkCorrections)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("auth: migrate corrections begin: %w", err)
	}
	defer tx.Rollback(ctx)
	uid := userID.String()

	var marker string
	if err := tx.QueryRow(ctx,
		`insert into corrections_migrated (user_id) values ($1)
		 on conflict do nothing returning user_id`, uid).Scan(&marker); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrAlreadyMigrated
		}
		return fmt.Errorf("auth: migrate corrections marker: %w", err)
	}

	for i := range items {
		if err := ValidateCorrection(items[i]); err != nil {
			return err
		}
	}

	// The cap is satisfied before the marker commits: count rows plus the
	// distinct new pairs in this request (repeat pairs upsert to one row).
	// An empty batch (or an all-duplicate batch at the cap) adds nothing and
	// passes; any genuinely new item over the cap fails the whole batch.
	var existing int
	if err := tx.QueryRow(ctx,
		`select count(*) from saved_corrections where user_id=$1`, uid).Scan(&existing); err != nil {
		return fmt.Errorf("auth: migrate corrections count: %w", err)
	}
	if len(items) > 0 {
		rows, err := tx.Query(ctx,
			`select original_hash, corrected_hash from saved_corrections where user_id=$1`, uid)
		if err != nil {
			return fmt.Errorf("auth: migrate corrections keys: %w", err)
		}
		seen, err := existingHashKeys(rows)
		if err != nil {
			return fmt.Errorf("auth: migrate corrections keys: %w", err)
		}
		added := 0
		for i := range items {
			oh, ch := correctionHashes(items[i].Original, items[i].Corrected)
			k := string(oh) + "\x00" + string(ch)
			if _, ok := seen[k]; !ok {
				seen[k] = struct{}{}
				added++
			}
		}
		if added > 0 && existing+added > MaxCorrectionsPerUser {
			return ErrCorrectionLimit
		}
	}

	for i := range items {
		original := NormalizeText(items[i].Original)
		corrected := NormalizeText(items[i].Corrected)
		origHash, corrHash := correctionHashes(original, corrected)
		extra := normalizeExtra(items[i].Extra)
		if _, err := tx.Exec(ctx,
			`insert into saved_corrections
			   (user_id, original, corrected, explanation, explanation_id, category,
			    original_hash, corrected_hash, extra)
			 values ($1,$2,$3,$4,$5,$6,$7,$8,$9)
			 on conflict (user_id, original_hash, corrected_hash) do update set
			   explanation=excluded.explanation, explanation_id=excluded.explanation_id,
			   category=excluded.category, extra=excluded.extra, saved_at=now()`,
			uid, original, corrected, items[i].Explanation,
			nullIfEmpty(items[i].ExplanationID), nullIfEmpty(items[i].Category),
			origHash, corrHash, extra); err != nil {
			return mapCheckViolation(fmt.Sprintf("migrate corrections insert %d", i), err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("auth: migrate corrections commit: %w", err)
	}
	return nil
}

// DeleteCorrection removes one correction (forward-only; no tombstones).
// A missing id (or another user's id) reads as ErrNotFound.
func (s *Store) DeleteCorrection(ctx context.Context, userID, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx,
		`delete from saved_corrections where id=$1 and user_id=$2`,
		id.String(), userID.String())
	if err != nil {
		return fmt.Errorf("auth: delete correction: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
