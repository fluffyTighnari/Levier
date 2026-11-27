# Levier Runtime SDK

The Runtime SDK is the small execution-side counterpart to the App SDK.

A runtime only needs:

```python
from levier_runtime import Context, Runtime

async def run(ctx: Context) -> str:
    await ctx.reply("hello")
    return "completed"

Runtime.start(run)
```

`Runtime.start()` needs no YAML and no explicit runtime token for a local
`levier up` stack. The higher-level `levier` package exposes the same objects
as `from levier import Context, Runtime`.

The SDK owns the RuntimeChannel, Hello, heartbeat, reconnect, Ack, event
sequence numbers, cancellation, tool-call transport, and graceful shutdown.

`RunContext` is plain Python:

- core: `runtime_name`, `run_id`, `input`, `params`, `timeouts`, `cancelled`
- optional: `model`, `tools`, `mcp_bindings`, `session_id`, `resume_from`,
  `resume_value` / `resume_value_set`
- operations: `reply`, `call_tool`, `error`; optional `emit`, `checkpoint`
- one-liners: `await ctx.toolbox()`, `await ctx.chat(...)`,
  `await ctx.invoke_all(reply, toolbox=...)`

`ctx.toolbox()` merges App, global, MCP, and Runtime-local tools into one
callable sequence. `ctx.chat()` uses the model already resolved for the Run.
`ctx.invoke_all()` dispatches model tool calls to the right source and emits
the same tool observability events.
- `ctx.logger` automatically carries run/app/runtime/attempt/trace fields
- `ctx.call_tool` automatically emits `TOOL_CALL_BEGIN` / `TOOL_CALL_END`
- uncaught `run(ctx)` exceptions become `ERROR` + a failed terminal run

## Subagents

`ctx.agent(name)` runs a second agent inside the same run. The child shares the
channel, event writer, cancel event, toolbox, and model, so it emits into the
same event stream with an `agent` marker instead of opening a second stream:

```python
async def run(ctx):
    async with ctx.agent("researcher") as sub:
        await sub.reply("looking it up")
        found = await sub.call_tool("search", {"query": "levier"})

    async with ctx.agent("writer") as sub:
        await sub.reply(f"summary: {found.result_json}")
    return "completed"
```

Entering emits `AGENT_STARTED`, leaving emits `AGENT_FINISHED`, both as custom
events, so declare `custom_events`. `ctx.subagents` is an in-memory
`SubagentRegistry` (`all()`, `running()`, `get(id)`, `as_dicts()`).

Subagents are flat and live only for this run: they cannot be resumed on their
own, and a parent checkpoint only contains what the parent chose to save. A
retried run starts its subagents from scratch.

## Runtime-local tools

A Runtime can register tools that live and execute inside its own process.
They join the same model-facing tool list, but never cross the App Gateway:

```python
from levier_runtime import Context, Runtime

async def run(ctx: Context) -> str:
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
        return {"order_id": arguments["order_id"], "status": "paid"}

    result = await ctx.call_tool("lookup_order", {"order_id": "o-1"})
    await ctx.reply(result.result_json)
    return "completed"

Runtime.start(run)
```

Register Runtime-local tools before opening `ctx.toolbox()`, `ctx.chat()`, or
`ctx.invoke()`. Names must not collide with control-plane tools. A Runtime that
advertises `RuntimeCapabilities(runtime_tools=True)` makes the capability
visible in the daemon handshake.

## Resume values

When the control plane resumes a waiting Run with an external value, the value
is available as `ctx.resume_value`, with `ctx.resume_value_set` distinguishing
an absent value from an explicit JSON `null`. This is the value a LangGraph
driver passes to `Command(resume=...)` or a custom Runtime uses to continue.

## Capabilities

A runtime advertises what it can do. Capabilities are additive: any combination
is valid and none of them excludes another. Declare them in `runtime.yaml`:

```yaml
runtime:
  name: "react1"
  capabilities: ["checkpoint", "session"]
```

or pass them where you start the runtime:

```python
from levier_runtime import Runtime

Runtime.start(run, capabilities=["checkpoint", "waiting"])
```

| Capability | Meaning |
| --- | --- |
| `checkpoint` | Save opaque state so a retried run can continue |
| `waiting` | Pause mid-run and resume after an external reply (implies `checkpoint`) |
| `session` | Keep state across the runs of one session |
| `custom_events` | Emit runtime-defined events |
| `runtime_tools` | Register tools that execute inside this process |
| `providers` | Resolve models itself; the platform withholds the provider API key |
| `sandbox` | Run inside an isolated execution sandbox |

A run asks for a subset of these, and the control plane only places it on a
daemon that advertises every one of them. The legacy `runtime.type` value is
still accepted and is translated into the equivalent set.

## Startup hooks

`run(ctx)` remains the default entry point. `Runtime.start_driver` adds an
optional `on_start`/`on_shutdown` layer for a runtime that needs to open
resources around runs:

```python
from levier_runtime import Runtime, RuntimeCapabilities


class MyDriver:
    capabilities = RuntimeCapabilities(checkpoint=True, custom_events=True)

    async def on_start(self, runtime):
        ...

    async def on_shutdown(self):
        ...

    async def run(self, ctx):
        ...
        return "completed"


Runtime.start_driver(MyDriver())
```

The driver does not replace the transport or lifecycle layer. The SDK still
owns the RuntimeChannel, heartbeat, reconnect, cancellation, events, and tool
transport. A runtime that implements its own model integration advertises
`RuntimeCapabilities(providers=True)` and uses its own provider client.

## Tests

```sh
make runtime-sdk-test
```

The suite includes the optional React/LLM/tool helpers as well as the
transport-free custom-runtime conformance test.

## Optional helpers

The SDK core does not depend on an LLM or a ReAct loop. Tool routing is built
into `ctx.toolbox()`.
Optional subpackages are included for runtimes that want them:

```text
levier_runtime.llm      provider protocol and HTTP providers
levier_runtime.tools    low-level ToolProvider interface
levier_runtime.react    ReactAgent and React checkpoint codec
levier_runtime.mcp      shared MCP Runtime client
```

`levier_runtime.react` requires `levier-agent-core`. A runtime that does not
use it does not install or import that dependency.

The MCP runtime is an independent shared process; its optional client lives at
`levier_runtime.mcp` so every runtime can reuse the same protocol implementation.

## Custom runtime example

```python
from levier_runtime import Runtime, RunContext


async def run(ctx: RunContext) -> str:
    await ctx.reply("working")
    result = await ctx.call_tool("search", {"query": "levier"})
    if not result.ok:
        await ctx.error(result.error_code, result.error_message, retryable=True)
        return "failed"
    await ctx.reply(result.result_json)
    return "completed"


Runtime.from_config("runtime.yaml").run(run)
```

The loop, model calls, and tool decisions belong to the runtime author. The
SDK only supplies the protocol, observability, cancellation, and lifecycle
baseline.
