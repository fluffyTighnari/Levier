<!-- Levier — TypeScript SDK 实施清单。 -->

# TypeScript SDK 待改动清单

| 项目 | 内容 |
|---|---|
| 状态 | Baseline v1.0 完成（App G0+G1+L3/L4、Runtime G0+G1+G2/L3；发布 / LangGraph/CrewAI 可选 helper 延期） |
| 基线 | `main` @ `d8c39df`（VERSION `1.0.0`） |
| 规范来源 | `docs/specs/SDK_PARADIGM.md`（Baseline v1.0）及 `contracts/sdk/` |
| 范围 | TypeScript App SDK 与 Runtime SDK（G0/G1 基线 + App L3/L4 + Runtime G2/L3 human/子代理/tools/ReactAgent/CLI） |
| 本次不做 | **发布部分保留不做**：npm 发布、release workflow、发布产物与发布文档暂不实施 |
| 备注 | 审查时工作区已有 `console/` 未提交改动，不属于本清单范围，勿混入 TS SDK 提交 |
| 首版边界 | Baseline v1.0：App G0+G1+L3/L4（高层 App/`@tool`/CLI/worker tools）；Runtime G0+G1+G2/L3（human/审批、完整子代理、tools provider、ReactAgent、CLI、`llm/`/`mcp/`/`testing`）；D13 扩展 `proto/` 工具字段并重生成 Go/Python/TS 生成物；D8 显式 worker + Node inline 兼容条款；发布不做；LangGraph/CrewAI helper 可选延期；不改 `openapi.yaml`/console 生成物 |
| console 基线 | 起始状态快照：`git diff -- console \| git hash-object --stdin` = `e1d63309dc691c79176dcdc374a7977cc3a10688`；status hash = `cd1880594b0e2fdcff021f8e7b388927d03ee191`；验收只比较新增改动 |
| 完成验证 | 2026-12-25 Baseline v1.0：TS 45 files / 259 tests / conformance 45/45（0 skipped）/ typecheck/build/check-generated/check:proto/boundary OK；contract 9 tests；Python sdk/python 44（1 skip）、sdk/levier 5、runtime_sdk 226（4 skip）、react_runtime 5、agent_core 19；Go test ./... / go vet 通过；make proto-lint/proto-check/contract-check/cli-check/structure-check/secrets-check/scripts-check 通过；console 基线 hash 未变；openapi/console 生成物/发布文件零改动；版本 1.0.0 与 tag 未变。工作区改动未提交，由后续提交处理 |

> 本清单是 TypeScript SDK 实施的唯一跟踪入口。完成一项后勾选并记录验证结果；提交/PR 在后续提交时补充；
> 规范语义以 `docs/specs/SDK_PARADIGM.md` 为准，本文件只列工程改动项，不复制规范正文。
> 子代理审核后的最终执行路径见 `docs/logs/plans/TYPESCRIPT_SDK_ACCEPTANCE.md`。

---

## 0. 必须遵守的边界

- [x] App SDK 与 Runtime SDK 可分别独立安装/引入，禁止互相导入。
- [x] App-only 安装不得引入 gRPC / protobuf / LLM / MCP 等可选依赖。
- [x] 核心导入不得急切加载可选依赖（gRPC、YAML、LLM、MCP 客户端等）。
- [x] L2 核心禁止导入 L3/L4；依赖方向严格为 `L4 → L3 → L2 → L1 → L0`。
- [x] 不新增未登记在 `contracts/sdk/` 的能力名或操作名。
- [x] 不在 `sdk/typescript/README.md` 复制/改写规范正文，只写安装、包名、命名风格、G0/G1 实现清单、跳过的 G1 操作与 L3 差异。
- [x] 所有跨语言错误保留 `code` / `message` / `retryable` / `request_id` / `details` 语义。
- [x] 输入校验失败统一映射 `INVALID_ARGUMENT`；运行时错误映射规范错误码。
- [x] 线上 `arguments_json` / `result_json` 字符串在 L0/L1 边界转换一次，业务层操作对象。
- [x] profile 解析严格遵循 `contracts/sdk/profile.md`，不复用/导入 Python 实现。

---

## 1. 待决策项（阻塞实现，需先拍板）

| 编号 | 决策项 | 备选/建议 | 结论 |
|---|---|---|---|
| D1 | 包布局与包名 | 按规范 §3.4 建立 `sdk/typescript/{app,runtime,tests,conformance,README.md}`；npm 包名 `levier-app` / `levier-runtime`，workspace 根 `private:true`；首版不建独立 `levier` 门面包 | 已拍板 |
| D2 | Node 最低版本 | Node `>=22`；使用内置 `fetch`/`WebSocket`/`AbortController`/`AsyncLocalStorage`，不引入 `ws`/`undici`；不兼容 Node 20 | 已拍板 |
| D3 | 模块与构建 | ESM-only（`"type":"module"`）、`tsc` + `NodeNext`、输出 `dist` + `.d.ts`；用 `exports` subpath 隔离可选模块；不做 CJS 双产物 | 已拍板 |
| D4 | 包管理与测试 | npm workspaces 置于 `sdk/typescript/`；提交 `package-lock.json`；vitest + strict TS；App 零运行时依赖；Runtime 运行时 `@grpc/grpc-js`、`yaml`（惰性加载），以及 ts-proto 生成代码所需的 `@bufbuild/protobuf` 运行时编解码库 | 已拍板 |
| D5 | 协议代码生成 | 方案 A：`buf` + 固定版本 `ts-proto` 静态生成；固定选项对齐 snake_case JSON：`forceLong=string`、`snakeToCamel=false`（字段与 JSON 保持 snake_case）、`outputServices=grpc-js`、`esModuleInterop=true`、import 后缀对齐 ESM；**消息/枚举与 gRPC service stub 分离文件**，service stub 仅在 channel 中动态加载；生成物放 `sdk/typescript/runtime/src/gen`，更新 `buf.gen.ts.yaml`/`Makefile`/CI；不用 runtime proto-loader | 已拍板 |
| D6 | OpenAPI 类型来源 | SDK 内 `openapi-typescript` 生成 `sdk/typescript/app/src/generated/openapi.ts` 并提交；`check-generated` 校验；禁止 import console 生成物；本阶段不改 `openapi.yaml` | 已拍板 |
| D7 | App/Runtime 共享 L1 类型 | 不抽共享包；App/Runtime 各自维护对外类型并用 canonical schema/fixture 测试断言；禁止跨包导入 | 已拍板 |
| D8 | 同步/异步 handler 语义 | handler 接受 `T \| Promise<T>`；App 提供显式 `execution: "worker"` 有界 worker 池，Runtime 同步自包含 handler 走有界 worker 池；async 留主循环/闭包 inline 兼容边界与限制在 SDK_PARADIGM.md §6.3/§7.4 及 README 声明 | 已拍板（Baseline v1.0 更新） |
| D9 | L3/G2 范围 | Baseline v1.0 已实现 App 高层门面/`@tool` schema 推断/App CLI 与 Runtime human、完整子代理、tools provider、ReactAgent、Runtime CLI；LangGraph/CrewAI helper、provider traits、sandbox 部署与并行多智能体编排按可选延期 | 已拍板（Baseline v1.0 更新） |
| D10 | `runtime.yaml` YAML 解析 | 使用 `yaml` 依赖并动态 import 惰性加载；严格校验未知字段/非法类型 → `ConfigError(CONFIG_ERROR)`；`loadRuntimeConfig`/`Runtime.from_config` 为 async | 已拍板 |
| D11 | npm 发布策略 | **本次保留不做**（后续另行处理）：`npm-publish.yml`、Trusted Publishing / `NPM_TOKEN`、npm 包名可用性检查 | 延期 |
| D12 | 浏览器支持 | 仅 Node；不提供 browser-safe 入口；README 说明文件凭据/Unix socket/gRPC/WebSocket 依赖 | 已拍板 |
| D13 | `Message` 扩展字段 / L1 字段命名 | Baseline v1.0 扩展 `proto/middleware/runtime/v1/runtime.proto`：`ChatMessage.tool_call_id/tool_calls`、`ToolCall` message、`ToolManifest.timeout_ms`，并重生成 Go/Python/TS 生成物；保留 `tests/contract/envelopes_legacy.json` 旧格式兼容；TS/Python/Go 全链路保留 tool 字段；TS 公共模型仍按 canonical schema 命名（`ToolSpec.input_schema` 对象、`input_schema_json` 仅线字段） | 已拍板（Baseline v1.0 更新） |
| D14 | `waitRun` 超时错误 | 固定为 `WaitTimeoutError extends LevierError`，`code="TRANSPORT_ERROR"`,`retryable=true`，并在 README/测试固定 | 已拍板 |
| D15 | OpenAPI `/ws` 文档漂移 | 本次不修改 `openapi.yaml`/console 生成物；作为独立后续项记录在 README/清单 | 延期 |

---

## 2. 契约漂移与前置修正

- [x] 确认并落地 `Message.tool_call_id` / `Message.tool_calls` 的线上承载（D13 已扩展）：`proto/` 新增 `ChatMessage.tool_call_id/tool_calls`、`ToolCall` 与 `ToolManifest.timeout_ms`，重生成 Go/Python/TS 生成物；TS/Python/Go 全链路保留字段，canonical schema 新增 `Credentials`/`RunRef`/`Checkpoint`/`Error.request_id`，旧 v1 envelope 由 `tests/contract/envelopes_legacy.json` 覆盖。
- [x] 记录 `docs/api/openapi.yaml` `/ws` 描述漂移（结论 D15）：当前写 protocol v1，但 schema/Python 使用 protocol 2 协商；本次不修改 `openapi.yaml`/console 生成物，作为独立后续项。
- [x] 明确 TS 公共模型字段命名（结论 D13）：canonical schema 使用 `input_schema` 对象，Python Runtime 使用 `input_schema_json` / 线上字符串；TS 对外类型按 canonical schema，仅边界转换一次。
- [x] 明确 `examples/node_counter_agent/serve.mjs` 不作为实现基础：它不发送 `hello`、不处理 v2 协商、无重连/进度/取消，只能作为最小线格式参考。
- [x] 如需调整规范正文或 `contracts/sdk/*`，按 §11.3 基准修改流程同步 fixtures / 参考实现 / 生成物 / 文档。

---

## 3. TypeScript 仓库骨架

### 3.1 根目录与公共配置

- [x] 新建 `sdk/typescript/README.md`（安装、包名、命名风格、G0/G1 清单、跳过的操作、L3 差异、conformance 运行结果）。
- [x] 新建 `sdk/typescript/package.json`（workspaces、脚本：typecheck/test/build/check-generated 等）。
- [x] 新建 `sdk/typescript/package-lock.json` 并提交。
- [x] 新建 `sdk/typescript/tsconfig.base.json`（strict、ES2022/NodeNext 或选定配置）及各包 `tsconfig.json`。
- [x] 新建 `sdk/typescript/vitest.config.ts`（如需）。
- [x] 新建 `sdk/typescript/.gitignore` 或在根 `.gitignore` 覆盖 `node_modules/`、`dist/`、`coverage/`。
- [x] 按 D1/D3 新建包目录：
  - [x] `sdk/typescript/app/`（App SDK 源码/包）
  - [x] `sdk/typescript/runtime/`（Runtime SDK 源码/包）
  - [x] `sdk/typescript/tests/`（共享/行为/集成测试；或说明如何与各包 tests 分工）
  - [x] `sdk/typescript/conformance/`（消费 `contracts/sdk/conformance` 的 TS runner）
- [x] 确认不会把 `sdk/typescript/node_modules`、`dist`、本地凭据纳入 git。

### 3.2 App SDK 期望模块布局（按 §3.2）

- [x] `sdk/typescript/app/src/` 下建立：
  - [x] 公共入口与导出清单（包根可导入）
  - [x] `errors`（`LevierError`、`HTTPError`、`TransportError`、`ProtocolError`、`AppInactiveError`、`ToolExecutionError`、`ToolCancelledError`、`CredentialsError` 及规范 code/retryable）
  - [x] `profile` / `_profile_resolution`（`profile.md` 规则的 TS 实现）
  - [x] `credentials`（`Credentials`、`Secret`、加载/校验/保存、POSIX 0600、`~` 展开）
  - [x] `http`（传输抽象、`LevierClient`、响应/错误解码、输入校验）
  - [x] `websocket`（App Bridge 连接：Node 内置 WebSocket 或选定实现）
  - [x] `app`（`LevierApp` 生命周期、注册、工具分发、取消/进度、`ToolCallContext`）
  - [x] `tools`（`ToolSpec` / handler 类型 / 低层注册）
  - [x] `cli`（L4 App CLI：`runCli`/`run_cli`/`LevierApp.runCli`，flags/help/version/check/print-config 脱敏/退出码）
  - [x] `facade`（L3 高层 `App` + `tool()` + schema 推断；独立 `levier` meta 包仍延期）

### 3.3 Runtime SDK 期望模块布局（按 §3.3）

- [x] `sdk/typescript/runtime/src/` 下建立：
  - [x] 公共入口与导出清单（`Runtime`、`RunContext`/`Context`、`RunFunction`、`RuntimeConfig`、`MiddlewareConfig`、`loadRuntimeConfig`、`RuntimeCapabilities`、`RuntimeDriver`、`Toolbox`、`Tool`、`ToolResult`、`ToolCall`、`ToolCallError`、`ToolSpec`、`Message`、`ModelConfig`、`Timeouts`、`McpBinding`、`SessionHandle`、session/error 类型、`Subagent*` 等）
  - [x] `types`（唯一 L1 模型定义，字段对齐 canonical schema）
  - [x] `errors`（规范错误与 code）
  - [x] `profile` / `_profile_resolution`
  - [x] `config`（`runtime.yaml` / env / profile 默认与校验，禁止 `runtime.capabilities`）
  - [x] `channel/`（gRPC RuntimeChannel 客户端、envelope 编解码、重连、心跳、出站队列）
  - [x] `events`（EventWriter：seq、delta 合并、checkpoint、终态保证）
  - [x] `context`（`RunContext`、Toolbox 路由、`SubagentContext`、logger）
  - [x] `manager`（TaskAssign/Ack/Cancel/Reconcile、并发与生命周期）
  - [x] `runtime`（进程生命周期、能力合并、Health 接入）
  - [x] `driver`（`RuntimeCapabilities` / `RuntimeDriver` / 能力推导与准入）
  - [x] `session`（`SessionStore`、`MemorySessionStore`、`FileSessionStore`、`from_config`、`SessionHandle`）
  - [x] `toolbox`（统一工具面与工具路由）
  - [x] `health`（`/healthz` `/readyz`）
  - [x] `testing`（`RuntimeHarness`、`FakeTool`、`ScriptedModel`；独立模块，不被包根急切加载）
  - [x] `llm/`（可选：OpenAI-compatible + Anthropic provider、ProviderRouter、流式 delta；不随核心导入加载）
  - [x] `mcp/`（可选：共享 MCP Runtime JSON-RPC over Unix socket/TCP 客户端）
  - [x] `human`/`react/`/`tools/` L3/G2 模块（`levier-runtime/{human,tools,react}` 子路径，根导入惰性）
  - [x] `cli`（L4 Runtime CLI：`levier-runtime/cli` `runCli`/`run_cli`）

---

## 4. 协议与生成物

### 4.1 Protobuf / gRPC

- [x] 按 D5 增加 TS 生成配置（如 `buf.gen.ts.yaml`）或 proto 加载方案。
- [x] 生成物加入仓库并带 "Code generated / DO NOT EDIT" 标记，或明确不入库时的构建步骤。
- [x] 更新 `Makefile`：
  - [x] `proto` 目标生成 TS（若采用生成方案）。
  - [x] `proto-check` 覆盖 TS 生成物：先运行 `node sdk/typescript/scripts/check-proto.mjs` 与已提交生成物比对，再重新生成并 `git diff --exit-code -- gen execution/runtime_sdk/src`（TS 生成物未跟踪时由前一步 stale check 保障）。
- [x] 更新 `.github/workflows/ci.yml` 的 `proto` job：安装 TS 生成插件/buf 依赖并校验。
- [x] TS Runtime 解析 `tests/contract/envelopes.json` 的协议 golden（Envelope 字段、oneof、64 位整数等 JSON 映射语义）。
- [x] 验证 TS Runtime 能加载/使用生成的 `middleware.runtime.v1` 类型（双向流 `RuntimeService.Channel`）。

### 4.2 OpenAPI / App WS

- [x] 按 D6 在 SDK 内生成/维护 HTTP API 类型，并加入 stale check。
- [x] 为 `contracts/app-ws.schema.json` 增加 TS 侧协议类型/测试（hello、hello_ack、subscribe、local_tool_call/result/progress、cancel、event、run_completed、caught_up、ping/pong、error）。
- [x] 使用 `sdk/python/tests/fixtures/*` 及 `contracts/app-ws.schema.json` 验证 TS 消息形状（或补充共享 golden）。

---

## 5. App SDK 实现清单

### 5.1 G0（必须）

- [x] 凭据/profile 解析优先级与 `profile.md` 一致：
  - [x] profile 路径按 `LEVIER_HOME` / Windows / macOS / XDG 规则。
  - [x] 扁平 YAML 解析（BOM、CRLF、引号转义、坏行忽略、后写覆盖）。
  - [x] 凭据路径、server、MCP refs 的完整优先级与环境变量覆盖。
  - [x] 项目 `.levier.json` 仅接受 JSON object。
  - [x] 凭据字段校验、`credential_version`、server 去尾 `/`、POSIX 0600、错误码 `CREDENTIALS_ERROR`。
  - [x] `Secret` 不通过 `toString`/`toJSON`/日志泄漏，仅显式 `reveal()`。
- [x] 低层 `LevierApp` 构造：校验 `LEVIER_APP_ID` 与凭据 `app_id` 一致；支持 credentials/server/transport/logger/on_event/mcp_refs 等注入。
- [x] HTTP 客户端：
  - [x] Bearer 鉴权、JSON 编解码（`allow_nan=false` 等价）、请求超时与传输错误映射。
  - [x] `GET /api/v1/apps/{id}`、`POST /api/v1/apps`（空 tools 不覆盖、mcp_refs）。
  - [x] `POST /api/v1/ws-token` 响应严格校验（ws_url/ws_token/expires_in）。
  - [x] `POST /api/v1/runs` 返回 202 校验 run_id/status，支持 `Idempotency-Key`。
  - [x] `GET /runs/{id}`、`GET /runs/{id}/events`、`POST /runs/{id}/cancel`、`POST /runs/{id}/resume`。
  - [x] `HTTPError` 保留 status/code/message/retryable/request_id/details。
- [x] `run.submit` 输入规范化：
  - [x] prompt / messages 互斥；空 prompt/messages 拒绝。
  - [x] messages 必须是消息对象序列，拒绝顶层 object/string/bytes；role 非空字符串、content 存在且为字符串、name 若存在为字符串。
  - [x] 请求体：`input`、`params` 合并 `max_steps`、`timeouts`、非空才发送可选字段。
  - [x] 通过 `contracts/sdk/conformance/messages.json` 全部 10 例；错误映射 `INVALID_ARGUMENT`。
- [x] 工具声明与分发：
  - [x] 低层 `tool(name, {description, schema, timeout_ms})` 注册；拒绝空名/重复名/非正 timeout/非 JSON schema。
  - [x] `local_tool_call` 校验 `msg_id`/`invocation_id`/`arguments_json` 为 JSON object。
  - [x] 未知工具 `TOOL_NOT_FOUND`；参数解析失败 `TOOL_EXEC_ERROR`；结果 JSON 序列化失败 `TOOL_EXEC_ERROR`；`ToolExecutionError` 保留 code/retryable。
  - [x] 回包 `correlation_id = msg_id`、`invocation_id` 原样、v2 `idempotent: true`。
  - [x] 重复活跃 `invocation_id` 拒绝且不覆盖旧调用。
  - [x] 读循环不被 handler 阻塞；多个在途调用并发。
- [x] App Bridge 生命周期：
  - [x] 连接顺序：校验 active → 注册工具 → 取 ws-token → 建 WS → 发送 hello。
  - [x] hello 携带 tools 清单、protocol/protocol_version=2、client/version、capabilities、可选 resume_cursor/runner_id/spec_name。
  - [x] capability 协商：`tool_call_v2`、`tool_progress`、`tool_cancel`、`idempotent_result`、`resume_cursor` 按实际实现逐项声明。
  - [x] 处理 `hello_ack`（protocol/connection_id/capabilities/heartbeat_interval_ms），记录 connected 并重发待订阅。
  - [x] 所有 WS 写串行化；ping/pong；读超时按 ping_interval 发 ping。
  - [x] 断线指数退避 0.5s..30s 含抖动；鉴权/权限/未激活（400/401/403/404/409/AppInactiveError）直接失败不重试。
  - [x] 收到 event 记录 cursor；重连 subscribe 携带 last_attempt/last_seq；run_completed 清除 cursor。
  - [x] 未知消息类型/可选字段忽略不崩溃；`ping` 回 `pong`；`error`/`caught_up` 转发 on_event。
  - [x] `serve`/`run()`、`start(timeout)`/`close()`/`stop()`/`wait_connected(timeout)`、可重启、停止时关闭 WS 并取消在途调用。
  - [x] `idle_timeout` 在有在途调用时暂停；`max_calls` 等在途 worker 发完结果后退出。
- [x] Run 客户端操作：
  - [x] `submitRun` / `getRun` / `waitRun` / `getEvents` / `listEvents` / `cancelRun`。
  - [x] `waitRun` 终态集合 `{completed, failed, cancelled, timeout, waiting}`；超时统一抛 `WaitTimeoutError`（`code="TRANSPORT_ERROR"`, `retryable=true`，见 D14）。
  - [x] 事件分页参数 `after_attempt`/`after_seq` 非负整数，`limit` 1..1000；返回 `events` / `caught_up` 等完整投影。
  - [x] `listModelProviders`、`toolsManifest`。
- [x] 错误类型与映射：基类含 code/message/retryable；所有传输/协议/HTTP 错误规范映射。

### 5.2 G1（标准）

- [x] 上下文操作：
  - [x] `listSessions(limit 1..1000)` → `GET /api/v1/sessions?limit=`
  - [x] `getSession(id)` → `GET /api/v1/sessions/{id}`
  - [x] `listSessionEvents` / `getSessionEvents` → `GET /api/v1/sessions/{id}/events?after_attempt&after_seq&limit`
  - [x] `closeSession(id)` → `POST /api/v1/sessions/{id}/close`
  - [x] `rotateSession(id="", close=true)`：旧 id 非空且 close 先 close（错误原样抛出），返回 32 位不透明新 id；不得声称删除 Runtime 内容。
  - [x] 所有 session_id 非空字符串校验（rotate 允许空但非字符串拒绝）。
- [x] `pendingRequest(runId)` / `describePendingRequest(events, runId)`：
  - [x] 分页读取直到 `caught_up`。
  - [x] 遍历 `TOOL_CALL_BEGIN`/`TOOL_CALL_END`；`error_code == TOOL_APPROVAL_REQUIRED` 记为 permission；否则返回最后未关闭工具调用为 question。
  - [x] question 从参数 `question/prompt/reason/message` 提取；无可识别调用返回 `kind="question", tool=""`。
  - [x] 通过 `context_operations.json` 的 pending 用例。
- [x] 工具进度/取消：
  - [x] `progress(value)` 发送 `local_tool_progress{correlation_id, invocation_id, run_id?, progress_json}`；不可序列化/断线失败不影响最终结果。
  - [x] `currentCall()` 返回 `invocation_id/run_id/correlation_id/cancelled/wait(timeout)`，异步上下文不串台（AsyncLocalStorage/等价机制）。
  - [x] `cancel` 消息设置取消标志并取消异步任务；结果无论返回值/异常统一 `TOOL_CANCELLED`。
  - [x] 断线/重连/停止取消全部在途调用；停止后不再启动新异步循环。
  - [x] 同步 handler 协作式取消约束文档化（按 D8）。
- [x] 高层 L3 门面：
  - [x] `App` 构造：tools、mcp refs、runtime、credentials、server、logger、on_event，以及 Run/Session/context 全量转发与 snake_case 别名。
  - [x] `tool()` 注册与 schema 推断（显式 schema 优先，源码参数/默认值 best-effort，JSDoc 仅 header 源码；无法推断生成空 schema + `additionalProperties:false`）。
  - [x] `app.run(prompt, opts, onWait)` 临时启动服务→提交→等待/自动回答 `on_wait`（permission bool→`{approve}`）→输出最终 `MESSAGE_COMPLETED`→关闭连接；无 callback 时按 waiting 原样返回；失败清理。
  - [x] 高层与低层保持相同错误/状态语义，不新增第二套状态。
- [x] L4 App CLI：`runCli`/`run_cli`/`LevierApp.runCli`/`App.runCli` 参数、`--credentials`/`--server`/`--mcp-ref`/`--max-calls`/`--idle-timeout`/`--ping-interval`/`--reconnect-*`/`--config`/`--log-level`、`--help`/`-h`、`--version`、`--check`、`--print-config` 脱敏、配置/凭据错误 stderr 与非零退出码。
- [x] App D8 worker：显式 `ToolOptions.execution:"worker"` 有界 worker 池（默认 4），SAB 取消、MessagePort 进度、`dist/worker.js`、cleanup/close 等待；inline 同步 handler 限制声明于 README/§6.3。

---

## 6. Runtime SDK 实现清单

### 6.1 G0（必须）

- [x] 配置与 profile：
  - [x] `runtime.yaml` 加载与严格校验（未知字段/非法类型 → `ConfigError(code=CONFIG_ERROR)`）。
  - [x] 环境变量覆盖清单（`LEVIER_MIDDLEWARE_*`、`LEVIER_RUNTIME_*`、`LEVIER_SESSION_*`、`LEVIER_HEALTH_ADDRESS` 等）优先级正确。
  - [x] 无配置文件时由用户 profile 推导本地默认：middleware.address、runtime.name、runtime_token、mcp_socket。
  - [x] 禁止配置/YAML/env 声明 `runtime.capabilities` / `LEVIER_RUNTIME_CAPABILITIES`。
  - [x] `runtime.session.store`（none/memory/file）+ path 校验与相对路径按配置目录解析；声明 `session` 必须有真实 store。
  - [x] `runtime.type` 兼容标签不替代能力；`sandbox.enabled` 推导 `sandbox` trait。
- [x] `RuntimeChannel` 客户端：
  - [x] 单一双向 gRPC 流 `RuntimeService.Channel`；首条消息 `Hello` 字段齐全（daemon_id/runtime_name/auth_token/runtime_type/max_concurrent_runs/version/labels/capabilities/running_runs）。
  - [x] 心跳默认 10s；出站队列控制消息（Ack/结果/心跳）优先于事件流；有界队列（control 64/event 256 可配置，满时拒绝/丢弃最旧并告警，写失败重新入队，重连保留 control）。
  - [x] 首次连接/初始 Hello 失败直接返回 `TransportError` 不重试，仅已建立连接断线后指数退避（初始 1s、最大 30s 含抖动；稳定 ≥5s 后重置）；Hello 写入成功才 connected/readyz 200。
  - [x] envelope 编解码、correlation_id 请求/响应、64 位整数/bytes 映射正确。
- [x] Manager 与生命周期：
  - [x] `TaskAssign` 校验：envelope.run_id==assign.run_id、run_id/app_id 非空、attempt/lease_epoch>=1、非 draining、resume_value_json 合法 JSON。
  - [x] 校验失败或容量满发送 `TaskAck{accepted:false,reason}`；重复同 epoch 活跃 run ack accepted 不重复执行；不同 epoch 活跃 run 拒绝。
  - [x] `TaskAck.accepted=true` 后才创建 RunContext 并发送 `RUN_STATUS running`；`handleTaskAssign` 串行化 ack/预占，pending 不同 epoch 拒绝、容量边界仅执行一次。
  - [x] `Cancel` / `Reconcile.cancel_run_ids` 设置取消事件并取消执行任务；close 等待忽略取消的 runner 清理；terminal 后迟到持久事件拒绝并记录 warn。
  - [x] `run(ctx)` 返回 `completed/failed/cancelled/waiting`；非法返回值按 `INVALID_RUNTIME_STATUS`+failed 处理。
  - [x] 未捕获异常 → 发 `ERROR(code=RUNTIME_ERROR,retryable=false)` + terminal failed；取消 → terminal cancelled 不再发 ERROR。
  - [x] terminal 后不发持久事件；恰好一个 terminal `RUN_STATUS`。
  - [x] 执行结束关闭 toolbox/MCP 会话并移除活跃 run。
  - [x] `Runtime.start` / `Runtime.from_config(...).run/serve/serve_driver` 与信号/优雅停机可用。
- [x] EventWriter：
  - [x] 持久事件每 attempt 从 seq=1 递增不跳号（发送成功后才推进 seq，失败不消耗）；ephemeral seq=0；按 `message_id` 分桶合并 delta。
  - [x] envelope 携带当前 run_id/attempt/lease_epoch。
  - [x] 事件类型固定枚举与 payload 必填字段（RUN_STATUS/MESSAGE_COMPLETED/TOOL_CALL_BEGIN/END/USAGE/ERROR/CHECKPOINT_SAVED/CUSTOM 等）。
  - [x] MESSAGE_DELTA 合并策略（默认 50ms 或 256 字符 flush；其他持久事件前 flush）。
- [x] RunContext（G0 基础）：
  - [x] 只读标识 `runtime_name/run_id/app_id/attempt/trace_id/started_at`。
  - [x] `input: Message[]` 保持顺序；`params`、`model`、`tools`、`mcp_bindings`、`timeouts`。
  - [x] `cancel_event`/`cancelled`/task 取消信号（AbortController/等价）。
  - [x] `reply(text, role)` 发 MESSAGE_COMPLETED；`error(code,message,retryable,data)` 发 ERROR。
  - [x] 结构化 logger 自动带 run_id/app_id/runtime_name/attempt/trace_id。
  - [x] `closeToolbox` 幂等清理。
- [x] 工具路由（G0 基础）：
  - [x] 统一工具路由 `callTool`：支持对象/JSON 字符串参数；非法参数错误映射；结果 `ToolResult`。
  - [x] `tool.call` 事件单点发射 `TOOL_CALL_BEGIN/END`，字段与 `tool_scope` 合约一致。
  - [x] 工具来源合并顺序：控制面（local/global）→ Runtime-local → MCP；同名优先级与冲突处理。
- [x] 能力声明模型：
  - [x] `RuntimeCapabilities` / `RuntimeDriver` / `driver_capabilities` 等价实现，支持属性/mapping/能力名序列。
  - [x] 未知能力名映射 `INVALID_ARGUMENT`；`waiting` 规范化自动补齐 `checkpoint`。
  - [x] 严格（非空声明）、显式空声明（严格空集合）、未声明（legacy 宽松）三种准入模式语义正确。
  - [x] 上报能力来自运行代码与部署 trait，不从 YAML/env 读取。
- [x] 协议 golden：`tests/contract/envelopes.json` 等价往返测试通过。

### 6.2 G1（标准）

- [x] `RunContext` 完整操作：
  - [x] `finish(text, role, events)`：先校验事件形状/name 非空/JSON 可序列化/`custom_events` 能力，再发回复后按序发 CUSTOM；校验失败不得发出回复。
  - [x] `emit(event_type, data, ephemeral, name, schema_version)` 固定事件；`emit_custom` 需 `custom_events` 且 name 非空；未知类型/非法元数据抛 usage error。
  - [x] `checkpoint(state)` 校验 `checkpoint` 能力 + ≤1MiB + JSON 无 NaN；发 Checkpoint（session_id 可空）与 CHECKPOINT_SAVED。
  - [x] `wait(state)` 校验 `waiting` 能力 → 保存 checkpoint → 返回 `"waiting"`。
  - [x] `resume_from` / `resume_value` / `resume_value_set` 严格区分 null 与未提供。
  - [x] `register_tool` / `tool()`：名称非空无空白、不与下发工具冲突、受 `runtime_tools` 准入、必须早于首次 toolbox/chat/invoke；追加 scope=runtime 的 ToolSpec。
  - [x] `call_json(name, arguments, default)`：解码 result_json，空结果返回 null，非法 JSON `BAD_TOOL_RESULT`，失败有 default 返回 default 否则抛 `ToolCallError`（保留 tool_name/error_code/error_message/retryable/result）。
  - [x] `invoke(call)` / `invoke_all(response)` 解析模型 ToolCall 并顺序执行。
  - [x] `agent(name, agent_id)`（G2 操作但 capabilities fixture 含 gate 用例）：`custom_events` 准入、发 AGENT_STARTED/AGENT_FINISHED（含 agent/agent_id）、异常/取消正确收尾；若跳过该操作须在 README 声明并从 fixture 跳过。
  - [x] `toolbox()` 懒构建并缓存：长度/迭代/索引、`find`、`local`、`mcp`、`specs`、`call`、`close`；`Toolbox` 打开 MCP 会话并注册路由。
- [x] Session（C3）：
  - [x] `SessionStore` 协议：async load/save/delete；`MemorySessionStore`；`FileSessionStore(dir)` 每 session 一文件、原子写、拒绝路径穿越。
  - [x] `from_config(store, path)`：none→null、memory、file（需 path，相对路径按配置目录）；非法值 `CONFIG_ERROR`。
  - [x] `SessionHandle`：`session_id`、`available`；`load(default)` 深拷贝 JSON object；`save(state)` 无 NaN 深 JSON；`load_raw/save_raw` opaque bytes；`delete`；`edit(default)` 正常保存/异常不保存；所有失败规范 code。
  - [x] `SessionUnavailableError`（缺 session_id/store/未声明/被禁用）消息含修复指引；`SessionStateError`。
- [x] MCP 客户端（可选 L3，但 G1 toolbox 需要）：
  - [x] newline-delimited JSON-RPC 连接 Unix socket 或 `tcp://host:port` / `host:port`。
  - [x] `mcp.health/open/call/close`、超时、并发请求 id 关联、断线 pending 失败。
  - [x] open 失败发 ERROR（`McpRuntimeError.code` 或 `MCP_RUNTIME_ERROR`）并跳过 binding；同一 tool 冲突跳过并告警不覆盖路由。
  - [x] call 在路由层强制超时（`tool_ms + 1s` 宽限）映射 `TOOL_TIMEOUT`；关闭失败仅告警。
- [x] LLM Provider（L3 可选，但 G1 `ctx.chat` 需要）：
  - [x] ProviderRouter：anthropic → Anthropic Messages；deepseek/openai → OpenAI-compatible；未知 provider `LLMError("BAD_REQUEST", retryable=false)`。
  - [x] `complete(messages, tools, model, on_delta)` → `LLMResponse{content, tool_calls, usage, model}`。
  - [x] 消息转换保留 `role/content/name/tool_call_id/tool_calls`，None 不用字符串 `"None"`。
  - [x] `on_delta` 流式输出转 ephemeral `MESSAGE_DELTA`；错误归一为 `LLMError`。
  - [x] 无 `ctx.model` 时 `chat` 抛 `RUNTIME_USAGE`。
- [x] `ctx.chat(messages=None, tools=None, on_delta=None)` 默认使用 `ctx.input` 与可见 tools specs。
- [x] Runtime-local 工具：
  - [x] handler 支持 async（留主循环）与同步自包含 handler（有界 worker 池，超时/取消 terminate；闭包/方法简写 inline 兼容边界已声明）；参数非 object → 错误；超时 `TOOL_TIMEOUT(retryable=true)`；结果序列化失败 `TOOL_EXEC_ERROR`；取消 `TOOL_CANCELLED`。
  - [x] 事件去重按 invocation_id；超时默认 `timeout_ms > tool.timeout_ms > ctx.timeouts.tool_ms > 60000`；控制面请求超时映射 `TOOL_TIMEOUT`，非超时 `TOOL_TRANSPORT_ERROR`；Toolbox.specs 保留 timeout_ms/approval；MCP 无 socket warn 跳过。
- [x] Health 服务：
  - [x] `health_address` 非空时提供 `GET /healthz` 200、`GET /readyz` 已连接 200 否则 503；绑定失败仅告警；默认 `0.0.0.0:8081`，空串禁用。
- [x] `testing` 模块（G1 必须）：
  - [x] `RuntimeHarness(run, {tools, model, session, runtime_name, app_id})` 使用与生产相同 RunContext/EventWriter/SessionStore。
  - [x] `run`/`run_once` 返回 `HarnessResult{status, events, messages_completed, replies, custom_events, tool_calls, tool_results, model_calls, session_state, error}`。
  - [x] `FakeTool(result|handler|error)`、`ScriptedModel(responses)`；run 抛异常时 status=failed 并记录 error。
  - [x] 独立模块导入，不随核心包根急切加载。
- [x] 配置/健康/能力准入/profile 的单元测试与反例覆盖。
- [x] G2/L3 Baseline v1.0 已实现：`ask_human`/`SuspendRun`、权限审批 `TOOL_APPROVAL_REQUIRED` 暂停与按原 invocation_id 恢复、完整子代理委托/自动 finalize/取消顺序、`ToolProvider`/`ToolExecutor` 适配、`ReactAgent`（会话 C3/C4 分离、pending answer/permission 恢复、remaining_calls、超时/取消/流式/单点事件/能力推导）、Runtime CLI（`levier-runtime/cli`）；可选延期：LangGraph/CrewAI helper、provider traits、sandbox 部署、并行工具/多智能体编排。

---

## 7. Conformance 与测试清单

- [x] TS conformance runner（建议 `sdk/typescript/conformance/` 或 `sdk/typescript/tests/conformance`）：
  - [x] 读取 `contracts/sdk/conformance/messages.json`（G0 全量，不得跳过）。
  - [x] 读取 `context_operations.json`（`run.submit` G0 必须；已实现 `context.*`/`pending_request` 不得跳过）。
  - [x] 读取 `capabilities.json`（G1；已实现操作不得跳过；跳过项在 `sdk/typescript/README.md` 明确声明）。
  - [x] 错误断言：`expect_error` 映射到规范 `code`/kind，`retryable=false`。
  - [x] 线请求断言：FakeTransport 记录 METHOD/path/query、请求体必要字段、结果形状。
- [x] 协议 golden：
  - [x] `contracts/app-ws.schema.json` + `sdk/python/tests/fixtures/*` 的 TS 校验。
  - [x] `tests/contract/envelopes.json` 的 TS protobuf/TS 模型往返校验。
- [x] profile 测试：
  - [x] 复用/补充 `contracts/cli/profile-fixtures/profile_cases.json` 等价用例，或为 TS 建立语言无关 profile fixture。
  - [x] 覆盖路径解析（Windows/macOS/Linux/LEVIER_HOME）、扁平 YAML 解析、环境/项目/profile 优先级、runtime_name/app_name 回退。
- [x] App 单元/行为测试：
  - [x] 凭据安全（0600、Secret 脱敏、缺失/非法字段）。
  - [x] HTTP 错误映射与响应校验。
  - [x] messages 规范化全部反例。
  - [x] WS hello/hello_ack/ping/pong、发送串行化、重连退避、subscribe/cursor、run_completed 清除。
  - [x] 工具调用成功/未知工具/非法参数/异常/不可序列化结果、并发、重复 invocation、progress、cancel（异步 + 同步协作）。
  - [x] `start/close/stop/restart`、idle_timeout、max_calls、停止取消在途调用。
  - [x] context 操作、rotate close 失败传播、pending_request question/permission/空结果。
  - [x] 高层 one-shot `run` / `on_wait`（permission bool→approve、无 callback 返回 waiting、失败清理、最终 MESSAGE_COMPLETED）。
- [x] Runtime 单元/行为测试：
  - [x] config 默认/profile/env/YAML 非法值/禁止 capabilities/session store 校验。
  - [x] channel hello/heartbeat/重连退避/控制队列优先/关联 id。
  - [x] TaskAssign 校验、容量拒绝、重复 epoch、Cancel/Reconcile、terminal 仅一次、异常→ERROR+failed、取消优先。
  - [x] event seq/ephemeral/delta 合并/flush/终态后禁止事件。
  - [x] 能力准入正反例 + legacy 宽松模式（空声明 `[]` 严格）。
  - [x] toolbox 合并/冲突/事件单点/调用超时/非法参数/call_json。
  - [x] session 全生命周期、FileSessionStore 原子性与路径穿越拒绝。
  - [x] MCP JSON-RPC、LLM provider（本地 mock HTTP/stream）、health、RuntimeHarness。
- [x] Baseline v1.0 补齐（B1–B5）测试：D13 工具字段/legacy envelope、App worker/取消/幂等/发送锁、App L3/L4、Runtime G0/G1 偏差、human/审批、子代理、tools provider、ReactAgent、Runtime CLI、canonical-model schema 与 exports/lazy/boundary（当前 45 files / 259 tests）。
- [x] 测试脚本：
  - [x] `npm run typecheck`、`npm test`、`npm run build` 可重复执行。
  - [ ] 可选：独立 Node 进程的 live smoke / e2e（对齐现有 `examples/counter_agent/tests` 思路，但不在默认单测中依赖控制面）。 (optional, not in first release)
  - [x] conformance 运行结果写入 `sdk/typescript/README.md` 的合规声明（包布局、导出清单、G0/G1 实现清单、跳过的 G1 操作、L3 差异）。

---

## 8. Makefile / CI / 构建发布 / 仓库检查

### 8.1 Makefile

- [x] `.PHONY` 增加 TS 目标。
- [x] 新增（命名可按既有风格调整）：
  - [x] `ts-sdk-install`（`cd sdk/typescript && npm ci` 或 `npm install`）
  - [x] `ts-sdk-typecheck`
  - [x] `ts-sdk-test`
  - [x] `ts-sdk-conformance`
  - [x] `ts-sdk-build`
  - [x] `ts-sdk-check`（生成物过期检查/可选 lint）
- [x] `proto` / `proto-check` 覆盖 TS 生成物（若采用预生成方案）。
- [x] 视需要把 `ts-sdk-check` 接入 `lint`（注意避免破坏无 Node 环境的 Go-only 检查；至少接入 CI）。
- [x] `cli-check` 是否并入 TS conformance 需明确（不要让 TS 依赖 Python 环境，或反之）。

### 8.2 GitHub Actions

- [x] `.github/workflows/ci.yml` 新增 `typescript` job：
  - [x] `actions/setup-node@v4`，`node-version: "22"`。
  - [x] cache 指向 `sdk/typescript/package-lock.json`。
  - [x] `npm ci`、生成物检查、typecheck、test、build。
- [ ] 可选：`cli-wrappers` 或新增 matrix 覆盖 Windows/macOS 的 TS 测试（尤其路径/换行/凭据权限/WS）。 (optional, not in first release)
- [x] 若生成 TS protobuf：`proto` job 安装对应 buf 插件并执行 `make proto-check` 检查 TS 生成物。
- [x] 更新 `.github/workflows/README.md` 的 job 列表。

### 8.3 发布（本次保留不做，整体延期）

- [ ] 延期：npm 发布 workflow、Trusted Publishing / `NPM_TOKEN`、release 产物 `.tgz` 纳入 `scripts/build-release.sh` / `checksums.txt`、`docs/development/RELEASE.md` 发布说明。本次仅保证 `npm run build` 与本地打包可运行，不改发布流程。 (deferred: publishing not in this change, D11)

### 8.4 仓库检查与忽略规则

- [x] `.gitignore` 覆盖 TS：`node_modules/`、`dist/`（若全局 `/dist/` 已存在需确认不误伤）、`coverage/`、`*.tsbuildinfo`（如使用）。
- [x] `tests/checks/check_structure.py`：
  - [x] `REQUIRED_DIRS` 是否需要加入 `sdk/typescript`（按结构规则决定）。
  - [x] `UNIT_CARDS` 是否加入 `sdk/typescript/README.md`。
  - [x] `TEXT_SUFFIXES` 是否加入 `.ts/.tsx/.mts/.cts/.js/.mjs/.cjs`（注意避免扫描 `node_modules`/`dist`；当前扫描目录不含 `sdk/` 时需确认新增扫描范围）。
  - [x] 如新增 TS 示例，扩展 `check_examples_isolation` 对示例引用的检查（当前只检查 `.go/.py`）。
- [x] 检查 `tests/checks/check_secrets.py`：
  - [x] 扫描只针对 git tracked；确保测试 fixture/示例中的 token 使用 placeholder 或加入明确 allowlist，避免误报。
  - [x] 若生成物进入 tracked，评估是否需要加入 `EXCLUDE_PREFIXES` 或生成物不含敏感内容。
- [x] 确认 `scripts-check` / `deps-check` 是否需要扩展 TS 边界检查（App/Runtime 互不导入、App-only 依赖闭包不含 gRPC/LLM），按需新增脚本或 CI 断言。

---

## 9. 文档、站点与示例

- [x] `README.md`：`What works today` 增加 TypeScript SDK 状态；`Next` 移除/调整 TypeScript。
- [x] `README.zh-CN.md`：同步中文更新。
- [x] `site/src/content/landing.js`：移除 landing 中 "TypeScript, Java and Go SDKs" 的 upcoming 文案或改为已支持状态。
- [x] `site/docs/` 中英文镜像同步（`verify-content.mjs` 会校验标题/围栏/链接/状态/日期一致）：
  - [x] `content/app-install.md` / `content/en/app-install.md`：增加 npm 安装/包名/TS 示例。
  - [x] `content/runtime-start.md` / 英文镜像：增加 TS Runtime 安装/启动示例（若 Runtime 已实现）。
  - [x] `content/app-dev.md` / `app-runs.md` / SDK reference 等涉及 Python-only 描述的页面按需补充 TS 说明。
  - [x] 如新增独立 TS SDK 页面：更新 `site/docs/manifest.json`、`site/src/content/nav.en.js`、`docsCopy.js` 并保证中英文成对。
- [x] `docs/README.md` / `docs/MAP.md`：已按需更新 `docs/MAP.md`（顶层结构、目录表、接入位置与依赖方向补充 `sdk/typescript`）；`docs/README.md` 无 SDK 目录索引需改。
- [x] `docs/specs/SDK_PARADIGM.md`：仅当 D13 或其他规范决策需要修订时更新（避免无故改规范性正文）。
- [x] `contracts/sdk/README.md`：如新增语言绑定的测试入口/profile 说明，按需补充；不要复制规范正文到语言 README。
- [ ] `docs/development/RELEASE.md`：**本次保留不做**（发布相关）。 (deferred: publishing not in this change, D11)
- [x] `examples/README.md`：增加 TS 示例说明（若新增）。
- [ ] 新增示例（建议）： (optional, not in first release)
  - [ ] `examples/typescript_counter_agent/`：使用 TS SDK 的 App 示例 + README（对齐 `examples/counter_agent` 的功能与测试思路）。 (optional, not in first release)
  - [ ] 可选：TS Runtime 示例（`run(ctx)` minimal）。 (optional, not in first release)
  - [ ] 如新增示例，更新 `Makefile` 和 CI 的可选测试入口。 (optional, not in first release)
- [x] 确认不改动/不覆盖用户已有 `console/` 未提交更改。

---

## 10. 验收门禁（完成定义）

### 10.1 参考门禁不回退

- [x] `python scripts/sync_sdk_profile.py --check`
- [x] `python scripts/generate_runtime_sdk_reference.py --check`
- [x] `PYTHONPATH=execution/runtime_sdk/src python tests/contract/test_contract.py -v`
- [x] `PYTHONPATH=sdk/python/src:sdk/levier/src python -m unittest discover -s sdk/python/tests -v`
- [x] `PYTHONPATH=sdk/levier/src:sdk/python/src:execution/runtime_sdk/src:execution/agent_core/src python -m unittest discover -s sdk/levier/tests -v`
- [x] `PYTHONPATH=execution/agent_core/src:execution/runtime_sdk/src python -m unittest discover -s execution/runtime_sdk/tests -v`
- [x] 对应 `make cli-check` / `make proto-check` 按改动范围通过。

### 10.2 TypeScript 门禁（新增）

- [x] `cd sdk/typescript && npm ci`
- [x] `npm run typecheck`
- [x] `npm test`
- [x] `npm run build`
- [x] `npm run conformance`（或对应 Makefile 目标）通过：
  - [x] `messages.json` 全量（G0）。
  - [x] `context_operations.json` 的 `run.submit`（G0）+ 已实现 G1 操作。
  - [x] `capabilities.json` 已实现能力（G1）。
  - [x] WS schema/golden 与 RuntimeChannel envelopes golden。
- [x] App-only 安装/依赖闭包验证：不引入 `@grpc/grpc-js`、protobuf、LLM/MCP 包（可在 CI 用 `npm ls --omit=dev` 或独立测试断言）。
- [x] 核心包导入可选依赖不急切加载（可用子进程/静态依赖检查验证）。
- [x] `sdk/typescript/README.md` 合规声明齐全：
  - [x] 包布局（§3.2/§3.3/§3.4）。
  - [x] 公共导出清单（§6.1/§7.1）。
  - [x] G0/G1 实现清单。
  - [x] 跳过的 G1 操作声明（如有）。
  - [x] L3 命名/惯用 API 差异说明（不得声明不同语义）。
  - [x] conformance runner 运行结果。
- [x] `git diff --check` 无空白错误；`make structure-check` / `make secrets-check` 等按改动范围通过。

---

## 11. 建议实施顺序（勾选顺序）

1. [x] 拍板 D1–D15，写入首版边界、console 基线快照及 D13/OpenAPI `/ws` 等契约漂移结论（步骤 1 审核 PASS）。
2. [x] 落地 `sdk/typescript` 骨架 + npm workspace + tsconfig + vitest + `.gitignore`。
3. [x] 落地 proto/OpenAPI 生成链与 stale check（D5/D6）。
4. [x] 落地 TS conformance runner 与 fixture 加载，接入 Makefile/CI（先红灯）。
5. [x] App SDK G0 → 通过 messages + run.submit + WS 协议测试。
6. [x] App SDK G1 → 通过 context.* / pending / progress / cancel（高层门面延期，见 D9）。
7. [x] Runtime SDK G0 → 通过 RuntimeChannel/envelopes/能力声明/工具路由/生命周期。
8. [x] Runtime SDK G1 → session/checkpoint/toolbox/MCP/LLM/RuntimeHarness/health。
9. [x] 文档与示例同步（README、site 中英文、示例；**发布相关保留不做**）。
10. [x] 全量门禁回归，更新本清单适用勾选项并记录验证结果（工作区改动未提交，提交/PR 后续补充）。

---

## 12. 变更涉及文件速查（预计）

新增：

- `sdk/typescript/**`
- `examples/typescript_counter_agent/**`（建议，非阻塞）
- `buf.gen.ts.yaml` / `sdk/typescript/runtime/src/gen/**`
- `sdk/typescript/app/src/generated/openapi.ts`

修改：

- `Makefile`
- `.github/workflows/ci.yml`
- `.github/workflows/README.md`
- `tests/checks/check_structure.py`、`tests/checks/check_secrets.py`（按需）
- `.gitignore`
- `README.md`、`README.zh-CN.md`
- `site/src/content/landing.js`
- `site/docs/content/*.md`、`site/docs/content/en/*.md`（现有页面成对修改）
- `examples/README.md`
- `docs/README.md`、`docs/MAP.md`（按需）
- `sdk/typescript/README.md`

本次明确不做（延期，不修改）：

- `.github/workflows/npm-publish.yml`、`.github/workflows/release.yml`、`scripts/build-release.sh`、`docs/development/RELEASE.md`（发布相关，D11）
- `docs/api/openapi.yaml`、`console/**`、`console/src/api/generated.ts`（D15 / 既有未提交改动不混入）
- `contracts/sdk/conformance/**`、`contracts/sdk/README.md`、`contracts/sdk/profile.md`（仅当发现确需修订时另行审批，本次默认不改）
- Baseline v1.0 按 D13 已扩展 `proto/middleware/runtime/v1/runtime.proto` 并重生成 Go/Python/TS 生成物（`gen/**`、`execution/runtime_sdk/src/middleware/**`、`sdk/typescript/runtime/src/gen/**`），同步更新 `contracts/sdk/canonical-models.schema.json`、`tests/contract/envelopes.json` 与 `tests/contract/envelopes_legacy.json`；这是唯一允许的 proto/生成物变更范围。
