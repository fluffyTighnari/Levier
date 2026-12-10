-- Levier — default Runtime binding per App.
-- Copyright 2026 The Levier Authors.

CREATE TABLE IF NOT EXISTS app_bindings (
  app_id        TEXT PRIMARY KEY REFERENCES apps(app_id) ON DELETE CASCADE,
  tenant_id     TEXT NOT NULL,
  runtime_name  TEXT NOT NULL,
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_by_ip TEXT NOT NULL DEFAULT '',
  updated_by_nickname TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_app_bindings_tenant
  ON app_bindings(tenant_id);

CREATE INDEX IF NOT EXISTS idx_app_bindings_runtime
  ON app_bindings(runtime_name);
