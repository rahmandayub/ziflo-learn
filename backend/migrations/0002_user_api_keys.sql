-- Migration 0002: per-user provider credentials (BYOK).
--
-- Ziflo runs pure BYOK: the Gemini API key belongs to the user, is sealed with
-- AES-256-GCM in the application (see internal/auth/secretbox.go), and is
-- never stored, logged or returned in plaintext. Only last4 is kept readable
-- so the UI can say which key is connected.
--
-- key_version records the KEK that sealed the row, so a KEK rotation can
-- decrypt old rows before rewriting them. nonce is the GCM nonce; ciphertext
-- carries no length prefix. Both are bound to user_id as AEAD associated data,
-- which is why the primary key is user_id itself.

CREATE TABLE IF NOT EXISTS user_api_keys (
  user_id     uuid PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  key_version smallint NOT NULL DEFAULT 1 CHECK (key_version > 0),
  nonce       bytea NOT NULL CHECK (octet_length(nonce) = 12),
  ciphertext  bytea NOT NULL CHECK (octet_length(ciphertext) BETWEEN 16 AND 512),
  last4       text NOT NULL DEFAULT '' CHECK (length(last4) <= 4),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now()
);
