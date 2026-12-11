-- Levier - immutable Runtime workspace revisions.
--
-- A revision records a snapshot of data/workspaces/<runtime_name>/current.
-- Files live under data/revisions/<source_hash>; this table stores only the
-- metadata needed to list, diff, and activate a snapshot.
--
-- Copyright 2026 The Levier Authors.

CREATE TABLE IF NOT EXISTS runtime_revisions (
  revision_id  TEXT PRIMARY KEY,
  runtime_name TEXT NOT NULL,
  parent_id    TEXT REFERENCES runtime_revisions(revision_id) ON DELETE SET NULL,
  source_hash  TEXT NOT NULL,
  source_path  TEXT NOT NULL,
  manifest_json JSONB NOT NULL DEFAULT '{}'::jsonb,
  message      TEXT NOT NULL DEFAULT '',
  file_count   INTEGER NOT NULL DEFAULT 0 CHECK (file_count >= 0),
  total_bytes  BIGINT NOT NULL DEFAULT 0 CHECK (total_bytes >= 0),
  status       TEXT NOT NULL DEFAULT 'draft'
                 CHECK (status IN ('draft', 'active', 'superseded')),
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  created_by   TEXT NOT NULL DEFAULT '',
  applied_at   TIMESTAMPTZ,
  applied_by   TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_runtime_revisions_runtime_created
  ON runtime_revisions(runtime_name, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_runtime_revisions_source_hash
  ON runtime_revisions(source_hash);

-- At most one active revision per Runtime. Applying another revision demotes
-- the previous one to superseded in the same transaction.
CREATE UNIQUE INDEX IF NOT EXISTS idx_runtime_revisions_one_active
  ON runtime_revisions(runtime_name)
  WHERE status = 'active';
