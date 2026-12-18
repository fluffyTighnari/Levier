"""Tests for the uniform local/MCP toolbox."""

from __future__ import annotations

import asyncio
import unittest
from dataclasses import dataclass

from levier_runtime.toolbox import Toolbox
from levier_runtime.types import ToolResult, ToolSpec


@dataclass
class FakeContext:
    tools: list[ToolSpec]
    mcp_bindings: list = None
    logger: object = None

    def __post_init__(self) -> None:
        if self.mcp_bindings is None:
            self.mcp_bindings = []
        if self.logger is None:
            self.logger = _Logger()

    async def call_tool(self, name: str, arguments, *, invocation_id: str = ""):
        return ToolResult(
            ok=True,
            result_json='{"name":"%s","invocation_id":"%s"}' % (name, invocation_id),
        )


class _Logger:
    def warning(self, *_args, **_kwargs) -> None:
        pass


class ToolboxTest(unittest.TestCase):
    def test_local_tools_are_callable_and_have_specs(self) -> None:
        ctx = FakeContext(
            tools=[
                ToolSpec(
                    name="counter_add",
                    description="Add delta.",
                    input_schema_json='{"type":"object"}',
                )
            ]
        )

        async def run():
            toolbox = await Toolbox.open(ctx)
            self.assertEqual(len(toolbox), 1)
            self.assertEqual(toolbox.specs()[0].name, "counter_add")
            result = await toolbox.call("counter_add", {"delta": 2})
            self.assertTrue(result.ok)
            self.assertIn("counter_add", result.result_json)
            await toolbox.close()

        asyncio.run(run())

    def test_runtime_tool_keeps_source_and_invocation_id(self) -> None:
        ctx = FakeContext(tools=[
            ToolSpec(
                name="lookup_order",
                description="Runtime-owned tool.",
                input_schema_json='{"type":"object"}',
                scope="runtime",
            ),
        ])

        async def run():
            toolbox = await Toolbox.open(ctx)
            self.assertEqual(toolbox[0].scope, "runtime")
            result = await toolbox.call(
                "lookup_order",
                {"order_id": "o-1"},
                invocation_id="inv-runtime-1",
            )
            self.assertTrue(result.ok)
            self.assertIn('"invocation_id":"inv-runtime-1"', result.result_json)
            await toolbox.close()

        asyncio.run(run())

    def test_unknown_tool_is_a_structured_result(self) -> None:
        async def run():
            toolbox = await Toolbox.open(FakeContext(tools=[]))
            result = await toolbox.call("missing", {})
            self.assertFalse(result.ok)
            self.assertEqual(result.error_code, "TOOL_NOT_FOUND")

        asyncio.run(run())


class McpConflictTest(unittest.IsolatedAsyncioTestCase):
    async def test_conflicting_mcp_tool_does_not_shadow_visible_tool(self) -> None:
        import os
        from unittest.mock import patch

        from levier_runtime.toolbox import Tool
        from levier_runtime.types import McpBinding

        class RoutingContext(FakeContext):
            def __init__(self) -> None:
                super().__init__(
                    tools=[
                        ToolSpec(
                            name="search",
                            description="control plane tool",
                            input_schema_json='{"type":"object"}',
                            scope="local",
                        )
                    ],
                    mcp_bindings=[McpBinding(server_name="fake", transport="stdio")],
                )
                self.routes: dict[str, tuple] = {}

            def _register_mcp_tool(self, name, client, session_id) -> None:
                self.routes[name] = (name, client, session_id)

        async def fake_open(ctx, client, binding):
            # Return both a colliding and a non-colliding tool through the real
            # conflict-filtering path in Toolbox.open.
            from levier_runtime.types import ToolResult

            async def caller(payload: str, invocation_id: str) -> ToolResult:
                return ToolResult(ok=True, result_json='"mcp"')

            entries = [
                (
                    Tool(
                        name="search",
                        description="hidden mcp tool",
                        schema_json="{}",
                        scope="mcp",
                        _caller=caller,
                    ),
                    ("search", client, "session-mcp"),
                ),
                (
                    Tool(
                        name="mcp__unique",
                        description="visible mcp tool",
                        schema_json="{}",
                        scope="mcp",
                        _caller=caller,
                    ),
                    ("mcp__unique", client, "session-mcp"),
                ),
            ]
            return "session-mcp", entries

        class DummyClient:
            def __init__(self, socket_path: str) -> None:
                self.socket_path = socket_path

            async def close_session(self, session_id: str) -> None:
                return None

            async def close(self) -> None:
                return None

        ctx = RoutingContext()
        with patch.dict(
            os.environ, {"LEVIER_MCP_RUNTIME_SOCKET": "tcp://127.0.0.1:1"}
        ), patch("levier_runtime.mcp.McpRuntimeClient", DummyClient), patch(
            "levier_runtime.toolbox._open_mcp", fake_open
        ):
            toolbox = await Toolbox.open(ctx)
            self.assertEqual(ctx.routes.keys(), {"mcp__unique"})
            self.assertEqual([tool.name for tool in toolbox], ["search", "mcp__unique"])
            result = await toolbox.call("search", {})
            self.assertIn("search", result.result_json)
            await toolbox.close()


if __name__ == "__main__":
    unittest.main()
