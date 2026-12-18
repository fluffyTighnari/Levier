-- Levier - model provider response strategy parameters.
-- Copyright 2026 The Levier Authors.

ALTER TABLE model_providers
  ADD COLUMN IF NOT EXISTS params_json TEXT NOT NULL DEFAULT '{}';
