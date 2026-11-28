"""CrewAI adapter tests: no crewai package required.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

import sys
import unittest
from pathlib import Path
from typing import Any

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
sys.path.insert(0, str(Path(__file__).resolve().parents[3] / "execution" / "runtime_sdk" / "src"))

from levier_runtime import RunContext  # noqa: E402
from levier_runtime.types import Message, ModelConfig, Timeouts  # noqa: E402

import crew_runtime  # noqa: E402


class _Events:
    def __init__(self) -> None:
        self.seq = 0
        self.emitted: list[tuple[str, dict[str, Any]]] = []

    async def emit(self, event_type, data, **kwargs) -> None:
        self.seq += 1
        self.emitted.append((event_type, dict(data)))

    async def emit_checkpoint(self, session_id: str, data: bytes, **kwargs) -> int:
        self.seq += 1
        return self.seq


def _ctx() -> RunContext:
    return RunContext(
        runtime_name="crewai1",
        run_id="run-1",
        app_id="app-1",
        input_messages=[Message(role="user", content="why is the sky blue?")],
        params={},
        model=ModelConfig(provider="openai", model="gpt-test", api_key="k"),
        tools=[],
        mcp_bindings=[],
        timeouts=Timeouts(run_ms=1000, tool_ms=500),
        session_id=None,
        resume_from=None,
        trace_id="trace-1",
        channel=object(),
        events=_Events(),
        attempt=1,
        lease_epoch=1,
    )


class _FakeCrew:
    def __init__(self, answer: str = "because of scattering") -> None:
        self.answer = answer
        self.inputs: dict[str, str] | None = None

    async def kickoff_async(self, *, inputs):
        self.inputs = dict(inputs)
        return type("Result", (), {"raw": self.answer})()


class _BlockingCrew:
    def __init__(self) -> None:
        self.inputs: dict[str, str] | None = None

    def kickoff(self, *, inputs):
        self.inputs = dict(inputs)
        return "blocking crew answer"


class CrewRuntimeTest(unittest.IsolatedAsyncioTestCase):
    async def test_run_replies_with_the_crew_result(self) -> None:
        crew = _FakeCrew()
        ctx = _ctx()

        status = await crew_runtime.run(ctx, build=lambda _ctx: crew)

        self.assertEqual(status, "completed")
        self.assertEqual(crew.inputs["prompt"], "why is the sky blue?")
        self.assertEqual(crew.inputs["run_id"], "run-1")
        replies = [data for kind, data in ctx._events.emitted if kind == "MESSAGE_COMPLETED"]
        self.assertEqual(replies[-1]["content"], "because of scattering")

    async def test_blocking_kickoff_is_supported(self) -> None:
        crew = _BlockingCrew()
        ctx = _ctx()

        status = await crew_runtime.run(ctx, build=lambda _ctx: crew)

        self.assertEqual(status, "completed")
        replies = [data for kind, data in ctx._events.emitted if kind == "MESSAGE_COMPLETED"]
        self.assertEqual(replies[-1]["content"], "blocking crew answer")

    async def test_crew_errors_surface_as_run_failures(self) -> None:
        def explode(_ctx):
            raise RuntimeError("crew could not start")

        with self.assertRaises(RuntimeError):
            await crew_runtime.run(_ctx(), build=explode)

    def test_adapter_declares_no_waiting(self) -> None:
        # Without checkpoint/resume there is nothing to pause and continue, so
        # advertising waiting would strand runs.
        source = (Path(__file__).resolve().parents[1] / "crew_runtime.py").read_text(
            encoding="utf-8"
        )
        self.assertNotIn('"waiting"', source)


if __name__ == "__main__":
    unittest.main()
