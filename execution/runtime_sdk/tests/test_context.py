"""Runtime SDK context operations tests."""

from __future__ import annotations

import json
import unittest

from middleware.runtime.v1 import runtime_pb2

from levier_runtime.context import MAX_CHECKPOINT_BYTES, RunContext, RuntimeUsageError
from levier_runtime.events import EventWriter
from levier_runtime.session import MemorySessionStore, SessionUnavailableError
from levier_runtime.types import (
    Message,
    ModelConfig,
    Timeouts,
    ToolCall,
    ToolCallError,
    ToolResult,
    ToolSpec,
)


class FakeChannel:
    def __init__(self, result: runtime_pb2.ToolCallResult | None = None) -> None:
        self.result = result or runtime_pb2.ToolCallResult(ok=True, result_json="42")
        self.sent: list[runtime_pb2.Envelope] = []
        self.requests: list[tuple[runtime_pb2.ToolCallRequest, dict]] = []

    async def send(self, envelope: runtime_pb2.Envelope) -> None:
        self.sent.append(envelope)

    async def request(self, payload, field, **kwargs):
        self.requests.append((payload, kwargs))
        return runtime_pb2.Envelope(tool_call_result=self.result)


def make_context(
    channel: FakeChannel,
    *,
    session_id: str = "",
    tools: list[ToolSpec] | None = None,
    session_store: object | None = None,
    capabilities: object | None = None,
) -> RunContext:
    return RunContext(
        runtime_name="test1",
        run_id="run-1",
        app_id="app-1",
        input_messages=[Message(role="user", content="hello")],
        params={"k": "v"},
        model=None,
        tools=list(tools or []),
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


class ContextTest(unittest.IsolatedAsyncioTestCase):
    async def test_reply_uses_one_persistent_event(self) -> None:
        channel = FakeChannel()
        ctx = make_context(channel)
        await ctx.reply("hi")
        event = channel.sent[0].event
        self.assertEqual(event.type, runtime_pb2.EventType.MESSAGE_COMPLETED)
        self.assertEqual(event.seq, 1)
        self.assertEqual(event.data.fields["content"].string_value, "hi")
        self.assertTrue(event.data.fields["message_id"].string_value)

    async def test_call_tool_round_trip(self) -> None:
        channel = FakeChannel()
        ctx = make_context(channel)
        result = await ctx.call_tool("add", {"a": 1})
        self.assertTrue(result.ok)
        self.assertEqual(result.result_json, "42")
        request, kwargs = channel.requests[0]
        self.assertEqual(request.tool_name, "add")
        self.assertEqual(json.loads(request.arguments_json), {"a": 1})
        self.assertEqual(kwargs["run_id"], "run-1")
        events = [
            item.event for item in channel.sent
            if item.WhichOneof("payload") == "event"
        ]
        self.assertEqual(
            [event.type for event in events],
            [
                runtime_pb2.EventType.TOOL_CALL_BEGIN,
                runtime_pb2.EventType.TOOL_CALL_END,
            ],
        )
        self.assertEqual(
            events[1].data.fields["result_json"].string_value,
            "42",
        )

    async def test_error_emits_normalized_error_event(self) -> None:
        channel = FakeChannel()
        ctx = make_context(channel)
        await ctx.error("MODEL_TIMEOUT", "model timed out", retryable=True)
        event = channel.sent[0].event
        self.assertEqual(event.type, runtime_pb2.EventType.ERROR)
        self.assertEqual(event.data.fields["code"].string_value, "MODEL_TIMEOUT")
        self.assertTrue(event.data.fields["retryable"].bool_value)

    async def test_error_data_cannot_override_normalized_fields(self) -> None:
        channel = FakeChannel()
        ctx = make_context(channel)
        await ctx.error(
            "REAL_CODE",
            "real message",
            retryable=False,
            data={"code": "FAKE", "message": "fake", "retryable": True, "extra": 1},
        )
        fields = channel.sent[0].event.data.fields
        self.assertEqual(fields["code"].string_value, "REAL_CODE")
        self.assertEqual(fields["message"].string_value, "real message")
        self.assertFalse(fields["retryable"].bool_value)
        self.assertEqual(fields["extra"].number_value, 1)

    async def test_logger_carries_run_context(self) -> None:
        ctx = make_context(FakeChannel())
        self.assertEqual(ctx.logger.extra["run_id"], "run-1")
        self.assertEqual(ctx.logger.extra["app_id"], "app-1")
        self.assertEqual(ctx.logger.extra["runtime_name"], "test1")
        self.assertEqual(ctx.logger.extra["trace_id"], "trace")

    async def test_checkpoint_without_session_is_run_scoped(self) -> None:
        channel = FakeChannel()
        ctx = make_context(channel)
        await ctx.checkpoint(b"state")
        checkpoint = next(
            item for item in channel.sent if item.WhichOneof("payload") == "checkpoint"
        )
        self.assertEqual(checkpoint.checkpoint.session_id, "")
        self.assertEqual(checkpoint.checkpoint.state, b"state")
        self.assertTrue(ctx._checkpoint_saved)

    async def test_wait_without_session_returns_waiting(self) -> None:
        channel = FakeChannel()
        ctx = make_context(channel)
        status = await ctx.wait({"step": 1})
        self.assertEqual(status, "waiting")
        checkpoint = next(
            item for item in channel.sent if item.WhichOneof("payload") == "checkpoint"
        )
        self.assertEqual(checkpoint.checkpoint.session_id, "")

    async def test_checkpoint_emits_checkpoint_and_event(self) -> None:
        channel = FakeChannel()
        ctx = make_context(channel, session_id="session-1")
        await ctx.reply("one")
        await ctx.checkpoint({"step": 1})
        checkpoint = next(
            item for item in channel.sent if item.WhichOneof("payload") == "checkpoint"
        )
        self.assertEqual(checkpoint.checkpoint.session_id, "session-1")
        self.assertEqual(checkpoint.checkpoint.event_seq_watermark, 1)
        saved = [
            item for item in channel.sent
            if item.WhichOneof("payload") == "event"
            and item.event.type == runtime_pb2.EventType.CHECKPOINT_SAVED
        ]
        self.assertEqual(len(saved), 1)

    async def test_runtime_tool_routes_locally_and_skips_bridge(self) -> None:
        channel = FakeChannel()
        ctx = make_context(channel)

        @ctx.tool(
            "lookup_order",
            description="Look up one order.",
            schema={
                "type": "object",
                "properties": {"order_id": {"type": "string"}},
                "required": ["order_id"],
            },
        )
        async def lookup_order(arguments):
            return {"status": "paid", "order_id": arguments["order_id"]}

        self.assertEqual(ctx.tools[-1].name, "lookup_order")
        self.assertEqual(ctx.tools[-1].scope, "runtime")
        result = await ctx.call_tool(
            "lookup_order",
            {"order_id": "o-1"},
            invocation_id="inv-runtime-1",
        )

        self.assertTrue(result.ok)
        self.assertEqual(
            json.loads(result.result_json),
            {"status": "paid", "order_id": "o-1"},
        )
        self.assertEqual(channel.requests, [])
        events = [
            item.event for item in channel.sent
            if item.WhichOneof("payload") == "event"
        ]
        self.assertEqual(
            [event.type for event in events],
            [
                runtime_pb2.EventType.TOOL_CALL_BEGIN,
                runtime_pb2.EventType.TOOL_CALL_END,
            ],
        )
        self.assertEqual(
            events[0].data.fields["invocation_id"].string_value,
            "inv-runtime-1",
        )
        self.assertEqual(
            events[1].data.fields["tool_scope"].string_value,
            "runtime",
        )

    async def test_runtime_tool_supports_sync_handlers(self) -> None:
        channel = FakeChannel()
        ctx = make_context(channel)

        @ctx.tool("double", description="Double a number.")
        def double(arguments):
            return {"value": arguments["value"] * 2}

        result = await ctx.call_tool("double", {"value": 3})
        self.assertTrue(result.ok)
        self.assertEqual(json.loads(result.result_json), {"value": 6})
        self.assertEqual(channel.requests, [])

    async def test_runtime_tool_errors_stay_local(self) -> None:
        channel = FakeChannel()
        ctx = make_context(channel)

        @ctx.tool("explode", description="Fail on purpose.")
        async def explode(_arguments):
            raise RuntimeError("boom")

        result = await ctx.call_tool("explode", {})
        self.assertFalse(result.ok)
        self.assertEqual(result.error_code, "TOOL_EXEC_ERROR")
        self.assertIn("boom", result.error_message)
        self.assertEqual(channel.requests, [])

    async def test_runtime_tool_rejects_bad_arguments(self) -> None:
        ctx = make_context(FakeChannel())
        ctx.register_tool("lookup", lambda arguments: arguments)
        bad_json = await ctx.call_tool("lookup", "{")
        self.assertEqual(bad_json.error_code, "BAD_TOOL_ARGUMENTS")
        non_object = await ctx.call_tool("lookup", "[]")
        self.assertEqual(non_object.error_code, "BAD_TOOL_ARGUMENTS")
        non_finite = await ctx.call_tool("lookup", '{"x": NaN}')
        self.assertEqual(non_finite.error_code, "BAD_TOOL_ARGUMENTS")
        with self.assertRaises(RuntimeUsageError):
            await ctx.call_tool("lookup", {}, timeout_ms=-1)

    async def test_runtime_tool_rejects_control_tool_collision(self) -> None:
        ctx = make_context(
            FakeChannel(),
            tools=[ToolSpec(name="search", description="Control tool", scope="local")],
        )
        with self.assertRaises(RuntimeUsageError):
            ctx.register_tool("search", lambda arguments: arguments)

    async def test_runtime_tool_reaches_toolbox_specs(self) -> None:
        ctx = make_context(FakeChannel())

        async def lookup_order(arguments):
            return {"order_id": arguments["order_id"]}

        ctx.register_tool("lookup_order", lookup_order, description="Look up an order.")
        toolbox = await ctx.toolbox()
        names = [spec.name for spec in toolbox.specs()]
        self.assertIn("lookup_order", names)
        self.assertEqual(toolbox.find("lookup_order").scope, "runtime")
        result = await toolbox.call("lookup_order", {"order_id": "o-1"})
        self.assertTrue(result.ok)
        self.assertIn("o-1", result.result_json)
        await ctx.close_toolbox()

    async def test_wait_saves_checkpoint_and_returns_waiting(self) -> None:
        channel = FakeChannel()
        ctx = make_context(channel, session_id="session-1")
        status = await ctx.wait({"step": 2})
        self.assertEqual(status, "waiting")
        checkpoint = next(
            item for item in channel.sent if item.WhichOneof("payload") == "checkpoint"
        )
        self.assertEqual(checkpoint.checkpoint.state, b'{"step":2}')

    async def test_oversized_checkpoint_is_rejected_locally(self) -> None:
        # The platform rejects it and the run would then fail later with a
        # confusing "waiting requires a saved checkpoint". Fail where it happens.
        channel = FakeChannel()
        ctx = make_context(channel, session_id="session-1")

        with self.assertRaises(RuntimeUsageError) as raised:
            await ctx.checkpoint(b"x" * (MAX_CHECKPOINT_BYTES + 1))

        self.assertIn("over the", str(raised.exception))
        self.assertFalse(ctx._checkpoint_saved)
        sent = [item for item in channel.sent if item.WhichOneof("payload") == "checkpoint"]
        self.assertEqual(sent, [])

    async def test_checkpoint_at_the_limit_is_accepted(self) -> None:
        channel = FakeChannel()
        ctx = make_context(channel, session_id="session-1")

        await ctx.checkpoint(b"x" * MAX_CHECKPOINT_BYTES)

        self.assertTrue(ctx._checkpoint_saved)


if __name__ == "__main__":
    unittest.main()


class ContextHelpersTest(unittest.IsolatedAsyncioTestCase):
    async def test_finish_emits_one_reply_then_custom_events(self) -> None:
        channel = FakeChannel()
        ctx = make_context(channel)
        await ctx.finish("final", events=[("intent", {"intent_type": "chat", "ended": False})])
        events = [
            item.event for item in channel.sent
            if item.WhichOneof("payload") == "event"
        ]
        self.assertEqual(
            [event.type for event in events],
            [
                runtime_pb2.EventType.MESSAGE_COMPLETED,
                runtime_pb2.EventType.CUSTOM,
            ],
        )
        self.assertEqual(events[0].data.fields["content"].string_value, "final")
        self.assertEqual(events[1].name, "intent")
        self.assertEqual(events[1].data.fields["intent_type"].string_value, "chat")

    async def test_finish_rejects_invalid_event_shapes_before_reply(self) -> None:
        channel = FakeChannel()
        ctx = make_context(channel)
        with self.assertRaises(RuntimeUsageError):
            await ctx.finish("final", events=[("intent", "not-a-mapping")])
        self.assertEqual(channel.sent, [])

    async def test_finish_checks_custom_events_capability_before_reply(self) -> None:
        channel = FakeChannel()
        ctx = make_context(channel, capabilities=set())
        with self.assertRaises(RuntimeUsageError):
            await ctx.finish("final", events=[("intent", {})])
        self.assertEqual(channel.sent, [])

    async def test_finish_rejects_empty_name_and_non_json_payload_before_reply(self) -> None:
        channel = FakeChannel()
        ctx = make_context(channel, capabilities=set())
        with self.assertRaises(RuntimeUsageError):
            await ctx.finish("final", events=[("", {})])
        ctx = make_context(channel, capabilities={"custom_events"})
        with self.assertRaises(RuntimeUsageError):
            await ctx.finish("final", events=[("intent", {"bad": object()})])
        self.assertEqual(channel.sent, [])

    async def test_call_json_returns_parsed_result(self) -> None:
        channel = FakeChannel()
        channel.result = runtime_pb2.ToolCallResult(
            ok=True,
            result_json='{"session_id":"","turns":2}',
        )
        ctx = make_context(channel)
        value = await ctx.call_json("get_session_state", {"a": 1})
        self.assertEqual(value, {"session_id": "", "turns": 2})

    async def test_call_json_raises_tool_call_error_with_context(self) -> None:
        channel = FakeChannel()
        channel.result = runtime_pb2.ToolCallResult(
            ok=False,
            error=runtime_pb2.ErrorInfo(code="TOOL_NOT_FOUND", message="unknown tool", retryable=False),
        )
        ctx = make_context(channel)
        with self.assertRaises(ToolCallError) as raised:
            await ctx.call_json("missing_tool", {})
        error = raised.exception
        self.assertEqual(error.tool_name, "missing_tool")
        self.assertEqual(error.error_code, "TOOL_NOT_FOUND")
        self.assertEqual(error.error_message, "unknown tool")
        self.assertEqual(error.result.ok, False)

    async def test_call_json_default_returns_on_failure(self) -> None:
        channel = FakeChannel()
        channel.result = runtime_pb2.ToolCallResult(
            ok=False,
            error=runtime_pb2.ErrorInfo(code="TOOL_NOT_FOUND", message="unknown tool"),
        )
        ctx = make_context(channel)
        self.assertEqual(await ctx.call_json("missing_tool", default={}), {})

    async def test_call_json_rejects_bad_json(self) -> None:
        channel = FakeChannel()
        channel.result = runtime_pb2.ToolCallResult(ok=True, result_json="not-json")
        ctx = make_context(channel)
        with self.assertRaises(ToolCallError) as raised:
            await ctx.call_json("bad_tool", {})
        self.assertEqual(raised.exception.error_code, "BAD_TOOL_RESULT")

    async def test_call_json_rejects_non_finite_json(self) -> None:
        channel = FakeChannel()
        channel.result = runtime_pb2.ToolCallResult(ok=True, result_json="NaN")
        ctx = make_context(channel)
        with self.assertRaises(ToolCallError) as raised:
            await ctx.call_json("bad_tool", {})
        self.assertEqual(raised.exception.error_code, "BAD_TOOL_RESULT")

    async def test_custom_event_validation_uses_runtime_usage_error(self) -> None:
        ctx = make_context(FakeChannel(), capabilities={"custom_events"})
        with self.assertRaises(RuntimeUsageError):
            await ctx.emit_custom("   ", {})
        with self.assertRaises(RuntimeUsageError):
            await ctx.emit("CUSTOM", {}, name="intent", schema_version="")
        with self.assertRaises(RuntimeUsageError):
            await ctx.emit_custom("intent", {"bad": float("nan")})
        with self.assertRaises(RuntimeUsageError):
            await ctx.emit("NOT_A_REAL_EVENT", {})

    async def test_runtime_tools_must_be_registered_before_first_use(self) -> None:
        ctx = make_context(FakeChannel(), capabilities={"runtime_tools"})
        await ctx.invoke_all([], toolbox=[])
        with self.assertRaises(RuntimeUsageError):
            ctx.register_tool("late_tool", lambda arguments: arguments)

    def test_tool_spec_from_proto_preserves_approval(self) -> None:
        manifest = runtime_pb2.ToolManifest(
            name="danger",
            description="Needs a person.",
            input_schema_json='{"type":"object"}',
            scope=runtime_pb2.LOCAL,
            approval=runtime_pb2.TOOL_APPROVAL_HUMAN,
            timeout_ms=1500,
        )
        spec = ToolSpec.from_proto(manifest)
        self.assertEqual(spec.scope, "local")
        self.assertEqual(spec.approval, "human")
        self.assertEqual(spec.timeout_ms, 1500)
        default = ToolSpec.from_proto(runtime_pb2.ToolManifest(name="safe"))
        self.assertEqual(default.approval, "auto")
        self.assertEqual(default.scope, "global")

    async def test_chat_rejects_invalid_roles_and_tool_fields(self) -> None:
        ctx = make_context(FakeChannel())
        ctx.model = ModelConfig(provider="openai", model="gpt", api_key="k", base_url="http://x")
        with self.assertRaises(RuntimeUsageError):
            await ctx.chat([{"role": "developer", "content": "x"}])
        with self.assertRaises(RuntimeUsageError):
            await ctx.chat([{"role": "user", "content": "x", "tool_calls": None}])
        with self.assertRaises(RuntimeUsageError):
            await ctx.chat([{"role": "assistant", "content": "", "tool_calls": [{"call_id": "c", "name": ""}]}])
        with self.assertRaises(RuntimeUsageError):
            await ctx.chat([{"role": "assistant", "content": "", "tool_calls": [{"call_id": "c", "name": "t", "arguments_json": 1}]}])
        with self.assertRaises(RuntimeUsageError):
            await ctx.chat([{"role": "user", "content": "x", "tool_call_id": 1}])

    def test_message_proto_round_trip_preserves_tool_calls(self) -> None:
        message = Message(
            role="assistant",
            content="",
            name="agent",
            tool_call_id="call-1",
            tool_calls=(
                ToolCall(
                    call_id="call-1",
                    name="lookup",
                    arguments_json='{"q":"x"}',
                    invocation_id="inv-1",
                ),
            ),
        )
        proto = message.to_proto()
        self.assertEqual(proto.tool_call_id, "call-1")
        self.assertEqual(proto.tool_calls[0].name, "lookup")
        self.assertEqual(proto.tool_calls[0].arguments_json, '{"q":"x"}')
        self.assertEqual(proto.tool_calls[0].invocation_id, "inv-1")
        back = Message.from_proto(proto)
        self.assertEqual(back, message)

    async def test_tool_result_json_helpers(self) -> None:
        ok = ToolResult(ok=True, result_json='{"a":1}')
        self.assertEqual(ok.json(), {"a": 1})
        self.assertIsNone(ToolResult(ok=True, result_json="").json())
        failed = ToolResult(ok=False, error_code="E", error_message="boom", retryable=True)
        self.assertEqual(failed.json(default="fallback"), "fallback")
        with self.assertRaises(ToolCallError) as raised:
            failed.json()
        self.assertTrue(raised.exception.retryable)
        self.assertEqual(raised.exception.error_code, "E")
        with self.assertRaises(ToolCallError) as bad:
            ToolResult(ok=True, result_json="Infinity").json()
        self.assertEqual(bad.exception.error_code, "BAD_TOOL_RESULT")

    async def test_context_session_round_trip(self) -> None:
        store = MemorySessionStore()
        ctx = make_context(FakeChannel(), session_id="session-1", session_store=store)
        state = await ctx.session.load(default={"messages": []})
        self.assertEqual(state, {"messages": []})
        state["messages"].append({"role": "user", "content": "hi"})
        await ctx.session.save(state)
        reopened = make_context(FakeChannel(), session_id="session-1", session_store=store)
        self.assertEqual(
            await reopened.session.load(),
            {"messages": [{"role": "user", "content": "hi"}]},
        )
        async with reopened.session.edit() as edited:
            edited["turns"] = 1
        self.assertEqual((await reopened.session.load())["turns"], 1)
        await reopened.session.delete()
        self.assertEqual(await reopened.session.load(), {})

    async def test_context_session_requires_session_and_store(self) -> None:
        no_session = make_context(FakeChannel(), session_store=MemorySessionStore())
        self.assertFalse(no_session.session.available)
        with self.assertRaises(SessionUnavailableError) as raised:
            await no_session.session.load()
        self.assertIn("session_id", str(raised.exception))

        no_store = make_context(FakeChannel(), session_id="session-1")
        self.assertFalse(no_store.session.available)
        with self.assertRaises(SessionUnavailableError) as raised:
            await no_store.session.save({"a": 1})
        self.assertIn("runtime.session.store", str(raised.exception))
