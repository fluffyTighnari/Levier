-- Levier - approved host process specs and desired state.
-- Copyright 2026 The Levier Authors.

CREATE TABLE IF NOT EXISTS managed_processes (
  process_id    TEXT PRIMARY KEY,
  runner_id     TEXT NOT NULL REFERENCES runners(runner_id) ON DELETE CASCADE,
  kind          TEXT NOT NULL CHECK (kind IN ('app', 'runtime')),
  name          TEXT NOT NULL,
  spec_hash     TEXT NOT NULL DEFAULT '',
  desired_state TEXT NOT NULL DEFAULT 'stopped'
                  CHECK (desired_state IN ('running', 'stopped')),
  actual_state  TEXT NOT NULL DEFAULT 'unknown'
                  CHECK (actual_state IN
                    ('unknown', 'stopped', 'starting', 'running', 'stopping', 'exited', 'failed')),
  pid           INTEGER NOT NULL DEFAULT 0 CHECK (pid >= 0),
  exit_code     INTEGER,
  last_error    TEXT NOT NULL DEFAULT '',
  started_at    TIMESTAMPTZ,
  stopped_at    TIMESTAMPTZ,
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (runner_id, name)
);

CREATE INDEX IF NOT EXISTS idx_managed_processes_runner_kind
  ON managed_processes(runner_id, kind);
CREATE INDEX IF NOT EXISTS idx_managed_processes_desired
  ON managed_processes(runner_id, desired_state);
