"""Runtime capability admission tests.

Declared runtime capabilities are a contract: gated operations must either be
admitted when declared or fail loudly when the declaration is missing.
"""

from __future__ import annotations

import asyncio
import unittest

from middleware.runtime.v1 import runtime_pb2

from levier_runtime.context import RunContext, RuntimeUsageError
from levier_runtime.events import EventWriter
from levier_runtime.session import MemorySessionStore, SessionUnavailableError
from levier_runtime.types import Message, ModelConfig, Timeouts


class FakeChannel:
    def __init__(self) -> None:
        self.sent: list[runtime_pb2.Envelope] = []

    async def send(self, envelope: runtime_pb2.Envelope) -> None:
        self.sent.append(envelope)


class FakeMcpClient:
    def __init__(self) -> None:
        self.calls: list[tuple[str, str, str, int]] = []

    async def call(self, session_id: str, name: str, arguments_json: str, timeout_ms: int):
        from levier_runtime.types import ToolResult

        self.calls.append((session_id, name, arguments_json, timeout_ms))
        return ToolResult(ok=True, result_json="5")


def make_context(*, capabilities=None, session_store=None, session_id=None) -> RunContext:
    channel = FakeChannel()
    return RunContext(
        runtime_name="cap-test",
        run_id="run-1",
        app_id="app-1",
        input_messages=[Message(role="user", content="hello")],
        params={},
        model=None,
        tools=[],
        mcp_bindings=[],
        timeouts=Timeouts(run_ms=1000, tool_ms=500),
        session_id=session_id or None,
        resume_from=None,
        trace_id="trace",
        channel=channel,
        events=EventWriter(channel, "run-1", 1, 1),
        attempt=1,
        lease_epoch=1,
        session_store=session_store,
        capabilities=capabilities,
    )


class CapabilityAdmissionTest(unittest.IsolatedAsyncioTestCase):
    async def test_undeclared_gated_operations_fail_loudly(self) -> None:
        ctx = make_context(capabilities=[])

        with self.assertRaises(RuntimeUsageError):
            ctx.register_tool("lookup", lambda arguments: arguments)
        with self.assertRaises(RuntimeUsageError):
            await ctx.emit_custom("intent", {"intent_type": "chat"})
        with self.assertRaises(RuntimeUsageError):
            await ctx.checkpoint(b"state")
        with self.assertRaises(RuntimeUsageError):
            await ctx.wait(b"state")
        with self.assertRaises(SessionUnavailableError):
            await ctx.session.load()
        with self.assertRaises(RuntimeUsageError):
            async with ctx.agent("helper"):
                pass

    async def test_declared_capabilities_admit_operations(self) -> None:
        ctx = make_context(
            capabilities={"runtime_tools", "custom_events", "checkpoint", "session"},
            session_store=MemorySessionStore(),
            session_id="session-1",
        )

        ctx.register_tool("lookup", lambda arguments: {"ok": True})
        await ctx.emit_custom("intent", {"intent_type": "chat"})
        await ctx.checkpoint({"step": 1})
        await ctx.session.save({"turns": 1})
        self.assertEqual(await ctx.session.load(), {"turns": 1})
        async with ctx.agent("helper") as sub:
            self.assertEqual(sub.name, "helper")

    async def test_waiting_implies_checkpoint_admission(self) -> None:
        ctx = make_context(capabilities={"waiting"})
        self.assertEqual(await ctx.wait({"step": 1}), "waiting")

    async def test_session_store_without_session_capability_is_not_advertised(self) -> None:
        ctx = make_context(
            capabilities={"checkpoint"},
            session_store=MemorySessionStore(),
            session_id="session-1",
        )
        self.assertFalse(ctx.session.available)
        with self.assertRaises(SessionUnavailableError) as raised:
            await ctx.session.load()
        self.assertIn("session", str(raised.exception))

    async def test_direct_custom_emit_is_gated(self) -> None:
        ctx = make_context(capabilities={"checkpoint"})
        with self.assertRaises(RuntimeUsageError):
            await ctx.emit("CUSTOM", {}, name="intent", schema_version="1")

    async def test_capabilities_none_preserves_direct_construction(self) -> None:
        ctx = make_context()
        ctx.register_tool("lookup", lambda arguments: arguments)
        await ctx.emit_custom("intent", {})
        await ctx.checkpoint(b"ok")
        self.assertTrue(ctx.session is not None)


class UnifiedToolRouterTest(unittest.IsolatedAsyncioTestCase):
    async def test_mcp_tool_emits_one_event_pair_via_router(self) -> None:
        ctx = make_context(capabilities={"runtime_tools"})
        client = FakeMcpClient()
        ctx._register_mcp_tool("mcp__math__add", client, "session-1")

        result = await ctx.call_tool("mcp__math__add", {"a": 2, "b": 3}, invocation_id="inv-1")

        self.assertTrue(result.ok)
        self.assertEqual(result.result_json, "5")
        self.assertEqual(client.calls[0][:3], ("session-1", "mcp__math__add", '{"a":2,"b":3}'))
        events = [item.event for item in ctx._channel.sent if item.WhichOneof("payload") == "event"]
        self.assertEqual(
            [event.type for event in events],
            [runtime_pb2.EventType.TOOL_CALL_BEGIN, runtime_pb2.EventType.TOOL_CALL_END],
        )
        self.assertEqual(events[0].data.fields["tool_scope"].string_value, "mcp")
        self.assertEqual(events[1].data.fields["result_json"].string_value, "5")

    async def test_emit_events_false_suppresses_router_pair(self) -> None:
        ctx = make_context()
        ctx._register_mcp_tool("mcp__math__add", FakeMcpClient(), "session-1")
        await ctx.call_tool("mcp__math__add", {}, emit_events=False)
        events = [item.event for item in ctx._channel.sent if item.WhichOneof("payload") == "event"]
        self.assertEqual(events, [])


class ReactSessionCapabilityTest(unittest.IsolatedAsyncioTestCase):
    async def test_explicit_store_cannot_bypass_disabled_session_capability(self) -> None:
        from levier_runtime.llm.base import LLMResponse
        from levier_runtime.react import ReactAgent

        class Provider:
            async def complete(self, messages, tools, model, *, on_delta=None):
                return LLMResponse(content="ok", model="test")

        store = MemorySessionStore()
        await store.save("session-1", b"not-json")
        ctx = make_context(
            capabilities={"checkpoint"},
            session_store=store,
            session_id="session-1",
        )
        ctx.model = ModelConfig(provider="test", model="test")
        agent = ReactAgent(Provider(), session_store=store, human_tools=False)
        status = await agent.run(ctx)

        self.assertEqual(status, "completed")
        # The disabled session capability is authoritative: the injected store
        # is not read or overwritten through a bypass path.
        self.assertEqual(await store.load("session-1"), b"not-json")


if __name__ == "__main__":
    unittest.main()
