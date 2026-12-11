-- Levier - one-off Runtime revision sandbox tests.
--
-- Tasks are queued by the admin API and claimed by a host runner through its
-- heartbeat. The control plane stores only the requested parameters and the
-- bounded result; workspace bytes stay on the shared revision volume.
--
-- Copyright 2026 The Levier Authors.

CREATE TABLE IF NOT EXISTS sandbox_tasks (
  task_id       TEXT PRIMARY KEY,
  runtime_name  TEXT NOT NULL,
  revision_id   TEXT NOT NULL REFERENCES runtime_revisions(revision_id) ON DELETE CASCADE,
  source_hash   TEXT NOT NULL,
  runner_id     TEXT NOT NULL DEFAULT '',
  status        TEXT NOT NULL DEFAULT 'queued'
                  CHECK (status IN ('queued', 'running', 'completed', 'failed')),
  request_json  JSONB NOT NULL DEFAULT '{}'::jsonb,
  result_json   JSONB NOT NULL DEFAULT '{}'::jsonb,
  mode          TEXT NOT NULL DEFAULT '',
  exit_code     INTEGER,
  logs          TEXT NOT NULL DEFAULT '',
  duration_ms   BIGINT NOT NULL DEFAULT 0 CHECK (duration_ms >= 0),
  last_error    TEXT NOT NULL DEFAULT '',
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  claimed_at    TIMESTAMPTZ,
  completed_at  TIMESTAMPTZ,
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_sandbox_tasks_queue
  ON sandbox_tasks(status, created_at);

CREATE INDEX IF NOT EXISTS idx_sandbox_tasks_runtime
  ON sandbox_tasks(runtime_name, revision_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_sandbox_tasks_runner
  ON sandbox_tasks(runner_id, status);
