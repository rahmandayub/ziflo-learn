-- Migration 0005: add accent & character_name for gemini-4-live multi-accent tutors.
-- Legacy persona rows ('Kai', 'Elena', 'Kenji') are migrated cleanly to curated characters.

ALTER TABLE user_preferences
  ADD COLUMN IF NOT EXISTS accent text NOT NULL DEFAULT 'en-US',
  ADD COLUMN IF NOT EXISTS character_name text NOT NULL DEFAULT 'Maya';

UPDATE user_preferences
SET character_name = CASE
  WHEN voice = 'Aoede' THEN 'Maya'
  WHEN voice = 'Kore' THEN 'Claire'
  WHEN voice = 'Puck' THEN 'Leo'
  WHEN voice = 'Charon' THEN 'Oliver'
  WHEN voice = 'Fenrir' THEN 'Marcus'
  WHEN persona NOT IN ('', 'Kai') THEN persona
  ELSE 'Maya'
END,
accent = CASE
  WHEN voice = 'Charon' THEN 'en-GB'
  ELSE 'en-US'
END
WHERE character_name = 'Maya' OR persona IN ('Kai', 'Elena', 'Kenji');
