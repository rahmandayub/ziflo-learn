// Package auth owns password hashing, text normalization and session
// token primitives. The user store and HTTP handlers consume these; the
// encodings here (PHC for passwords, base64url raw + SHA-256 for tokens)
// are the contract those layers rely on.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
	"golang.org/x/text/unicode/norm"
)

// Argon2id parameters for password hashing: 64 MiB, 3 iterations, 2 lanes.
const (
	argonMemory uint32 = 65536
	argonTime   uint32 = 3
	argonThread uint8  = 2
	argonKeyLen uint32 = 32
	saltLen            = 16
)

// dummySalt backs DummyVerify: a fixed salt keeps the timing burn free of an
// RNG failure path while the argon2 pass itself costs the same as a verify.
var dummySalt = make([]byte, saltLen)

// HashPassword hashes password with argon2id and returns the PHC encoding.
func HashPassword(password string) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("auth: salt: %w", err)
	}
	hash := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThread, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThread,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash)), nil
}

// VerifyPassword reports whether password matches the PHC-encoded hash.
// Malformed input is a mismatch, never a panic.
func VerifyPassword(encoded, password string) bool {
	m, t, p, salt, want, err := decodeHash(encoded)
	if err != nil {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, t, m, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// DummyVerify burns one argon2id pass over password so unknown-user logins
// cost the same as a real verify and cannot be told apart by timing.
func DummyVerify(password string) {
	_ = argon2.IDKey([]byte(password), dummySalt, argonTime, argonMemory, argonThread, argonKeyLen)
}

// NormalizeText trims surrounding space and folds to Unicode NFC so lookups
// compare canonically equivalent input the same way.
func NormalizeText(s string) string {
	return norm.NFC.String(strings.TrimSpace(s))
}

// NewSessionToken mints 256 bits of entropy: the base64url raw token handed
// to the client and its SHA-256 hash for storage. Only the hash is stored.
func NewSessionToken() (raw string, hash []byte, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", nil, fmt.Errorf("auth: token entropy: %w", err)
	}
	raw = base64.RawURLEncoding.EncodeToString(buf)
	return raw, HashToken(raw), nil
}

// HashToken maps a presented raw token to its stored form.
func HashToken(raw string) []byte {
	sum := sha256.Sum256([]byte(raw))
	return sum[:]
}

// decodeHash parses a PHC string produced by HashPassword.
func decodeHash(encoded string) (m, t uint32, p uint8, salt, hash []byte, err error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return 0, 0, 0, nil, nil, fmt.Errorf("auth: bad format")
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return 0, 0, 0, nil, nil, fmt.Errorf("auth: bad version")
	}
	var threads uint
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &threads); err != nil {
		return 0, 0, 0, nil, nil, fmt.Errorf("auth: bad params")
	}
	// argon2 panics on zero rounds or lanes, and uint8 truncates lanes above
	// 255; a corrupt row must read as a mismatch, never crash the process or
	// verify under the wrong parameters.
	if m == 0 || t < 1 || threads < 1 || threads > 255 {
		return 0, 0, 0, nil, nil, fmt.Errorf("auth: bad params")
	}
	p = uint8(threads)
	if salt, err = base64.RawStdEncoding.DecodeString(parts[4]); err != nil {
		return 0, 0, 0, nil, nil, fmt.Errorf("auth: bad salt")
	}
	if hash, err = base64.RawStdEncoding.DecodeString(parts[5]); err != nil {
		return 0, 0, 0, nil, nil, fmt.Errorf("auth: bad hash")
	}
	// Empty or short salt/hash must not verify: ConstantTimeCompare of two
	// empty slices returns 1, which would authenticate any password.
	if len(salt) != saltLen || len(hash) != int(argonKeyLen) {
		return 0, 0, 0, nil, nil, fmt.Errorf("auth: bad salt or hash length")
	}
	return m, t, p, salt, hash, nil
}
