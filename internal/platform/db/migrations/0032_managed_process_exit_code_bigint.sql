-- Levier - preserve full Windows process exit codes.
--
-- Windows reports exit codes such as 0xffffffff (4294967295), which do not fit
-- in INTEGER. A failed heartbeat previously returned 500 and delayed the
-- runner's state update.
--
-- Copyright 2026 The Levier Authors.

ALTER TABLE managed_processes
  ALTER COLUMN exit_code TYPE BIGINT;
