-- Levier - map approved Runtime specs to their control-plane Runtime name and
-- support an explicit local-approval restart request.
--
-- Copyright 2026 The Levier Authors.

ALTER TABLE managed_processes
  ADD COLUMN IF NOT EXISTS runtime_name TEXT NOT NULL DEFAULT '';

ALTER TABLE managed_processes
  ADD COLUMN IF NOT EXISTS restart_requested_at TIMESTAMPTZ;

ALTER TABLE managed_processes
  ADD COLUMN IF NOT EXISTS restart_revision_id TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_managed_processes_runtime_name
  ON managed_processes(runtime_name);
