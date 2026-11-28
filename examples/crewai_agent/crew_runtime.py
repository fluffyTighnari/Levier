"""Run one CrewAI Crew inside a Levier run.

The Crew owns the agents, tasks, and its own internal loop. Levier owns the run
lifecycle, events, cancellation, and the tool bridge. There is deliberately no
checkpoint or resume here: see the README for what that means.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

import asyncio
from typing import Any, Awaitable, Callable

from levier_runtime import RunContext

# build(ctx) returns a Crew, or anything with kickoff_async/kickoff.
CrewBuilder = Callable[[RunContext], Any]


def inputs_from(ctx: RunContext) -> dict[str, str]:
    """Shape the run input into the ``inputs`` mapping a Crew expects."""
    prompt = "\n".join(message.content for message in ctx.input if message.content)
    return {
        "prompt": prompt,
        "run_id": ctx.run_id,
        "session_id": ctx.session_id or "",
    }


async def kickoff(crew: Any, inputs: dict[str, str]) -> str:
    """Run the crew and normalize whatever it returns into text."""
    if hasattr(crew, "kickoff_async"):
        result = await crew.kickoff_async(inputs=inputs)
    else:
        # Older releases only expose the blocking entry point.
        result = await asyncio.to_thread(crew.kickoff, inputs=inputs)
    return _as_text(result)


def _as_text(result: Any) -> str:
    raw = getattr(result, "raw", None)
    if isinstance(raw, str):
        return raw
    if isinstance(result, str):
        return result
    return str(result)


async def run(ctx: RunContext, *, build: CrewBuilder | None = None) -> str:
    """One Levier run: build the crew, run it, report the result."""
    if build is None:
        from .crew import build_crew  # imported lazily: needs the crewai package

        build = build_crew
    crew = build(ctx)
    await ctx.reply(await kickoff(crew, inputs_from(ctx)))
    return "completed"


async def serve() -> int:
    """Start a Levier runtime that serves this example."""
    from levier_runtime import Runtime

    return Runtime.start(run, capabilities=["checkpoint", "session"])


__all__ = ["inputs_from", "kickoff", "run", "serve"]
