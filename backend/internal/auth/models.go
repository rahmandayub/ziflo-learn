package auth

import (
	"time"

	"github.com/google/uuid"
)

// User is the identity row. Password and Google linkage are presence flags:
// the password hash itself never leaves the store except through
// GetPasswordHash for the login verify path.
type User struct {
	ID          uuid.UUID
	Email       string
	Name        string
	AvatarURL   string
	HasPassword bool
	HasGoogle   bool
	// EmailVerified is true once the owner proved control of the mailbox.
	// Accounts start unverified; only a consumed verification token or a
	// verified Google ID token flips it.
	EmailVerified bool
	CreatedAt     time.Time
}

// Session is a sliding session row. ExpiresAt is refreshed by TouchSession
// and capped by AbsoluteExpiresAt, which is fixed at creation.
type Session struct {
	ID                uuid.UUID
	UserID            uuid.UUID
	AuthenticatedAt   time.Time
	ExpiresAt         time.Time
	AbsoluteExpiresAt time.Time
}

// Preferences mirrors user_preferences. Defaults match the migration.
type Preferences struct {
	TargetLanguage   string
	Level            string
	Voice            string
	Persona          string
	StyleSuggestions bool
}

// DefaultPreferences returns the preference set for users without a row,
// matching the user_preferences column defaults.
func DefaultPreferences() Preferences {
	return Preferences{
		TargetLanguage:   "English",
		Level:            "Intermediate",
		Voice:            "Aoede",
		Persona:          "Kai",
		StyleSuggestions: false,
	}
}
