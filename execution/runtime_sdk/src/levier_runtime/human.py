"""Ask a person for an answer from inside a run.

The tool does not execute anything: calling it stops the run so the platform can
collect an answer, and the answer comes back as this tool call's result when the
run resumes.

    from levier_runtime.human import register_ask_human

    async def run(ctx):
        register_ask_human(ctx)
        ...

This module needs `levier-agent-core`, so it is imported explicitly rather than
from the package root.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

from typing import Any, Mapping

ASK_HUMAN_TOOL = "ask_human"

ASK_HUMAN_DESCRIPTION = (
    "Ask a person for information or a decision you cannot make yourself. "
    "Use it when the answer changes what you do next, not to confirm obvious "
    "things. The run pauses until someone replies, and their reply is returned "
    "as this tool's result."
)

ASK_HUMAN_SCHEMA: dict[str, Any] = {
    "type": "object",
    "properties": {
        "question": {
            "type": "string",
            "description": "What you need from the person. Keep it specific.",
        },
        "options": {
            "type": "array",
            "items": {"type": "string"},
            "description": "Optional list of acceptable answers.",
        },
    },
    "required": ["question"],
}


def ask_human(arguments: Mapping[str, Any] | None = None) -> str:
    """Pause the run instead of returning a result.

    Raising is the whole implementation: the agent loop catches it, records the
    pending call in the checkpoint, and the runtime reports `waiting`.
    """
    from levier_agent_core import SuspendRun

    raise SuspendRun()


def register_ask_human(
    ctx: Any,
    *,
    name: str = ASK_HUMAN_TOOL,
    description: str = ASK_HUMAN_DESCRIPTION,
    schema: Mapping[str, Any] | None = None,
) -> None:
    """Register the ask-human tool on one run context.

    Idempotent: the agent registers it itself, and an entry point that also calls
    this must not blow up with a duplicate-tool error.
    """
    if _already_registered(ctx, name):
        return
    ctx.register_tool(
        name,
        ask_human,
        description=description,
        schema=dict(schema or ASK_HUMAN_SCHEMA),
    )


def _already_registered(ctx: Any, name: str) -> bool:
    """True when this run context already has a tool with that name."""
    lookup = getattr(ctx, "_runtime_tool", None)
    if callable(lookup):
        return lookup(name) is not None
    return False
