# Levier LangGraph Runtime

Optional LangGraph helpers for Levier. This package is intentionally separate
from `levier-runtime`; installing the core Runtime SDK never installs
LangGraph.

There is no driver type to inherit. Build the graph, attach a `LevierSaver`,
and call `run_graph` from an ordinary `run(ctx)` function:

```python
from langgraph.graph import StateGraph, START, END
from levier_langgraph_runtime import LANGGRAPH_CAPABILITIES, LevierSaver, run_graph
from levier_runtime import Runtime


def build_graph(checkpointer):
    graph = StateGraph(GraphState)
    graph.add_node("work", work)
    graph.add_edge(START, "work")
    graph.add_edge("work", END)
    return graph.compile(checkpointer=checkpointer)


async def run(ctx):
    graph = build_graph(LevierSaver(ctx))
    return await run_graph(
        ctx,
        graph,
        input_builder=lambda ctx: {"messages": [...]},
    )


Runtime.start(run, capabilities=LANGGRAPH_CAPABILITIES)
```

`run_graph` maps LangGraph node lifecycle to custom events, persists the
LangGraph checkpointer state through `ctx.checkpoint`, and returns `waiting`
when the graph pauses at an interrupt. It reads the graph's `checkpointer`
attribute, so the saver you compiled with is the one a resumed checkpoint is
restored into.

Resume uses the standard Levier Run resume entry point: `run_graph` detects
pending interrupts, restores the checkpoint into the saver, and continues with
`Command(resume=...)`. When the resume request carries `{"resume": ...}`, the
value arrives as `ctx.resume_value` with `ctx.resume_value_set=True` and takes
precedence over the `resume_value` fallback.

Checkpoint state is saved with or without a session. With a session the state
is shared across the runs of that session; without one it belongs to the run
and survives its retries.

`LANGGRAPH_CAPABILITIES` declares `checkpoint`, `custom_events`, `waiting`, and
`session`. `waiting` implies `checkpoint`; drop `session` only if the runtime
must never receive session runs.

`LevierCheckpointSaver` remains as an alias of `LevierSaver`.
