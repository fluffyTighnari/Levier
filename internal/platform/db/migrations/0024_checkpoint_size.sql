-- Levier - bound the checkpoint blobs.
-- Copyright 2026 The Levier Authors.
--
-- A checkpoint is rewritten on every step, so its size is a storage budget, not
-- a transport detail. The SDK and the protocol validator both refuse anything
-- larger; this constraint is the last line of defence, so no code path can grow
-- the sessions or runs table without bound.
--
-- The limit is protocol.MaxCheckpointBytes. A migration cannot import Go, so the
-- number is repeated here: change both together.

ALTER TABLE sessions
  DROP CONSTRAINT IF EXISTS sessions_checkpoint_size;

ALTER TABLE sessions
  ADD CONSTRAINT sessions_checkpoint_size
  CHECK (checkpoint_blob IS NULL OR octet_length(checkpoint_blob) <= 1048576)
  NOT VALID;

ALTER TABLE runs
  DROP CONSTRAINT IF EXISTS runs_checkpoint_size;

ALTER TABLE runs
  ADD CONSTRAINT runs_checkpoint_size
  CHECK (checkpoint_blob IS NULL OR octet_length(checkpoint_blob) <= 1048576)
  NOT VALID;
