-- Migration 0001: auth session + Postgres foundation.
--
-- Per the design spike (Postgres 16): generated hash columns using
-- sha256(convert_to(...)) are rejected (not immutable), so the sha256
-- columns below are plain bytea written explicitly by the application
-- (SHA-256 over the NFC-normalized UTF-8 bytes, 32 bytes at rest).

CREATE EXTENSION IF NOT EXISTS citext;

CREATE TABLE IF NOT EXISTS users (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  email citext UNIQUE NOT NULL,
  password_hash text,
  google_sub text UNIQUE,
  name text NOT NULL DEFAULT '',
  avatar_url text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS sessions (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  token_hash bytea UNIQUE NOT NULL,
  user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at timestamptz NOT NULL DEFAULT now(),
  authenticated_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL,
  absolute_expires_at timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS sessions_expires_at_idx ON sessions(expires_at);
CREATE INDEX IF NOT EXISTS sessions_user_id_idx ON sessions(user_id);

CREATE TABLE IF NOT EXISTS user_preferences (
  user_id uuid PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  target_language text NOT NULL DEFAULT 'English',
  level text NOT NULL DEFAULT 'Intermediate',
  voice text NOT NULL DEFAULT 'Aoede',
  persona text NOT NULL DEFAULT 'Kai',
  style_suggestions boolean NOT NULL DEFAULT false,
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS saved_corrections (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  original text NOT NULL CHECK (length(original) <= 500),
  corrected text NOT NULL CHECK (length(corrected) <= 500),
  explanation text NOT NULL DEFAULT '' CHECK (length(explanation) <= 2000),
  explanation_id text,
  category text,
  original_hash bytea NOT NULL CHECK (octet_length(original_hash) = 32),
  corrected_hash bytea NOT NULL CHECK (octet_length(corrected_hash) = 32),
  extra jsonb NOT NULL DEFAULT '{}' CHECK (pg_column_size(extra) <= 2048),
  saved_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (user_id, original_hash, corrected_hash)
);

-- One-shot bulk-upload marker for the localStorage migration.
CREATE TABLE IF NOT EXISTS corrections_migrated (
  user_id uuid PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS call_usage (
  user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  day date NOT NULL,
  calls int NOT NULL DEFAULT 0,
  call_seconds bigint NOT NULL DEFAULT 0,
  PRIMARY KEY (user_id, day)
);
