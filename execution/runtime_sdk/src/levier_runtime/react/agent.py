"""Optional ReAct agent for Levier runtimes.

The loop lives in `levier_agent_core`; this module only translates between
RunContext and the loop contract.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

import json
from typing import Any, Sequence

from levier_runtime import RunContext
from levier_runtime.driver import RuntimeCapabilities
from levier_runtime.human import register_ask_human

from levier_agent_core import (
    SuspendRun,
    AgentCore,
    LLMResponse as CoreLLMResponse,
    Message as CoreMessage,
    ModelRef,
    ProviderFailure,
    RunSpec,
    ToolCall as CoreToolCall,
    ToolResult as CoreToolResult,
    ToolSpec as CoreToolSpec,
    Usage,
)
from levier_agent_core.events import (
    ErrorEvent,
    MessageCompleted,
    MessageDelta,
    ToolFinished,
    ToolStarted,
    UsageEvent,
)
from levier_runtime.ids import new_ulid
from levier_runtime.llm.base import (
    DeltaCallback,
    LLMError,
    LLMProvider,
    LLMResponse,
    Message,
    ModelConfig,
    ToolCall,
    ToolSpec,
)
from levier_runtime.react.checkpoint import CheckpointError, CheckpointState, capture

# The platform answers a call this way when a person has to approve it first.
APPROVAL_REQUIRED_CODE = "TOOL_APPROVAL_REQUIRED"
from levier_runtime.tools.base import ToolProvider, ToolResult, as_tool_provider

_DEFAULT_MAX_STEPS = 32
_DEFAULT_STEP_TIMEOUT_MS = 120_000
_DEFAULT_TOOL_TIMEOUT_MS = 60_000


class ReactAgent:
    """Implement the standard ReAct loop for a Levier Runtime."""

    def __init__(
        self,
        provider: LLMProvider,
        tools: ToolProvider | object | None = None,
        *,
        default_step_timeout_ms: int = _DEFAULT_STEP_TIMEOUT_MS,
        default_tool_timeout_ms: int = _DEFAULT_TOOL_TIMEOUT_MS,
        session_store: Any | None = None,
        human_tools: bool = True,
        sandbox: bool = False,
    ) -> None:
        self.provider = provider
        self.tools = _ContextToolProvider() if tools is None else as_tool_provider(tools)
        self.default_step_timeout_ms = default_step_timeout_ms
        self.default_tool_timeout_ms = default_tool_timeout_ms
        # Where the conversation lives between runs. The control plane only
        # passes a session id; it never stores the conversation.
        self.session_store = session_store
        # Whether this agent exposes the ask-human tool, which is what lets a run
        # pause for a person.
        self.human_tools = human_tools
        # Whether this process runs inside a sandbox container. It does not change
        # the loop; it only makes the advertised capabilities match reality.
        self.sandbox = sandbox

    def capabilities(self) -> RuntimeCapabilities:
        """Return what this agent can actually do, derived from its wiring.

        The declaration has to come from here rather than from the entry point: an
        entry that hand-writes "session" while the agent has no store promises
        something nothing implements, and the run silently starts from an empty
        conversation. Deriving it makes that impossible.

        - checkpoint: the agent saves state through `ctx.checkpoint` on every step.
        - waiting: it turns a SuspendRun into a paused run, whether the pause comes
          from a human tool or from a tool the platform wants confirmed.
        - session: only when a store was supplied — that store *is* the capability.
        """
        return RuntimeCapabilities(
            checkpoint=True,
            waiting=True,
            session=self.session_store is not None,
            runtime_tools=self.human_tools,
            sandbox=self.sandbox,
        )
    async def run(self, ctx: RunContext) -> str:
        """Adapt one RunContext to the agent core loop."""
        if self.human_tools:
            # Registered per run because the tool closes over this run's context.
            register_ask_human(ctx)
        max_steps = max(1, _int_param(ctx.params, "max_steps", _DEFAULT_MAX_STEPS))
        step_timeout_ms = _int_param(
            ctx.params,
            "step_timeout_ms",
            self.default_step_timeout_ms,
        )
        tool_timeout_ms = ctx.timeouts.tool_ms or self.default_tool_timeout_ms

        messages = [_message_from_context(message) for message in ctx.input]
        start_step = 1
        resume: CheckpointState | None = None
        session_run = self._session_enabled(ctx)
        # A session run continues the conversation the store holds. This is a new
        # turn, not a resume: the platform only told us which session it is.
        if session_run and not ctx.resume_from:
            history, ok = await self._load_session(ctx)
            if not ok:
                return "failed"
            if history:
                messages = list(history) + messages
        if ctx.resume_from:
            try:
                resume = CheckpointState.decode(ctx.resume_from)
            except CheckpointError as exc:
                await self._emit_error(ctx, "INVALID_CHECKPOINT", str(exc))
                return "failed"
            if resume.runtime_name != ctx.runtime_name:
                await self._emit_error(
                    ctx,
                    "CHECKPOINT_RUNTIME_MISMATCH",
                    f"checkpoint runtime {resume.runtime_name!r} does not match {ctx.runtime_name!r}",
                )
                return "failed"
            if (resume.session_id or "") != (ctx.session_id or ""):
                await self._emit_error(
                    ctx,
                    "CHECKPOINT_SESSION_MISMATCH",
                    f"checkpoint session {resume.session_id!r} does not match {ctx.session_id!r}",
                )
                return "failed"
            if session_run:
                # The checkpoint only records where the attempt stopped; the
                # conversation is in the store, which already contains this run's
                # input because every completed step writes it back.
                history, ok = await self._load_session(ctx)
                if not ok:
                    return "failed"
                if not history:
                    await self._emit_error(
                        ctx,
                        "SESSION_STATE_MISSING",
                        "this run has a checkpoint but the session store is empty",
                    )
                    return "failed"
                messages = list(history)
                start_step = max(1, resume.step + 1)
            elif resume.messages:
                if resume.run_id == ctx.run_id:
                    # Retrying this run: the input is the one already recorded,
                    # so replaying history replaces it rather than appending.
                    messages = list(resume.messages)
                    start_step = max(1, resume.step + 1)
                else:
                    # A later run in the same session: keep the conversation and
                    # add this run's input, and give it its own step budget.
                    messages = list(resume.messages) + messages

            if resume.pending_call:
                pending = resume.pending_call
                if pending.get("kind") == "permission":
                    # The answer was a decision, so the call still has to run. A
                    # denial comes back as the tool result and the model reacts
                    # to it like any other tool error.
                    result = await ctx.call_tool(
                        str(pending.get("name", "")),
                        str(pending.get("arguments_json") or "{}"),
                        timeout_ms=None,
                        invocation_id=str(pending.get("invocation_id") or ""),
                    )
                    messages.append(
                        Message(
                            role="tool",
                            name=str(pending.get("name", "")),
                            tool_call_id=str(pending.get("call_id", "")),
                            content=result.result_json
                            if result.ok
                            else json.dumps(
                                {"code": result.error_code, "message": result.error_message},
                                ensure_ascii=False,
                            ),
                        )
                    )
                    start_step = max(1, resume.step + 1)
                else:
                    if not ctx.resume_value_set:
                        await self._emit_error(
                            ctx,
                            "RESUME_VALUE_REQUIRED",
                            "run is paused waiting for an answer; resume it with one",
                        )
                        return "failed"
                    # The answer completes the tool call the run stopped on.
                    answer = json.dumps({"answer": ctx.resume_value}, ensure_ascii=False)
                    messages.append(
                        Message(
                            role="tool",
                            name=str(pending.get("name", "")),
                            tool_call_id=str(pending.get("call_id", "")),
                            content=answer,
                        )
                    )
                    start_step = max(1, resume.step + 1)
                    # Close the tool-start event the paused attempt left open, so
                    # an observer does not see a call that never finishes.
                    if pending.get("invocation_id"):
                        finish: dict[str, Any] = {
                            "invocation_id": str(pending["invocation_id"]),
                            "tool_name": str(pending.get("name", "")),
                            "ok": True,
                            "result_json": answer,
                            "duration_ms": 0,
                            "resumed": True,
                        }
                        finish_scope = _tool_scope(ctx, str(pending.get("name", "")))
                        if finish_scope:
                            finish["tool_scope"] = finish_scope
                        emit_end = getattr(ctx, "_emit_tool_end", None)
                        if callable(emit_end):
                            await emit_end(finish)
                        else:
                            await ctx.emit("TOOL_CALL_END", finish)

        try:
            tools = [_tool_from_context(tool) for tool in ctx.tools]
            model = _model_from_context(ctx.model)
            if model is None:
                await self._emit_error(ctx, "MODEL_REQUIRED", "run input has no model")
                return "failed"
        except Exception as exc:
            await self._emit_error(ctx, "INVALID_RUN_INPUT", str(exc))
            return "failed"

        result = None
        saved_on_cancel = False
        try:
            tools.extend(await self.tools.open(ctx))
            spec = RunSpec(
                run_id=ctx.run_id,
                start_step=start_step,
                messages=[_to_core_message(message) for message in messages],
                tools=[_to_core_tool(tool) for tool in tools],
                model=ModelRef(
                    provider=model.provider,
                    model=model.model,
                    params=dict(model.params),
                ),
                max_steps=max_steps,
                step_timeout_ms=step_timeout_ms,
                tool_timeout_ms=tool_timeout_ms,
                session_id=ctx.session_id or "",
            )
            core = AgentCore(
                _ProviderAdapter(self.provider, model),
                _ToolAdapter(self.tools, ctx, tool_timeout_ms),
                new_id=new_ulid,
            )

            async def on_step_end(core_messages: Sequence[CoreMessage], step: int) -> None:
                if ctx.session_id:
                    await self._save_checkpoint(
                        ctx,
                        [_to_react_message(message) for message in core_messages],
                        step,
                    )

            async def on_cancel(core_messages: Sequence[CoreMessage], step: int) -> None:
                nonlocal saved_on_cancel
                if ctx.session_id and step > 0:
                    try:
                        await self._save_checkpoint(
                            ctx,
                            [_to_react_message(message) for message in core_messages],
                            step,
                        )
                        saved_on_cancel = True
                    except Exception:
                        pass

            result = await core.run(
                spec,
                lambda event: _emit_core_event(ctx, event),
                abort=_CtxAbort(ctx),
                on_step_end=on_step_end,
                on_cancel=on_cancel,
            )
        finally:
            # Save when the state outlives the attempt: a session run continues
            # in a later run, and a paused or cancelled run may be resumed. A
            # plain run that finished has nothing left to continue.
            outlives_attempt = result is not None and result.status in {
                "waiting",
                "cancelled",
            }
            if (
                not saved_on_cancel
                and result is not None
                and result.steps > 0
                and (ctx.session_id or outlives_attempt)
            ):
                pending = None
                if result.status == "waiting" and result.pending_call is not None:
                    pending = {
                        "call_id": result.pending_call.call_id,
                        "name": result.pending_call.name,
                        "arguments_json": result.pending_call.arguments_json,
                        "step": result.pending_call.step,
                        "invocation_id": result.pending_call.invocation_id,
                        # Without this the resume treats a permission request as
                        # a plain answer and never runs the call.
                        "kind": result.pending_call.kind,
                    }
                try:
                    await self._save_checkpoint(
                        ctx,
                        [_to_react_message(message) for message in result.messages],
                        result.steps,
                        pending_call=pending,
                    )
                except Exception:
                    pass
            try:
                await self.tools.close(ctx)
            except Exception:
                pass
        return result.status if result is not None else "failed"

    def _session_enabled(self, ctx: RunContext) -> bool:
        """Whether this run can persist cross-run conversation state."""
        if not ctx.session_id:
            return False
        if getattr(ctx.session, "available", False):
            return True
        if self.session_store is None:
            return False
        # With a capability declaration, an injected store is only usable when
        # the runtime actually declared the session capability; it must not
        # bypass an undeclared/disabled session gate.
        capabilities = getattr(ctx, "_capabilities", None)
        if capabilities is None:
            return True
        return "session" in capabilities

    def _explicit_store(self, ctx: RunContext) -> Any | None:
        if self.session_store is None:
            return None
        capabilities = getattr(ctx, "_capabilities", None)
        if capabilities is None or "session" in capabilities:
            return self.session_store
        return None

    async def _load_session(self, ctx: RunContext) -> tuple[list[Message], bool]:
        """Read this session's conversation from the unified session context.

        Uses ``ctx.session`` when the runtime configured a store and falls back
        to an explicitly injected ``session_store`` for embedding callers.
        Returns (messages, ok): a store failure or unreadable state fails the
        run rather than silently starting from empty history.
        """
        try:
            if getattr(ctx.session, "available", False):
                raw = await ctx.session.load_raw()
            else:
                fallback = self._explicit_store(ctx)
                if fallback is None:
                    return [], True
                raw = await fallback.load(ctx.session_id)
        except Exception as exc:  # store boundary
            await self._emit_error(ctx, "SESSION_STORE_ERROR", str(exc))
            return [], False
        if not raw:
            return [], True
        try:
            state = CheckpointState.decode(raw)
        except CheckpointError as exc:
            await self._emit_error(ctx, "INVALID_SESSION_STATE", str(exc))
            return [], False
        if (state.session_id or "") != (ctx.session_id or ""):
            await self._emit_error(
                ctx,
                "SESSION_STATE_MISMATCH",
                "stored conversation belongs to another session",
            )
            return [], False
        return list(state.messages), True

    async def _save_checkpoint(
        self,
        ctx: RunContext,
        messages: Sequence[Message],
        step: int,
        *,
        pending_call: dict[str, Any] | None = None,
    ) -> None:
        session_run = self._session_enabled(ctx)
        # The checkpoint is what a retry of *this run* needs. For a session run
        # the conversation is in the store, so keeping it here too would tie the
        # checkpoint to the length of the chat.
        checkpoint_state = capture(
            session_id=ctx.session_id or "",
            run_id=ctx.run_id,
            attempt=ctx.attempt,
            runtime_name=ctx.runtime_name,
            step=step,
            messages=[] if session_run else list(messages),
            pending_call=pending_call,
            last_event_seq=0,
        )
        await ctx.checkpoint(checkpoint_state.encode())
        if session_run:
            session_state = capture(
                session_id=ctx.session_id or "",
                run_id=ctx.run_id,
                attempt=ctx.attempt,
                runtime_name=ctx.runtime_name,
                step=step,
                messages=list(messages),
                pending_call=pending_call,
                last_event_seq=0,
            )
            if getattr(ctx.session, "available", False):
                await ctx.session.save_raw(session_state.encode())
            else:
                fallback = self._explicit_store(ctx)
                if fallback is not None:
                    await fallback.save(ctx.session_id, session_state.encode())

    async def __call__(self, ctx: RunContext) -> str:
        """Allow the agent to be used as a RunManager runner."""
        return await self.run(ctx)

    async def _emit_error(
        self,
        ctx: RunContext,
        code: str,
        message: str,
        *,
        retryable: bool = False,
    ) -> None:
        await ctx.error(code, message, retryable=retryable)


class _ContextToolProvider:
    """Use the Runtime SDK toolbox for MCP and the bridge for local tools."""

    async def open(self, ctx: RunContext) -> Sequence[ToolSpec]:
        toolbox = await ctx.toolbox()
        return [
            ToolSpec(
                name=tool.name,
                description=tool.description,
                input_schema_json=tool.schema_json,
            )
            for tool in toolbox
            if tool.scope == "mcp"
        ]

    async def call(
        self,
        ctx: RunContext,
        call: ToolCall,
        timeout_ms: int,
    ) -> ToolResult:
        # Ensure MCP bindings are open and routed on ctx before calling.
        await ctx.toolbox()
        # ReactAgent emits TOOL_CALL_* from the agent-core event bridge, so the
        # router must not emit a second pair for the same invocation.
        result = await ctx.call_tool(
            call.name,
            call.arguments_json,
            timeout_ms=timeout_ms,
            invocation_id=call.invocation_id,
            emit_events=False,
        )
        if result.error_code == APPROVAL_REQUIRED_CODE:
            # The platform wants a person's decision. Close the tool span with
            # the approval error so pending-request readers see a permission
            # pause, then pause instead of feeding the model a fake result; the
            # resumed attempt runs the call.
            end: dict[str, Any] = {
                "invocation_id": call.invocation_id,
                "tool_name": call.name,
                "ok": False,
                "duration_ms": 0,
                "error_code": result.error_code,
                "error_message": result.error_message,
                "retryable": result.retryable,
            }
            scope = _tool_scope(ctx, call.name)
            if scope:
                end["tool_scope"] = scope
            emit_end = getattr(ctx, "_emit_tool_end", None)
            if callable(emit_end):
                await emit_end(end)
            else:
                await ctx.emit("TOOL_CALL_END", end)
            raise SuspendRun(kind="permission")
        return ToolResult(
            ok=result.ok,
            result_json=result.result_json,
            error_code=result.error_code,
            error_message=result.error_message,
            retryable=result.retryable,
        )

    async def close(self, ctx: RunContext) -> None:
        await ctx.close_toolbox()


class _CtxAbort:
    def __init__(self, ctx: RunContext) -> None:
        self.ctx = ctx

    def is_set(self) -> bool:
        return self.ctx.cancelled


class _ProviderAdapter:
    def __init__(self, provider: LLMProvider, model: ModelConfig) -> None:
        self.provider = provider
        self.model = model

    async def complete(
        self,
        messages: Sequence[CoreMessage],
        tools: Sequence[CoreToolSpec],
        model: ModelRef,
        *,
        on_delta: DeltaCallback | None = None,
    ) -> CoreLLMResponse:
        try:
            response = await self.provider.complete(
                [_to_react_message(message) for message in messages],
                [_to_react_tool(tool) for tool in tools],
                self.model,
                on_delta=on_delta,
            )
        except LLMError as exc:
            raise ProviderFailure(exc.code, str(exc), retryable=exc.retryable) from exc
        except Exception as exc:  # noqa: BLE001 - adapter boundary
            raise ProviderFailure("LLM_ERROR", str(exc)) from exc
        return _to_core_response(response)


class _ToolAdapter:
    def __init__(self, tools: ToolProvider, ctx: RunContext, timeout_ms: int) -> None:
        self.tools = tools
        self.ctx = ctx
        self.timeout_ms = timeout_ms

    async def call(self, call: CoreToolCall) -> CoreToolResult:
        result = await self.tools.call(
            self.ctx,
            ToolCall(
                call_id=call.call_id,
                name=call.name,
                arguments_json=call.arguments_json,
                invocation_id=call.invocation_id,
            ),
            self.timeout_ms,
        )
        return CoreToolResult(
            ok=result.ok,
            result_json=result.result_json,
            error_code=result.error_code,
            error_message=result.error_message,
            retryable=result.retryable,
        )


async def _emit_core_event(
    ctx: RunContext,
    event: Any,
) -> None:
    if isinstance(event, MessageDelta):
        await ctx.emit(
            "MESSAGE_DELTA",
            {"message_id": event.message_id, "delta": event.delta, "step": event.step},
            ephemeral=True,
        )
        return
    if isinstance(event, MessageCompleted):
        data: dict[str, Any] = {
            "message_id": event.message_id,
            "role": "assistant",
            "content": event.content,
            "step": event.step,
        }
        if event.model:
            data["model"] = event.model
        if event.tool_calls:
            data["tool_calls"] = [
                {
                    "call_id": call.call_id,
                    "tool_name": call.name,
                    "arguments_json": call.arguments_json,
                }
                for call in event.tool_calls
            ]
        await ctx.emit("MESSAGE_COMPLETED", data)
        return
    if isinstance(event, UsageEvent):
        await ctx.emit("USAGE", event.usage.to_dict())
        return
    if isinstance(event, ToolStarted):
        data: dict[str, Any] = {
            "invocation_id": event.invocation_id,
            "tool_name": event.tool_name,
            "arguments_json": event.arguments_json,
        }
        scope = _tool_scope(ctx, event.tool_name)
        if scope:
            data["tool_scope"] = scope
        emit_begin = getattr(ctx, "_emit_tool_begin", None)
        if callable(emit_begin):
            await emit_begin(data)
        else:
            await ctx.emit("TOOL_CALL_BEGIN", data)
        return
    if isinstance(event, ToolFinished):
        data = {
            "invocation_id": event.invocation_id,
            "tool_name": event.tool_name,
            "ok": event.ok,
            "duration_ms": event.duration_ms,
        }
        scope = _tool_scope(ctx, event.tool_name)
        if scope:
            data["tool_scope"] = scope
        if event.ok:
            data["result_json"] = event.result_json
        else:
            data["error_code"] = event.error_code
            data["error_message"] = event.error_message
            data["retryable"] = event.retryable
        emit_end = getattr(ctx, "_emit_tool_end", None)
        if callable(emit_end):
            await emit_end(data)
        else:
            await ctx.emit("TOOL_CALL_END", data)
        return
    if isinstance(event, ErrorEvent):
        code = "MAX_STEPS_EXCEEDED" if event.code == "MAX_STEPS" else event.code
        await ctx.emit(
            "ERROR",
            {"code": code, "message": event.message, "retryable": event.retryable},
        )


def _to_core_message(message: Message) -> CoreMessage:
    return CoreMessage(
        role=message.role,
        content=message.content,
        name=message.name,
        tool_call_id=message.tool_call_id,
        tool_calls=tuple(
            CoreToolCall(
                call_id=call.call_id,
                name=call.name,
                arguments_json=call.arguments_json,
                invocation_id=call.invocation_id,
            )
            for call in message.tool_calls
        ),
    )


def _to_react_message(message: CoreMessage) -> Message:
    return Message(
        role=message.role,
        content=message.content,
        name=message.name,
        tool_call_id=message.tool_call_id,
        tool_calls=tuple(
            ToolCall(
                call_id=call.call_id,
                name=call.name,
                arguments_json=call.arguments_json,
                invocation_id=call.invocation_id,
            )
            for call in message.tool_calls
        ),
    )


def _to_core_tool(tool: ToolSpec) -> CoreToolSpec:
    return CoreToolSpec(
        name=tool.name,
        description=tool.description,
        input_schema_json=tool.input_schema_json,
    )


def _to_react_tool(tool: CoreToolSpec) -> ToolSpec:
    return ToolSpec(
        name=tool.name,
        description=tool.description,
        input_schema_json=tool.input_schema_json,
    )


def _to_core_response(response: LLMResponse) -> CoreLLMResponse:
    return CoreLLMResponse(
        content=response.content,
        tool_calls=[
            CoreToolCall(
                call_id=call.call_id,
                name=call.name,
                arguments_json=call.arguments_json,
                invocation_id=call.invocation_id,
            )
            for call in response.tool_calls
        ],
        usage=_to_core_usage(response.usage),
        model=response.model,
    )


def _to_core_usage(raw: dict[str, int]) -> Usage:
    input_tokens = int(raw.get("input_tokens", raw.get("prompt_tokens", 0)))
    output_tokens = int(raw.get("output_tokens", raw.get("completion_tokens", 0)))
    return Usage(
        input_tokens=input_tokens,
        output_tokens=output_tokens,
        total_tokens=int(raw.get("total_tokens", input_tokens + output_tokens)),
        cache_read_tokens=int(raw.get("cache_read_tokens", raw.get("prompt_cache_hit_tokens", 0))),
        cache_write_tokens=int(raw.get("cache_write_tokens", 0)),
    )


def _int_param(params: dict[str, Any], name: str, default: int) -> int:
    value = params.get(name)
    if isinstance(value, bool):
        return default
    if isinstance(value, (int, float)):
        return int(value)
    if isinstance(value, str):
        try:
            return int(value)
        except ValueError:
            return default
    return default


def _tool_scope(ctx: RunContext, tool_name: str) -> str:
    lookup = getattr(ctx, "_tool_scope", None)
    if callable(lookup):
        try:
            return str(lookup(tool_name) or "")
        except Exception:
            return ""
    return ""


def _message_from_context(message: Any) -> Message:
    if isinstance(message, Message):
        return message
    return Message(
        role=message.role,
        content=message.content,
        name=message.name,
    )


def _tool_from_context(tool: Any) -> ToolSpec:
    if isinstance(tool, ToolSpec):
        return tool
    return ToolSpec(
        name=tool.name,
        description=tool.description,
        input_schema_json=tool.input_schema_json,
    )


def _model_from_context(model: Any) -> ModelConfig | None:
    if model is None:
        return None
    if isinstance(model, ModelConfig):
        return model
    return ModelConfig(
        provider=model.provider,
        model=model.model,
        api_key=model.api_key,
        base_url=model.base_url,
        params=dict(model.params),
    )
