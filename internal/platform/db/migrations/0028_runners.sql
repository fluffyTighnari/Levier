-- Levier - host runner registration and heartbeat leases.
-- Copyright 2026 The Levier Authors.

CREATE TABLE IF NOT EXISTS runners (
  runner_id        TEXT PRIMARY KEY,
  status           TEXT NOT NULL DEFAULT 'online'
                     CHECK (status IN ('online', 'offline')),
  version          TEXT NOT NULL DEFAULT '',
  hostname         TEXT NOT NULL DEFAULT '',
  capabilities_json JSONB NOT NULL DEFAULT '{}'::jsonb,
  registered_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  last_seen_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  lease_expires_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_runners_status_lease
  ON runners(status, lease_expires_at);
