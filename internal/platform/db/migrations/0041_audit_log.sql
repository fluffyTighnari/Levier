-- Levier - durable operator audit log.
--
-- Copyright 2026 The Levier Authors.

CREATE TABLE IF NOT EXISTS audit_log (
  id              TEXT PRIMARY KEY,
  at              TIMESTAMPTZ NOT NULL DEFAULT now(),
  actor_ip        TEXT NOT NULL DEFAULT '',
  actor_nickname  TEXT NOT NULL DEFAULT '',
  action          TEXT NOT NULL,
  target_type     TEXT NOT NULL DEFAULT '',
  target_id       TEXT NOT NULL DEFAULT '',
  request_id      TEXT NOT NULL DEFAULT '',
  detail_json     JSONB NOT NULL DEFAULT '{}'::jsonb
);

CREATE INDEX IF NOT EXISTS idx_audit_log_at
  ON audit_log (at DESC);

CREATE INDEX IF NOT EXISTS idx_audit_log_action
  ON audit_log (action, at DESC);

CREATE INDEX IF NOT EXISTS idx_audit_log_target
  ON audit_log (target_type, target_id, at DESC);
