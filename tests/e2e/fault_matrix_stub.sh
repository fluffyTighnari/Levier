#!/bin/sh
# Run the single-node fault matrix against a local stub provider.
#
# Requirements:
#   - LEVIER_DATABASE_URL points at a reachable PostgreSQL database
#   - psql, Go and Python 3.12 are on PATH
#   - LEVIER_CONFIG points at the control-plane YAML (default: levier.example.yaml)
#   - If the config does not listen on 127.0.0.1:8080, set LEVIER_URL too
#
# The stub is deterministic and needs no model key. It is intended for CI and
# server-side acceptance, not for production traffic.
#
# Copyright 2026 The Levier Authors.
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
cd "$ROOT"

DB_URL=${LEVIER_DATABASE_URL:?set LEVIER_DATABASE_URL to a PostgreSQL database}
CONFIG=${LEVIER_CONFIG:-levier.example.yaml}
PORT=${LEVIER_STUB_PORT:-18081}
DELAY=${LEVIER_STUB_DELAY:-0.8}
GO=${GO:-go}
PYTHON=${PYTHON:-python3}

export LEVIER_DATABASE_URL="$DB_URL"
export LEVIER_CONFIG="$CONFIG"
export LEVIER_SECRET_FAKE=${LEVIER_SECRET_FAKE:-dummy}
export LEVIER_STUB_PORT="$PORT"

"$PYTHON" tests/e2e/stub_provider.py --port "$PORT" --delay "$DELAY" &
STUB_PID=$!
trap 'kill "$STUB_PID" 2>/dev/null || true' EXIT INT TERM
sleep 1

"$GO" build -o bin/migrate ./cmd/migrate
"$ROOT/bin/migrate" -config "$CONFIG"

psql "$DB_URL" -v ON_ERROR_STOP=1 <<SQL
UPDATE model_providers SET is_default = FALSE, updated_at = now();
INSERT INTO model_providers
  (provider_id, name, adapter, base_url, default_model, models_json, secret_ref, enabled, is_default, created_at, updated_at)
VALUES
  ('mdl_stub_deepseek', 'deepseek', 'openai_compatible', 'http://127.0.0.1:$PORT/v1',
   'deepseek-flash', '["deepseek-flash"]', 'fake', TRUE, TRUE, now(), now())
ON CONFLICT (name) DO UPDATE SET
  adapter = EXCLUDED.adapter,
  base_url = EXCLUDED.base_url,
  default_model = EXCLUDED.default_model,
  models_json = EXCLUDED.models_json,
  secret_ref = EXCLUDED.secret_ref,
  enabled = TRUE,
  is_default = TRUE,
  updated_at = now();
SQL

"$PYTHON" tests/e2e/fault_matrix.py
