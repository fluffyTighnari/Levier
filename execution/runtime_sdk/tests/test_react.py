"""Levier - ReAct runtime tests.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

import asyncio
import json
import unittest

from middleware.runtime.v1 import runtime_pb2

from levier_runtime.channel.envelope import new_envelope, response_envelope
from levier_runtime.context import RunContext
from levier_runtime.llm.base import LLMResponse, Message, ModelConfig, ToolCall, ToolSpec
from levier_runtime.manager import ManagerConfig, RunManager
from levier_runtime.human import register_ask_human
from levier_runtime.react import ReactAgent
from levier_runtime.react.checkpoint import CheckpointState, capture
from levier_runtime.tools.base import ToolResult
from levier_runtime.types import Timeouts


class FakeSender:
    def __init__(self) -> None:
        self.sent: list[runtime_pb2.Envelope] = []

    async def send(self, envelope: runtime_pb2.Envelope) -> None:
        self.sent.append(envelope)

    async def send_response(self, request: runtime_pb2.Envelope, payload, field: str) -> None:
        self.sent.append(response_envelope(request, payload, field))


class ScriptedProvider:
    def __init__(self, responses: list[LLMResponse | Exception]) -> None:
        self.responses = list(responses)
        self.calls: list[tuple[list[Message], list[ToolSpec]]] = []

    async def complete(self, messages, tools, model, *, on_delta=None) -> LLMResponse:
        self.calls.append((list(messages), list(tools)))
        self.model = model
        response = self.responses.pop(0)
        if isinstance(response, Exception):
            raise response
        return response


class BlockingProvider:
    def __init__(self) -> None:
        self.started = asyncio.Event()

    async def complete(self, messages, tools, model, *, on_delta=None) -> LLMResponse:
        self.started.set()
        await asyncio.Event().wait()
        return LLMResponse(content="never")


class SlowProvider:
    async def complete(self, messages, tools, model, *, on_delta=None) -> LLMResponse:
        await asyncio.sleep(1)
        return LLMResponse(content="late")


class StreamingProvider:
    async def complete(self, messages, tools, model, *, on_delta=None) -> LLMResponse:
        for text in ("Hel", "lo"):
            if on_delta is not None:
                await on_delta(text)
        return LLMResponse(
            content="Hello",
            usage={"input_tokens": 4, "output_tokens": 2},
            model=model.model,
        )


class FakeTools:
    def __init__(self, result: ToolResult) -> None:
        self.result = result
        self.calls: list[ToolCall] = []

    async def __call__(self, ctx, call: ToolCall, timeout_ms: int) -> ToolResult:
        self.calls.append(call)
        return self.result


def assign_envelope(
    *,
    params: dict[str, object] | None = None,
    tools: list[str] | None = None,
) -> runtime_pb2.Envelope:
    assign = runtime_pb2.TaskAssign(
        run_id="run-react",
        app_id="app-1",
        input=[
            runtime_pb2.ChatMessage(role="system", content="be brief"),
            runtime_pb2.ChatMessage(role="user", content="hello"),
        ],
        model=runtime_pb2.ModelProfile(
            provider="anthropic",
            model="claude-test",
            api_key="test-key",
        ),
        tools=[
            runtime_pb2.ToolManifest(
                name=name,
                description=f"{name} tool",
                input_schema_json='{"type":"object"}',
            )
            for name in (tools or [])
        ],
    )
    if params:
        assign.params.update(params)
    return new_envelope(assign, "task_assign", run_id="run-react", attempt=1, lease_epoch=1)


def payload_type(envelope: runtime_pb2.Envelope) -> str:
    return envelope.WhichOneof("payload")


class _RecordingEvents:
    """Minimal EventWriter stand-in for direct RunContext tests."""

    def __init__(self) -> None:
        self.seq = 0
        self.emitted: list[tuple[str, dict[str, object]]] = []
        self.checkpoint_data: bytes | None = None

    async def emit(self, event_type, data, **kwargs) -> None:
        self.seq += 1
        self.emitted.append((event_type, dict(data)))

    async def emit_checkpoint(self, session_id: str, data: bytes, **kwargs) -> int:
        self.seq += 1
        self.checkpoint_data = bytes(data)
        return self.seq

    @property
    def errors(self) -> list[tuple[str, str]]:
        return [
            (str(data.get("code", "")), str(data.get("message", "")))
            for event_type, data in self.emitted
            if event_type == "ERROR"
        ]


def _ctx(
    *,
    resume_from: bytes | None = None,
    resume_value: object = None,
    run_id: str = "run-react",
    session_id: str | None = "session-1",
) -> RunContext:
    ctx = RunContext(
        runtime_name="react1",
        run_id=run_id,
        app_id="app-1",
        input_messages=[Message(role="user", content="hello")],
        params={},
        model=ModelConfig(provider="anthropic", model="claude-test", api_key="k"),
        tools=[],
        mcp_bindings=[],
        timeouts=Timeouts(run_ms=1000, tool_ms=500),
        session_id=session_id,
        resume_from=resume_from,
        trace_id="trace-1",
        channel=object(),
        events=_RecordingEvents(),
        attempt=1,
        lease_epoch=1,
        resume_value=resume_value,
        resume_value_set=resume_value is not None,
    )
    # Test-only handle on the writer so assertions can read what was emitted.
    ctx.events = ctx._events
    return ctx


class ReactAgentTest(unittest.IsolatedAsyncioTestCase):
    async def asyncTearDown(self) -> None:
        if hasattr(self, "manager"):
            await self.manager.close()

    async def wait_until(self, predicate, timeout: float = 1.0) -> None:
        async def inner() -> None:
            while not predicate():
                await asyncio.sleep(0.005)

        await asyncio.wait_for(inner(), timeout)

    async def start(self, provider, tools=None, **kwargs) -> FakeSender:
        sender = FakeSender()
        runner = ReactAgent(provider, tools)
        self.manager = RunManager(
            sender,
            ManagerConfig(runtime_name="react1"),
            runner,
        )
        await self.manager.handle(assign_envelope(**kwargs))
        await self.wait_until(lambda: self.manager.running_count() == 0)
        return sender

    def events(self, sender: FakeSender) -> list[runtime_pb2.Envelope]:
        return [env for env in sender.sent if payload_type(env) == "event"]

    async def test_react_completes_without_tools(self) -> None:
        provider = ScriptedProvider([
            LLMResponse(
                content="hi there",
                usage={"input_tokens": 3, "output_tokens": 2},
                model="fake-1",
            ),
        ])
        sender = await self.start(provider)

        events = self.events(sender)
        self.assertEqual(
            [event.event.type for event in events],
            [
                runtime_pb2.EventType.RUN_STATUS,
                runtime_pb2.EventType.USAGE,
                runtime_pb2.EventType.MESSAGE_COMPLETED,
                runtime_pb2.EventType.RUN_STATUS,
            ],
        )
        self.assertEqual([event.event.seq for event in events], [1, 2, 3, 4])
        message = events[2].event.data
        self.assertEqual(message.fields["content"].string_value, "hi there")
        self.assertEqual(message.fields["role"].string_value, "assistant")
        self.assertEqual(message.fields["step"].number_value, 1)
        self.assertEqual(events[-1].event.data.fields["status"].string_value, "completed")
        self.assertEqual(len(provider.calls), 1)

    async def test_react_executes_tool_and_continues(self) -> None:
        provider = ScriptedProvider([
            LLMResponse(
                tool_calls=[
                    ToolCall(call_id="call-1", name="add", arguments_json='{"a":1,"b":2}'),
                ],
            ),
            LLMResponse(content="the answer is 3"),
        ])
        tools = FakeTools(ToolResult(ok=True, result_json="3"))
        sender = await self.start(provider, tools)

        events = self.events(sender)
        self.assertEqual(
            [event.event.type for event in events],
            [
                runtime_pb2.EventType.RUN_STATUS,
                runtime_pb2.EventType.MESSAGE_COMPLETED,
                runtime_pb2.EventType.TOOL_CALL_BEGIN,
                runtime_pb2.EventType.TOOL_CALL_END,
                runtime_pb2.EventType.MESSAGE_COMPLETED,
                runtime_pb2.EventType.RUN_STATUS,
            ],
        )
        begin = events[2].event.data
        end = events[3].event.data
        self.assertEqual(begin.fields["tool_name"].string_value, "add")
        self.assertTrue(begin.fields["invocation_id"].string_value)
        self.assertTrue(end.fields["ok"].bool_value)
        self.assertEqual(end.fields["result_json"].string_value, "3")
        self.assertEqual(events[-1].event.data.fields["status"].string_value, "completed")

        self.assertEqual(len(provider.calls), 2)
        second_messages = provider.calls[1][0]
        tool_message = next(message for message in second_messages if message.role == "tool")
        self.assertEqual(tool_message.tool_call_id, "call-1")
        self.assertEqual(tool_message.name, "add")
        self.assertEqual(tool_message.content, "3")
        self.assertEqual(tools.calls[0].invocation_id, begin.fields["invocation_id"].string_value)

    async def test_react_tool_error_is_fed_back(self) -> None:
        provider = ScriptedProvider([
            LLMResponse(tool_calls=[ToolCall(call_id="call-1", name="add")]),
            LLMResponse(content="recovered"),
        ])
        tools = FakeTools(
            ToolResult(
                ok=False,
                error_code="TOOL_TIMEOUT",
                error_message="too slow",
                retryable=True,
            )
        )
        sender = await self.start(provider, tools)

        events = self.events(sender)
        end = next(
            event for event in events
            if event.event.type == runtime_pb2.EventType.TOOL_CALL_END
        )
        self.assertFalse(end.event.data.fields["ok"].bool_value)
        self.assertEqual(end.event.data.fields["error_code"].string_value, "TOOL_TIMEOUT")
        self.assertTrue(end.event.data.fields["retryable"].bool_value)

        tool_message = next(
            message for message in provider.calls[1][0] if message.role == "tool"
        )
        error = json.loads(tool_message.content)
        self.assertEqual(error["code"], "TOOL_TIMEOUT")
        self.assertEqual(events[-1].event.data.fields["status"].string_value, "completed")

    async def test_react_uses_runtime_local_tools(self) -> None:
        provider = ScriptedProvider([
            LLMResponse(
                tool_calls=[
                    ToolCall(
                        call_id="call-runtime",
                        name="runtime_add",
                        arguments_json='{"a":2,"b":3}',
                    ),
                ],
            ),
            LLMResponse(content="5"),
        ])
        sender = FakeSender()

        async def runner(ctx):
            @ctx.tool(
                "runtime_add",
                description="Add two numbers in the runtime.",
                schema={"type": "object"},
            )
            async def runtime_add(arguments):
                return {"sum": arguments["a"] + arguments["b"]}

            return await ReactAgent(provider).run(ctx)

        self.manager = RunManager(
            sender,
            ManagerConfig(runtime_name="react1"),
            runner,
        )
        await self.manager.handle(assign_envelope())
        await self.wait_until(lambda: self.manager.running_count() == 0)

        offered = [tool.name for tool in provider.calls[0][1]]
        self.assertIn("runtime_add", offered)
        events = self.events(sender)
        begin = next(
            event for event in events
            if event.event.type == runtime_pb2.EventType.TOOL_CALL_BEGIN
        )
        end = next(
            event for event in events
            if event.event.type == runtime_pb2.EventType.TOOL_CALL_END
        )
        self.assertEqual(begin.event.data.fields["tool_name"].string_value, "runtime_add")
        self.assertEqual(begin.event.data.fields["tool_scope"].string_value, "runtime")
        self.assertEqual(
            [event.event.type for event in events].count(
                runtime_pb2.EventType.TOOL_CALL_BEGIN
            ),
            1,
        )
        self.assertEqual(
            [event.event.type for event in events].count(
                runtime_pb2.EventType.TOOL_CALL_END
            ),
            1,
        )
        self.assertEqual(end.event.data.fields["tool_scope"].string_value, "runtime")
        self.assertEqual(end.event.data.fields["result_json"].string_value, '{"sum":5}')
        tool_message = next(
            message for message in provider.calls[1][0] if message.role == "tool"
        )
        self.assertEqual(tool_message.content, '{"sum":5}')

    async def test_react_max_steps(self) -> None:
        provider = ScriptedProvider([
            LLMResponse(tool_calls=[ToolCall(call_id=f"call-{n}", name="loop")])
            for n in range(2)
        ])
        tools = FakeTools(ToolResult(ok=True, result_json="ok"))
        sender = await self.start(
            provider,
            tools,
            params={"max_steps": 2},
        )

        events = self.events(sender)
        types = [event.event.type for event in events]
        self.assertEqual(types.count(runtime_pb2.EventType.TOOL_CALL_BEGIN), 2)
        error = next(event for event in events if event.event.type == runtime_pb2.EventType.ERROR)
        self.assertEqual(error.event.data.fields["code"].string_value, "MAX_STEPS_EXCEEDED")
        self.assertEqual(events[-1].event.data.fields["status"].string_value, "failed")
        self.assertEqual(len(provider.calls), 2)

    async def test_react_step_timeout(self) -> None:
        sender = await self.start(
            SlowProvider(),
            params={"step_timeout_ms": 10},
        )

        events = self.events(sender)
        error = next(event for event in events if event.event.type == runtime_pb2.EventType.ERROR)
        self.assertEqual(error.event.data.fields["code"].string_value, "STEP_TIMEOUT")
        self.assertEqual(events[-1].event.data.fields["status"].string_value, "failed")

    async def test_react_provider_error(self) -> None:
        sender = await self.start(ScriptedProvider([RuntimeError("boom")]))

        events = self.events(sender)
        error = next(event for event in events if event.event.type == runtime_pb2.EventType.ERROR)
        self.assertEqual(error.event.data.fields["code"].string_value, "LLM_ERROR")
        self.assertEqual(error.event.data.fields["message"].string_value, "boom")
        self.assertEqual(events[-1].event.data.fields["status"].string_value, "failed")

    async def test_react_streams_delta_events(self) -> None:
        sender = await self.start(StreamingProvider())

        events = self.events(sender)
        deltas = [
            event for event in events
            if event.event.type == runtime_pb2.EventType.MESSAGE_DELTA
        ]
        self.assertEqual(
            [event.event.data.fields["delta"].string_value for event in deltas],
            # Two provider chunks, coalesced into one message: the whole point of
            # batching is that a UI gets a few messages instead of one per chunk.
            ["Hello"],
        )
        self.assertTrue(all(event.event.ephemeral for event in deltas))
        self.assertTrue(all(event.event.seq == 0 for event in deltas))
        self.assertTrue(all(event.event.source == "daemon" for event in deltas))
        message = next(
            event for event in events
            if event.event.type == runtime_pb2.EventType.MESSAGE_COMPLETED
        )
        self.assertEqual(message.event.data.fields["content"].string_value, "Hello")
        self.assertEqual(
            message.event.data.fields["message_id"].string_value,
            deltas[0].event.data.fields["message_id"].string_value,
        )
        persistent = [event.event.seq for event in events if not event.event.ephemeral]
        self.assertEqual(persistent, [1, 2, 3, 4])

    async def test_react_passes_model_config(self) -> None:
        provider = ScriptedProvider([LLMResponse(content="ok")])
        await self.start(provider)
        self.assertEqual(
            provider.model,
            ModelConfig(
                provider="anthropic",
                model="claude-test",
                api_key="test-key",
            ),
        )

    async def test_ask_human_pauses_and_resumes_with_the_answer(self) -> None:
        # First attempt: the model asks a question instead of answering.
        provider = ScriptedProvider([
            LLMResponse(tool_calls=[
                ToolCall(
                    call_id="c1",
                    name="ask_human",
                    arguments_json='{"question":"delete the records?"}',
                ),
            ]),
        ])
        runner = ReactAgent(provider)
        ctx = _ctx(session_id=None)
        register_ask_human(ctx)

        status = await runner.run(ctx)

        self.assertEqual(status, "waiting")
        self.assertIsNotNone(ctx.events.checkpoint_data)
        state = CheckpointState.decode(ctx.events.checkpoint_data)
        self.assertEqual(state.pending_call["call_id"], "c1")
        self.assertEqual(state.pending_call["name"], "ask_human")

        # Second attempt: the answer completes the pending call.
        resumed_provider = ScriptedProvider([LLMResponse(content="noted")])
        resumed = ReactAgent(resumed_provider)
        next_ctx = _ctx(
            session_id=None,
            resume_from=ctx.events.checkpoint_data,
            resume_value="no, keep them",
        )
        status = await resumed.run(next_ctx)

        self.assertEqual(status, "completed")
        sent, _tools = resumed_provider.calls[0]
        answer = sent[-1]
        self.assertEqual(answer.role, "tool")
        self.assertEqual(answer.tool_call_id, "c1")
        self.assertIn("no, keep them", answer.content)
        # The tool-start from the paused attempt is closed, not left hanging.
        closed = [
            data
            for event_type, data in next_ctx.events.emitted
            if event_type == "TOOL_CALL_END"
        ]
        self.assertEqual(len(closed), 1)
        self.assertTrue(closed[0]["ok"])
        self.assertEqual(closed[0]["tool_name"], "ask_human")

    async def test_resume_without_an_answer_fails_loudly(self) -> None:
        provider = ScriptedProvider([
            LLMResponse(tool_calls=[
                ToolCall(call_id="c1", name="ask_human", arguments_json="{}"),
            ]),
        ])
        ctx = _ctx(session_id=None)
        register_ask_human(ctx)
        await ReactAgent(provider).run(ctx)

        resumed = _ctx(session_id=None, resume_from=ctx.events.checkpoint_data)
        status = await ReactAgent(ScriptedProvider([])).run(resumed)

        self.assertEqual(status, "failed")
        self.assertEqual(resumed.events.errors[0][0], "RESUME_VALUE_REQUIRED")
    async def test_permission_resume_runs_the_call_once(self) -> None:
        """A permission reply is a decision, so the call runs after it.

        Treating it like an answer would feed the model a fake tool result and
        the tool would never run.
        """
        history = capture(
            session_id="",
            run_id="run-react",
            attempt=1,
            runtime_name="react1",
            step=1,
            messages=[
                Message(
                    role="assistant",
                    content="",
                    tool_calls=(
                        ToolCall(
                            call_id="c1",
                            name="danger",
                            arguments_json="{}",
                            invocation_id="inv-1",
                        ),
                    ),
                ),
            ],
            last_event_seq=1,
            pending_call={
                "call_id": "c1",
                "name": "danger",
                "arguments_json": "{}",
                "step": 1,
                "invocation_id": "inv-1",
                "kind": "permission",
            },
        )
        provider = ScriptedProvider([LLMResponse(content="done")])
        calls: list[dict[str, Any]] = []

        runner = ReactAgent(provider)
        ctx = _ctx(session_id=None, resume_from=history.encode(), resume_value={"approve": True})

        async def fake_call_tool(name, arguments, **kwargs):
            calls.append({"name": name, **kwargs})
            return ToolResult(ok=True, result_json='{"ran":true}')

        ctx.call_tool = fake_call_tool  # type: ignore[method-assign]

        status = await runner.run(ctx)

        self.assertEqual(status, "completed")
        # The call is re-issued with the same invocation id, which is how the
        # platform knows this is the approved call and not a new one.
        self.assertEqual(calls[0]["name"], "danger")
        self.assertEqual(calls[0]["invocation_id"], "inv-1")
        sent, _tools = provider.calls[0]
        self.assertEqual(sent[-1].role, "tool")
        self.assertIn("ran", sent[-1].content)

    async def test_session_turn_continues_from_the_runtime_store(self) -> None:
        """A later run continues the conversation without a platform checkpoint.

        This is the real requirement: the platform only says which session it
        is; the history lives on the runtime.
        """
        from levier_runtime.session import MemorySessionStore

        store = MemorySessionStore()
        first = _ctx(session_id="session-1")
        first.input = [Message(role="user", content="remember 42")]
        await ReactAgent(ScriptedProvider([LLMResponse(content="OK")]), session_store=store).run(first)

        provider = ScriptedProvider([LLMResponse(content="42")])
        second = _ctx(session_id="session-1")
        second.run_id = "run-2"
        second.input = [Message(role="user", content="what number?")]

        status = await ReactAgent(provider, session_store=store).run(second)

        self.assertEqual(status, "completed")
        sent, _tools = provider.calls[0]
        contents = [(message.role, message.content) for message in sent]
        self.assertIn(("user", "remember 42"), contents)
        self.assertIn(("assistant", "OK"), contents)
        self.assertEqual(contents[-1], ("user", "what number?"))

    async def test_unreadable_session_state_fails_the_run(self) -> None:
        from levier_runtime.session import MemorySessionStore

        store = MemorySessionStore()
        await store.save("session-1", b"not json")
        ctx = _ctx(session_id="session-1")

        status = await ReactAgent(ScriptedProvider([]), session_store=store).run(ctx)

        self.assertEqual(status, "failed")
        self.assertEqual(ctx.events.errors[0][0], "INVALID_SESSION_STATE")

    async def test_session_run_keeps_the_conversation_out_of_the_checkpoint(self) -> None:
        """The checkpoint stays small however long the chat gets.

        It carries where the attempt stopped; the conversation is in the store.
        """
        from levier_runtime.session import MemorySessionStore

        store = MemorySessionStore()
        ctx = _ctx(session_id="session-1")
        await ReactAgent(ScriptedProvider([LLMResponse(content="OK")]), session_store=store).run(ctx)

        state = CheckpointState.decode(ctx.events.checkpoint_data)
        self.assertEqual(state.messages, [])
        self.assertEqual(state.step, 1)

        stored = CheckpointState.decode(await store.load("session-1"))
        self.assertIn(("user", "hello"), [(m.role, m.content) for m in stored.messages])

    async def test_session_retry_resumes_from_the_store(self) -> None:
        """A retry of a session run continues at the saved step without re-adding input."""
        from levier_runtime.session import MemorySessionStore

        store = MemorySessionStore()
        history = capture(
            session_id="session-1",
            run_id="run-react",
            attempt=1,
            runtime_name="react1",
            step=1,
            messages=[
                Message(role="user", content="hello"),
                Message(role="assistant", content="working"),
            ],
            last_event_seq=2,
        )
        await store.save("session-1", history.encode())

        provider = ScriptedProvider([LLMResponse(content="done")])
        ctx = _ctx(session_id="session-1", resume_from=history.encode())
        status = await ReactAgent(provider, session_store=store).run(ctx)

        self.assertEqual(status, "completed")
        sent, _tools = provider.calls[0]
        contents = [(message.role, message.content) for message in sent]
        # The store already contains this run's input, so it appears once.
        self.assertEqual(contents.count(("user", "hello")), 1)
        self.assertEqual(contents[-1], ("assistant", "working"))

    async def test_react_cancel_interrupts(self) -> None:
        provider = BlockingProvider()
        sender = FakeSender()
        runner = ReactAgent(provider)
        self.manager = RunManager(
            sender,
            ManagerConfig(runtime_name="react1"),
            runner,
        )
        await self.manager.handle(assign_envelope())
        await asyncio.wait_for(provider.started.wait(), 1)
        cancel = new_envelope(
            runtime_pb2.Cancel(reason="user"),
            "cancel",
            run_id="run-react",
            attempt=1,
            lease_epoch=1,
        )
        await self.manager.handle(cancel)
        await self.wait_until(lambda: self.manager.running_count() == 0)

        events = self.events(sender)
        self.assertEqual(events[-1].event.data.fields["status"].string_value, "cancelled")

    async def test_session_resume_appends_the_new_run_input(self) -> None:
        """A new run in a session continues the conversation.

        Replacing the history instead of appending would silently drop the new
        question, which is what a session-scoped checkpoint used to do.
        """
        history = capture(
            session_id="session-1",
            run_id="run-earlier",
            attempt=1,
            runtime_name="react1",
            step=2,
            messages=[
                Message(role="user", content="remember 42"),
                Message(role="assistant", content="OK"),
            ],
            last_event_seq=3,
        )
        provider = ScriptedProvider([LLMResponse(content="42")])
        runner = ReactAgent(provider)

        await runner.run(_ctx(resume_from=history.encode(), run_id="run-react"))

        sent, _tools = provider.calls[0]
        contents = [(message.role, message.content) for message in sent]
        self.assertIn(("user", "remember 42"), contents)
        self.assertIn(("assistant", "OK"), contents)
        self.assertIn(("user", "hello"), contents)
        self.assertEqual(
            contents[-1],
            ("user", "hello"),
            "the new run's input must come last",
        )

    async def test_retry_replays_history_without_duplicating_input(self) -> None:
        history = capture(
            session_id="session-1",
            run_id="run-react",
            attempt=1,
            runtime_name="react1",
            step=1,
            messages=[
                Message(role="system", content="be brief"),
                Message(role="user", content="hello"),
            ],
            last_event_seq=2,
        )
        provider = ScriptedProvider([LLMResponse(content="hi")])
        runner = ReactAgent(provider)

        await runner.run(_ctx(resume_from=history.encode(), run_id="run-react"))

        sent, _tools = provider.calls[0]
        contents = [(message.role, message.content) for message in sent]
        self.assertEqual(contents.count(("user", "hello")), 1)


class ReactSandboxCapabilityTest(unittest.TestCase):
    def test_sandbox_capability_is_additive(self) -> None:
        agent = ReactAgent(ScriptedProvider([]), sandbox=True)
        labels = agent.capabilities().as_labels()
        self.assertEqual(labels.get("sandbox"), "true")
        self.assertEqual(labels.get("checkpoint"), "true")
        self.assertEqual(labels.get("waiting"), "true")

    def test_sandbox_capability_off_by_default(self) -> None:
        agent = ReactAgent(ScriptedProvider([]))
        self.assertNotIn("sandbox", agent.capabilities().as_labels())
