-- Levier - allow the wait-deadline task type.
-- Copyright 2026 The Levier Authors.
--
-- A paused run gets its own deadline task, because entering waiting cancels the
-- run deadline. The task type vocabulary lives in two places: the Go constants
-- in internal/state/workflow and this check constraint, so both must move
-- together.

ALTER TABLE run_tasks
  DROP CONSTRAINT IF EXISTS run_tasks_task_type_check;

ALTER TABLE run_tasks
  ADD CONSTRAINT run_tasks_task_type_check CHECK (task_type IN
    ('RUN_DISPATCH', 'RUN_RETRY', 'RUN_TIMEOUT', 'RUN_WAIT_TIMEOUT', 'RUN_RECONCILE'));
