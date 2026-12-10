-- Levier - bounded stdout/stderr captured from managed host processes.
-- Copyright 2026 The Levier Authors.

CREATE TABLE IF NOT EXISTS managed_process_logs (
  log_id      BIGSERIAL PRIMARY KEY,
  process_id  TEXT NOT NULL REFERENCES managed_processes(process_id) ON DELETE CASCADE,
  runner_id   TEXT NOT NULL,
  stream      TEXT NOT NULL CHECK (stream IN ('stdout', 'stderr')),
  line        TEXT NOT NULL,
  truncated   BOOLEAN NOT NULL DEFAULT FALSE,
  ts          TIMESTAMPTZ NOT NULL DEFAULT now(),
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_managed_process_logs_process
  ON managed_process_logs(process_id, log_id);
