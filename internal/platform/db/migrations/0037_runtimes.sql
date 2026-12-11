-- Levier - canonical Runtime identity and workspace binding.
--
-- Before this migration a Runtime was only a string repeated in revisions,
-- runner process specs, bindings, and the console's temporary project table.
-- This migration makes `runtimes` the single identity record. A workspace row
-- records where the editable tree lives; it is not a new Runtime type.
--
-- Copyright 2026 The Levier Authors.

CREATE TABLE IF NOT EXISTS runtimes (
  runtime_name       TEXT PRIMARY KEY,
  display_name       TEXT NOT NULL DEFAULT '',
  description        TEXT NOT NULL DEFAULT '',
  source_kind        TEXT NOT NULL DEFAULT 'managed'
                       CHECK (source_kind IN ('managed', 'external', 'builtin')),
  execution_kind     TEXT NOT NULL DEFAULT 'runner'
                       CHECK (execution_kind IN ('runner', 'container', 'builtin')),
  editable           BOOLEAN NOT NULL DEFAULT TRUE,
  entrypoint         TEXT NOT NULL DEFAULT 'runtime.py',
  active_revision_id TEXT NOT NULL DEFAULT '',
  labels             JSONB NOT NULL DEFAULT '{}'::jsonb,
  max_concurrent_runs INTEGER NOT NULL DEFAULT 0 CHECK (max_concurrent_runs >= 0),
  created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Runtime names are identities, so case variants are the same Runtime.
CREATE UNIQUE INDEX IF NOT EXISTS idx_runtimes_name_lower
  ON runtimes (lower(runtime_name));

CREATE TABLE IF NOT EXISTS runtime_workspaces (
  runtime_name TEXT PRIMARY KEY REFERENCES runtimes(runtime_name) ON DELETE CASCADE,
  kind         TEXT NOT NULL DEFAULT 'managed-root'
                 CHECK (kind IN ('managed-root', 'host-path', 'runner-path')),
  root         TEXT NOT NULL DEFAULT '',
  status       TEXT NOT NULL DEFAULT 'ready'
                 CHECK (status IN ('ready', 'missing', 'error')),
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Legacy project rows are migrated into workspaces by the Go importer. This
-- marker keeps the import idempotent and keeps the old rows available for a
-- rollback window.
ALTER TABLE runtime_projects
  ADD COLUMN IF NOT EXISTS migrated_at TIMESTAMPTZ;

DO $$
DECLARE
  conflict_names TEXT;
BEGIN
  SELECT string_agg(name, ', ' ORDER BY name)
  INTO conflict_names
  FROM (
    SELECT runtime_name AS name FROM runtime_projects
    UNION
    SELECT runtime_name FROM runtime_revisions
    UNION
    SELECT runtime_name FROM managed_processes WHERE runtime_name <> ''
    UNION
    SELECT runtime_name FROM app_bindings WHERE runtime_name <> ''
  ) AS names
  GROUP BY lower(name)
  HAVING count(DISTINCT name) > 1;

  IF conflict_names IS NOT NULL THEN
    RAISE EXCEPTION 'runtime names collide case-insensitively: %', conflict_names;
  END IF;
END $$;

-- The console-managed project store becomes a managed Runtime.
INSERT INTO runtimes
  (runtime_name, display_name, description, source_kind, execution_kind,
   editable, entrypoint, created_at, updated_at)
SELECT runtime_name, display_name, description, 'managed', 'runner',
       TRUE, entrypoint, created_at, updated_at
FROM runtime_projects
ON CONFLICT DO NOTHING;

-- Workspace revisions and approved runner specs predate the identity table.
-- They remain editable because their files live under the managed workspace
-- root; the console can adopt them without changing their paths.
INSERT INTO runtimes
  (runtime_name, display_name, source_kind, execution_kind, editable)
SELECT DISTINCT runtime_name, runtime_name, 'external', 'runner', TRUE
FROM runtime_revisions
WHERE runtime_name <> ''
ON CONFLICT DO NOTHING;

INSERT INTO runtimes
  (runtime_name, display_name, source_kind, execution_kind, editable)
SELECT DISTINCT runtime_name, runtime_name, 'external', 'runner', TRUE
FROM managed_processes
WHERE runtime_name <> ''
ON CONFLICT DO NOTHING;

INSERT INTO runtimes
  (runtime_name, display_name, source_kind, execution_kind, editable)
SELECT DISTINCT runtime_name, runtime_name, 'external', 'runner', TRUE
FROM app_bindings
WHERE runtime_name <> ''
ON CONFLICT DO NOTHING;

INSERT INTO runtime_workspaces (runtime_name, kind, root, status)
SELECT runtime_name, 'managed-root', '', 'ready'
FROM runtimes
ON CONFLICT DO NOTHING;

UPDATE runtimes AS runtime
SET active_revision_id = active.revision_id
FROM (
  SELECT DISTINCT ON (runtime_name) runtime_name, revision_id
  FROM runtime_revisions
  WHERE status = 'active'
  ORDER BY runtime_name, created_at DESC
) AS active
WHERE runtime.runtime_name = active.runtime_name;
