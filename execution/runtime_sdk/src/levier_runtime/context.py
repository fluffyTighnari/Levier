"""The single runtime-author-facing object.

`RunContext` deliberately exposes plain values and high-level methods only.
Transport details, protobuf messages, sequence numbers, and lease handling stay
inside the Runtime SDK.

The common loop is three calls: `await ctx.toolbox()` returns local and MCP
tools, `await ctx.chat(...)` calls the resolved model, and
`await ctx.invoke_all(reply, toolbox=tools)` dispatches every tool call.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

import asyncio
import inspect
import json
import logging
import time
from contextlib import asynccontextmanager
from dataclasses import dataclass
from datetime import datetime, timezone
from typing import Any, AsyncIterator, Callable, Mapping

from middleware.runtime.v1 import runtime_pb2

from .channel.client import ChannelClient
from .events import EventWriter
from .ids import new_ulid
from .session import SessionHandle
from .subagents import (
    STATUS_CANCELLED,
    STATUS_COMPLETED,
    STATUS_FAILED,
    SubagentInfo,
    SubagentRegistry,
)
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


class RuntimeUsageError(ValueError):
    """Raised when a runtime uses a context operation incorrectly."""

    code = "RUNTIME_USAGE"
    retryable = False

    @property
    def message(self) -> str:
        return str(self)


_UNSET = object()


def _reject_json_constant(value: str) -> Any:
    raise ValueError(f"non-finite JSON number {value!r} is not allowed")


def _normalize_capabilities(value: Any) -> frozenset[str] | None:
    """Normalize a capability declaration into enabled names."""
    if value is None:
        return None
    labels = getattr(value, "as_labels", None)
    if callable(labels):
        value = labels()
    if isinstance(value, Mapping):
        names = [
            str(name)
            for name, enabled in value.items()
            if enabled is True or str(enabled).strip().lower() == "true"
        ]
    else:
        names = [str(name) for name in value]
    enabled = {name.strip() for name in names if name.strip()}
    if "waiting" in enabled:
        enabled.add("checkpoint")
    return frozenset(enabled)


_CHAT_ROLES = frozenset({"system", "user", "assistant", "tool"})


def _chat_role(value: Any) -> str:
    if value is None:
        return "user"
    if not isinstance(value, str) or value not in _CHAT_ROLES:
        raise RuntimeUsageError("chat message role must be system, user, assistant, or tool")
    return value


def _chat_text(value: Any, field_name: str) -> str:
    if value is None:
        return ""
    if not isinstance(value, str):
        raise RuntimeUsageError(f"chat message {field_name} must be a string")
    return value


def _tool_calls_from_value(value: Any) -> tuple[ToolCall, ...]:
    if value is None:
        return ()
    if not isinstance(value, (list, tuple)):
        raise RuntimeUsageError("chat message tool_calls must be a list")
    result: list[ToolCall] = []
    for item in value:
        if isinstance(item, ToolCall):
            result.append(item)
            continue
        if isinstance(item, Mapping):
            call_id = item.get("call_id", item.get("callId"))
            name = item.get("name")
            if not isinstance(call_id, str) or not isinstance(name, str) or not name:
                raise RuntimeUsageError(
                    "chat tool call requires string call_id and non-empty name"
                )
            arguments = item.get("arguments_json", item.get("arguments", ""))
            if arguments is None:
                arguments_json = ""
            elif isinstance(arguments, str):
                arguments_json = arguments
            elif isinstance(arguments, Mapping):
                try:
                    arguments_json = _arguments_json(arguments)
                except (TypeError, ValueError) as exc:
                    raise RuntimeUsageError("chat tool call arguments are not valid JSON") from exc
            else:
                raise RuntimeUsageError("chat tool call arguments_json must be a string")
            invocation_id = item.get("invocation_id", item.get("invocationId", ""))
            if invocation_id is None:
                invocation_id = ""
            if not isinstance(invocation_id, str):
                raise RuntimeUsageError("chat tool call invocation_id must be a string")
            result.append(
                ToolCall(
                    call_id=call_id,
                    name=name,
                    arguments_json=arguments_json,
                    invocation_id=invocation_id,
                )
            )
            continue
        call_id = getattr(item, "call_id", None)
        name = getattr(item, "name", None)
        if not isinstance(call_id, str) or not isinstance(name, str) or not name:
            raise RuntimeUsageError("chat tool call requires string call_id and non-empty name")
        arguments = getattr(item, "arguments_json", "")
        if arguments is None:
            arguments = ""
        if not isinstance(arguments, str):
            raise RuntimeUsageError("chat tool call arguments_json must be a string")
        invocation_id = getattr(item, "invocation_id", "")
        if invocation_id is None:
            invocation_id = ""
        if not isinstance(invocation_id, str):
            raise RuntimeUsageError("chat tool call invocation_id must be a string")
        result.append(
            ToolCall(
                call_id=call_id,
                name=name,
                arguments_json=arguments,
                invocation_id=invocation_id,
            )
        )
    return tuple(result)


def _arguments_json(value: Any) -> str:
    if isinstance(value, Mapping):
        return json.dumps(value, ensure_ascii=False, separators=(",", ":"), allow_nan=False)
    if value is None:
        return ""
    return str(value)


# Must match protocol.MaxCheckpointBytes on the control plane and the database
# constraint from migration 0024.
MAX_CHECKPOINT_BYTES = 1 << 20


@dataclass(frozen=True)
class _RuntimeTool:
    """One tool registered and executed inside a runtime process."""

    name: str
    description: str
    schema_json: str
    handler: Callable[..., Any]
    timeout_ms: int = 0


class RunContext:
    """State and operations available to one `run(ctx)` invocation."""

    def __init__(
        self,
        *,
        runtime_name: str,
        run_id: str,
        app_id: str,
        input_messages: list[Message],
        params: dict[str, Any],
        model: ModelConfig | None,
        tools: list[ToolSpec],
        mcp_bindings: list[McpBinding],
        timeouts: Timeouts,
        session_id: str | None,
        resume_from: bytes | None,
        trace_id: str,
        channel: ChannelClient,
        events: EventWriter,
        attempt: int,
        lease_epoch: int,
        resume_value: Any = None,
        resume_value_set: bool = False,
        session_store: Any | None = None,
        capabilities: Any | None = None,
    ) -> None:
        self.runtime_name = runtime_name
        self.run_id = run_id
        self.app_id = app_id
        self.input = input_messages
        self.params = params
        self.model = model
        self.tools = tools
        self.mcp_bindings = mcp_bindings
        self.timeouts = timeouts
        self.session_id = session_id
        # When capabilities are supplied by the runtime entry point, L2
        # operations are admitted against the same declaration that was
        # advertised to the control plane. Direct/test construction leaves this
        # unset so existing callers remain permissive.
        self._capabilities = _normalize_capabilities(capabilities)
        session_enabled = (
            None
            if self._capabilities is None
            else "session" in self._capabilities
        )
        self.session = SessionHandle(
            session_store,
            session_id,
            enabled=session_enabled,
        )
        self.resume_from = resume_from
        self.resume_value = resume_value
        self.resume_value_set = resume_value_set
        self.trace_id = trace_id
        self.cancel_event = asyncio.Event()
        self.started_at = datetime.now(tz=timezone.utc)
        self.outcome = ""
        self.task: asyncio.Task[Any] | None = None
        # Useful for runtimes that include attempt information in their own
        # checkpoint or logs; it is not a control-plane action.
        self.attempt = attempt

        self._channel = channel
        self._events = events
        self._attempt = attempt
        self._lease_epoch = lease_epoch
        self._toolbox = None
        self._tools_locked = False
        self._checkpoint_saved = False
        self._runtime_tools: dict[str, _RuntimeTool] = {}
        # MCP tools opened by ctx.toolbox(): name -> (client, session_id).
        # Routing them through call_tool keeps event emission in one place.
        self._mcp_tools: dict[str, tuple[Any, str]] = {}
        # Per-run dedupe so two layers can never emit the same tool event pair.
        self._tool_event_begun: set[str] = set()
        self._tool_event_ended: set[str] = set()
        # Subagents live only in this process and only for this run.
        self.subagents = SubagentRegistry()
        self.logger = logging.LoggerAdapter(
            logging.getLogger("levier_runtime.run"),
            {
                "run_id": run_id,
                "app_id": app_id,
                "runtime_name": runtime_name,
                "attempt": attempt,
                "trace_id": trace_id,
            },
        )

    @property
    def cancelled(self) -> bool:
        """Whether the control plane has requested cancellation."""
        return self.cancel_event.is_set()

    def _require_capability(self, name: str, operation: str) -> None:
        if self._capabilities is None:
            return
        enabled = set(self._capabilities)
        if "waiting" in enabled:
            enabled.add("checkpoint")
        if name not in enabled:
            raise RuntimeUsageError(
                f"{operation} requires the {name!r} runtime capability; "
                "declare it in Runtime.start(..., capabilities=...)"
            )

    def _tool_scope(self, name: str) -> str:
        """Return the declared scope of a visible tool, or an empty string."""
        if name in self._runtime_tools:
            return "runtime"
        if name in self._mcp_tools:
            return "mcp"
        for tool in self.tools:
            if tool.name == name:
                return str(tool.scope or "")
        return ""

    def _register_mcp_tool(self, name: str, client: Any, session_id: str) -> None:
        """Record one MCP tool route opened by the toolbox."""
        self._mcp_tools[name] = (client, session_id)

    async def _emit_tool_begin(self, data: dict[str, Any]) -> None:
        invocation_id = str(data.get("invocation_id") or "")
        if invocation_id:
            if invocation_id in self._tool_event_begun:
                return
            self._tool_event_begun.add(invocation_id)
        await self._emit_safe("TOOL_CALL_BEGIN", data)

    async def _emit_tool_end(self, data: dict[str, Any]) -> None:
        invocation_id = str(data.get("invocation_id") or "")
        if invocation_id:
            if invocation_id in self._tool_event_ended:
                return
            self._tool_event_ended.add(invocation_id)
        await self._emit_safe("TOOL_CALL_END", data)

    async def _call_with_events(
        self,
        name: str,
        arguments_json: str,
        *,
        invocation_id: str,
        caller: Callable[[], Any],
        emit_events: bool = True,
        tool_scope: str = "",
    ) -> ToolResult:
        """Run one tool call and emit the single TOOL_CALL_BEGIN/END pair."""
        if emit_events:
            begin: dict[str, Any] = {
                "invocation_id": invocation_id,
                "tool_name": name,
                "arguments_json": arguments_json,
            }
            if tool_scope:
                begin["tool_scope"] = tool_scope
            await self._emit_tool_begin(begin)
        started = time.monotonic()
        try:
            result = await caller()
        except asyncio.CancelledError:
            raise
        except Exception as exc:  # transport failures become tool results
            result = ToolResult(
                ok=False,
                error_code="TOOL_TRANSPORT_ERROR",
                error_message=str(exc),
                retryable=True,
            )
        if emit_events:
            data: dict[str, Any] = {
                "invocation_id": invocation_id,
                "tool_name": name,
                "ok": result.ok,
                "duration_ms": int((time.monotonic() - started) * 1000),
            }
            if tool_scope:
                data["tool_scope"] = tool_scope
            if result.ok:
                data["result_json"] = result.result_json
            else:
                data["error_code"] = result.error_code
                data["error_message"] = result.error_message
                data["retryable"] = result.retryable
            await self._emit_tool_end(data)
        return result

    async def reply(self, text: str, *, role: str = "assistant") -> None:
        """Emit one completed assistant message."""
        await self.emit(
            "MESSAGE_COMPLETED",
            {
                "message_id": new_ulid(),
                "role": role,
                "content": text,
            },
        )

    async def finish(
        self,
        text: str,
        *,
        role: str = "assistant",
        events: "list[tuple[str, Mapping[str, Any]]] | tuple[tuple[str, Mapping[str, Any]], ...] | None" = None,
    ) -> None:
        """Emit one final reply followed by optional custom events.

        This is a small convenience over :meth:`reply` and
        :meth:`emit_custom`: it guarantees one ``MESSAGE_COMPLETED`` per call
        and keeps the event order consistent without adding protocol fields::

            await ctx.finish(
                answer,
                events=[("intent", {"intent_type": "chat", "ended": False})],
            )
        """
        pending = list(events or ())
        if pending:
            self._require_capability("custom_events", "finish(events=...)")
        validated: list[tuple[str, dict[str, Any]]] = []
        for item in pending:
            if not isinstance(item, (tuple, list)) or len(item) != 2:
                raise RuntimeUsageError("finish events must be (name, payload) pairs")
            name, data = item
            event_name = str(name).strip()
            if not event_name:
                raise RuntimeUsageError("finish event name is required")
            if not isinstance(data, Mapping):
                raise RuntimeUsageError("finish event payload must be a mapping")
            payload = dict(data)
            try:
                json.dumps(payload, ensure_ascii=False, allow_nan=False)
            except (TypeError, ValueError) as exc:
                raise RuntimeUsageError(
                    f"finish event payload must be JSON-serializable: {exc}"
                ) from exc
            validated.append((event_name, payload))
        await self.reply(text, role=role)
        for name, data in validated:
            await self.emit_custom(name, data)

    async def emit(
        self,
        event_type: str,
        data: dict[str, Any],
        *,
        ephemeral: bool = False,
        name: str = "",
        schema_version: str = "",
    ) -> None:
        """Emit one event by protocol name, e.g. MESSAGE_DELTA.

        The SDK assigns sequence numbers and envelope scope. Custom events use
        ``emit_custom``; this method keeps the fixed-event path compatible.
        """
        is_custom = event_type == "CUSTOM" or event_type == runtime_pb2.EventType.CUSTOM
        if is_custom:
            self._require_capability("custom_events", "emit(CUSTOM)")
            normalized_name = str(name or "").strip()
            if not normalized_name:
                raise RuntimeUsageError("custom event name is required")
            normalized_version = str(schema_version or "").strip()
            if not normalized_version:
                raise RuntimeUsageError("custom event schema_version is required")
            name = normalized_name
            schema_version = normalized_version
        elif name or schema_version:
            raise RuntimeUsageError(
                "event name and schema_version are only valid for CUSTOM events"
            )
        if not isinstance(data, Mapping):
            raise RuntimeUsageError("event data must be a mapping")
        try:
            json.dumps(
                dict(data),
                ensure_ascii=False,
                separators=(",", ":"),
                allow_nan=False,
            )
        except (TypeError, ValueError) as exc:
            raise RuntimeUsageError(
                f"event data must be JSON-serializable: {exc}"
            ) from exc
        try:
            await self._events.emit(
                event_type,
                dict(data),
                ephemeral=ephemeral,
                name=name,
                schema_version=schema_version,
            )
        except ValueError as exc:
            raise RuntimeUsageError(str(exc)) from exc

    async def emit_custom(
        self,
        name: str,
        data: dict[str, Any],
        *,
        schema_version: str = "1",
        ephemeral: bool = False,
    ) -> None:
        """Emit one runtime-defined event with name and schema version."""
        self._require_capability("custom_events", "emit_custom")
        await self.emit(
            "CUSTOM",
            data,
            ephemeral=ephemeral,
            name=name,
            schema_version=schema_version,
        )

    def register_tool(
        self,
        name: str,
        handler: Callable[..., Any],
        *,
        description: str = "",
        schema: Mapping[str, Any] | str | None = None,
        timeout_ms: int = 0,
    ) -> None:
        """Register a tool executed inside this runtime process.

        Runtime-local tools join ``ctx.tools`` and therefore the same unified
        model tool list as App, global, and MCP tools. ``ctx.call_tool`` routes
        these tools directly and never sends them through the App Gateway.
        """
        if self._toolbox is not None or self._tools_locked:
            raise RuntimeUsageError(
                "register runtime tools before the first toolbox(), chat(), or invoke()"
            )
        self._require_capability("runtime_tools", "register_tool")
        normalized_name = str(name or "").strip()
        if not normalized_name:
            raise RuntimeUsageError("runtime tool name is required")
        if any(character.isspace() for character in normalized_name):
            raise RuntimeUsageError("runtime tool name must not contain whitespace")
        if not callable(handler):
            raise RuntimeUsageError("runtime tool handler must be callable")
        if normalized_name in self._runtime_tools:
            raise RuntimeUsageError(
                f"runtime tool {normalized_name!r} is already registered"
            )
        if any(tool.name == normalized_name for tool in self.tools):
            raise RuntimeUsageError(
                f"runtime tool {normalized_name!r} conflicts with a control-plane tool"
            )
        if timeout_ms < 0:
            raise RuntimeUsageError("runtime tool timeout_ms must not be negative")
        normalized_description = description or inspect.getdoc(handler) or ""
        self._runtime_tools[normalized_name] = _RuntimeTool(
            name=normalized_name,
            description=normalized_description,
            schema_json=_normalize_tool_schema(schema),
            handler=handler,
            timeout_ms=timeout_ms,
        )
        self.tools.append(
            ToolSpec(
                name=normalized_name,
                description=normalized_description,
                input_schema_json=self._runtime_tools[normalized_name].schema_json,
                scope="runtime",
            )
        )

    def tool(
        self,
        name: str | None = None,
        *,
        description: str = "",
        schema: Mapping[str, Any] | str | None = None,
        timeout_ms: int = 0,
    ) -> Callable[[Callable[..., Any]], Callable[..., Any]]:
        """Decorator form of :meth:`register_tool`."""

        def decorator(handler: Callable[..., Any]) -> Callable[..., Any]:
            self.register_tool(
                name or handler.__name__,
                handler,
                description=description,
                schema=schema,
                timeout_ms=timeout_ms,
            )
            return handler

        return decorator

    def _runtime_tool(self, name: str) -> _RuntimeTool | None:
        return self._runtime_tools.get(name)

    async def toolbox(self) -> "Any":
        """Return every visible tool as one callable sequence.

        The toolbox includes App, global, Runtime-local, and MCP tools. MCP
        sessions are opened lazily on the first call and closed when the Run
        ends. Runtime authors do not need to construct an MCP client.
        """
        if self._toolbox is None:
            self._tools_locked = True
            from .toolbox import Toolbox

            self._toolbox = await Toolbox.open(self)
        return self._toolbox

    async def chat(
        self,
        messages: "list[Any] | None" = None,
        *,
        tools: "Any" = None,
        on_delta: "Any" = None,
    ) -> "Any":
        """Call the model already resolved for this Run.

        ``ctx.chat(ctx.input)`` uses every visible tool. The returned provider
        response has ``content`` and ``tool_calls``. Provider failures become an
        ERROR event and a failed Run automatically.
        """
        self._tools_locked = True
        if self.model is None:
            raise RuntimeUsageError("this run has no model; configure a provider and make it the default")
        from .llm.base import Message as LLMMessage
        from .llm.base import ModelConfig as LLMModelConfig
        from .llm.router import ProviderRouter

        values = list(self.input if messages is None else messages)
        converted = []
        for message in values:
            if isinstance(message, LLMMessage):
                converted.append(message)
            elif isinstance(message, Mapping):
                if "tool_calls" in message and message.get("tool_calls") is None:
                    raise RuntimeUsageError("chat message tool_calls must be a list")
                converted.append(
                    LLMMessage(
                        role=_chat_role(message.get("role")),
                        content=_chat_text(message.get("content"), "content"),
                        name=_chat_text(message.get("name"), "name"),
                        tool_call_id=_chat_text(
                            message.get("tool_call_id"), "tool_call_id"
                        ),
                        tool_calls=_tool_calls_from_value(message.get("tool_calls")),
                    )
                )
            else:
                converted.append(
                    LLMMessage(
                        role=_chat_role(getattr(message, "role", None)),
                        content=_chat_text(getattr(message, "content", None), "content"),
                        name=_chat_text(getattr(message, "name", None), "name"),
                        tool_call_id=_chat_text(
                            getattr(message, "tool_call_id", None), "tool_call_id"
                        ),
                        tool_calls=_tool_calls_from_value(
                            getattr(message, "tool_calls", None)
                        ),
                    )
                )

        if tools is None:
            tools = await self.toolbox()
        specs = _tool_specs(tools)
        model = LLMModelConfig(
            provider=self.model.provider,
            model=self.model.model,
            api_key=self.model.api_key,
            base_url=self.model.base_url,
            params=dict(self.model.params),
        )
        return await ProviderRouter().complete(converted, specs, model, on_delta=on_delta)

    async def invoke(
        self,
        call: "Any",
        *,
        toolbox: "Any" = None,
    ) -> ToolResult:
        """Parse one model tool call and route it by its source."""
        self._tools_locked = True
        name, arguments, invocation_id = _tool_call(call)
        active = toolbox if toolbox is not None else await self.toolbox()
        return await active.call(
            name,
            arguments,
            invocation_id=invocation_id,
        )

    async def invoke_all(
        self,
        response: "Any",
        *,
        toolbox: "Any" = None,
    ) -> "list[ToolResult]":
        """Execute every tool call in one provider response."""
        self._tools_locked = True
        calls = getattr(response, "tool_calls", response)
        active = toolbox if toolbox is not None else await self.toolbox()
        results: list[ToolResult] = []
        for call in calls:
            results.append(await self.invoke(call, toolbox=active))
        return results

    async def call_tool(
        self,
        name: str,
        arguments: Mapping[str, Any] | str | None = None,
        *,
        timeout_ms: int | None = None,
        emit_events: bool = True,
        invocation_id: str = "",
    ) -> ToolResult:
        """Call one tool through the unified runtime tool router.

        Runtime-local, MCP, App, and global tools all route through this method.
        By default the router is the single emitter of
        ``TOOL_CALL_BEGIN`` / ``TOOL_CALL_END`` for one invocation. Runtimes or
        helpers that emit those events themselves (for example the ReAct core
        event bridge) pass ``emit_events=False`` to avoid duplicates.
        """
        if not name:
            raise RuntimeUsageError("tool name is required")
        if timeout_ms is not None:
            if isinstance(timeout_ms, bool) or not isinstance(timeout_ms, int):
                raise RuntimeUsageError("timeout_ms must be an integer")
            if timeout_ms < 0:
                raise RuntimeUsageError("timeout_ms must not be negative")
        if isinstance(arguments, Mapping):
            try:
                arguments_json = json.dumps(
                    arguments,
                    ensure_ascii=False,
                    separators=(",", ":"),
                    allow_nan=False,
                )
            except (TypeError, ValueError) as exc:
                raise RuntimeUsageError(
                    f"tool arguments are not valid JSON: {exc}"
                ) from exc
        elif arguments is None:
            arguments_json = "{}"
        elif isinstance(arguments, str):
            arguments_json = arguments
        else:
            raise RuntimeUsageError("tool arguments must be a mapping or JSON string")

        resolved_invocation_id = invocation_id or new_ulid()
        runtime_tool = self._runtime_tools.get(name)
        if runtime_tool is not None:
            return await self._call_runtime_tool(
                runtime_tool,
                arguments_json,
                timeout_ms=timeout_ms,
                invocation_id=resolved_invocation_id,
                emit_events=emit_events,
            )

        if name in self._mcp_tools:
            return await self._call_mcp_tool(
                name,
                arguments_json,
                timeout_ms=timeout_ms,
                invocation_id=resolved_invocation_id,
                emit_events=emit_events,
            )

        timeout = timeout_ms or self.timeouts.tool_ms or 60_000

        async def call_bridge() -> ToolResult:
            response = await self._channel.request(
                runtime_pb2.ToolCallRequest(
                    invocation_id=resolved_invocation_id,
                    tool_name=name,
                    arguments_json=arguments_json,
                    timeout_ms=timeout,
                ),
                "tool_call_request",
                run_id=self.run_id,
                attempt=self._attempt,
                lease_epoch=self._lease_epoch,
                timeout=max(timeout / 1000.0 + 1.0, 1.0),
            )
            return ToolResult.from_proto(response.tool_call_result)

        return await self._call_with_events(
            name,
            arguments_json,
            invocation_id=resolved_invocation_id,
            caller=call_bridge,
            emit_events=emit_events,
        )

    async def call_json(
        self,
        name: str,
        arguments: Mapping[str, Any] | str | None = None,
        *,
        timeout_ms: int | None = None,
        emit_events: bool = True,
        invocation_id: str = "",
        default: Any = _UNSET,
    ) -> Any:
        """Call a tool and parse its JSON result.

        Equivalent to :meth:`call_tool` followed by ``result.json()``: a failed
        call raises :class:`ToolCallError` unless ``default`` is provided, and a
        malformed JSON result always raises ``ToolCallError``. The original
        result is attached as ``error.result``.
        """
        result = await self.call_tool(
            name,
            arguments,
            timeout_ms=timeout_ms,
            emit_events=emit_events,
            invocation_id=invocation_id,
        )
        if not result.ok:
            if default is not _UNSET:
                return default
            raise ToolCallError.from_result(result, tool_name=name)
        if not result.result_json.strip():
            return None
        try:
            return json.loads(
                result.result_json,
                parse_constant=_reject_json_constant,
            )
        except (json.JSONDecodeError, ValueError) as exc:
            raise ToolCallError(
                tool_name=name,
                error_code="BAD_TOOL_RESULT",
                error_message=f"tool result is not valid JSON: {exc}",
                retryable=False,
                result=result,
            ) from exc

    async def _call_runtime_tool(
        self,
        tool: _RuntimeTool,
        arguments_json: str,
        *,
        timeout_ms: int | None,
        invocation_id: str,
        emit_events: bool,
    ) -> ToolResult:
        timeout = timeout_ms or tool.timeout_ms or self.timeouts.tool_ms or 60_000

        async def invoke_tool() -> ToolResult:
            try:
                arguments = json.loads(
                    arguments_json,
                    parse_constant=_reject_json_constant,
                )
            except (json.JSONDecodeError, ValueError) as exc:
                return ToolResult(
                    ok=False,
                    error_code="BAD_TOOL_ARGUMENTS",
                    error_message=f"runtime tool arguments are invalid JSON: {exc}",
                )
            if not isinstance(arguments, Mapping):
                return ToolResult(
                    ok=False,
                    error_code="BAD_TOOL_ARGUMENTS",
                    error_message="runtime tool arguments must be a JSON object",
                )
            try:

                async def invoke() -> Any:
                    if inspect.iscoroutinefunction(tool.handler):
                        return await tool.handler(arguments)
                    value = await asyncio.to_thread(tool.handler, arguments)
                    if inspect.isawaitable(value):
                        return await value
                    return value

                value = await asyncio.wait_for(invoke(), timeout=max(timeout, 1) / 1000.0)
                return _runtime_tool_result(value)
            except asyncio.CancelledError:
                raise
            except asyncio.TimeoutError:
                return ToolResult(
                    ok=False,
                    error_code="TOOL_TIMEOUT",
                    error_message=f"runtime tool {tool.name!r} timed out",
                    retryable=True,
                )
            except Exception as exc:  # runtime-local failures stay local
                return ToolResult(
                    ok=False,
                    error_code="TOOL_EXEC_ERROR",
                    error_message=str(exc),
                )

        return await self._call_with_events(
            tool.name,
            arguments_json,
            invocation_id=invocation_id,
            caller=invoke_tool,
            emit_events=emit_events,
            tool_scope="runtime",
        )

    async def _call_mcp_tool(
        self,
        name: str,
        arguments_json: str,
        *,
        timeout_ms: int | None,
        invocation_id: str,
        emit_events: bool,
    ) -> ToolResult:
        client, session_id = self._mcp_tools[name]
        timeout = timeout_ms or self.timeouts.tool_ms or 60_000

        async def invoke_tool() -> ToolResult:
            from .mcp import McpRuntimeError

            try:
                return await asyncio.wait_for(
                    client.call(session_id, name, arguments_json, timeout),
                    timeout=max(timeout, 1) / 1000.0 + 1.0,
                )
            except asyncio.TimeoutError:
                return ToolResult(
                    ok=False,
                    error_code="TOOL_TIMEOUT",
                    error_message=f"MCP tool {name!r} timed out",
                    retryable=True,
                )
            except McpRuntimeError as exc:
                return ToolResult(
                    ok=False,
                    error_code=exc.code,
                    error_message=str(exc),
                    retryable=exc.retryable,
                )
            except Exception as exc:  # runtime boundary
                return ToolResult(
                    ok=False,
                    error_code="MCP_RUNTIME_ERROR",
                    error_message=str(exc),
                    retryable=True,
                )

        return await self._call_with_events(
            name,
            arguments_json,
            invocation_id=invocation_id,
            caller=invoke_tool,
            emit_events=emit_events,
            tool_scope="mcp",
        )

    async def error(
        self,
        code: str,
        message: str,
        *,
        retryable: bool = False,
        data: dict[str, Any] | None = None,
    ) -> None:
        """Emit one normalized ERROR event."""
        payload: dict[str, Any] = {
            "code": code,
            "message": message,
            "retryable": retryable,
        }
        if data:
            payload = {**data, **payload}
        await self.emit("ERROR", payload)

    async def _emit_safe(self, event_type: str, data: dict[str, Any]) -> None:
        """Emit an SDK observability event without failing the run itself."""
        try:
            await self.emit(event_type, data)
        except Exception as exc:  # noqa: BLE001 - observability must not mask run
            self.logger.warning("runtime event emission failed", extra={
                "event_type": event_type,
                "error": str(exc),
            })

    async def checkpoint(self, state: bytes | Mapping[str, Any]) -> None:
        """Send an opaque checkpoint for this run or session.

        The SDK transports the bytes; the runtime owns their schema. A run that
        belongs to a session stores state on the session, so a later run of the
        same session resumes from it. A run without a session stores state on
        the run itself, which is enough to resume a retry of that run and
        disappears with it.
        """
        self._require_capability("checkpoint", "checkpoint")
        if isinstance(state, Mapping):
            try:
                data = json.dumps(
                    state,
                    ensure_ascii=False,
                    separators=(",", ":"),
                    allow_nan=False,
                ).encode("utf-8")
            except (TypeError, ValueError) as exc:
                raise RuntimeUsageError(
                    f"checkpoint state is not valid JSON: {exc}"
                ) from exc
        elif isinstance(state, (bytes, bytearray)):
            data = bytes(state)
        else:
            raise RuntimeUsageError("checkpoint state must be bytes or a mapping")

        # Checkpoints are rewritten every step and stored in a hot row, so the
        # limit is a storage budget, not a transport detail. Failing here gives
        # the runtime author a clear error instead of a dropped snapshot.
        if len(data) > MAX_CHECKPOINT_BYTES:
            raise RuntimeUsageError(
                f"checkpoint state is {len(data)} bytes, over the "
                f"{MAX_CHECKPOINT_BYTES} byte limit; keep large artifacts out of "
                "the checkpoint"
            )

        session_id = self.session_id or ""
        watermark = await self._events.emit_checkpoint(
            session_id,
            data,
            watermark=self._events.seq,
        )
        self._checkpoint_saved = True
        await self.emit(
            "CHECKPOINT_SAVED",
            {
                "session_id": session_id,
                "event_seq_watermark": watermark,
            },
        )

    async def wait(self, state: bytes | Mapping[str, Any]) -> str:
        """Persist a checkpoint and return the waiting status for ``run``."""
        self._require_capability("waiting", "wait")
        await self.checkpoint(state)
        return "waiting"

    async def close_toolbox(self) -> None:
        """Close any MCP sessions opened by :meth:`toolbox`."""
        if self._toolbox is None:
            self._mcp_tools.clear()
            return
        await self._toolbox.close()
        self._toolbox = None
        self._mcp_tools.clear()

    @asynccontextmanager
    async def agent(self, name: str, *, agent_id: str | None = None) -> AsyncIterator["SubagentContext"]:
        """Run one subagent inside this run.

        The child shares the channel, event writer, cancel event, toolbox, and
        model of the parent, so it emits into the same run stream with an
        ``agent`` marker instead of opening a second stream::

            async with ctx.agent("researcher") as sub:
                await sub.reply("looking it up")

        Subagents are flat: they live in memory for this run, cannot resume on
        their own, and a parent checkpoint has to capture whatever the parent
        wants back from them.
        """
        self._require_capability("custom_events", "ctx.agent")
        info = self.subagents.start(name, agent_id=agent_id)
        await self.emit_custom(
            "AGENT_STARTED",
            _agent_payload(info),
            schema_version="1",
        )
        status = STATUS_COMPLETED
        error = ""
        try:
            yield SubagentContext(self, info)
        except asyncio.CancelledError:
            status = STATUS_CANCELLED
            raise
        except Exception as exc:
            status = STATUS_FAILED
            error = str(exc)
            raise
        finally:
            finished = self.subagents.finish(info.agent_id, status=status, error=error)
            await self._emit_agent_finished(finished or info)

    async def _emit_agent_finished(self, info: SubagentInfo) -> None:
        try:
            await self.emit_custom(
                "AGENT_FINISHED",
                _agent_payload(info),
                schema_version="1",
            )
        except (Exception, asyncio.CancelledError):  # pragma: no cover - never mask the agent outcome
            self.logger.warning(
                "subagent finish event failed",
                extra={"agent_id": info.agent_id, "status": info.status},
            )


class SubagentContext:
    """A view of one run context scoped to a subagent.

    Everything not overridden here delegates to the parent, so a subagent uses
    the same channel, event writer, cancel event, toolbox, and model.
    """

    def __init__(self, parent: RunContext, info: SubagentInfo) -> None:
        self._parent = parent
        self.info = info

    @property
    def agent_id(self) -> str:
        """The identity of this subagent within the run."""
        return self.info.agent_id

    @property
    def name(self) -> str:
        """The human-readable subagent name."""
        return self.info.name

    @property
    def cancelled(self) -> bool:
        """Cancellation follows the parent run."""
        return self._parent.cancelled

    async def reply(self, text: str, *, role: str = "assistant") -> None:
        """Emit one completed assistant message tagged with this subagent."""
        await self.emit(
            "MESSAGE_COMPLETED",
            {"message_id": new_ulid(), "role": role, "content": text},
        )

    async def error(
        self,
        code: str,
        message: str,
        *,
        retryable: bool = False,
        data: dict[str, Any] | None = None,
    ) -> None:
        """Emit one normalized ERROR event tagged with this subagent."""
        payload: dict[str, Any] = {
            "code": code,
            "message": message,
            "retryable": retryable,
        }
        if data:
            payload = {**data, **payload}
        await self.emit("ERROR", payload)

    async def emit(
        self,
        event_type: str,
        data: dict[str, Any],
        **kwargs: Any,
    ) -> None:
        """Emit an event tagged with this subagent."""
        await self._parent.emit(event_type, _tag_agent(data, self.info), **kwargs)

    async def emit_custom(
        self,
        name: str,
        data: dict[str, Any],
        **kwargs: Any,
    ) -> None:
        """Emit a custom event tagged with this subagent."""
        await self._parent.emit_custom(name, _tag_agent(data, self.info), **kwargs)

    def __getattr__(self, item: str) -> Any:
        return getattr(self._parent, item)


def _tag_agent(data: Mapping[str, Any], info: SubagentInfo) -> dict[str, Any]:
    tagged = dict(data)
    tagged["agent"] = info.name
    tagged["agent_id"] = info.agent_id
    return tagged


def _agent_payload(info: SubagentInfo) -> dict[str, Any]:
    return {
        "agent": info.name,
        "agent_id": info.agent_id,
        "status": info.status,
        "started_at": info.started_at.isoformat(),
        "finished_at": info.finished_at.isoformat() if info.finished_at else "",
        "error": info.error,
    }


def _runtime_tool_result(value: Any) -> ToolResult:
    if isinstance(value, ToolResult):
        return value
    if all(hasattr(value, attribute) for attribute in (
        "ok", "result_json", "error_code", "error_message", "retryable",
    )):
        return ToolResult(
            ok=bool(value.ok),
            result_json=str(value.result_json),
            error_code=str(value.error_code),
            error_message=str(value.error_message),
            retryable=bool(value.retryable),
        )
    try:
        result_json = json.dumps(
            value,
            ensure_ascii=False,
            separators=(",", ":"),
            allow_nan=False,
        )
    except (TypeError, ValueError) as exc:
        return ToolResult(
            ok=False,
            error_code="TOOL_EXEC_ERROR",
            error_message=f"runtime tool result is not JSON serializable: {exc}",
        )
    return ToolResult(ok=True, result_json=result_json)


def _normalize_tool_schema(schema: Mapping[str, Any] | str | None) -> str:
    if schema is None:
        return '{"type":"object"}'
    if isinstance(schema, Mapping):
        value: Any = schema
    elif isinstance(schema, str):
        try:
            value = json.loads(schema)
        except json.JSONDecodeError as exc:
            raise RuntimeUsageError(f"runtime tool schema is invalid JSON: {exc}") from exc
    else:
        raise RuntimeUsageError("runtime tool schema must be a mapping or JSON string")
    if not isinstance(value, Mapping):
        raise RuntimeUsageError("runtime tool schema must be a JSON object")
    return json.dumps(value, ensure_ascii=False, separators=(",", ":"))


def _tool_specs(tools: Any) -> list[Any]:
    from .llm.base import ToolSpec as LLMToolSpec

    if hasattr(tools, "specs") and callable(tools.specs):
        return list(tools.specs())
    result = []
    for tool in tools:
        if isinstance(tool, LLMToolSpec):
            result.append(tool)
            continue
        schema = getattr(tool, "schema_json", "") or getattr(tool, "input_schema_json", "")
        if not schema:
            schema_value = getattr(tool, "schema", None)
            if isinstance(schema_value, Mapping):
                schema = json.dumps(schema_value, ensure_ascii=False, separators=(",", ":"))
        result.append(
            LLMToolSpec(
                name=str(getattr(tool, "name", "")),
                description=str(getattr(tool, "description", "")),
                input_schema_json=str(schema or "{}"),
            )
        )
    return result


def _tool_call(call: Any) -> tuple[str, str, str]:
    if isinstance(call, Mapping):
        name = str(call.get("name", ""))
        arguments = call.get("arguments_json", call.get("arguments", "{}"))
        invocation_id = str(
            call.get("invocation_id", call.get("invocationId", ""))
        )
    else:
        name = str(getattr(call, "name", ""))
        arguments = getattr(call, "arguments_json", None)
        if arguments is None:
            arguments = getattr(call, "arguments", "{}")
        invocation_id = str(getattr(call, "invocation_id", ""))
    if not name:
        raise RuntimeUsageError("tool call has no name")
    if isinstance(arguments, Mapping):
        encoded = json.dumps(
            arguments,
            ensure_ascii=False,
            separators=(",", ":"),
            allow_nan=False,
        )
    elif arguments is None:
        encoded = "{}"
    else:
        encoded = str(arguments)
    return name, encoded, invocation_id
