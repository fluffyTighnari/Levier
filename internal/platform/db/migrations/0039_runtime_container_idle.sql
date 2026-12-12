-- Levier - idle tracking for managed workspace containers.
--
-- Copyright 2026 The Levier Authors.

ALTER TABLE runtime_containers
  ADD COLUMN IF NOT EXISTS last_used_at TIMESTAMPTZ NOT NULL DEFAULT now();

CREATE INDEX IF NOT EXISTS idx_runtime_containers_last_used
  ON runtime_containers(role, last_used_at);
