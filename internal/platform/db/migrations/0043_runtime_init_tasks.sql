-- Levier — host-side local Runtime initialization tasks.
--
-- A runner creates a runtime.py scaffold and optionally a host virtual
-- environment from the project's requirements file. It never edits runner.yaml;
-- the operator approves the generated spec locally.
--
-- Copyright 2026 The Levier Authors.

CREATE TABLE IF NOT EXISTS runtime_init_tasks (
  task_id             TEXT PRIMARY KEY,
  runner_id           TEXT NOT NULL REFERENCES runners(runner_id) ON DELETE CASCADE,
  runtime_name        TEXT NOT NULL,
  project_dir         TEXT NOT NULL,
  entrypoint          TEXT NOT NULL DEFAULT 'runtime.py',
  requirements_path   TEXT NOT NULL DEFAULT 'requirements.txt',
  create_venv         BOOLEAN NOT NULL DEFAULT FALSE,
  recreate_venv       BOOLEAN NOT NULL DEFAULT FALSE,
  status              TEXT NOT NULL DEFAULT 'queued'
                        CHECK (status IN ('queued', 'running', 'completed', 'failed')),
  entrypoint_path     TEXT NOT NULL DEFAULT '',
  venv_path           TEXT NOT NULL DEFAULT '',
  python_path         TEXT NOT NULL DEFAULT '',
  output              TEXT NOT NULL DEFAULT '',
  error               TEXT NOT NULL DEFAULT '',
  created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
  claimed_at          TIMESTAMPTZ,
  completed_at        TIMESTAMPTZ,
  updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_runtime_init_tasks_runner_status
  ON runtime_init_tasks(runner_id, status, created_at);

CREATE INDEX IF NOT EXISTS idx_runtime_init_tasks_status_created
  ON runtime_init_tasks(status, created_at);
