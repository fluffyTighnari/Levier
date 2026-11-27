-- Levier - run-scoped checkpoints.
-- Copyright 2026 The Levier Authors.
--
-- A run that belongs to a session keeps its checkpoint on the session row, so a
-- later run in the same session can resume from it. A run without a session
-- keeps one on its own row: that is enough to survive a retry of the same run,
-- and it disappears with the run during pruning.
--
-- Additive and nullable, so an older binary keeps working during a roll.

ALTER TABLE runs
  ADD COLUMN IF NOT EXISTS checkpoint_blob BYTEA,
  ADD COLUMN IF NOT EXISTS checkpoint_attempt INTEGER NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS checkpoint_watermark BIGINT NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS checkpoint_updated_at TIMESTAMPTZ;
