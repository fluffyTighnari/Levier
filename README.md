# Levier

**English** · [中文](README.zh-CN.md)

**A run function is all you need.**

Levier is a local control plane for LLM agent runs. It schedules runs, routes tool calls, records state and events, and gives you one CLI.

It is not an agent framework. You keep the runtime loop and the app tools; Levier owns the run around them.

Current release: `1.0.0` · Python App + Python Runtime · TypeScript App + Runtime SDKs (`sdk/typescript`).

## Why it stays small

- **One runtime function.** `run(ctx)` is all a runtime implements. Decide the model calls, tool order, loop and stop condition.
- **One app entry.** Decorate tools with `@tool`; `App.run()` serves their calls and returns the results.
- **One local control plane.** Scheduling, run state, events and logs live in the CLI.
- **One machine.** Apps, runtimes, models and MCP servers can all run locally.
- **No runtime.yaml, daemon ID or gRPC.** Connect the function; Levier handles the run.

## App: `@tool` and `App.run()`

```python
from levier import App, tool

counter = {"value": 0}

@tool
def counter_add(delta: int) -> dict:
    """Add delta to the counter."""
    counter["value"] += delta
    return {"value": counter["value"]}

@tool
def counter_get() -> dict:
    """Read the counter."""
    return {"value": counter["value"]}

app = App(tools=[counter_add, counter_get])
app.run()
```

`app.run()` without a prompt is the serving lifecycle: the App stays connected
and can serve local tools for many runs. `app.run("...")` is the one-shot form:
it connects, submits that run, serves its tools, then disconnects. The console
treats the serving lifecycle as the normal resource; `levier run --with-app`
starts the same App only for the duration of one run.


<details>
<summary>Before: framework wiring</summary>

```python
from langchain.agents import AgentExecutor, create_openai_tools_agent
from langchain.tools import StructuredTool
from langchain_openai import ChatOpenAI
from langchain_core.prompts import ChatPromptTemplate

# counter_add / counter_get already exist as Python functions.
tools = [
    StructuredTool.from_function(counter_add),
    StructuredTool.from_function(counter_get),
]
llm = ChatOpenAI(model="gpt-4o", temperature=0)
prompt = ChatPromptTemplate.from_messages([
    ("system", "You are a counter assistant."),
    ("user", "{input}"),
    ("agent_scratchpad", "{agent_scratchpad}"),
])
agent = create_openai_tools_agent(llm, tools, prompt)
AgentExecutor(agent=agent, tools=tools).invoke({"input": "add 5, then read"})
```

</details>

## Runtime: one async function

```python
from levier import Context, Runtime

async def run(ctx: Context) -> str:
    tools = await ctx.toolbox()
    reply = await ctx.chat(ctx.input, tools=tools)
    await ctx.invoke_all(reply, toolbox=tools)
    return "completed"

Runtime.start(run)
```

<details>
<summary>Before: hand-written transport, schema, dispatch and loop</summary>

```text
You build and keep:
  the transport
  the tool schema
  local/MCP dispatch
  MCP connections and reconnects
  retries, errors and events
  the model loop and output stream
```

</details>

Neither side imports the other. The Runtime gets tools through `ctx`; the App serves them through `@tool`. The same `run(ctx)` works with the local scheduler or a remote runtime.

## Quick start

Linux / macOS:

```sh
curl -fsSL https://raw.githubusercontent.com/fluffyTighnari/Levier/main/scripts/install.sh | sh
```

Windows: use the [install guide](https://fluffytighnari.github.io/Levier/docs/#/levier-install).

`levier up` is the single local-stack entry point. It prepares `.env` (0600,
generating and validating local secrets), creates `data/`, builds missing
images, starts Compose, waits for `/readyz`, records the local stack in your
profile, and opens the console in a browser (use `--no-open` to skip). Use
`--build` to force a rebuild, `--no-build` to forbid builds, `--env-file PATH`
for a custom environment file, `--dry-run` to print the plan, `--mode host`
with `--runner-config runner.yaml` for host processes, and `--demo` (or
`--all`) to initialize and start the example agent.

From a source checkout, `./start.sh` (Linux / macOS / WSL / Git Bash) and
`.\start.ps1` (Windows PowerShell) are thin wrappers that locate or build the
local CLI and forward these options to `levier up`; they do not implement a
separate stack lifecycle.

```sh
levier up
levier status
```

`levier up` starts the control plane, console, MCP runtime, and the built-in
runtimes. Open `http://127.0.0.1:3521` for the console; the control plane's
`:3520` Admin API stays on loopback.

| Local service | Default port |
|---|---|
| Control plane HTTP / Admin API | `3520` |
| Web console | `3521` |
| Runtime Gateway (gRPC) | `3522` |
| MCP runtime (TCP) | `3523` |

The host runner has no inbound listener: it dials the control plane on `3520`
and the runtime-facing gRPC gateway on `3522`. Update an existing profile with
`levier up`, or point it explicitly at the new control plane with
`levier setup --server http://127.0.0.1:3520`.

To start host processes from the console, open **Runners** and use
**Generate runner.yaml**: add the host App/Runtime directories and copy or
download the generated YAML. The Console embeds the Runner and Runtime tokens in
that file automatically, so save it privately and run the one-line command shown
there. Runner host interaction is currently **Beta**; see
`docs/specs/RUNNER_BEHAVIOR_MATRIX.md` for its verified boundaries.

```sh
levier runner --config runner.yaml
```

The runner only starts specs declared locally; the console cannot submit a
command line. An App path must also be initialized with `levier init` in that
project (or through the Console's App initialization task) before its process
can start. Until then the Runner shows the spec as **Needs setup / blocked**
with the missing locator or server mismatch instead of reporting a healthy App.
Generic scripts that do not connect to Levier should use `kind: process`.
Only one `levier runner` process per `runner_id` may run on a host; a second
invocation exits with a lock error.

Connect a model, save the App sample above as `app.py`, initialize the project, and submit a run:

```sh
levier model connect --url https://api.deepseek.com --key sk-... --model deepseek-chat

levier init --runtime echo1
levier run "Add 2, then add 3, then read the counter." --with-app
```

Stop the stack with `levier down`.

## What works today

Python App SDK, Python Runtime SDK, TypeScript App + Runtime SDKs and the local CLI control plane. The TypeScript SDK covers App G0+G1 plus L3/L4 (high-level App, `@tool`, App CLI) and Runtime G0+G1 plus G2/L3 (human approvals, subagents, tool providers, ReactAgent, Runtime CLI); see [`sdk/typescript/README.md`](sdk/typescript/README.md) for its package layout, limitations and conformance results. LangGraph/CrewAI helpers, publishing and browser support remain deferred.

**Next:** Java and Go SDKs; sandbox and long-running runtimes; multi-agent runs; streaming.

## Documentation

[Five-minute setup and full reference](https://fluffytighnari.github.io/Levier/docs/)

## License

MIT. See [LICENSE](LICENSE).
