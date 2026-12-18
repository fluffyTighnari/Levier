# React Runtime

React 是唯一内置的常驻 Runtime，也是运行时作者可直接组合的参考实现。包本身很薄：
读配置，组合可选的 `levier_runtime.react`，然后把 `run(ctx)` 交给 Runtime SDK。
工具（含 MCP）来自 `ctx.toolbox()`。

```text
execution/react_runtime/
  react.example.yaml
  src/levier_react_runtime/
    __init__.py
    __main__.py       # 公共 CLI 外壳 + ReactAgent 组合 + ask_human 注册
```

## 它提供什么能力

| 能力 | 怎么来的 |
| --- | --- |
| `checkpoint` | 每一步和暂停时把对话快照写到 `ctx.checkpoint` |
| `session` | 同一 session 的后续 run 带着历史继续对话 |
| `waiting` | 模型调用 `ask_human` 时暂停；人的回答作为该次工具调用的结果返回 |
| 工具 | App / global / MCP 来自 `ctx.toolbox()`，本地工具来自 `ctx.register_tool` |
| 子 agent | `ctx.agent(name)`，共享同一个事件流 |

它**不声明** `custom_events`（只发标准事件），也不声明 `providers`（默认使用平台下发的模型 profile）。
`sandbox` 是部署属性，由 `runtime.sandbox.enabled`（或 `ReactAgent(sandbox=True)`）上报；能力都由运行代码派生，
不在 YAML 或环境变量里声明。

## What lives where

| Layer | Owner |
|---|---|
| RuntimeChannel, lifecycle, events, cancellation, tool transport | `levier-runtime` |
| ReAct loop, provider router, checkpoint codec | optional `levier_runtime.react` / `.llm` |
| ask-human 工具与挂起信号 | `levier_runtime.human` + `levier-agent-core` |
| Toolbox, local tool bridge, MCP client | Runtime SDK (`ctx.toolbox()`) |
| Shared MCP process | `execution/mcp_runtime` |
| Configuration and process entry point | this package |

The ReAct helper is optional. A custom runtime can use the SDK alone, or import
`ReactAgent` when it wants the same loop.

## Configuration

`react.example.yaml` 使用标准 Runtime SDK 结构；能力由 `ReactAgent.capabilities()` 按实际装配派生，不写进 YAML：

```yaml
middleware:
  address: "127.0.0.1:3522"
  auth_token: "change-me"

runtime:
  name: "react1"
  instance_id: "daemon-local-1"
  session:
    store: file
    path: /var/lib/levier/sessions
  max_concurrent_runs: 4

logging:
  level: "info"
```

能力可任意叠加、互不排斥；旧的 `type: normal|sandbox|longterm` 仅作为兼容标签保留，不再授予能力。`runtime.capabilities`（YAML 与环境变量 `LEVIER_RUNTIME_CAPABILITIES`）会被配置加载器拒绝。`waiting` 隐含 `checkpoint`。

The SDK reads `middleware`, `runtime`, and `logging`. MCP is resolved per run by
`ctx.toolbox()` from the profile or `LEVIER_MCP_RUNTIME_SOCKET`; there is no
React-specific MCP configuration.

Use the SDK environment names:

```text
LEVIER_RUNTIME_CONFIG
LEVIER_MIDDLEWARE_ADDRESS
LEVIER_MIDDLEWARE_TLS
LEVIER_RUNTIME_TOKEN
LEVIER_RUNTIME_TOKEN_FILE
LEVIER_RUNTIME_NAME
LEVIER_RUNTIME_INSTANCE_ID
LEVIER_RUNTIME_TYPE
LEVIER_RUNTIME_MAX_CONCURRENT_RUNS
LEVIER_RUNTIME_LABELS
LEVIER_RUNTIME_LOG_LEVEL
```

## 人在回路

`__main__.py` 在每次 run 里注册 `ask_human`，所以模型可以主动要求人工介入：

```text
模型调用 ask_human(question="要不要删除这 3 条记录？")
  → run 变成 waiting，快照（含待回答的调用）写入 checkpoint
App: POST /api/v1/runs/{id}/resume  {"resume": "不要"}
  → run 重新派发，回答成为该次工具调用的结果，模型继续
```

没有 session 也可以暂停：这种 run 的快照落在 run 域。等待有上限
（`workflow.waiting_timeout`，默认 24h），超时会以 `timeout` 结束而不是无限挂着。


## Install

From `execution/react_runtime/`:

```sh
uv sync --locked
```

or with the standard library:

```sh
python3 -m venv .venv
.venv/bin/python -m ensurepip
.venv/bin/python -m pip install -e ../agent_core
.venv/bin/python -m pip install -e ../runtime_sdk
.venv/bin/python -m pip install -e .
```

## Run

From `execution/react_runtime/`:

```sh
PYTHONPATH=src:../runtime_sdk/src:../agent_core/src .venv/bin/python -m levier_react_runtime \
  --config react.example.yaml --check
```

```sh
PYTHONPATH=src:../runtime_sdk/src:../agent_core/src .venv/bin/python -m levier_react_runtime \
  --config react.example.yaml
```

CLI:

```text
--config PATH       runtime YAML
--check             validate and exit
--print-config      print redacted effective config
--version           print package version
--log-level LEVEL   override logging level
```

Start the shared MCP Runtime separately when MCP bindings are used:

```sh
cd ../mcp_runtime
PYTHONPATH=src .venv/bin/python -m levier_mcp_runtime --socket /tmp/levier-mcp.sock
```

Or let `levier up` provide the local TCP endpoint through the user profile.

## Tests

```sh
make react-runtime-test
make runtime-sdk-test
```

`runtime-sdk-test` covers the optional ReAct/LLM/tool helpers; the React test
suite covers the thin CLI composition layer.
