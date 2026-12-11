-- Levier - virtual Runtime projects and their editable files.
--
-- Runtime projects are control-plane entities. File bytes live in PostgreSQL,
-- so the console never needs a host path, a runner mount, or an approval file
-- just to create and edit a runtime.
--
-- Copyright 2026 The Levier Authors.

CREATE TABLE IF NOT EXISTS runtime_projects (
  runtime_name TEXT PRIMARY KEY,
  display_name TEXT NOT NULL DEFAULT '',
  description TEXT NOT NULL DEFAULT '',
  template     TEXT NOT NULL DEFAULT 'python',
  entrypoint   TEXT NOT NULL DEFAULT 'runtime.py',
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS runtime_files (
  runtime_name TEXT NOT NULL REFERENCES runtime_projects(runtime_name) ON DELETE CASCADE,
  path         TEXT NOT NULL,
  content      TEXT NOT NULL,
  content_hash TEXT NOT NULL,
  size_bytes   BIGINT NOT NULL CHECK (size_bytes >= 0),
  updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (runtime_name, path)
);

CREATE INDEX IF NOT EXISTS idx_runtime_files_project
  ON runtime_files(runtime_name, path);
