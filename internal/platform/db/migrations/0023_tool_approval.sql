-- Levier - tool approval policy and pending decisions.
-- Copyright 2026 The Levier Authors.
--
-- Two orthogonal questions decide a tool call:
--   * may this App use the tool at all?   -> acl_json / allowed_tools_json
--   * must a person approve this call?    -> tool_defs.approval
--
-- Only two approval values. "Denied" is an ACL question, not an approval one,
-- so the two axes cannot contradict each other.
--
-- Only tools the platform can see (App-local and global) may ask for approval:
-- MCP and runtime-local calls never reach the control plane, so the platform
-- could not verify who answered them.

ALTER TABLE tool_defs
  ADD COLUMN IF NOT EXISTS approval TEXT NOT NULL DEFAULT 'auto';

ALTER TABLE tool_defs
  DROP CONSTRAINT IF EXISTS tool_defs_approval_check;

ALTER TABLE tool_defs
  ADD CONSTRAINT tool_defs_approval_check CHECK (approval IN ('auto', 'human'));

-- One pending approval per run. A run executes its tool calls one at a time, so
-- run_id is enough to bind a person's answer to the call that is waiting. The
-- invocation_id is what makes a grant single-use: a later call to the same tool
-- carries a different id and asks again.
CREATE TABLE IF NOT EXISTS tool_approvals (
  run_id        TEXT PRIMARY KEY REFERENCES runs(run_id) ON DELETE CASCADE,
  invocation_id TEXT NOT NULL,
  tool_name     TEXT NOT NULL,
  decision      TEXT CHECK (decision IN ('approved', 'denied')),
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  decided_at    TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_tool_approvals_pending
  ON tool_approvals(run_id)
  WHERE decision IS NULL;
