<!-- Levier — product scope and boundary freeze (current). -->

# 产品范围与边界（SCOPE）

| 项目 | 内容 |
|---|---|
| 状态 | 现行边界规范（Levier 1.0.x） |
| 产品名 | Levier |
| 目的 | 冻结产品边界，明确谁负责什么、什么不属于产品核心 |
| 相关 | [`ARCHITECTURE.md`](ARCHITECTURE.md)、[`DESIGN.md`](DESIGN.md)、[`SDK_PARADIGM.md`](SDK_PARADIGM.md)、[`../../README.md`](../../README.md) |

本文只回答四件事：**产品是什么、包含什么、谁负责什么、什么算越界**。变更产品边界必须修改
本文；跨边界实现变更需要 ADR（`docs/adr/`）。

## 1. 一句话定义

**Levier 是 Agent Run 的控制面，并随产品提供 SDK（App/Runtime）、内置 Runtime、MCP 连接进程、
Web Console、主机 Runner 与可选 Sandbox/工作区能力。**

控制面负责 App/Runtime 注册、Run 生命周期、调度与租约、工具路由、事件持久化与推送、模型 Provider
目录、会话元数据与 Checkpoint 存储；执行循环归 App/Runtime 作者或内置 Runtime；两者通过版本化契约解耦。

Levier 不实现业务工具、不实现 MCP Server、不实现业务前端，也不把业务数据放进控制面。

## 2. 产品负责 / 不负责

### 2.1 产品负责

```text
App / 工具 / MCP 引用 / Model Provider / App-Runtime Pair 的注册与隔离
Run 创建、排队、调度、租约/fencing、重试、取消、超时、waiting/resume、检查点恢复
local / global 工具路由、幂等调用记录；MCP 引用解析为 per-Run bindings
事件持久化、分页/WS 回放、订阅游标；Admin public API 与自描述/自检/指标/健康
App 认证、短期 ws_token、Admin/Console 凭据、模型与 MCP secret 托管
PostgreSQL 状态与任务队列、多副本控制面角色（control/api/runtime-gateway/app-gateway）
App SDK 与 Runtime SDK（Python 参考实现；语言无关规范 contracts/sdk）
内置执行侧组件：Runtime SDK、Agent Core、React Runtime、Echo 一致性夹具、LangGraph helper、MCP Runtime
Web Console（独立进程/同源代理）：App/Runtime/Pair/Run/Model/MCP/Runner/Workspace 管理
主机 Runner（Beta）：执行本机 runner.yaml 已批准的 app/runtime/process spec，初始化任务与日志转发
工作区与不可变 Revision、修订测试；可选 Sandbox 容器与控制面管理的常驻 Runtime 容器
备份/恢复/轮换、维护清理（显式启用）
```

### 2.2 产品不负责

```text
业务工具实现、业务数据与业务权限模型
MCP Server 实现（只提供共享 MCP 连接与访问控制）
模型供应商自身（只保证已适配 provider 的调用与目录管理）
业务前端/业务 UI
部署平台、集群编排、服务网格（提供 Docker Compose/脚本与可选 Docker 集成）
无限规模/跨地域调度、强一致多主数据库、工具 exactly-once
```

## 3. 边界与责任矩阵

| 边界 | 内容 | 当前决定 |
|---|---|---|
| 产品边界 | 用户到底在用什么 | 控制面 + Console + SDK + 默认执行侧组件 + Runner；示例不构成承诺 |
| 进程边界 | 哪些东西跑在不同进程 | 控制面（可多副本角色）、Console、Runner、Runtime（宿主或容器）、MCP Runtime、App 独立；Sandbox 容器按 Run |
| 契约边界 | 升级时不能随便变 | App HTTP `/api/v1`（`docs/api/openapi.yaml`）、App WS v1/v2 additive（`contracts/app-ws.schema.json`）、RuntimeChannel v1（`proto/`）、SDK 规范（`docs/specs/SDK_PARADIGM.md` + `contracts/sdk/`） |
| 部署边界 | 一个部署单元 | 本地单进程/单机 Compose 为最小形态；支持独立 PostgreSQL 与多副本控制面；可选 Docker Sandbox/常驻 Runtime/Runner |

| 能力 | 负责方 | 说明 |
|---|---|---|
| Run 生命周期/调度/租约/多副本 | Levier 控制面 | 状态机、任务队列、事件投影、fencing |
| 业务工具 | App | 进程内 handler；控制面只路由/记录 |
| 工具路由/幂等 | Levier 控制面 Gateway | local/global 调用记录；MCP/Runtime-local 不走 Gateway |
| 模型循环 | Runtime 作者/内置 Runtime | 控制面提供 ModelProfile；不强制 Agent 框架 |
| 模型凭据 | Levier 控制面 | 托管 secret/目录解析；App 不接触 |
| 上下文内容（Session/Checkpoint 状态） | Runtime | Runtime store/checkpoint 字节；控制面只存元数据/搬运 |
| MCP 连接/Session/secret 解析 | MCP Runtime | 独立故障域；allowed_tools 过滤 |
| App 认证/凭据 | Levier 控制面 + CLI/SDK | App key、ws_token、轮换；SDK 只读凭据 |
| Console/工作区/Runner/容器管理 | Levier 控制面 + Console + Runner | 可选部署面；边界见 Runner 行为矩阵 |
| 事件持久化/回放/操作面 | Levier 控制面 | 多副本共享 PostgreSQL |

## 4. 默认组件、可替换契约与示例

随产品默认提供的组件（可被同契约实现替换，产品承诺开箱可用并纳入验收）：

```text
execution/runtime_sdk/   Runtime SDK（含可选 L3 helper）
execution/agent_core/    可选 ReAct 循环核心（独立契约）
execution/react_runtime/ 内置 ReAct Runtime
execution/echo_runtime/  最小一致性夹具（不是产品默认 runtime）
execution/langgraph_runtime/ LangGraph helper（不是 daemon）
execution/mcp_runtime/   共享 MCP 连接进程
sdk/python/ + sdk/levier/ Python App SDK（参考实现）
```

仅作参考/示例（不构成产品承诺）：`examples/`、`docs/guides/PLAN_EXECUTE.md` 等。
契约只来自 `contracts/`、`proto/`、`docs/api/openapi.yaml`、`docs/specs/`；**默认组件可替换，契约不能随意改。**

## 5. 非目标与演进

永久非目标见 §2.2。历史计划/阶段性未做项记录在 `docs/logs/plans/`；当前实现/未实现以
`docs/specs/` 与代码测试为准，不在本文件维护状态流水账。当前版本号与对外能力摘要见仓库 `README.md`。

## 6. 兼容性承诺

```text
App HTTP/WS、RuntimeChannel 都有版本；破坏性变更必须提升协议版本并提供迁移期
默认组件可跟随实现演进；契约先变，再改实现与文档
错误码、事件字段、WebSocket 消息类型、SDK 规范操作/能力词表都属于受控契约
```

## 7. 边界健康测试

```text
1. 换掉 App，控制面需要改吗？                         不需要（仅走版本化契约）
2. 换掉内置 Runtime 为自定义 Runtime，App 需要改吗？   不需要
3. 升级控制面，App/Runtime 只依赖版本化契约与 SDK 吗？ 是
4. 换掉 MCP Server，控制面/App 需要改吗？             不需要（重注册/引用即可）
```

## 8. 变更流程

```text
改产品边界/范围  → 修改本文并评审
改线契约         → 先改 contracts/ 或 proto/ 或 docs/api/ + 契约测试
改 SDK 语义      → 先改 docs/specs/SDK_PARADIGM.md + contracts/sdk/ + conformance fixtures
跨边界实现变更   → 先写 ADR（docs/adr/）再改代码
只改默认组件/示例 → 不影响本文件与契约（但仍需测试）
```
