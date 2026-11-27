# execution

执行侧代码。Runtime SDK 负责协议与生命周期；MCP Runtime 独立运行；内置的常驻 Runtime 只有一个 React。

```text
execution/
  runtime_sdk/     Runtime SDK
                   channel / lifecycle / RunContext / events
                   optional: react / llm / tools / mcp client

  mcp_runtime/     独立 MCP Server
                   多个 Runtime 共享同一个进程和 socket

  react_runtime/   唯一内置的常驻 Runtime
                   配置 + 组合 ReactAgent；能力齐全
                   checkpoint / session / waiting / tools / 子 agent

  echo_runtime/    最小实现，只作一致性夹具
                   smoke 门禁和"最小可用 runtime"的活文档，不是产品选项

  agent_core/      可选 ReAct 循环库
                   可被 Runtime 作者复用，不是 Runtime 核心

  langgraph_runtime/ 可选 LangGraph helper 包
                     LevierSaver + run_graph，写进自己的 run() 里用，不是 daemon
```

## 三个容易混淆的定位

| 包 | 是什么 | 不是什么 |
| --- | --- | --- |
| `react_runtime` | 内置的常驻 agent runtime，声明 `checkpoint/session/waiting` | 不是唯一可写的 runtime，自定义 runtime 直接用 SDK |
| `echo_runtime` | 一致性夹具：45 行、零额外依赖，冒烟门禁用它就不必依赖模型 | 不是"二选一的另一个产品 runtime" |
| `mcp_runtime` | MCP Server，给 tool 层提供工具 | **不是** Levier daemon，不连控制面 |

`langgraph_runtime` 也不是 daemon。图执行、interrupt、图状态归 LangGraph，Levier 只提供
`LevierSaver`（把图快照接到 `ctx.checkpoint`）和 `run_graph`（把 interrupt 映射成 `waiting`）：

```python
from levier_langgraph_runtime import LANGGRAPH_CAPABILITIES, LevierSaver, run_graph

async def run(ctx):
    return await run_graph(ctx, build_graph(LevierSaver(ctx)))

Runtime.start(run, capabilities=LANGGRAPH_CAPABILITIES)
```

## 依赖方向

```text
react_runtime ────┐
echo_runtime ─────┼──> runtime_sdk
langgraph_runtime ┘

react_runtime ──> agent_core
react_runtime ──> mcp_runtime（可选共享进程）

mcp_runtime 独立运行，不依赖 SDK 或具体 Runtime。
```

`runtime_sdk` 的核心只包含 Runtime、RunContext、channel、生命周期、事件、取消、错误和工具传输。`levier_runtime.react`、`levier_runtime.llm`、`levier_runtime.tools`、`levier_runtime.mcp` 是可选 helper；Echo 不导入它们。

## 运行

```sh
# React（内置常驻 runtime）
PYTHONPATH=execution/agent_core/src:execution/runtime_sdk/src:execution/react_runtime/src \
  python -m levier_react_runtime \
  --config execution/react_runtime/react.example.yaml

# Echo（一致性夹具）
PYTHONPATH=execution/runtime_sdk/src:execution/echo_runtime/src \
  python -m levier_echo_runtime \
  --config execution/echo_runtime/runtime.yaml

# LangGraph (optional package)
pip install -e execution/langgraph_runtime
PYTHONPATH=execution/runtime_sdk/src:execution/langgraph_runtime/src \
  python -m unittest discover -s execution/langgraph_runtime/tests -v

# Shared MCP Runtime
PYTHONPATH=execution/mcp_runtime/src \
  python -m levier_mcp_runtime --socket /tmp/levier-mcp.sock
```

所有内置 Runtime 都只依赖 Runtime SDK 的协议契约；其中 React 通过可选的 `ReactAgent` 组合 ReAct 能力。

