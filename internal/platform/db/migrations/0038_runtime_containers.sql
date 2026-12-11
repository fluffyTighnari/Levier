-- Levier - managed Runtime container desired state.
--
-- The manager still discovers containers by Docker labels, but desired state
-- must survive a control-plane restart. One row records whether the runtime or
-- workspace container should be running and the last observed container id.
--
-- Copyright 2026 The Levier Authors.

CREATE TABLE IF NOT EXISTS runtime_containers (
  runtime_name  TEXT NOT NULL REFERENCES runtimes(runtime_name) ON DELETE CASCADE,
  role          TEXT NOT NULL CHECK (role IN ('runtime', 'workspace')),
  desired_state TEXT NOT NULL DEFAULT 'stopped'
                  CHECK (desired_state IN ('running', 'stopped')),
  container_id  TEXT NOT NULL DEFAULT '',
  revision_id   TEXT NOT NULL DEFAULT '',
  actual_state  TEXT NOT NULL DEFAULT 'unknown',
  last_error    TEXT NOT NULL DEFAULT '',
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (runtime_name, role)
);

CREATE INDEX IF NOT EXISTS idx_runtime_containers_desired
  ON runtime_containers(desired_state);
