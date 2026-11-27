-- Levier - capability requirements per run.
-- Copyright 2026 The Levier Authors.
--
-- Placement used to be a single-value choice between normal, sandbox, and
-- longterm, which forced those abilities to be mutually exclusive. A run now
-- names the capabilities it needs and any combination is valid.
--
-- Stored as a comma-separated list so the migration cannot fail on array
-- conversion. An empty string means "no requirement beyond a healthy daemon".

ALTER TABLE runs
  ADD COLUMN IF NOT EXISTS required_caps TEXT NOT NULL DEFAULT '';
