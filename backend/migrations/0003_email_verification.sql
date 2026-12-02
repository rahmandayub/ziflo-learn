-- Migration 0003: email verification.
--
-- Registration issues a session immediately, so an account can exist before its
-- owner has proved they control the mailbox. email_verified_at records that
-- proof; NULL means "never verified".
--
-- Tokens are stored as SHA-256 of the raw value (32 bytes, same rule as session
-- tokens): the raw token lives only in the emailed URL, so a database read
-- cannot mint a verification link. Consuming is a single statement so two
-- concurrent clicks cannot both succeed.

ALTER TABLE users ADD COLUMN IF NOT EXISTS email_verified_at timestamptz;

CREATE TABLE IF NOT EXISTS email_tokens (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  token_hash bytea UNIQUE NOT NULL CHECK (octet_length(token_hash) = 32),
  created_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL,
  consumed_at timestamptz
);

CREATE INDEX IF NOT EXISTS email_tokens_user_id_idx ON email_tokens(user_id);
CREATE INDEX IF NOT EXISTS email_tokens_expires_at_idx ON email_tokens(expires_at);
