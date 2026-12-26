"""Offline helpers for testing a Runtime without a control plane.

These helpers exercise the same ``RunContext`` operations, ``EventWriter``, and
``SessionStore`` used in production, but replace the gRPC channel and model
provider with in-process fakes. They are opt-in test utilities: importing the
runtime SDK does not import this module.
"""

from __future__ import annotations

import inspect
import json
from dataclasses import dataclass, field
from typing import Any, AsyncIterator, Callable, Mapping, Sequence

from middleware.runtime.v1 import runtime_pb2

from .context import RunContext, RuntimeUsageError
from .events import EventWriter
from .llm.base import LLMResponse
from .session import MemorySessionStore, SessionStore
from .types import Message, ModelConfig, Timeouts, ToolCall, ToolResult, ToolSpec

_UNSET = object()


class FakeTool:
    """A scripted App/global tool for :class:`RuntimeHarness`."""

    def __init__(
        self,
        result: Any = None,
        *,
        description: str = "",
        schema: Mapping[str, Any] | None = None,
        timeout_ms: int = 1000,
        error_code: str = "",
        error_message: str = "",
        retryable: bool = False,
        handler: Callable[[dict[str, Any]], Any] | None = None,
    ) -> None:
        self.result = result
        self.description = description
        self.schema = schema or {"type": "object"}
        self.timeout_ms = timeout_ms
        self.error_code = error_code
        self.error_message = error_message
        self.retryable = retryable
        self.handler = handler

    async def call(self, arguments: dict[str, Any]) -> ToolResult:
        if self.error_code:
            return ToolResult(
                ok=False,
                error_code=self.error_code,
                error_message=self.error_message or self.error_code,
                retryable=self.retryable,
            )
        value = self.result
        if self.handler is not None:
            value = self.handler(arguments)
            if inspect.isawaitable(value):
                value = await value
        if isinstance(value, ToolResult):
            return value
        return ToolResult(
            ok=True,
            result_json=json.dumps(
                value,
                ensure_ascii=False,
                separators=(",", ":"),
                allow_nan=False,
            ),
        )


class ScriptedModel:
    """A provider returning predefined responses in order.

    Each item may be a string, an ``LLMResponse``, a callable receiving
    ``(messages, tools)``, or an exception to raise. It implements both the
    provider ``complete(...)`` used by ``ReactAgent`` and the harness
    ``chat(...)`` hook used by ``RunContext.chat``.
    """

    def __init__(self, responses: Sequence[Any] | AsyncIterator[Any]) -> None:
        if isinstance(responses, (str, bytes)):
            responses = [responses]
        self.responses = list(responses)
        self.calls: list[dict[str, Any]] = []

    async def _next(self, messages: Any, tools: Any, *, on_delta: Any = None) -> LLMResponse:
        self.calls.append({
            "messages": list(messages) if messages is not None else [],
            "tools": list(tools) if tools is not None else [],
        })
        if not self.responses:
            raise RuntimeError("ScriptedModel has no scripted response left")
        item = self.responses.pop(0)
        if isinstance(item, BaseException):
            raise item
        if callable(item):
            item = item(messages, tools)
            if inspect.isawaitable(item):
                item = await item
        if isinstance(item, str):
            response = LLMResponse(content=item, model="scripted")
        elif isinstance(item, LLMResponse):
            response = item
        else:
            raise TypeError(f"unsupported scripted model response: {item!r}")
        if on_delta is not None and response.content:
            await on_delta(response.content)
        return response

    async def complete(self, messages, tools, model, *, on_delta=None) -> LLMResponse:
        return await self._next(messages, tools, on_delta=on_delta)

    async def chat(self, messages=None, *, tools=None, on_delta=None) -> LLMResponse:
        return await self._next(messages, tools, on_delta=on_delta)


@dataclass
class HarnessResult:
    """Structured outcome of one :class:`RuntimeHarness` run."""

    status: str
    events: list[dict[str, Any]] = field(default_factory=list)
    messages_completed: list[dict[str, Any]] = field(default_factory=list)
    custom_events: list[dict[str, Any]] = field(default_factory=list)
    tool_calls: list[str] = field(default_factory=list)
    tool_results: list[dict[str, Any]] = field(default_factory=list)
    model_calls: list[dict[str, Any]] = field(default_factory=list)
    session_state: dict[str, Any] | None = None
    error: str | None = None

    @property
    def replies(self) -> list[str]:
        return [
            str(item.get("content") or "")
            for item in self.messages_completed
        ]


class _HarnessChannel:
    def __init__(self, tools: Mapping[str, FakeTool], result: HarnessResult) -> None:
        self.tools = tools
        self.result = result
        self.envelopes: list[runtime_pb2.Envelope] = []

    async def send(self, envelope: runtime_pb2.Envelope) -> None:
        self.envelopes.append(envelope)

    async def request(self, payload: Any, field: str, **kwargs: Any) -> runtime_pb2.Envelope:
        if not isinstance(payload, runtime_pb2.ToolCallRequest):
            raise RuntimeError(f"unexpected channel request field {field!r}")
        tool = self.tools.get(payload.tool_name)
        self.result.tool_calls.append(payload.tool_name)
        try:
            arguments = json.loads(payload.arguments_json or "{}")
        except json.JSONDecodeError:
            arguments = {}
        if tool is None:
            tool_result = ToolResult(
                ok=False,
                error_code="TOOL_NOT_FOUND",
                error_message=f"unknown tool {payload.tool_name!r}",
            )
        else:
            tool_result = await tool.call(arguments if isinstance(arguments, dict) else {})
        self.result.tool_results.append({
            "tool_name": payload.tool_name,
            "ok": tool_result.ok,
            "result_json": tool_result.result_json,
            "error_code": tool_result.error_code,
            "error_message": tool_result.error_message,
        })
        proto = runtime_pb2.ToolCallResult(
            ok=tool_result.ok,
            result_json=tool_result.result_json,
            error=runtime_pb2.ErrorInfo(
                code=tool_result.error_code,
                message=tool_result.error_message,
                retryable=tool_result.retryable,
            ) if not tool_result.ok else None,
        )
        return runtime_pb2.Envelope(tool_call_result=proto)


class RuntimeHarness:
    """Run one ``run(ctx)`` offline with fake tools, session store, and model."""

    def __init__(
        self,
        run: Callable[[RunContext], Any],
        *,
        tools: Mapping[str, FakeTool] | None = None,
        model: ScriptedModel | Any | None = None,
        session: SessionStore | None | object = _UNSET,
        runtime_name: str = "harness",
        app_id: str = "app-harness",
    ) -> None:
        self._run = run
        self.tools = dict(tools or {})
        self.model = model
        if session is _UNSET:
            session = MemorySessionStore()
        self.session = session if isinstance(session, SessionStore) else session
        self.runtime_name = runtime_name
        self.app_id = app_id
        self._calls = 0

    def _normalize_input(self, value: Any) -> list[Message]:
        if value is None:
            return []
        if isinstance(value, str):
            return [Message(role="user", content=value)]
        if isinstance(value, Message):
            return [value]
        result: list[Message] = []
        for item in value:
            if isinstance(item, Message):
                result.append(item)
            elif isinstance(item, Mapping):
                role_value = item.get("role", "user")
                if role_value is None:
                    role_value = "user"
                if not isinstance(role_value, str) or role_value not in {
                    "system", "user", "assistant", "tool"
                }:
                    raise RuntimeUsageError(
                        "message role must be system, user, assistant, or tool"
                    )
                content_value = item.get("content", "")
                if content_value is None:
                    content_value = ""
                if not isinstance(content_value, str):
                    raise RuntimeUsageError("message content must be a string")
                name_value = item.get("name", "")
                if name_value is None:
                    name_value = ""
                if not isinstance(name_value, str):
                    raise RuntimeUsageError("message name must be a string")
                tool_call_id_value = item.get("tool_call_id", "")
                if tool_call_id_value is None:
                    tool_call_id_value = ""
                if not isinstance(tool_call_id_value, str):
                    raise RuntimeUsageError("message tool_call_id must be a string")
                raw_calls = item.get("tool_calls", [])
                if "tool_calls" in item and raw_calls is None:
                    raise RuntimeUsageError("message tool_calls must be a list")
                if not isinstance(raw_calls, (list, tuple)):
                    raise RuntimeUsageError("message tool_calls must be a list")
                calls = []
                for call in raw_calls:
                    if not isinstance(call, Mapping):
                        raise RuntimeUsageError("each tool call must be a mapping")
                    call_id = call.get("call_id")
                    call_name = call.get("name")
                    if (
                        not isinstance(call_id, str)
                        or not isinstance(call_name, str)
                        or not call_name
                    ):
                        raise RuntimeUsageError(
                            "tool call requires string call_id and non-empty name"
                        )
                    arguments_json = call.get("arguments_json", "")
                    if arguments_json is None:
                        arguments_json = ""
                    if not isinstance(arguments_json, str):
                        raise RuntimeUsageError("tool call arguments_json must be a string")
                    invocation_id = call.get("invocation_id", "")
                    if invocation_id is None:
                        invocation_id = ""
                    if not isinstance(invocation_id, str):
                        raise RuntimeUsageError("tool call invocation_id must be a string")
                    calls.append(
                        ToolCall(
                            call_id=call_id,
                            name=call_name,
                            arguments_json=arguments_json,
                            invocation_id=invocation_id,
                        )
                    )
                result.append(Message(
                    role=role_value,
                    content=content_value,
                    name=name_value,
                    tool_call_id=tool_call_id_value,
                    tool_calls=tuple(calls),
                ))
            else:
                result.append(Message(role="user", content=str(item)))
        return result

    async def run_once(
        self,
        input: Any = None,
        session_id: str = "",
        params: Mapping[str, Any] | None = None,
        tools: Mapping[str, FakeTool] | None = None,
    ) -> HarnessResult:
        self._calls += 1
        run_id = f"harness-run-{self._calls}"
        active_tools = {**self.tools, **dict(tools or {})}
        result = HarnessResult(status="failed")
        channel = _HarnessChannel(active_tools, result)
        events = EventWriter(channel, run_id, 1, 1)
        specs = [
            ToolSpec(
                name=name,
                description=tool.description or f"{name} tool",
                input_schema_json=json.dumps(
                    tool.schema,
                    ensure_ascii=False,
                    allow_nan=False,
                ),
                scope="local",
            )
            for name, tool in active_tools.items()
        ]
        model_config = (
            ModelConfig(provider="scripted", model="scripted")
            if self.model is not None
            else None
        )
        ctx = RunContext(
            runtime_name=self.runtime_name,
            run_id=run_id,
            app_id=self.app_id,
            input_messages=self._normalize_input(input),
            params=dict(params or {}),
            model=model_config,
            tools=specs,
            mcp_bindings=[],
            timeouts=Timeouts(run_ms=30_000, tool_ms=5_000),
            session_id=session_id or None,
            resume_from=None,
            trace_id="trace-harness",
            channel=channel,
            events=events,
            attempt=1,
            lease_epoch=1,
            session_store=self.session if self.session is not None else None,
        )
        if self.model is not None:
            model = self.model

            async def fake_chat(messages=None, *, tools=None, on_delta=None):
                if hasattr(model, "chat"):
                    return await model.chat(messages, tools=tools, on_delta=on_delta)
                if hasattr(model, "complete"):
                    return await model.complete(
                        list(ctx.input if messages is None else messages),
                        tools,
                        model_config,
                        on_delta=on_delta,
                    )
                value = model(messages, tools)
                if inspect.isawaitable(value):
                    value = await value
                return value

            ctx.chat = fake_chat  # type: ignore[method-assign]

        model_calls_before = (
            len(self.model.calls)
            if self.model is not None and isinstance(getattr(self.model, "calls", None), list)
            else 0
        )
        try:
            status = await self._run(ctx)
            result.status = str(status)
        except Exception as exc:  # noqa: BLE001 - test harness reports the raw failure
            result.status = "failed"
            result.error = str(exc)
        try:
            await events.flush_deltas()
        except Exception:  # pragma: no cover - best effort observability
            pass
        try:
            await ctx.close_toolbox()
        except Exception:  # pragma: no cover - best effort cleanup
            pass

        for envelope in channel.envelopes:
            if envelope.WhichOneof("payload") != "event":
                continue
            event = envelope.event
            data = _struct_to_dict(event.data)
            item = {
                "seq": event.seq,
                "event_type": runtime_pb2.EventType.Name(event.type),
                "ephemeral": event.ephemeral,
                "name": event.name,
                "data": data,
            }
            result.events.append(item)
            if item["event_type"] == "MESSAGE_COMPLETED":
                result.messages_completed.append(data)
            elif item["event_type"] == "CUSTOM":
                result.custom_events.append({"name": event.name, "data": data})
            elif item["event_type"] == "ERROR" and result.error is None:
                result.error = str(data.get("message") or "")

        if self.model is not None and hasattr(self.model, "calls"):
            result.model_calls = list(self.model.calls[model_calls_before:])
        if self.session is not None and session_id:
            try:
                result.session_state = await ctx.session.load(default={})
            except Exception as exc:  # pragma: no cover - corrupt store boundary
                if result.error is None:
                    result.error = str(exc)
        return result

    async def run(
        self,
        input: Any = None,
        session_id: str = "",
        params: Mapping[str, Any] | None = None,
        tools: Mapping[str, FakeTool] | None = None,
    ) -> HarnessResult:
        return await self.run_once(
            input=input,
            session_id=session_id,
            params=params,
            tools=tools,
        )


def _struct_to_dict(value: Any) -> dict[str, Any]:
    try:
        from google.protobuf.json_format import MessageToDict

        result = MessageToDict(value)
    except Exception:
        result = {}
    return result if isinstance(result, dict) else {}


__all__ = [
    "FakeTool",
    "HarnessResult",
    "RuntimeHarness",
    "ScriptedModel",
]
