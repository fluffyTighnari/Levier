"""Thin built-in React Runtime entry point.

The Runtime SDK owns configuration, lifecycle, events, cancellation, the tool
toolbox, and the common CLI. This package only composes the optional ReactAgent
helper with the provider router.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

from pathlib import Path

from levier_runtime import __version__ as RUNTIME_VERSION
from levier_runtime.cli import run_cli
from levier_runtime.context import RunContext
from levier_runtime.llm import ProviderRouter
from levier_runtime.react import ReactAgent
from levier_runtime.runtime import Runtime

_SOURCE_CONFIG = Path(__file__).resolve().parents[2] / "react.example.yaml"
_DEFAULT_CONFIG = (
    _SOURCE_CONFIG
    if _SOURCE_CONFIG.is_file()
    else Path(__file__).with_name("react.example.yaml")
)

async def _serve(runtime: Runtime, _args) -> None:
    config = runtime.config
    # Share the runtime's lazily-built store so ctx.session and ReactAgent use
    # the same single session-context instance.
    store = runtime.session_store()
    agent = ReactAgent(
        ProviderRouter(),
        session_store=store,
        sandbox=config.sandbox_enabled,
    )

    async def run(ctx: RunContext) -> str:
        return await agent.run(ctx)

    # The agent reports what it can do, so the declaration cannot drift from the
    # wiring: no store means no session capability, and the SDK refuses to serve a
    # session claim it cannot keep.
    await runtime.serve(
        run,
        capabilities=agent.capabilities(),
        has_session_store=store is not None,
    )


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
