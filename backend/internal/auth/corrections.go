package auth

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

// IsCorrectionsMigrated reports whether the one-shot localStorage bulk
// upload marker is set for userID. The write path (bulk PUT, second-PUT
// 409) belongs to the corrections task; this read exists so /auth/me can
// report correctionsMigrated without that task's writes.
func (s *Store) IsCorrectionsMigrated(ctx context.Context, userID uuid.UUID) (bool, error) {
	var n int
	if err := s.pool.QueryRow(ctx,
		`select count(*) from corrections_migrated where user_id=$1`,
		userID.String()).Scan(&n); err != nil {
		return false, fmt.Errorf("auth: corrections migrated check: %w", err)
	}
	return n > 0, nil
}
