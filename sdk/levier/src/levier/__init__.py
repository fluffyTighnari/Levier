"""One import for Levier Apps and Runtimes.

Apps::

    from levier import App, tool

    @tool
    def counter_add(delta: int) -> dict:
        return {"value": delta}

    app = App(tools=[counter_add], mcp=["github"])
    app.run()

Runtimes::

    from levier import Context, Runtime

    async def run(ctx: Context) -> str:
        tools = await ctx.toolbox()
        reply = await ctx.chat(ctx.input, tools=tools)
        await ctx.invoke_all(reply, toolbox=tools)
        return "completed"

    Runtime.start(run)

The heavy runtime SDK is imported lazily so an App-only installation stays
small and has no gRPC dependency.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

from typing import Any

from levier_app import ToolCallContext, ToolCancelledError, ToolExecutionError

from .app import App
from .tools import Tool, schema_from_function, tool

__version__ = "1.0.0"

__all__ = [
    "App",
    "Tool",
    "ToolCallContext",
    "ToolCancelledError",
    "ToolExecutionError",
    "schema_from_function",
    "tool",
    "Context",
    "Runtime",
    "RuntimeCapabilities",
    "RuntimeDriver",
    "RunContext",
    "Toolbox",
    "ConfigError",
    "RuntimeStartupError",
    "RuntimeUsageError",
    "ToolCallError",
    "SessionStateError",
    "SessionUnavailableError",
    "__version__",
]


def __getattr__(name: str) -> Any:
    if name in {
        "Context",
        "RunContext",
        "Runtime",
        "RuntimeCapabilities",
        "RuntimeDriver",
        "Toolbox",
        "ConfigError",
        "RuntimeStartupError",
        "RuntimeUsageError",
        "ToolCallError",
        "SessionStateError",
        "SessionUnavailableError",
    }:
        from levier_runtime import (
            ConfigError,
            Context,
            RunContext,
            Runtime,
            RuntimeCapabilities,
            RuntimeDriver,
            RuntimeStartupError,
            RuntimeUsageError,
            SessionStateError,
            SessionUnavailableError,
            ToolCallError,
        )
        from levier_runtime.toolbox import Toolbox

        exports = {
            "ConfigError": ConfigError,
            "Context": Context,
            "RunContext": RunContext,
            "Runtime": Runtime,
            "RuntimeCapabilities": RuntimeCapabilities,
            "RuntimeDriver": RuntimeDriver,
            "RuntimeStartupError": RuntimeStartupError,
            "RuntimeUsageError": RuntimeUsageError,
            "Toolbox": Toolbox,
            "ToolCallError": ToolCallError,
            "SessionStateError": SessionStateError,
            "SessionUnavailableError": SessionUnavailableError,
        }
        return exports[name]
    raise AttributeError(f"module 'levier' has no attribute {name!r}")
