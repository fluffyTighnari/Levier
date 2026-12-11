-- Levier - carry the approved revision snapshot hash in a restart request so
-- the host runner can checkout the code only after stopping the process.
--
-- Copyright 2026 The Levier Authors.

ALTER TABLE managed_processes
  ADD COLUMN IF NOT EXISTS restart_source_hash TEXT NOT NULL DEFAULT '';
