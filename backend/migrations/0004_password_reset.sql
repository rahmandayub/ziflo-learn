-- Migration 0004: password reset reuses email_tokens with a purpose.
--
-- One table, one hashing rule, one expiry rule, but the purposes are not
-- interchangeable: a signup verification link must never reset a password, or a
-- forwarded welcome email would hand over the account. Consuming therefore
-- filters on purpose.

ALTER TABLE email_tokens ADD COLUMN IF NOT EXISTS purpose text NOT NULL DEFAULT 'verify_email';

CREATE INDEX IF NOT EXISTS email_tokens_user_purpose_idx ON email_tokens(user_id, purpose);
