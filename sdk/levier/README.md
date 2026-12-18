# `levier` Python SDK

One import for both sides of Levier. The cross-language SDK layering, capability
grades, unified operations, and context-management rules are specified in
[`docs/specs/SDK_PARADIGM.md`](../../docs/specs/SDK_PARADIGM.md).

## App

```python
from levier import App, tool

counter = {"value": 0}


@tool
def counter_add(delta: int) -> dict:
    """Add delta to the counter."""
    counter["value"] += delta
    return {"value": counter["value"]}


app = App(tools=[counter_add])

if __name__ == "__main__":
    app.run()
```

`@tool` infers the JSON schema from type hints and the description from the
first docstring line. `App` loads credentials, the server address, and MCP refs
from the user profile, and owns the WebSocket lifecycle.

One-shot Run:

```python
app.run("Add 2, then read the counter.")
```

## Runtime

```python
from levier import Context, Runtime


async def run(ctx: Context) -> str:
    tools = await ctx.toolbox()
    reply = await ctx.chat(ctx.input, tools=tools)
    await ctx.invoke_all(reply, toolbox=tools)
    await ctx.reply(reply.content or "done")
    return "completed"


if __name__ == "__main__":
    Runtime.start(run)
```

App tool handlers can report progress with `app.progress(value)`, observe
cooperative cancellation via `app.current_call()` / `app.cancelled`, and async
handlers are cancelled at the task boundary (results map to `TOOL_CANCELLED`).
Profile/credential resolution follows the shared baseline in
`contracts/sdk/profile.md`.

`Runtime.start()` needs no YAML or runtime token for a local `levier up` stack.
`ctx.toolbox()` includes both local App tools and MCP tools; `ctx.chat()` uses
the model already resolved for the Run; `ctx.invoke_all()` dispatches each tool
call to the right source.

Session-aware runtimes can use `ctx.session` directly instead of building a
store and encoding bytes by hand, and `ctx.finish()` / `ctx.call_json()` keep
the common reply and tool-result flow short:

```python
from levier import Context, Runtime, RuntimeCapabilities


async def run(ctx: Context) -> str:
    state = await ctx.session.load(default={"messages": []})
    state["messages"].append({"role": "user", "content": ctx.input[-1].content})
    value = await ctx.call_json("lookup", {"query": ctx.input[-1].content})
    response = await ctx.chat(state["messages"])
    await ctx.finish(response.content, events=[("intent", {"intent_type": "chat"})])
    await ctx.session.save(state)
    return "completed"


Runtime.start(
    run,
    capabilities=RuntimeCapabilities(custom_events=True, session=True),
)
```

`levier runtime init --template session-chat` writes a runnable version of this
starter, and `levier_runtime.testing.RuntimeHarness` tests it offline.

For an existing web project, `levier app init --name <app> --template
fastapi-bridge` writes a framework-agnostic `levier_bridge.py` scaffold with
`LevierBridge.start/chat/close` around `levier.App`; `app.start()` and
`app.close()` are also available directly on `levier.App`. Existing files are
never overwritten.

## Install from the repository

```sh
python -m pip install -e ./sdk/python -e ./execution/runtime_sdk -e ./sdk/levier
```
