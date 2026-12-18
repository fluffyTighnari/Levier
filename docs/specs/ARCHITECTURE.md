<!-- Levier — current architecture (normative overview). -->

# 架构（ARCHITECTURE）

| 项目 | 内容 |
|---|---|
| 状态 | 现行架构说明 |
| 适用版本 | Levier 1.0.x |
| 相关规范 | [`DESIGN.md`](DESIGN.md)、[`CONTRACT.md`](CONTRACT.md)、[`DAEMON_CONTRACT.md`](DAEMON_CONTRACT.md)、[`APP_ADAPTER_CONTRACT.md`](APP_ADAPTER_CONTRACT.md)、[`SDK_PARADIGM.md`](SDK_PARADIGM.md) |

本文描述当前实现的进程组成、代码包边界、依赖方向、一次 Run 的端到端路径与工具路径。

## 1. 进程视图

```text
App 进程               App SDK + 业务工具 + WebSocket（App Bridge）
Console 浏览器         Web UI（经 console 进程同源代理访问控制面）
levier console         SPA 静态服务 + /api 代理，独立端口 3521
控制面（levier）       HTTP/Admin API :3520、Runtime Gateway gRPC :3522、控制角色、调度、
                      事件、模型 provider、工作区、Runner 注册、Sandbox/常驻 Runtime 管理
Runner 进程            levier runner --config runner.yaml；出站连接控制面，只启动本机已批准 spec
内置 Runtime           React Runtime / 可选常驻 Runtime 容器；通过 RuntimeChannel 连接控制面
MCP Runtime            独立共享进程 :3523（TCP/Unix socket）；连接外部 MCP Server
PostgreSQL             目录、Run、任务队列、事件、会话、检查点、调用记录、配置目录的唯一事实来源
Docker（可选）         Sandbox Run 容器、工作区修订测试容器、控制面管理的常驻 Runtime 容器
```

控制面可单进程（`gateway.roles: ["all"]`）运行，也可拆成 `control` / `api` /
`runtime-gateway` / `app-gateway` 多副本角色，经由 PostgreSQL 共享状态与内部 gRPC 协作；
多副本部署下的会话归属与事件序列由 lease/epoch 与数据库约束保证。

## 2. 控制面包（`internal/`）

```text
contract/        错误码、事件/协议常量、能力词表、角色定义（无 internal 依赖）
platform/        配置、数据库、errs、id、observe、版本/时钟
state/
  register/      App / Tool / MCP / Model Provider / App-Runtime Pair 目录与密钥引用
  runstore/      Run / Event / Session / Checkpoint / Tool Invocation 持久化
  workflow/      PostgreSQL RunTaskQueue（任务租约、重试、超时、恢复）
controlplane/
  control/       调度、租约/fencing、Run 状态机、事件投影、Sandbox/常驻 Runtime 生命周期
  controlremote/ 角色间控制调用（多副本/内部 gRPC）
  controlservice/ 控制面服务装配
runtime/
  connection/    Daemon Hub / App Hub / 在线状态
  gateway/       工具网关（local/global 路由、幂等、调用记录）
  runtimegateway/ gRPC RuntimeChannel 入口
  sandbox/       Docker sandbox 与常驻 Runtime 容器管理
app/
  httpapi/       App/Admin HTTP API、App WebSocket、Console/Runner/Workspace 路由
  appgateway/    App 侧路由/连接装配
runner/          主机 Runner 协议与托管进程管理
ops/             自检、自描述、维护、工作区、Runtime 导入/初始化/助手
console/         Console 静态资源与服务代理
testing/         fake daemon/app 等测试替身
```

依赖方向保持单向；`tests/checks/check_deps.sh`（`make deps-check`）与结构检查（`make structure-check`）强制护栏。

## 3. 执行侧布局（`execution/`）

```text
execution/
  runtime_sdk/        Runtime SDK：channel/lifecycle/context/events/session/toolbox/
                      config/profile/health/testing；可选 L3：react、llm、tools、mcp、human
  agent_core/         可选 ReAct 循环库（不依赖 Levier/protobuf/MCP）
  react_runtime/      内置 ReAct Runtime（薄组合：Runtime SDK + agent_core + ProviderRouter）
  echo_runtime/       最小一致性夹具 Runtime（非产品默认）
  langgraph_runtime/  LangGraph helper（LevierSaver + run_graph，不是 daemon）
  mcp_runtime/        独立 MCP 共享进程（JSON-RPC over TCP/Unix socket）
```

App SDK（`sdk/python` + `sdk/levier`）只通过 HTTP/WS 连接控制面；Runtime SDK 只通过
RuntimeChannel gRPC 连接控制面；二者互不导入。语言绑定的完整规范见
[`SDK_PARADIGM.md`](SDK_PARADIGM.md)。

## 4. 一次 Run 的生命周期

```text
App POST /api/v1/runs
  -> handleCreateRun：校验 App 凭据/输入/配额；推导所需能力；确保 Session（有 session_id/要求时）
  -> 事务写 runs + run_tasks(RUN_DISPATCH, RUN_TIMEOUT)
  -> workflow worker claim RUN_DISPATCH
  -> control.Handle：组装 TaskAssign（模型 profile、工具 manifest、MCP bindings、超时、
     session/checkpoint/resume、trace） -> 选择声明所需能力且健康的 Runtime -> AssignRun
  -> RuntimeChannel: TaskAssign -> TaskAck -> RUN_STATUS running
  -> Runtime 执行 run(ctx)：调用模型、经 ToolCallRequest/Result 路由工具、发事件
  -> 控制面持久化事件并向 App 订阅连接推送
  -> Runtime 发 RUN_STATUS terminal 或 waiting
       terminal -> CAS 终态并取消其余任务
       waiting  -> 必须已有 checkpoint；释放容量/暂停超时，等 resume 重新入队
  -> App/Admin 可读取 Run/事件/会话事件、取消、resume
```

语义：Run 调度 at-least-once；`attempt`/`lease_epoch` 用于 fencing（旧尝试事件丢弃）；
local/global 工具可能重试执行，需要副作用的 App 应按 `invocation_id` 幂等。带 session 的
Run 内容保存在 Runtime 侧 `SessionStore`，控制面只存 Session 元数据与路由/daemon 归属。

## 5. 工具路径

```text
App local   Runtime -> ToolCallRequest -> gateway.Invoker -> AppHub -> App WebSocket
            -> local_tool_result（progress/cancel 为 v2 additive）
global      Runtime -> ToolCallRequest -> gateway.Invoker -> executor（HTTP/webhook）
MCP         Runtime -> mcp_runtime JSON-RPC -> MCP Server
            （不经过 gateway，不写 tool_invocations；Runtime 按 bindings 打开/关闭会话）
Runtime-local  Runtime 进程内直接执行（不经过网桥；scope=runtime）
```

`local/global` 调用由网关记录到 `tool_invocations`；工具事件由 Runtime SDK 统一路由单点发射
（见 `SDK_PARADIGM.md` §7.4/§7.6）。

## 6. 控制面运行面

- HTTP API/Admin API、Console 代理、健康/就绪/指标/自描述/状态/自检由 `internal/app/httpapi`
  与 `internal/ops/*` 提供；默认端口见 `levier.example.yaml`。
- 模型 Provider 由控制面目录管理（`levier model connect`/Console Models），API key 存于
  秘密配置；TaskAssign 下发解析后的 `ModelProfile`，Runtime 不持久化密钥。
- Session / Checkpoint / waiting-resume / capabilities 调度见 `DESIGN.md` 与 `SDK_PARADIGM.md`。
- Sandbox 与常驻 Runtime 容器属于控制面可选能力，由 `levier.example.yaml` 的 `sandbox`/`runtime`
  段启用，进程边界与 Docker 隔离；未启用时对应 Run 明确失败而不是无限排队。
- 主机 Runner 无入站监听；只执行本机 `runner.yaml` 已批准 spec（`kind: app/runtime/process`），
  行为边界见 [`RUNNER_BEHAVIOR_MATRIX.md`](RUNNER_BEHAVIOR_MATRIX.md)。
- Console 是独立进程/端口，同源代理控制面请求并由服务端注入 Admin 凭据；ADR 见 `docs/adr/0007-console.md`。

## 7. 契约与文档关系

| 契约 | 文件 |
|---|---|
| App HTTP API | `docs/api/openapi.yaml` |
| App WebSocket | `contracts/app-ws.schema.json` |
| RuntimeChannel gRPC | `proto/middleware/runtime/v1/runtime.proto` |
| SDK 行为/语言绑定 | [`SDK_PARADIGM.md`](SDK_PARADIGM.md) + `contracts/sdk/` |
| 配置/凭据 | [`CONFIG.md`](CONFIG.md) + `contracts/sdk/profile.md` |
| Daemon/协议冻结规则 | [`DAEMON_CONTRACT.md`](DAEMON_CONTRACT.md)、[`CONTRACT.md`](CONTRACT.md) |
