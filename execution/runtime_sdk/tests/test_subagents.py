"""Subagent context and registry tests."""

from __future__ import annotations

import asyncio
import unittest
from typing import Any

from levier_runtime.context import RunContext
from levier_runtime.subagents import (
    STATUS_CANCELLED,
    STATUS_COMPLETED,
    STATUS_FAILED,
    SubagentRegistry,
)


class FakeEvents:
    """Stand-in for EventWriter, capturing emitted events."""

    def __init__(self) -> None:
        self.seq = 0
        self.emitted: list[tuple[str, dict[str, Any], dict[str, Any]]] = []

    async def emit(self, event_type: str, data: dict[str, Any], **kwargs: Any) -> None:
        self.seq += 1
        self.emitted.append((event_type, dict(data), dict(kwargs)))

    async def emit_checkpoint(self, session_id: str, data: bytes, **kwargs: Any) -> int:
        self.seq += 1
        return self.seq


class FakeChannel:
    running_runs = 0

    def running_count(self) -> int:
        return 0


def make_context() -> tuple[RunContext, FakeEvents]:
    events = FakeEvents()
    ctx = RunContext(
        runtime_name="react1",
        run_id="run-1",
        app_id="app-1",
        input_messages=[],
        params={},
        model=None,
        tools=[],
        mcp_bindings=[],
        timeouts=type("T", (), {"run_ms": 1000, "tool_ms": 500})(),
        session_id="session-1",
        resume_from=None,
        trace_id="trace-1",
        channel=FakeChannel(),  # type: ignore[arg-type]
        events=events,  # type: ignore[arg-type]
        attempt=1,
        lease_epoch=1,
    )
    return ctx, events


class SubagentContextTest(unittest.IsolatedAsyncioTestCase):
    async def test_agent_shares_the_parent_stream_and_tags_events(self) -> None:
        ctx, events = make_context()

        async with ctx.agent("researcher") as sub:
            await sub.reply("found it")
            self.assertEqual(sub.run_id, "run-1")
            self.assertEqual(sub.session_id, "session-1")
            self.assertFalse(sub.cancelled)

        types = [event_type for event_type, _, _ in events.emitted]
        self.assertEqual(types, ["CUSTOM", "MESSAGE_COMPLETED", "CUSTOM"])

        started = events.emitted[0][1]
        self.assertEqual(started["agent"], "researcher")
        self.assertEqual(started["status"], "running")
        self.assertTrue(started["agent_id"])

        message = events.emitted[1][1]
        self.assertEqual(message["agent"], "researcher")
        self.assertEqual(message["agent_id"], started["agent_id"])
        self.assertEqual(message["content"], "found it")

        finished = events.emitted[2][1]
        self.assertEqual(finished["status"], "completed")
        self.assertTrue(finished["finished_at"])

    async def test_registry_records_the_subagent(self) -> None:
        ctx, _events = make_context()

        async with ctx.agent("writer") as sub:
            self.assertEqual(len(ctx.subagents), 1)
            self.assertEqual(ctx.subagents.running()[0].agent_id, sub.agent_id)

        info = ctx.subagents.get(sub.agent_id)
        self.assertIsNotNone(info)
        self.assertEqual(info.status, STATUS_COMPLETED)
        self.assertEqual(ctx.subagents.running(), [])
        self.assertEqual(ctx.subagents.as_dicts()[0]["name"], "writer")

    async def test_failure_is_recorded_and_reraised(self) -> None:
        ctx, events = make_context()

        with self.assertRaises(RuntimeError):
            async with ctx.agent("flaky") as sub:
                raise RuntimeError("boom")

        info = ctx.subagents.get(sub.agent_id)
        self.assertEqual(info.status, STATUS_FAILED)
        self.assertEqual(info.error, "boom")
        finished = events.emitted[-1][1]
        self.assertEqual(finished["status"], STATUS_FAILED)
        self.assertEqual(finished["error"], "boom")

    async def test_cancellation_is_recorded(self) -> None:
        ctx, events = make_context()

        with self.assertRaises(asyncio.CancelledError):
            async with ctx.agent("worker") as sub:
                raise asyncio.CancelledError()

        self.assertEqual(ctx.subagents.get(sub.agent_id).status, STATUS_CANCELLED)
        self.assertEqual(events.emitted[-1][1]["status"], STATUS_CANCELLED)

    async def test_nested_agents_are_siblings(self) -> None:
        ctx, _events = make_context()

        async with ctx.agent("outer") as outer:
            async with outer.agent("inner") as inner:
                self.assertNotEqual(outer.agent_id, inner.agent_id)

        self.assertEqual(len(ctx.subagents), 2)
        self.assertTrue(all(info.status == STATUS_COMPLETED for info in ctx.subagents.all()))


class SubagentRegistryTest(unittest.TestCase):
    def test_start_requires_a_name(self) -> None:
        with self.assertRaises(ValueError):
            SubagentRegistry().start("   ")

    def test_finish_of_an_unknown_agent_is_ignored(self) -> None:
        self.assertIsNone(SubagentRegistry().finish("nope"))

    def test_projection_is_json_friendly(self) -> None:
        registry = SubagentRegistry()
        info = registry.start("a")
        registry.finish(info.agent_id, status=STATUS_COMPLETED)
        projection = registry.as_dicts()[0]
        self.assertEqual(projection["agent_id"], info.agent_id)
        self.assertIsInstance(projection["started_at"], str)
        self.assertIsInstance(projection["finished_at"], str)


if __name__ == "__main__":
    unittest.main()
