-- Levier - link managed host processes to App identities and record which
-- Runner spec a live App connection came from.
--
-- Copyright 2026 The Levier Authors.

ALTER TABLE managed_processes
  DROP CONSTRAINT IF EXISTS managed_processes_kind_check;
ALTER TABLE managed_processes
  ADD CONSTRAINT managed_processes_kind_check
  CHECK (kind IN ('app', 'runtime', 'process'));

ALTER TABLE managed_processes
  DROP CONSTRAINT IF EXISTS managed_processes_actual_state_check;
ALTER TABLE managed_processes
  ADD CONSTRAINT managed_processes_actual_state_check
  CHECK (actual_state IN
    ('unknown', 'stopped', 'starting', 'running', 'stopping', 'exited', 'failed', 'blocked'));

ALTER TABLE managed_processes
  ADD COLUMN IF NOT EXISTS app_id TEXT NOT NULL DEFAULT '';
ALTER TABLE managed_processes
  ADD COLUMN IF NOT EXISTS app_name TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_managed_processes_app_id
  ON managed_processes(app_id);

ALTER TABLE app_connections
  ADD COLUMN IF NOT EXISTS runner_id TEXT NOT NULL DEFAULT '';
ALTER TABLE app_connections
  ADD COLUMN IF NOT EXISTS spec_name TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_app_connections_source
  ON app_connections(runner_id, spec_name)
  WHERE status = 'online';
