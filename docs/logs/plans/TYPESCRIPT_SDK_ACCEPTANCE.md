<!-- Levier — TypeScript SDK 最终执行路径与验收清单（已按子代理审核修订）。 -->

# TypeScript SDK 最终执行路径与验收清单

| 项目 | 内容 |
|---|---|
| 状态 | Baseline v1.0 完成（步骤 1–20 及 B1–B6 均经子代理审核 PASS；发布/LangGraph/CrewAI 可选辅助延期） |
| 依据 | `docs/logs/plans/TYPESCRIPT_SDK_CHECKLIST.md`、`TYPESCRIPT_SDK_BASELINE_PLAN.md` + 子代理审核 |
| 范围 | App G0+G1+L3/L4（高层 App/`@tool`/CLI/worker tools）；Runtime G0+G1+G2/L3（human/审批、完整子代理、tools provider、ReactAgent、CLI、`llm/`/`mcp/`/`testing`）；D13 扩展 proto 工具字段并重生成 Go/Python/TS 生成物；D8 显式 worker + Node inline 兼容条款 |
| 明确不做 | 发布相关（npm publish、release workflow、发布产物/文档）；修改 `docs/api/openapi.yaml`/console 生成物；修改已有 `console/` 未提交变更；可选延期 LangGraph/CrewAI helper、provider traits、sandbox 部署、并行多智能体编排 |
| console 基线 | 起始 `git diff -- console \| git hash-object --stdin` = `e1d63309dc691c79176dcdc374a7977cc3a10688`；`git status --porcelain -- console \| git hash-object --stdin` = `cd1880594b0e2fdcff021f8e7b388927d03ee191`；仅比较新增改动 |
| 核心约束 | App SDK 与 Runtime SDK 互不导入；App 零运行时依赖；Runtime 可选依赖惰性加载；不复制规范正文；不改未登记能力/操作；公共模型按 canonical schema 命名（`ToolSpec.input_schema` 对象，线上 `input_schema_json` 字符串仅边界转换一次） |

---

## 1. 最终执行路径（每步完成后单独送子代理审核）

### 阶段 0：决策与边界

- [x] **步骤 1｜决策与范围落档**（子代理复核 PASS；B1 按 D13/D8 更新）
  - 交付：更新 `TYPESCRIPT_SDK_CHECKLIST.md`（D1–D15 结论、首版边界、延期项、console 基线）；本验收清单定稿。
  - 补充落档：ts-proto 固定选项与消息/service 文件分离；L1 字段命名转换；D8 同步 handler/显式 worker 条款；D13 工具字段跨 proto 保留与 legacy fixture 要求；`waitRun` 超时错误 `WaitTimeoutError`；可选延期边界到 README。
  - 验证：`git diff --check`；仅清单/验收文档变化；`git diff -- console` 与基线 hash 一致；无发布文件/proto/openapi 变化。
  - 完成判定：无待定决策；后续步骤所需范围/依赖/包名/Node 版本明确。

### 阶段 1：TypeScript 骨架与生成链

- [x] **步骤 2｜TypeScript workspace 骨架**（子代理审核 PASS）
  - 交付：`sdk/typescript/{package.json,package-lock.json,tsconfig.base.json,vitest.config.ts,README.md,.gitignore}`、`app/`、`runtime/`、`conformance/` 及各自 `package.json`/`tsconfig.json`；最小占位源文件（避免空包 `tsc` 报错）与占位测试（或脚本 `--passWithNoTests`）。
  - 内容：npm workspaces（`app`,`runtime`,`conformance`）；App 零运行时依赖；Runtime 运行时依赖 `@grpc/grpc-js`、`yaml`（惰性加载）；根 devDependencies：typescript/vitest/@types/node/ajv/openapi-typescript 及 proto 生成所需工具；ESM-only、strict TS、`NodeNext`；Runtime exports map 至少 `.`、`./testing`、`./session`（按需公开 `./llm`、`./mcp`、`./config` 等）；测试/conformance 从源码导入（vitest alias/相对 src 路径，不依赖 dist）。
  - 验证：`cd sdk/typescript && npm install && npm ci && npm run typecheck && npm test -- --run && npm run build`；`git status` 不含 `node_modules`/`dist`。
  - 完成判定：空包 typecheck/test/build 全绿且锁文件生成；exports map 可解析。

- [x] **步骤 3｜Protobuf/gRPC TS 生成与 envelope golden**（子代理审核 PASS）
  - 交付：`buf.gen.ts.yaml`；`sdk/typescript/runtime/src/gen/**`（DO NOT EDIT 标记；消息/枚举文件与 gRPC service stub 文件分离）；`sdk/typescript/tests/runtime/envelopes.test.ts`；`Makefile` 的 `proto`/`proto-check` 更新；`.github/workflows/ci.yml` 的 `proto` job 更新。
  - 内容：按 D5 固定版本 ts-proto 生成 `middleware.runtime.v1` 类型与 `@grpc/grpc-js` service stub；选项包括 `forceLong=string`、`snakeToCamel=false`、`outputServices=grpc-js`、`esModuleInterop=true`、`outputJsonMethods=true`（必要时按生成结果调整并在清单记录）；测试解析 `tests/contract/envelopes.json` 全部 11 条，断言 `fromJSON`/`toJSON` 往返：顶层 payload oneof、snake_case 字段、int64 字符串、`google.protobuf.Struct`、枚举值、bytes。
  - 验证：`make proto-check`（本机缺 buf/plugin 时记录并确保 CI 配置正确，不手改生成物）；`cd sdk/typescript && npm test -- tests/runtime/envelopes.test.ts && npm run typecheck`。
  - 完成判定：生成物入库且 stale check 覆盖；envelopes 11/11；Python/Go 现有生成物无差异；核心导入不加载 service stub。

- [x] **步骤 4｜OpenAPI App 类型生成**（子代理审核 PASS）
  - 交付：`sdk/typescript/app/src/generated/openapi.ts`、生成脚本、`package.json` 的 `generate:api`/`check-generated`。
  - 内容：从 `docs/api/openapi.yaml` 生成并提交；`check-generated` 在临时目录重生成后与 committed 文件比较；不 import console 生成物；不修改 `openapi.yaml`。
  - 验证：`cd sdk/typescript && npm run generate:api && npm run check-generated && npm run typecheck`。
  - 完成判定：生成物可编译；手工篡改能被 check 检出；console diff 基线不变。

- [x] **步骤 5｜一致性 fixture runner 框架**（子代理审核 PASS）
  - 交付：`sdk/typescript/conformance/src/{runner.ts,fixtures.ts,assertions.ts}`、`conformance/README.md`、脚本 `conformance`（支持 `--side app|runtime --tier G0|G1`；默认运行 G0+G1 全部已实现侧/用例，并打印统计）。
  - 内容：加载三个 fixture；规范错误断言（`code`/`retryable=false`）、FakeTransport 线请求（METHOD/path/query/body 子集）断言、结果形状断言、tier 过滤与显式跳过白名单（G0 不可跳过）；用 fake adapter 自测框架；本阶段不接阻塞 CI。
  - 验证：`cd sdk/typescript && npm test -- tests/conformance && npm run typecheck && npm run conformance -- --help`。
  - 完成判定：框架自测通过；输出通过/失败/跳过统计；默认参数行为已定义。

### 阶段 2：App SDK（G0 → G1）

- [x] **步骤 6｜App G0 基础层：errors/profile/credentials**（子代理审核 PASS）
  - 交付：`app/src/{errors.ts,profile.ts,credentials.ts,index.ts}`；`tests/app/{profile,credentials}.test.ts`；profile fixtures 支持。
  - 内容：错误层级（`LevierError/HTTPError/TransportError/ProtocolError/AppInactiveError/ToolExecutionError/ToolCancelledError/CredentialsError/WaitTimeoutError`，保留 code/message/retryable/request_id/details）；profile 路径规则/原始扁平 YAML 解析/项目 `.levier.json`/凭据/server/MCP refs 优先级；平台与环境注入便于测试；凭据字段校验、`credential_version`、server 去尾 `/`、POSIX 0600（Windows 平台门控/注入 mode 测试）、`Secret` 不因 `toString`/`toJSON`/JSON.stringify/日志泄漏（显式 `reveal()`）；错误映射 `CREDENTIALS_ERROR`。
  - 验证：`cd sdk/typescript && npm test -- tests/app/profile.test.ts tests/app/credentials.test.ts && npm run typecheck`。
  - 完成判定：`profile_cases.json` 18 例语义覆盖（7 parse 拆成 raw parse 断言 + 4 name + 2 server + 5 credentials 的 resolver 归一组，保持与 `profile_resolution.py` 一致）；平台路径/BOM/CRLF/引号/转义/坏行覆盖；Secret/0600 平台门控测试通过。

- [x] **步骤 7｜App G0 HTTP 客户端与 Run 客户端操作**（子代理审核 PASS）
  - 交付：`app/src/{http.ts,types.ts}` 及测试/conformance adapter（`pending.ts` 可在步骤 9 加入）。
  - 内容：Bearer 鉴权、严格 JSON 编解码（拒绝 NaN/Infinity）、超时与传输错误映射；App GET/POST 注册（空 tools 不覆盖、`mcp_refs`）；ws-token 严格校验（ws_url/ws_token/expires_in）；run.submit 输入规范化（`messages.json` 10/10、`Idempotency-Key`、202 校验、请求体字段合并/非空才发）；`getRun/waitRun/getEvents/listEvents/cancelRun`；`waitRun` 超时固定 `WaitTimeoutError(code=TRANSPORT_ERROR,retryable=true)` 并有专项测试；`listModelProviders`；`HTTPError` 字段完整保留。（`toolsManifest` 属于 `LevierApp`，在步骤 8 交付/验证。）
  - 验证：`cd sdk/typescript && npm test -- tests/app/http.test.ts tests/conformance/messages.test.ts && npm run conformance -- --side app --tier G0 && npm run typecheck`。
  - 完成判定：messages 10/10；context_operations 的 `run.submit` 通过；HTTP 错误/响应校验反例覆盖；G0 不声明未实现的 G1 capabilities。

- [x] **步骤 8｜App G0 工具、WebSocket 与 LevierApp 生命周期**（子代理审核 PASS）
  - 交付：`app/src/{tools.ts,websocket.ts,app.ts,index.ts}`；`tests/app/{websocket,app,ws-schema}.test.ts`；README 生命周期/同步 handler 限制草稿。
  - 内容：
    - 低层 `LevierApp` 构造校验 `LEVIER_APP_ID == credentials.app_id`；支持 credentials/server/transport/logger/on_event/mcp_refs 注入；低层 `tool(name,{description,schema,timeout_ms})` 及拒绝规则（空名/重复名/非正 timeout/非 JSON schema）。
    - local_tool_call 校验、结果编码（correlation_id=msg_id、invocation_id 原样、v2 idempotent:true）、未知工具 `TOOL_NOT_FOUND`/解析失败 `TOOL_EXEC_ERROR`/序列化失败/异常映射/重复活跃 invocation 拒绝；并发 async handler 不阻塞读循环；D8 明确纯同步阻塞 handler 的内联限制与协作式取消。
    - WS URL 构造（http(s)→ws(s)、绝对 ws/wss、app_id/token 查询参数）；串行写、hello 全字段（tools、protocol/protocol_version=2、client/version、capabilities、可选 resume_cursor/runner_id/spec_name）、hello_ack、ping/pong、读超时、退避 0.5s..30s 抖动、鉴权/未激活不重试、event cursor/subscribe/run_completed 清理、未知消息忽略。
    - 生命周期 async API：`serve()`/`start(timeout)`/`close()`/`stop()`/`waitConnected(timeout)`/`runOnce`（或等价）语义在 README/类型中固定；可重启、停止关闭 WS 并取消在途调用、`idle_timeout`/`max_calls` 等待在途结果发完。
  - 验证：`cd sdk/typescript && npm test -- tests/app/websocket.test.ts tests/app/app.test.ts tests/app/ws-schema.test.ts && npm run conformance -- --side app --tier G0`。
  - 完成判定：App G0 门禁通过；app-ws schema 与 4 个 python fixtures 形状 golden 通过；生命周期/重连/清理/注入校验测试通过。

- [x] **步骤 9｜App G1 上下文、进度、取消与能力声明**（子代理审核 PASS）
  - 交付：扩展 `app/src/{http.ts,pending.ts,app.ts}`；`tests/app/{context,pending,cancel,progress,resume}.test.ts`；README App G0/G1 实现声明与跳过项（App 应无跳过）。
  - 内容：
    - context.*：`listSessions/getSession/listSessionEvents/getSessionEvents/closeSession/rotateSession`（limit 1..1000、after_attempt/after_seq 非负、session_id 校验、rotate 旧 id 非空且 close 先 close 错误原样抛出、返回 32 位新 id、不声称删除内容）。
    - `context.attach/open` 语义落在 `submitRun`：`session_id` 非空字符串 strip 校验→attach；空 session 或兼容 `runtime_type="longterm"` 时服务端生成并透传 `session_id`；非法输入 `INVALID_ARGUMENT`。
    - `resumeRun(runId, resume?)`：`POST /api/v1/runs/{id}/resume`，未提供与提供 `resume` 的请求体区分、响应/错误断言。
    - `pendingRequest` / `describePendingRequest`：分页直到 caught_up；遍历 TOOL_CALL_BEGIN/END；`TOOL_APPROVAL_REQUIRED`→permission；最后未关闭工具调用→question（从 question/prompt/reason/message 提取）；空结果 `kind="question", tool=""`。
    - `progress(value)` 发送 local_tool_progress，失败不影响最终结果；`currentCall()` 基于 AsyncLocalStorage 并发不串台；`cancel` 设置取消标志并取消异步任务、统一 `TOOL_CANCELLED`、断线/停止取消在途调用；G1 完成声明全部 5 项 hello capabilities 并测试“声明即实现”。
  - 验证：`cd sdk/typescript && npm test -- tests/app/context.test.ts tests/app/pending.test.ts tests/app/cancel.test.ts tests/app/progress.test.ts tests/app/resume.test.ts && npm run conformance -- --side app --tier G1`。
  - 完成判定：`context_operations.json` 10/10（run.submit 复验 + context 7 例 + pending 2 例）；App 无跳过声明；G1 hello capabilities 精确等于 `contracts/sdk/capabilities.json.app_features.names`；App G0+G1 完成。

### 阶段 3：Runtime SDK（G0 → G1）

- [x] **步骤 10｜Runtime G0 类型、配置、能力声明模型**（子代理审核 PASS）
  - 交付：`runtime/src/{types.ts,errors.ts,profile.ts,config.ts,driver.ts,index.ts}`；`tests/runtime/{profile,config,driver}.test.ts`。
  - 内容：L1 模型对齐 canonical schema（`ToolSpec.input_schema` 对象，类型层保留 `Message.tool_call_id/tool_calls`，D13 扩展后跨 proto 保留）；错误类型与 code；Runtime profile 默认值与 env 覆盖完整清单（`LEVIER_MIDDLEWARE_ADDRESS/TLS`、`LEVIER_RUNTIME_TOKEN/TOKEN_FILE/NAME/INSTANCE_ID/TYPE/MAX_CONCURRENT_RUNS/LABELS/LOG_LEVEL`、`LEVIER_RUNTIME_CAPABILITIES` 在 env 同样拒绝、`LEVIER_SESSION_STORE/PATH`、`LEVIER_HEALTH_ADDRESS`、`LEVIER_RUNTIME_SANDBOX`、profile 默认/绑定 token、`mcp_socket`）；`runtime.yaml` 严格校验（`yaml` 动态 import、未知字段/非法类型/禁止 `runtime.capabilities`/非法 store/path 相对配置目录解析 → `ConfigError(CONFIG_ERROR)`）；`RuntimeCapabilities/RuntimeDriver/driverCapabilities`：严格声明/显式空集合/legacy 宽松、`waiting` 自动补 `checkpoint`、未知能力 `INVALID_ARGUMENT`、`sandbox` trait；根导入不加载 yaml/gRPC。
  - 验证：`cd sdk/typescript && npm test -- tests/runtime/profile.test.ts tests/runtime/config.test.ts tests/runtime/driver.test.ts && npm run typecheck`。
  - 完成判定：配置正反例、profile 优先级（含 18 profile_cases 语义）、能力推导/准入模式通过；子进程验证 root import 未加载 yaml/gRPC。

- [x] **步骤 11｜Runtime G0 EventWriter 与 RuntimeChannel 客户端**（子代理审核 PASS）
  - 交付：`runtime/src/events.ts`、`runtime/src/channel/{client.ts,envelope.ts,index.ts}`；`tests/runtime/{events,channel,envelopes}.test.ts`。
  - 内容：持久事件 seq 从 1 递增、ephemeral seq=0、envelope 字段、固定事件类型与 payload、MESSAGE_DELTA 50ms/256 字符合并及持久事件前 flush、terminal 后禁发；gRPC 单双向流、首条 Hello 字段齐全（含 capabilities/running_runs）、心跳 10s、控制队列优先、退避 1s..30s 抖动且稳定 ≥5s 重置、correlation_id 关联、断线重连；channel 动态加载生成 gRPC service stub（`@grpc/grpc-js` 不进入 root/events/静态依赖图），可注入 fake channel。
  - 验证：`cd sdk/typescript && npm test -- tests/runtime/events.test.ts tests/runtime/channel.test.ts tests/runtime/envelopes.test.ts`。
  - 完成判定：envelopes 11/11；seq/合并/flush/重连/心跳/控制队列通过；子进程验证 root/events/config import 不加载 gRPC。

- [x] **步骤 12｜Runtime G0 Manager、Runtime 生命周期、RunContext 基础与工具路由**（子代理审核 PASS）
  - 交付：`runtime/src/{manager.ts,runtime.ts,context.ts,toolbox.ts}`；`tests/runtime/{manager,runtime,context-g0,tool-routing}.test.ts`。
  - 内容：
    - TaskAssign 校验与 TaskAck（envelope/run_id 匹配、非空、attempt/lease_epoch≥1、非 draining、resume_value_json 合法 JSON、容量拒绝、重复同 epoch 不重跑、不同 epoch 拒绝）；accept 后创建 RunContext 并发 RUN_STATUS running；Cancel/Reconcile 取消执行。
    - run(ctx) 状态归一与非法返回值错误 code 对齐参考（`INVALID_RUNTIME_STATUS` → terminal failed）；未捕获异常→ERROR(RUNTIME_ERROR,retryable=false)+terminal failed；取消→cancelled 不再发 ERROR；恰好一个 terminal、终态后禁发持久事件、结束关闭 toolbox/移除活跃 run。
    - 声明 `session` 却无真实 store 的启动失败（ConfigError/CONFIG_ERROR 类）；返回 waiting 但未声明→`WAITING_NOT_SUPPORTED`、未保存 checkpoint→`WAITING_WITHOUT_CHECKPOINT` 的 manager 门禁；§4.3 相关错误码覆盖。
    - `Runtime.start`/`from_config(...).run/serve/serve_driver`、信号/优雅停机；RunContext 标识/输入/取消信号/reply/error/结构化 logger/closeToolbox 幂等；基础 callTool（对象/JSON 字符串参数、ToolResult、合法/非法参数错误映射、事件单点 TOOL_CALL_BEGIN/END、来源顺序与冲突）。
  - 验证：`cd sdk/typescript && npm test -- tests/runtime/manager.test.ts tests/runtime/runtime.test.ts tests/runtime/context-g0.test.ts tests/runtime/tool-routing.test.ts && npm run conformance -- --side runtime --tier G0`。
  - 完成判定：Runtime G0 生命周期/异常/终态/事件序号/基础工具路由/waiting 门禁通过；无 Python/App 依赖。

- [x] **步骤 13｜Runtime G1 Session（C3）**（子代理审核 PASS；README edit/from_config 说明在步骤 19 补齐）
  - 交付：`runtime/src/session.ts`、`tests/runtime/session.test.ts`；`./session` subpath。
  - 内容：SessionStore 协议、MemorySessionStore、FileSessionStore(dir)（每 session 一文件、原子替换、拒绝路径穿越 `/` `\` `.` `..`）；`fromConfig(store,path)` 语义与相对路径解析（`session.py` 导出 `from_config`，TS 惯用 `fromConfig` 并保留别名说明）；SessionHandle（session_id/available/load/save/load_raw/save_raw/delete/edit：`edit` 的 TS API 形态固定为异步回调/函数包装并记录 README；深拷贝 JSON object、NaN 拒绝、异常不保存、错误 code）；SessionUnavailableError 修复指引与 SessionStateError；ctx.session 能力门禁与共享同一 store；覆盖 `capabilities.json` 中 2 条 session 用例或由步骤 14 runner 验证。
  - 验证：`cd sdk/typescript && npm test -- tests/runtime/session.test.ts`。
  - 完成判定：store 生命周期、损坏 JSON、路径穿越、原子性、错误 code（SESSION_*）、平台门控文件测试通过。

- [x] **步骤 14｜Runtime G1 RunContext 完整操作、最小 agent stub 与 capabilities fixture**（子代理审核 PASS）
  - 交付：扩展 `runtime/src/context.ts`、新增 `runtime/src/subagents.ts`（最小 G2 gate stub）；`tests/runtime/{context-g1,capabilities}.test.ts`；conformance runtime adapter。
  - 内容：finish（先校验事件形状/name 非空/JSON 可序列化/custom_events，再发回复后 CUSTOM；失败不发回复）、emit/emitCustom（能力门禁、未知类型/元数据错误）、checkpoint（能力、≤1MiB、JSON 无 NaN、Checkpoint + CHECKPOINT_SAVED、失败不标记）、wait（waiting→checkpoint→"waiting"）、resume_from/resume_value/resume_value_set 区分 null/未提供、register_tool/tool() 时机/名称/冲突/runtime_tools 门禁、call_json/ToolCallError（BAD_TOOL_RESULT、default、空结果 null）、invoke/invoke_all、最小 agent()/SubagentRegistry（custom_events 门禁，AGENT_STARTED/FINISHED 含 agent/agent_id，异常/取消收尾）；记录为最小 G2 stub，不实现完整 G2。
  - 验证：`cd sdk/typescript && npm test -- tests/runtime/context-g1.test.ts tests/runtime/capabilities.test.ts && npm run conformance -- --side runtime --tier G1`。
  - 完成判定：`capabilities.json` 14/14 通过（含 2 条 session 用例与 agent gate）；严格/显式空/legacy 宽松模式单测覆盖；Runtime fixture 无跳过声明。

- [x] **步骤 15｜Runtime G1 Toolbox 完整面与 MCP 客户端**（子代理审核 PASS）
  - 交付：`runtime/src/toolbox.ts`（完整）、`runtime/src/mcp/client.ts`；`tests/runtime/{toolbox,mcp}.test.ts`；MCP subpath/惰性导入。
  - 内容：Toolbox 长度/迭代/索引/find/local/mcp/specs/call/close；懒构建缓存、首次打开按 mcp_bindings 连接并注册路由；来源合并顺序（控制面→runtime-local→MCP）/冲突跳过告警不覆盖；runtime-local handler（async + D8 协作式 sync）、参数解析错误、超时默认 `timeout_ms > tool.timeout_ms > ctx.timeouts.tool_ms > 60000`、序列化错误、事件按 invocation_id 去重；MCP newline-delimited JSON-RPC（Unix socket 或 `tcp://host:port`/`host:port`；mcp socket 解析自 env/profile）、`mcp.health/open/call/close`、超时/并发 id 关联/断线 pending 失败、open 失败发 ERROR 跳过 binding、工具命名空间断言（`mcp__server__` 前缀）、call 路由层 `tool_ms+1s` 宽限 → `TOOL_TIMEOUT`、close 失败仅告警。
  - 验证：`cd sdk/typescript && npm test -- tests/runtime/toolbox.test.ts tests/runtime/mcp.test.ts`。
  - 完成判定：合并/冲突/事件单点/超时/去重/call_json 集成、MCP 关联/命名空间/错误映射通过；root import 不加载 MCP 模块/依赖。

- [x] **步骤 16｜Runtime G1 LLM Provider 与 ctx.chat**（子代理审核 PASS）
  - 交付：`runtime/src/llm/{base.ts,http.ts,router.ts,openai.ts,anthropic.ts,index.ts}`；`tests/runtime/{llm,chat}.test.ts`；`./llm` subpath。
  - 内容：ProviderRouter（anthropic→Anthropic Messages；deepseek/openai→OpenAI-compatible；未知 `LLMError("BAD_REQUEST",retryable=false)`）；complete 返回 `LLMResponse{content,tool_calls,usage,model}`；消息转换保留 role/content/name/tool_call_id/tool_calls、null 不用 "None" 字符串；两个 provider 的本地 mock HTTP/SSE 流式测试；**流式 delta 接线归属固定**：`ctx.chat` 默认包装调用方 `on_delta`，每个 delta 通过 EventWriter 写 ephemeral `MESSAGE_DELTA`（message_id 一致、seq=0），同时在 README 记录该约定；错误归一 LLMError；ctx.chat 默认使用 ctx.input/可见 tools、无 model 抛 RUNTIME_USAGE；llm 惰性加载。
  - 验证：`cd sdk/typescript && npm test -- tests/runtime/llm.test.ts tests/runtime/chat.test.ts`。
  - 完成判定：本地 mock HTTP/流式测试、消息字段保留、delta 事件断言通过；root import 不加载 llm 模块。

- [x] **步骤 17｜Runtime G1 Testing、Health、公共导出与惰性加载**（子代理审核 PASS）
  - 交付：`runtime/src/testing.ts`、`runtime/src/health.ts`；更新 `runtime/src/index.ts`、package exports；`tests/runtime/{testing,health,exports}.test.ts`。
  - 内容：RuntimeHarness（生产同款 RunContext/EventWriter/SessionStore）、run/run_once 返回 HarnessResult 全字段、FakeTool/ScriptedModel、run 异常 status=failed 记录 error；testing 独立 subpath 不随核心加载；Health `/healthz` 200、`/readyz` 连接状态 200/503、绑定失败仅告警、默认 `0.0.0.0:8081`、空串禁用；按 §7.1 完整公共导出，Session* 从 `./session` 导出；子进程断言 root import 不加载 `@grpc/grpc-js`/`yaml`/llm/mcp/testing（可结合 loader hook/静态 import 图检查）。
  - 验证：`cd sdk/typescript && npm test -- tests/runtime/testing.test.ts tests/runtime/health.test.ts tests/runtime/exports.test.ts && npm run typecheck && npm run build`。
  - 完成判定：Harness/health/导出/惰性加载通过；Runtime G0+G1 完成。

### 阶段 4：工程集成、文档与最终回归

- [x] **步骤 18｜Makefile、CI、检查脚本与依赖边界**（子代理审核 PASS）
  - 交付：`Makefile` 新增 `ts-sdk-install/typecheck/test/conformance/build/check/boundary`；`.github/workflows/ci.yml` 新增 Node 22 `typescript` job（cache `sdk/typescript/package-lock.json`，执行生成物检查/typecheck/test/conformance/build/boundary）；`proto` job 覆盖 TS（安装 Node/ts-proto 插件）；`.github/workflows/README.md`；`sdk/typescript/scripts/check-boundaries.mjs`；`tests/checks/check_structure.py`、`tests/checks/check_secrets.py` 按需更新；`.gitignore` 收尾。
  - 内容：不把 TS 门禁强塞进 `make lint`；CI job 在测试绿后启用；boundary 检查 App/Runtime 互不导入、App 生产依赖闭包无 grpc/protobuf/LLM/MCP、App 零运行时依赖、root import 惰性、生成 service 文件不被静态引入；structure 加入 `sdk/typescript` 与 README，扫描排除 node_modules/dist；secrets 处理 fixture placeholder/窄 allowlist；proto-check 覆盖 TS 生成物；`package.json` workspace scripts 中确认无发布脚本。
  - 验证：`make ts-sdk-install ts-sdk-typecheck ts-sdk-test ts-sdk-conformance ts-sdk-build ts-sdk-check ts-sdk-boundary`；`make structure-check secrets-check scripts-check`；`cd sdk/typescript && npm ls --omit=dev --workspace levier-app`。
  - 完成判定：CI 配置覆盖全部 TS 门禁；边界/结构/秘密检查通过；App 生产依赖闭包合规；无发布 workflow 改动。

- [x] **步骤 19｜文档、站点与示例（不含发布）**（子代理审核 PASS）
  - 交付：`sdk/typescript/README.md` 完整合规声明（包布局、公共导出、G0/G1 与 B1–B5 实现清单、L3/G2 命名/惯用 API 差异（不得声明不同语义）、D13 工具字段跨 proto 保留、D8 worker/inline 限制、可选延期项、conformance 结果、wait 超时错误约定）；`README.md`/`README.zh-CN.md`；`site/src/content/landing.js`；`site/docs` 中英文成对页面（优先 `app-install`、`runtime-start`、`app-dev`、`app-runs`，不新增页面避免 manifest/nav 扩散）；`docs/README.md`/`docs/MAP.md` 按需；`examples/README.md`；可选示例 `examples/typescript_counter_agent/`（非阻塞项）。
  - 内容：明确 TS SDK 状态与安装/命名/最小代码示例；不复制规范正文；不改发布文档/openapi.yaml/console；示例不引入 App/Runtime 互相依赖。
  - 验证：`cd site && node scripts/verify-content.mjs`（如需依赖先安装）；`git diff --check`；比较 console 基线与无新增改动；检查改动文件名不包含 `npm-publish.yml`、`release.yml`、`scripts/build-release.sh`、`docs/development/RELEASE.md`。
  - 完成判定：站点中英文校验通过；README/合规声明与实现一致；发布范围零改动；console 基线未变。

- [x] **步骤 20｜最终回归门禁与清单勾选**（最终回归通过）
  - 交付：勾选 `TYPESCRIPT_SDK_CHECKLIST.md` 与 `TYPESCRIPT_SDK_ACCEPTANCE.md` 完成项并记录验证结果；最终交付说明。
  - 验证（仓库根，逐条执行）：
    ```sh
    python scripts/sync_sdk_profile.py --check
    python scripts/generate_runtime_sdk_reference.py --check
    PYTHONPATH=execution/runtime_sdk/src python tests/contract/test_contract.py -v
    PYTHONPATH=sdk/python/src:sdk/levier/src python -m unittest discover -s sdk/python/tests -v
    PYTHONPATH=sdk/levier/src:sdk/python/src:execution/runtime_sdk/src:execution/agent_core/src python -m unittest discover -s sdk/levier/tests -v
    PYTHONPATH=execution/agent_core/src:execution/runtime_sdk/src python -m unittest discover -s execution/runtime_sdk/tests -v
    PYTHONPATH=execution/agent_core/src:execution/runtime_sdk/src:execution/react_runtime/src python -m unittest discover -s execution/react_runtime/tests -v
    PYTHONPATH=execution/agent_core/src python -m unittest discover -s execution/agent_core/tests -v
    python -m compileall -q sdk/python/src sdk/levier/src execution/runtime_sdk/src execution/react_runtime/src execution/langgraph_runtime/src
    make cli-check proto-check structure-check secrets-check scripts-check
    cd sdk/typescript && npm ci && npm run typecheck && npm test && npm run conformance && npm run conformance -- --side app --tier G0 && npm run conformance -- --side runtime --tier G0 && npm run conformance -- --side app --tier G1 && npm run conformance -- --side runtime --tier G1 && npm run build && npm run check-generated
    node sdk/typescript/scripts/check-boundaries.mjs
    git diff --check
    ```
    （Windows 环境命令按需调整 PYTHONPATH 分隔符或使用 Makefile 等价目标；`make cli-check`/`proto-check` 若受本机工具缺失影响需记录并保持 CI 配置正确。）
  - 完成判定：Python 参考门禁无回退、TS G0/G1 全绿、README 合规声明与 conformance 结果一致、清单适用项全部勾选且延期/可选项明确标注，未混入 console/发布改动；console hash 与基线一致，发布文件无新增改动。
  - 验证结果（2026-12-25 Baseline v1.0，Windows/PowerShell）：
    - profile 检查：`sync_sdk_profile.py --check` 通过；`generate_runtime_sdk_reference.py --check` 通过（已同步 `Message.to_proto` 引用）。
    - contract：9 tests OK；sdk/python 44 tests OK（1 个 Windows POSIX 权限测试平台跳过）；sdk/levier 5 tests OK；execution/runtime_sdk 226 tests OK（4 个 Unix socket/MCP 环境相关跳过）；execution/react_runtime 5 tests OK；execution/agent_core 19 tests OK；compileall 通过。
    - `make proto-lint proto-check contract-check cli-check structure-check secrets-check scripts-check` 通过；`proto-check: TypeScript generated files match (4 files)`；structure check OK (17 units, 7 rules)；secret scan OK；Go `go test ./...` 与 `go vet ./...` 通过。
    - TS：`check-generated`、`check:proto`、typecheck、build 通过；vitest 45 files / 259 tests passed；conformance 45/45（全量）及 App G0 11/11、Runtime G0 11/11、App G1 9/9、Runtime G1 14/14 均 0 skipped；boundary OK（App/Runtime isolated, App zero runtime deps, Runtime root lazy, testing isolated）。
    - `git diff --check` 通过；console 基线 hash 仍为 `e1d63309dc691c79176dcdc374a7977cc3a10688` / `cd1880594b0e2fdcff021f8e7b388927d03ee191`；发布相关文件、`docs/api/openapi.yaml`、console 生成物无新增改动；`VERSION`/SDK 版本保持 `1.0.0`，`v1.0.0` tag 未变。
    - 说明：本环境为 Windows，make 等价执行了各目标；提交/PR 尚未创建，工作区改动留给后续提交。

### 阶段 5：Baseline v1.0 补齐（B1–B6）

- [x] **B1｜契约、proto 与 L1 模型对齐**（子代理复核 PASS）：D13 扩展 `ChatMessage.tool_call_id/tool_calls`、`ToolCall`、`ToolManifest.timeout_ms` 并重生成 Go/Python/TS 生成物；canonical schema 增加 `Credentials`/`RunRef`/`Checkpoint`/`Error.request_id`；Python/TS 全链路保留工具字段，旧格式由 `tests/contract/envelopes_legacy.json` 兼容；`RunRef.status` 等 §0 决策落档；D8 §6.3 条款同步。
- [x] **B2｜App 核心强化**（子代理复核 PASS）：App 显式 worker 工具（有界池、SAB 取消、MessagePort 进度、cleanup/close）；发送锁/重连保留；取消/超时/幂等缓存（TTL 5min/容量 1024/重连保留/清理规则）；输入校验与 `deadline_ms` 相对超时。
- [x] **B3｜App L3/L4**（子代理复核 PASS）：`Tool`/`tool`/`schemaFromFunction`/JSDoc；高层 `App` 门面/run/onWait/permission/失败清理/全部 Run/Session/context 转发与 snake_case 别名；App CLI flags/help/config/log-level/脱敏/退出码。
- [x] **B4｜Runtime G0/G1 偏差修正**（子代理复核 PASS）：Channel 有界可配置队列/保留 control/初始失败不重试/Hello 成功才 connected/readyz；Manager 串行 ack/预占/close 等 runner/迟到事件拒绝记录；工具超时优先级与超时映射；Runtime-local worker 执行路径/取消/并发上限/闭包 inline 限制；MCP timeout/approval 保留；`withSessionEdit` AsyncDisposable + callback；SessionStore 错误/异步 FileStore 串行写；EventWriter delta 分桶/seq 失败不推进；RuntimeHarness/driverCapabilities/ModelConfig/ProviderRouter/error 字段。
- [x] **B5｜Runtime G2/L3**（子代理复核 PASS）：human `ask_human`/`SuspendRun`/参数校验/幂等；审批 `TOOL_APPROVAL_REQUIRED` 暂停与按原 invocation_id 经同一 ToolProvider/MCP/超时恢复一次，多次审批可再次暂停；完整子代理委托/自动 finalize/`AGENT_FINISHED` 先于 terminal；tools provider/executor/`TOOL_NOT_AVAILABLE`；ReactAgent 工具循环/多步/max_steps/step/tool timeout/provider error/cancel/流式/单点事件/会话 C3/C4/remaining_calls/answer+permission 恢复/会话保存失败 `SESSION_STORE_ERROR`/checkpoint invocation_id 保留；Runtime CLI 退出码严格按错误类型/Node code 分类；package 子路径导出与 lazy 边界。
- [x] **B6｜Conformance、文档与最终门禁**（子代理最终审核 PASS）：更新 `sdk/typescript/README.md`、根 README/README.zh-CN、`docs/MAP.md`、清单与验收文档；D13/D8/延期表述同步；扩展 B1–B5 回归测试；完整 TS/Python/Go/contract/structure/secrets/scripts/diff/console hash/版本/tag/发布文件门禁通过；保留 `v1.0.0` 与发布延期。

---

## 2. 验收清单

### 2.1 阶段级验收

| 阶段 | 验收项 | 完成标志 |
|---|---|---|
| 决策与边界 | D1–D15 拍板（D8/D9/D13 按 Baseline v1.0 更新）；范围 App G0+L3/L4、Runtime G0+G2/L3；发布与 LangGraph/CrewAI 可选 helper 延后；console 基线未变 | 清单/README 无“待定”；基线文件未越界 |
| 骨架与生成物 | workspace/lock/tsconfig/vitest/忽略规则/exports map；proto TS 生成（消息/stub 分离）与 stale check；OpenAPI TS 生成与 stale check；conformance runner 框架 | `npm ci/typecheck/test/build` 通过；`make proto-check` 通过；`check-generated` 通过 |
| App G0 | 凭据/profile/Secret；HTTP/Run 客户端；工具注册/分发；WS 生命周期/重连/cursor/停止；messages 与 run.submit 合规；`WaitTimeoutError` | App G0 单测通过；`messages.json` 10/10；`context_operations.json` run.submit 通过；WS schema + 4 fixtures golden 通过 |
| App G1 | context.*、pending_request、resumeRun、attach/open 语义、progress、currentCall、cancel；5 项 hello 能力全实现 | `context_operations.json` 10/10；App 无跳过声明；并发取消/上下文隔离测试通过 |
| Runtime G0 | types/config/capabilities；EventWriter/Channel；Manager/Runtime/RunContext 基础/工具路由；envelopes golden；waiting/session 启动校验 | Runtime G0 单测通过；envelopes 11/11；terminal/异常/取消/重连/门禁测试通过 |
| Runtime G1 | Session/checkpoint/wait/finish/emit/resume/call_json/invoke/agent gate；Toolbox+MCP；LLM/chat/delta；RuntimeHarness/Health；公共导出与惰性加载 | `capabilities.json` 14/14；G1 单测通过；惰性加载检查通过 |
| App L3/L4 + Runtime G2/L3 (Baseline v1.0) | App `@tool`/高层门面/CLI/worker tools；Runtime G0/G1 偏差修复、human/审批、完整子代理、tools provider、ReactAgent、Runtime CLI、D13 工具字段穿透与 legacy 兼容 | TS 45 files / 259 tests；conformance 45/45；typecheck/build/check-generated/check:proto/boundary 通过 |
| 工程门禁 | Makefile 目标、CI Node 22 job、proto CI、boundary 脚本、structure/secrets/gitignore；Go test/vet | CI 配置覆盖全部门禁；边界检查通过；App-only 依赖闭包合规；Go test/vet 通过 |
| 文档与回归 | README/合规声明/site 中英文/示例；Python/Go/contract 参考门禁；发布零改动；console 基线；D15 仅登记 | 全量门禁通过；`git diff --check`；console hash 与基线一致；openapi/console 生成物/发布文件无新增变更；版本与 tag 不变 |

### 2.2 Fixture / Gate 映射

| Fixture / 门禁 | 来源 | 目标步骤 | 验收方式 |
|---|---|---|---|
| `messages.json`（10 cases，G0） | `contracts/sdk/conformance/messages.json` | 7（9 复验） | 10/10，不得跳过；错误统一 `INVALID_ARGUMENT` |
| `context_operations.json`（10 cases） | `contracts/sdk/conformance/context_operations.json` | 7（run.submit）、9（其余 9：context 7 + pending 2） | METHOD/path/query、请求体子集、结果形状、`SESSION_ACTIVE` 等错误 `retryable=false` |
| `capabilities.json`（14 cases，G1） | `contracts/sdk/conformance/capabilities.json` | 13（2 session）、14（其余 12，含 agent gate） | 14/14；`declared:[]` 严格空；legacy 宽松模式单测覆盖 |
| App WS schema + fixtures（4 形状样例） | `contracts/app-ws.schema.json`、`sdk/python/tests/fixtures/*` | 8、9 | ajv 校验消息形状与 v2 字段；G1 结束 hello capabilities 精确等于 `contracts/sdk/capabilities.json` 的 `app_features.names`（5 项） |
| RuntimeChannel envelopes（11 messages） | `tests/contract/envelopes.json` + `middleware.runtime.v1` 生成类型 | 3、11 | `fromJSON`/`toJSON` 往返：oneof、snake_case、int64 字符串、Struct、枚举、bytes |
| Profile 基线（18 例） | `contracts/sdk/profile.md`、`contracts/cli/profile-fixtures/profile_cases.json`、Python `profile_resolution.py` | 6、10 | 拆分 raw parse 与 resolver 归一；7 parse + 4 name + 2 server + 5 credentials 语义覆盖 |
| Canonical models | `contracts/sdk/canonical-models.schema.json`、`tests/contract/envelopes.json` + `envelopes_legacy.json` | 6、10、14、B1 | TS/Go/Python 类型与边界转换覆盖字段/空值规则；`input_schema` 对象 vs `input_schema_json` 字符串边界转换一次；D13 tool 字段跨 proto 保留与新/旧 envelope 兼容 |
| Python 参考门禁 | `scripts/sync_sdk_profile.py --check`、`scripts/generate_runtime_sdk_reference.py --check`、`tests/contract/test_contract.py`、§11.5 完整命令、`make cli-check/proto-check` | 20 | 全部通过，无回归 |
| TS 工程门禁 | `npm ci/typecheck/test/conformance/build/check-generated`、`ts-sdk-check`、`ts-sdk-boundary`、structure/secrets/scripts | 18、20 | 全部通过；CI Node 22 job 绿；App-only 闭包无 gRPC/protobuf/LLM/MCP |
| 范围门禁 | git 基线比较 | 19、20 | console hash 与起始一致（仅允许原有改动存在，不允许新增）；无发布 workflow/发布脚本/发布文档改动；无 `npm publish` |

---

## 3. 延期 / 非首版项（明确不验收）

- 发布：`.github/workflows/npm-publish.yml`、Trusted Publishing / `NPM_TOKEN`、release 产物/checksums、`docs/development/RELEASE.md` 发布说明。
- 契约漂移（D15）：`docs/api/openapi.yaml` `/ws` 描述与 console 重生成、既有 `console/**` 未提交改动（保持不动；D13 的 proto/生成物扩展已在 Baseline v1.0 完成，不属于延期项）。
- 可选 G2/L3 延期：LangGraph/CrewAI helper、provider traits、sandbox 部署、并行工具/多智能体编排、独立 `levier` meta 包/Bridge 模板。
- 浏览器支持（仅 Node）。
