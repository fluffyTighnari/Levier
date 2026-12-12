-- Levier - App/Runtime routing pairs.
--
-- app_bindings remains the default/fallback route. A pair adds another Runtime
-- candidate for an App, enabling one-to-many and many-to-many routing.
--
-- Copyright 2026 The Levier Authors.

CREATE TABLE IF NOT EXISTS app_runtime_pairs (
  pair_id      TEXT PRIMARY KEY,
  app_id       TEXT NOT NULL REFERENCES apps(app_id) ON DELETE CASCADE,
  tenant_id    TEXT NOT NULL DEFAULT 'default',
  runtime_name TEXT NOT NULL,
  weight       INTEGER NOT NULL DEFAULT 1 CHECK (weight > 0),
  enabled      BOOLEAN NOT NULL DEFAULT TRUE,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (app_id, runtime_name)
);

CREATE INDEX IF NOT EXISTS idx_app_runtime_pairs_runtime
  ON app_runtime_pairs(runtime_name);
