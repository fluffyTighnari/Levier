-- Levier - separate desired-state changes from heartbeat status updates.
--
-- Heartbeats update actual_state every interval. Desired-state reconciliation
-- must only react to explicit start/stop/restart requests, otherwise an exited
-- one-shot process is started again on every heartbeat regardless of its
-- restart policy.
--
-- Copyright 2026 The Levier Authors.

ALTER TABLE managed_processes
  ADD COLUMN IF NOT EXISTS desired_updated_at TIMESTAMPTZ;

UPDATE managed_processes
SET desired_updated_at = updated_at
WHERE desired_updated_at IS NULL;

ALTER TABLE managed_processes
  ALTER COLUMN desired_updated_at SET DEFAULT now();
ALTER TABLE managed_processes
  ALTER COLUMN desired_updated_at SET NOT NULL;
