"""Run a compiled LangGraph graph inside a plain Levier run function.

This module owns only the boundary between a LangGraph graph and a Levier
RunContext. Graph execution, interrupts, and state semantics remain LangGraph's;
Levier owns sessions, checkpoints, routing, and waiting/resume.

There is no special driver type. Build the graph yourself, attach a
`LevierSaver`, and call `run_graph` from `run()`:

    async def run(ctx):
        graph = build_graph(LevierSaver(ctx))
        return await run_graph(ctx, graph)

    Runtime.start(run, capabilities=LANGGRAPH_CAPABILITIES)

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

import json
from collections.abc import Sequence
from typing import Any, Callable

from levier_runtime import RunContext, RuntimeCapabilities

from .checkpoint import LangGraphCheckpointError, LevierSaver

InputBuilder = Callable[[RunContext], Any]

# What the adapter can do when a runtime advertises it. `waiting` is the only
# one that is not optional: a graph that pauses must be able to save state.
LANGGRAPH_CAPABILITIES: tuple[str, ...] = (
    "checkpoint",
    "custom_events",
    "waiting",
    "session",
)


def run_capabilities() -> RuntimeCapabilities:
    """Return the capability declaration that matches this helper."""
    return RuntimeCapabilities.from_names(LANGGRAPH_CAPABILITIES)


def _default_input(ctx: RunContext) -> dict[str, Any]:
    return {
        "messages": [
            {"role": message.role, "content": message.content, "name": message.name}
            for message in ctx.input
        ]
    }


async def run_graph(
    ctx: RunContext,
    graph: Any,
    *,
    store: Any | None = None,
    thread_id: str | None = None,
    input_builder: InputBuilder | None = None,
    resume_value: Any = None,
    recursion_limit: int = 50,
    include_node_output: bool = False,
    final_builder: Callable[[Any], str] | None = None,
) -> str:
    """Run one compiled graph and return ``completed``, ``waiting``, or ``failed``.

    The graph must be compiled with a `LevierSaver`, because that saver is where a
    resumed Levier checkpoint is restored. ``thread_id`` defaults to the saver's,
    which defaults to the run's session id or run id.

    Pass ``store`` (a `levier_runtime.session.SessionStore`) to keep the
    conversation on the runtime: the graph state is restored from it at the start
    and written back when the run pauses or completes. Without it a session run
    starts from an empty graph, because the platform no longer stores sessions.
    """
    saver = getattr(graph, "checkpointer", None)
    if saver is not None and not isinstance(saver, LevierSaver):
        saver = None

    if thread_id is None:
        thread_id = saver.thread_id if saver is not None else (ctx.session_id or ctx.run_id)

    use_context_session = bool(ctx.session_id) and bool(
        getattr(getattr(ctx, "session", None), "available", False)
    )
    # Explicit store fallback is for direct/embedding callers without a
    # capability declaration, or for callers that explicitly declared the
    # session capability. An injected store must not bypass an undeclared or
    # disabled session gate.
    capabilities = getattr(ctx, "_capabilities", None)
    session_declared = capabilities is None or "session" in capabilities
    session_store = (
        store
        if (store is not None and ctx.session_id and session_declared)
        else None
    )
    if (session_store is not None or use_context_session) and saver is not None:
        # The session's state first, so a retry's own checkpoint (loaded below)
        # still wins when both exist.
        try:
            if use_context_session:
                raw = await ctx.session.load_raw()
            else:
                raw = await session_store.load(ctx.session_id)
        except Exception as exc:  # store boundary
            await ctx.error("SESSION_STORE_ERROR", str(exc), retryable=False)
            return "failed"
        if raw:
            try:
                saver.load(raw)
            except LangGraphCheckpointError as exc:
                await ctx.error("INVALID_SESSION_STATE", str(exc), retryable=False)
                return "failed"

    resuming = bool(ctx.resume_from)
    if resuming:
        if saver is None:
            await ctx.error(
                "CHECKPOINT_UNSUPPORTED",
                "graph was not compiled with a LevierSaver, so it cannot resume",
                retryable=False,
            )
            return "failed"
        try:
            saver.load(ctx.resume_from)
        except LangGraphCheckpointError as exc:
            await ctx.error("INVALID_CHECKPOINT", str(exc), retryable=False)
            return "failed"

    config = {
        "configurable": {"thread_id": thread_id},
        "recursion_limit": max(1, int(recursion_limit)),
    }

    if resuming:
        state = await graph.aget_state(config)
        if state.interrupts:
            from langgraph.types import Command

            if getattr(ctx, "resume_value_set", False):
                value = ctx.resume_value
            elif callable(resume_value):
                value = resume_value(ctx)
            else:
                value = resume_value
            graph_input: Any = Command(resume=value)
        elif state.next:
            graph_input = None
        else:
            await ctx.error(
                "CHECKPOINT_NOT_PAUSED",
                "LangGraph checkpoint has no pending work to resume",
                retryable=False,
            )
            return "failed"
    else:
        graph_input = (input_builder or _default_input)(ctx)

    async for event in graph.astream_events(graph_input, config, version="v2"):
        await _emit_graph_event(ctx, event, include_node_output=include_node_output)

    state = await graph.aget_state(config)

    if state.interrupts or state.next:
        # `waiting` is only valid once state is saved. It is saved twice on
        # purpose: the platform copy resumes *this* run, the store copy is the
        # conversation the *next* run of the session continues from.
        if saver is None:
            await ctx.error(
                "CHECKPOINT_UNSUPPORTED",
                "graph paused without a LevierSaver, so it cannot be resumed",
                retryable=False,
            )
            return "failed"
        dump = saver.dump()
        try:
            await ctx.checkpoint(dump)
        except Exception as exc:  # checkpoint validation/transport boundary
            await ctx.error(
                str(getattr(exc, "code", "") or "CHECKPOINT_ERROR"),
                str(exc),
                retryable=False,
            )
            return "failed"
        if use_context_session:
            try:
                await ctx.session.save_raw(dump)
            except Exception as exc:  # store boundary
                await ctx.error("SESSION_STORE_ERROR", str(exc), retryable=False)
                return "failed"
        elif session_store is not None:
            try:
                await session_store.save(ctx.session_id, dump)
            except Exception as exc:  # store boundary
                await ctx.error("SESSION_STORE_ERROR", str(exc), retryable=False)
                return "failed"
        await ctx.emit_custom(
            "graph.interrupted",
            {
                "next": list(state.next),
                "interrupts": [_interrupt_payload(item) for item in state.interrupts],
            },
            schema_version="1",
        )
        return "waiting"

    if (session_store is not None or use_context_session) and saver is not None:
        try:
            if use_context_session:
                await ctx.session.save_raw(saver.dump())
            else:
                await session_store.save(ctx.session_id, saver.dump())
        except Exception as exc:  # store boundary
            await ctx.error("SESSION_STORE_ERROR", str(exc), retryable=False)
            return "failed"

    await ctx.emit_custom(
        "graph.completed",
        {"run_id": ctx.run_id, "thread_id": thread_id},
        schema_version="1",
    )
    # A graph's answer is in its state, not in a message channel, so give the
    # caller one hook to turn the final state into the run's reply.
    if final_builder is not None:
        try:
            text = final_builder(state.values)
        except Exception as exc:  # author code
            await ctx.error("FINAL_BUILDER_ERROR", str(exc), retryable=False)
            return "failed"
        if text:
            await ctx.reply(str(text))
    return "completed"


def tool_caller(ctx: RunContext) -> Callable[..., Any]:
    """Return a blocking tool caller usable inside a graph node.

    LangGraph runs sync nodes on a worker thread, where there is no event loop, so
    a node cannot simply ``await ctx.call_tool``. Create this once in ``run()``
    (where the loop exists) and close over it in your nodes:

        call = tool_caller(ctx)

        def search_node(state):
            result = call("search_places", {"city": state["city"]})
            return {"places": result.result_json if result.ok else ""}

    The call blocks that node — and only that node — until the platform answers.
    """
    import asyncio

    loop = asyncio.get_running_loop()

    def call(
        name: str,
        arguments: Any = None,
        *,
        timeout_ms: int | None = None,
        timeout: float = 120.0,
    ) -> Any:
        if isinstance(arguments, str):
            arguments_json = arguments
        else:
            arguments_json = json.dumps(
                arguments or {},
                ensure_ascii=False,
                allow_nan=False,
            )
        coroutine = ctx.call_tool(name, arguments_json, timeout_ms=timeout_ms)
        return asyncio.run_coroutine_threadsafe(coroutine, loop).result(timeout=timeout)

    return call


async def _emit_graph_event(
    ctx: RunContext,
    event: Any,
    *,
    include_node_output: bool,
) -> None:
    if not isinstance(event, dict):
        return
    metadata = event.get("metadata")
    if not isinstance(metadata, dict):
        return
    node = metadata.get("langgraph_node")
    if not isinstance(node, str) or not node:
        return
    event_type = event.get("event")
    if event_type not in {"on_chain_start", "on_chain_end"}:
        return
    step = metadata.get("langgraph_step")
    data: dict[str, Any] = {"node": node, "step": step}
    if event_type == "on_chain_start":
        name = "graph.node.started"
    else:
        name = "graph.node.finished"
        if include_node_output:
            output = event.get("data")
            if isinstance(output, dict):
                output = output.get("output")
            if _is_jsonable(output):
                data["output"] = output
    await ctx.emit_custom(name, data, schema_version="1")


def _interrupt_payload(interrupt: Any) -> dict[str, Any]:
    value = getattr(interrupt, "value", None)
    if not _is_jsonable(value):
        value = str(value)
    return {
        "id": str(getattr(interrupt, "id", "")),
        "value": value,
    }


def _is_jsonable(value: Any) -> bool:
    try:
        json.dumps(value, ensure_ascii=False, allow_nan=False)
    except (TypeError, ValueError):
        return False
    return True


def capability_names() -> Sequence[str]:
    """Return the recommended capability names as a plain sequence."""
    return LANGGRAPH_CAPABILITIES
