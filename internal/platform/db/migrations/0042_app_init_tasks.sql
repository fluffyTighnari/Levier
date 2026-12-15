-- Levier — host-side App project initialization tasks.
--
-- The control plane owns the App identity. A runner claims a task, asks the
-- control plane for a one-time key, and writes only project locators and
-- credentials on the host. It never writes app.py, a venv, or executable code.
--
-- Copyright 2026 The Levier Authors.

CREATE TABLE IF NOT EXISTS app_init_tasks (
  task_id             TEXT PRIMARY KEY,
  runner_id           TEXT NOT NULL REFERENCES runners(runner_id) ON DELETE CASCADE,
  app_name            TEXT NOT NULL,
  project_dir         TEXT NOT NULL,
  runtime_name        TEXT NOT NULL DEFAULT '',
  mcp_refs            TEXT NOT NULL DEFAULT '',
  status              TEXT NOT NULL DEFAULT 'queued'
                        CHECK (status IN ('queued', 'running', 'completed', 'failed')),
  app_id              TEXT NOT NULL DEFAULT '',
  credentials_path    TEXT NOT NULL DEFAULT '',
  project_config_path TEXT NOT NULL DEFAULT '',
  error               TEXT NOT NULL DEFAULT '',
  created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
  claimed_at          TIMESTAMPTZ,
  completed_at        TIMESTAMPTZ,
  updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_app_init_tasks_runner_status
  ON app_init_tasks(runner_id, status, created_at);

CREATE INDEX IF NOT EXISTS idx_app_init_tasks_status_created
  ON app_init_tasks(status, created_at);
