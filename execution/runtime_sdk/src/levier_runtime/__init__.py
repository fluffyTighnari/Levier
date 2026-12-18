"""Levier Runtime SDK.

A runtime author defines one `run(ctx)` function and gives it to `Runtime`:

    from levier_runtime import Runtime, RunContext

    async def run(ctx: RunContext) -> str:
        await ctx.reply("hello")
        return "completed"

    Runtime.from_config("runtime.yaml").run(run)

The SDK owns the RuntimeChannel and protocol. Model, tools, MCP, and checkpoint
are optional capabilities exposed through `RunContext`.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

__version__ = "1.0.0"

from .config import ConfigError, MiddlewareConfig, RuntimeConfig, load_runtime_config
from .context import RunContext, RuntimeUsageError, SubagentContext
from .driver import RuntimeCapabilities, RuntimeDriver
from .runtime import Runtime, RuntimeStartupError, RunFunction
from .session import SessionHandle, SessionStateError, SessionUnavailableError
from .subagents import SubagentInfo, SubagentRegistry
from .toolbox import Tool, Toolbox
from .types import (
    McpBinding,
    Message,
    ModelConfig,
    Timeouts,
    ToolCall,
    ToolCallError,
    ToolResult,
    ToolSpec,
)

# The short name runtime authors see in the docs.
Context = RunContext

__all__ = [
    "ConfigError",
    "Context",
    "McpBinding",
    "Message",
    "MiddlewareConfig",
    "ModelConfig",
    "RunContext",
    "RunFunction",
    "Runtime",
    "RuntimeCapabilities",
    "RuntimeConfig",
    "RuntimeDriver",
    "RuntimeStartupError",
    "RuntimeUsageError",
    "SessionHandle",
    "SessionStateError",
    "SessionUnavailableError",
    "SubagentContext",
    "SubagentInfo",
    "SubagentRegistry",
    "Timeouts",
    "Tool",
    "ToolCall",
    "ToolCallError",
    "ToolResult",
    "ToolSpec",
    "Toolbox",
    "load_runtime_config",
]
