-- Levier - remember which daemon holds a session's conversation.
-- Copyright 2026 The Levier Authors.
--
-- Session state moves to the runtime, so a session can only continue on the
-- daemon that has it. Placement needs to know which one that was; without this
-- column a session run silently starts from an empty history on another daemon.

ALTER TABLE sessions
  ADD COLUMN IF NOT EXISTS last_daemon_id TEXT NOT NULL DEFAULT '';
