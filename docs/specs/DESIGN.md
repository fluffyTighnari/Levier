<!-- Levier — current core design. -->

# 核心设计（DESIGN）

| 项目 | 内容 |
|---|---|
| 状态 | 现行设计规范（Levier 1.0.x） |
| 范围 | 控制面核心：领域模型、状态机、调度与多副本、会话/检查点、工具/模型/MCP、Sandbox/Runner 边界 |
| 详细契约 | [`ARCHITECTURE.md`](ARCHITECTURE.md)、[`DAEMON_CONTRACT.md`](DAEMON_CONTRACT.md)、[`APP_ADAPTER_CONTRACT.md`](APP_ADAPTER_CONTRACT.md)、[`SDK_PARADIGM.md`](SDK_PARADIGM.md)、[`CONTRACT.md`](CONTRACT.md)、[`MCP.md`](MCP.md)、[`AGENT_CORE_CONTRACT.md`](AGENT_CORE_CONTRACT.md) |

本文描述当前实现的领域模型与不变量；具体协议字段/公共 API 以各契约与 `contracts/` 为准。

## 1. 目标与非目标

目标：

```text
App 通过 HTTP/WS 接入；工具留在 App 进程，业务状态由 App 持有
Runtime 通过 RuntimeChannel 接入；执行循环归 Runtime/Agent Core，控制面拥有 Run 生命周期
Run 可排队、调度、心跳、取消、超时、重试、等待/恢复、检查点恢复
本地/global 工具路由、幂等调用记录与事件持久化/回放/推送
模型 Provider 目录由控制面管理，凭据不进入 App；Runtime 按次获得模型 profile
Session 内容保存在 Runtime 侧 store，控制面保存元数据与 daemon 归属
多副本控制面通过 PostgreSQL 与角色拆分协作；ingress/网关与 Connect/Control 可独立扩展
Console（Web UI）、主机 Runner、工作区/版本与 Sandbox/常驻 Runtime 作为可选部署能力
```

非目标（当前实现不承诺）：

```text
工具 exactly-once（at-least-once，App 按 invocation_id 幂等）
业务前端/业务权限模型
MCP Server 实现（只提供共享 MCP 连接进程）
跨地域调度/多主数据库/不限规模压测指标
```

## 2. 领域模型

| 实体 | 说明 |
|---|---|
| App | 一个租户下持 App 凭据的应用身份；注册 body 名、状态、tools、mcp_refs、default runtime/binding/pairs；App 连接经 WS 提供 local 工具 |
| Run | 一次执行：输入消息、params、model、timeouts、runtime_name、required capabilities、session_id 可选、状态/attempt/fencing |
| RunTask | PostgreSQL 任务队列 `RUN_DISPATCH/RUN_RETRY/RUN_TIMEOUT/RUN_RECONCILE`，带租约/重试上限 |
| Event | 持久/临时事件，主键 `(run_id,attempt,seq)`；source `daemon/mw`；CUSTOM 带 name/schema_version |
| Session | 逻辑会话元数据（app/tenant/status/current_run_id/last_daemon_id/expires_at）；内容在 Runtime store |
| Checkpoint | Run/session 域不透明状态（≤1MiB）+ event_seq_watermark；由控制面存储、Runtime 解释 |
| Tool / ToolInvocation | App/global 工具目录与调用记录（Gateway 幂等）；Runtime-local/MCP 工具不写入 |
| ModelProvider | 模型 provider 名称/适配器/base_url/默认模型/参数与加密 secret；解析为 Run 的 ModelProfile |
| McpServer | 共享 MCP runtime 的注册定义/传输/秘密占位/allowed_tools；App 以引用声明 |
| Daemon / Runtime | Runtime 实例注册与在线状态、labels、能力、容量、版本、running_runs |
| Runner / ManagedProcess | 主机 runner 注册/心跳/desired specs 与进程状态；仅执行本地已批准 spec |
| Workspace / Revision | Runtime 工程目录编辑、不可变版本快照、diff/apply/rollback/test |
| Capability | Runtime 声明的执行能力词表：`checkpoint/waiting/session/custom_events/runtime_tools`（`sandbox/providers` 为部署 trait 兼容映射） |

## 3. Run 状态机与崩溃语义

```text
queued -> assigned -> running -> completed
   |         |         |---> failed
   |         |         |---> cancelled
   |         |         |---> timeout
   |         |         |---> waiting -> queued（resume 重新入队）
   |         +--> queued（daemon lost / reconcile / re-dispatch）
   +--> cancelled / timeout
```

- 终态不可逆；`attempt`/`lease_epoch` fencing：旧 epoch 事件/终态被丢弃，旧 daemon 被 Reconcile 取消。
- 调度语义 at-least-once；Runtime 接受 TaskAssign 后 Ack，拒绝/超时/离线由队列退避重试；
  daemon 重连必须上报 `running_runs` 供控制面对账。
- `waiting`：Runtime 必须先保存 checkpoint（否则 `WAITING_WITHOUT_CHECKPOINT`）并声明 `waiting`
  能力（否则 `WAITING_NOT_SUPPORTED`）；控制面冻结超时/容量，resume（可带 JSON 恢复值）重新入队。
- 事件：只有持久事件消耗 `seq`（per run per attempt 从 1 递增，daemon seq < 2^62，MW 事件 seq≥2^62）；
  ephemeral 事件（`MESSAGE_DELTA`）seq=0 不落库；终态/错误事件有保护缓冲，满时断连/requeue 不静默丢终态。
- 失败分类：协议错误/工具错误成结构化 `Error{code,message,retryable}`；未捕获 Runtime 异常 → `ERROR`+`failed`。

## 4. 调度、能力与多副本

- Run 请求推导所需能力（`session_id`/兼容 `runtime_type` → `session` 等）；调度器只在**声明了全部所需能力**
  的在线 Runtime 中选择，考虑容量、labels、会话绑定的 daemon（存在时）与健康心跳。
- Runtime 能力由运行代码声明（`RuntimeCapabilities`/driver，SDK 推导）并通过 Hello 上报；`runtime.type`
  仅为兼容字段。能力语义与 SDK 准入矩阵见 [`SDK_PARADIGM.md`](SDK_PARADIGM.md) §9。
- Runtime 离线/心跳超时（默认 Heartbeat 10s，失联 30s 判定）触发其 active Run 重新排队或失败。
- 多副本：`gateway.roles` 拆分 `control/api/runtime-gateway/app-gateway`；共享 PostgreSQL 与
  `gateway.instance_id`/presence lease（heartbeat/lease_ttl）；内部 gRPC 使用 `grpc.internal_addr`/
  `internal_token`；`ws_token_secret` 保证跨副本 token 校验一致；Run 队列/事件分片（`workflow.event_shards`）
  保持单 Run 顺序；App/daemon 连接按连接归属路由。

## 5. Session 与 Checkpoint

- 同一 Session 同时只允许一个活跃 Run；`current_run_id` 作为租约/派发门控；终态或 waiting-release 后释放。
- Session 内容归 Runtime 的 `SessionStore`（`memory`/`file`/自定义），控制面只在 `sessions` 保存元数据；
  Session 绑定最后持有内容的 daemon（`last_daemon_id`），后续该会话 Run 需被调度回同一 daemon 或其共享 store。
- Runtime 必须配置真实 store 才能声明 `session`；`ctx.session` 不可用抛带修复指引错误。
- Checkpoint 存储域：session Run 写 session 域（供后续 Resume/checkpoint 读取与当前会话），无 session Run
  写 run 域；控制面仅保存 bytes/watermark，不解析格式；resume 时由 TaskAssign `resume_from` 与
  `resume_value_json` 下发。
- Session 逻辑关闭（`close_session`）不删除 Runtime 文件；物理清理由 Runtime store 策略/retention 或未来协议处理。
- 详细操作规范见 [`SDK_PARADIGM.md`](SDK_PARADIGM.md) §7–§8。

## 6. 模型 Provider 与凭据

- Provider 目录（name/adapter/base_url/default model/params/secret）由控制面管理，Admin 写入密钥，
  读取/日志只给摘要；TaskAssign 按 Run 解析 `ModelProfile`（api_key/base_url/params）。App 永远看不到模型密钥。
- Runtime 的 `ctx.chat`/ProviderRouter 使用下发的 profile（Anthropic/OpenAI-compatible），provider
  路由与错误归一见 `SDK_PARADIGM.md` §7.5；`providers` 能力只是部署 trait，平台仍下发 profile。
- 模型密钥可为托管 secret 配置；缺失密钥/无效 provider 在 Run 调度或调用前给出结构化错误。

## 7. 工具路由与 MCP

- local 工具经 Gateway → AppHub → App WS，单个 invocation 只投递一个连接，App 按 `invocation_id` 幂等；
  超时/App 不可达返回 `TOOL_TIMEOUT`/`APP_UNREACHABLE`。
- global 工具由控制面 executor（HTTP/webhook）执行并记录调用；与 local 共用幂等/single-flight 与记录。
- MCP：`mcp_runtime` 独立进程（TCP/Unix socket）管理 MCP 连接/会话/`${secret:...}` 解析/allowed_tools；
  App 只声明引用，控制面解析为 TaskAssign `mcp_bindings`，Runtime 的 `ctx.toolbox()` 按 Run 开放/关闭；
  不经过 Gateway、不写 tool_invocations；工具名命名空间 `mcp__<server>__<tool>`。
- Runtime-local 工具由 Runtime 进程内执行、注册进入模型工具面，不经过网桥；scope=`runtime`。
- 详见 [`MCP.md`](MCP.md) 与 `SDK_PARADIGM.md` §7.4。

## 8. Runner、工作区与 Sandbox/常驻 Runtime

- **Runner**：`levier runner` 无入站监听，主动注册/心跳/拉取 desired state；只启动本机 `runner.yaml`
  中已批准的 spec；`kind: app` 需项目已由 `levier init` 初始化并匹配 server/app_id；`kind: process`
  为通用进程。一个 `runner_id` 每主机只允许一个进程（文件锁）。行为矩阵见 [`RUNNER_BEHAVIOR_MATRIX.md`](RUNNER_BEHAVIOR_MATRIX.md)。
- **工作区/版本**：控制面管理 Runtime 目录（`workspace.root`）与不可变版本快照；文件读写/列表经 Admin API，
  受限大小/数量/深度；修订可 diff/apply/rollback/test；工作区为源，常驻 Runtime 容器只运行某个 revision。
- **Sandbox**：`sandbox.enabled=true` 时控制面按 Run 在 Docker 拉起一次性容器（每 Run 一容器），
  容器通过指定网络回连 Runtime Gateway，使用 `LEVIER_RUNTIME_*` 身份/地址环境变量并派生 `sandbox` trait；
  支持资源/网络限制与孤儿/超龄回收；未启用时 sandbox Run 明确失败。Windows 支持 npipe Docker 端点。
- **常驻 Runtime 容器**：`runtime.enabled=true` 时管理工作区 Runtime 容器（只读挂载当前 revision/工作区，
  按 `runtime.py` 启动），含版本测试与工作区预览容器；容器生命周期与孤儿回收由控制面管理。
- 这些能力为可选部署能力，不影响基础单进程控制面 + 主机 Runner/Runtime 的最小运行形态。

## 9. 安全边界

```text
Admin token / control token 仅控制面/CLI/Console 使用，不进入 Runtime/App 业务代码
App key 只在注册/轮换时返回一次，数据库存 hash；ws_token 短期绑定 app_id
daemon token/runner token/runtime token 均为独立凭据，可文件挂载；日志/错误脱敏
模型/MCP secret 仅控制面/MCP Runtime 解析，App 不接触；Runtime 只拿到当次模型 profile 与 MCP 连接描述
Secret 文件/凭据文件 0600（POSIX 校验）；请求体/配置/契约测试与密钥扫描门禁
```

## 10. 可观测性与运维面

- `/healthz` liveness、`/readyz`（DB/依赖就绪）、`/metrics` Prometheus 指标（HTTP/run/event/tool/workflow/daemon/token）、
  `/meta`、`/status`、`/admin/logs`、`/admin/audit`、`/admin/probes` 等；请求带 `X-Request-ID`。
- Run 事件可经 HTTP 分页/WS subscribe 回放（cursor `(attempt,seq)`）；结构化日志带 trace/run/app 字段。
- 维护/清理由 `levier maintenance`/`retention` 显式启用，离线执行；备份/恢复/轮换见 [`../guides/LIFECYCLE.md`](../guides/LIFECYCLE.md)。

## 11. 已知边界与兼容

- 工具 at-least-once；严格 exactly-once 需要业务幂等键。
- 旧字段 `runtime.type`、App 注册 `multiagent` 等保留兼容，不作为新语义来源。
- 未实现/后续方向记录在 `docs/logs/plans/` 与 roadmap；当前行为以规范与测试为准。
