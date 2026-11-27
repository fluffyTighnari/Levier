---
title: 内置 Runtime
status: published
description: 内置常驻的 react1，以及作夹具用的 echo1。
updated: 2026-11-27
---

内置的常驻 Runtime 只有一个：`react1`。`echo1` 是一致性夹具，不是"另一个可选 runtime"。

## 1. react1 — 唯一的内置常驻 Runtime

具备完整的运行时能力：

| 能力 | 含义 |
| --- | --- |
| `checkpoint` | 每步和暂停时保存快照 |
| `session` | 同一 session 的后续 run 带历史继续 |
| `waiting` | 模型可以主动要求人工介入，暂停后等人回答 |
| 工具 | App / global / MCP / 本地工具统一进同一个工具箱 |
| 子 agent | `ctx.agent(name)`，共享同一个事件流 |

```sh
levier run "Add 2 and 3." --runtime react1
```

需要先配置模型：

```sh
levier model connect --url ... --key ... --model ...
```

### 人在回路

模型可以调用 `ask_human` 主动暂停：

```text
模型: ask_human(question="要不要删除这 3 条记录？")
  → run 变成 waiting
App: POST /api/v1/runs/{id}/resume  {"resume": "不要"}
  → 重新派发，回答作为这次工具调用的结果，模型继续
```

- 没有 session 也能暂停：快照落在 run 域。
- 等待有上限（`workflow.waiting_timeout`，默认 24h），超时以 `timeout` 结束。

## 2. echo1 — 一致性夹具

最小实现，不调用模型，不调用工具，**不声明任何能力**。

```sh
levier run "hello" --runtime echo1
```

它存在的理由都和功能无关：

- 冒烟门禁用它跑通"提交 → 派发 → 事件 → 完成"，不需要模型 key，也不依赖外部 API；
- 它是"最小可用 Runtime"的活文档（45 行、零额外依赖）；
- 它只被"不要求任何能力"的 run 选中，本身就是能力选点的一条活体测试。

不适合验证模型或工具。

## 3. 内置 CLI

```text
levier-react-runtime --config PATH --check --print-config --version --log-level LEVEL
levier-echo-runtime  --config PATH --check --print-config --version --log-level LEVEL
```

`--print-config` 会隐藏 token。

## 4. 选择建议

| 目标 | 选择 |
|---|---|
| 常规 Agent 循环 | `react1` |
| 人在回路 / 跨轮会话 | `react1` |
| 验证整条链路（无模型） | `echo1` |
| 自定义 prompt / 工具顺序 | 自己的 `run(ctx)` |
| 图执行（LangGraph） | 可选包 `levier_langgraph_runtime` 的 `run_graph` |
| 完全不用模型 | 自己的 Runtime |

## 5. conformance

Echo 是最小 conformance 示例：它只实现 `run(ctx)` 契约，不依赖 React、LLM
或 ToolRouter。写自己的 Runtime 时可以参考它的行为。

注意别和 `levier daemon check` 混淆：那是 Go 写的协议级假 daemon，用来检查一个控制面
能不能正常握手和派发。

## 下一步

- 写 Runtime：[Runtime 核心流程](runtime-core.md)
- Context：[Context](runtime-context.md)
- 能力与放置：[实例与容量](runtime-remote.md)
