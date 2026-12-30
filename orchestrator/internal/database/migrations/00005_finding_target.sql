-- +goose Up
-- The host a finding is about. With the session and the title it tells which finding
-- of the agent a later claim repeats; the title alone made two hosts one.
ALTER TABLE findings ADD COLUMN target TEXT NOT NULL DEFAULT '';

-- 00004 gave every finding there was the verdict of an unproven claim of the agent,
-- also those that the operator had entered.
UPDATE findings SET verdict = 'manual' WHERE source = 'manual' AND verdict = 'candidate';
