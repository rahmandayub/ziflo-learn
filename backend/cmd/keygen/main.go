package main

// keygen mints the AES-256 key-encryption key (KEK) that seals each user's
// Gemini API key at rest. Print it once into your staging environment; never
// commit it, and keep a copy: losing it makes every stored user key
// unreadable (users must re-enter them).
//
// The value is a random 32-byte key, base64-encoded — exactly what
// ZIFLO_KEY_ENCRYPTION_KEY expects.

import (
	"fmt"
	"log"

	"ziflo/backend/internal/auth"
)

func main() {
	key, err := auth.NewKeyEncryptionKey()
	if err != nil {
		log.Fatalf("keygen: %v", err)
	}
	fmt.Println(key)
}
