-- Levier - stop storing session content and event watermarks on sessions.
-- Copyright 2026 The Levier Authors.
--
-- Session content moved to the runtime, so the platform no longer keeps it. The
-- event watermark only existed to describe that blob and nothing reads it: the
-- session event feed pages by (attempt, seq) inside each run.
--
-- Dropped rather than left behind: a column nobody writes is a lie in the API
-- and invites a future reader to trust a zero.

ALTER TABLE sessions
  DROP COLUMN IF EXISTS checkpoint_blob,
  DROP COLUMN IF EXISTS event_attempt,
  DROP COLUMN IF EXISTS event_watermark;
