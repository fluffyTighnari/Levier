"""Thin built-in React Runtime entry point.

The Runtime SDK owns configuration, lifecycle, events, cancellation, the tool
toolbox, and the common CLI. This package only composes the optional ReactAgent
helper with the provider router.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

from pathlib import Path

from levier_runtime import RuntimeCapabilities, __version__ as RUNTIME_VERSION
from levier_runtime.cli import run_cli
from levier_runtime.context import RunContext
from levier_runtime.human import register_ask_human
from levier_runtime.llm import ProviderRouter
from levier_runtime.react import ReactAgent
from levier_runtime.runtime import Runtime

_SOURCE_CONFIG = Path(__file__).resolve().parents[2] / "react.example.yaml"
_DEFAULT_CONFIG = (
    _SOURCE_CONFIG
    if _SOURCE_CONFIG.is_file()
    else Path(__file__).with_name("react.example.yaml")
)

# What this runtime can serve. The agent checkpoints per session and resumes a
# conversation from it, and it can pause for a person through the ask-human tool.
# It does not emit custom events or ship runtime-local tools of its own.
_CAPABILITIES = RuntimeCapabilities(checkpoint=True, session=True, waiting=True)


async def _serve(runtime: Runtime, _args) -> None:
    agent = ReactAgent(ProviderRouter())

    async def run(ctx: RunContext) -> str:
        # The model can ask a person and pause the run; the answer comes back as
        # that tool call's result when the run resumes.
        register_ask_human(ctx)
        return await agent.run(ctx)

    await runtime.serve(run, capabilities=_CAPABILITIES.as_labels())


def main(argv: list[str] | None = None) -> int:
    return run_cli(
        prog="levier-react-runtime",
        version=RUNTIME_VERSION,
        default_config=_DEFAULT_CONFIG,
        config_env=("LEVIER_RUNTIME_CONFIG",),
        serve=_serve,
        argv=argv,
    )


if __name__ == "__main__":
    raise SystemExit(main())
