<!-- Levier — SDK 规范（baseline v1.0, normative） -->

# Levier SDK 规范（Baseline v1.0）

| 项目 | 内容 |
|---|---|
| 规范版本 | `1.0`（规范性正文，所有语言绑定必须实现） |
| 适用对象 | 所有语言 App SDK 与 Runtime SDK 绑定（Python 为参考实现，后续 TypeScript/Go/Java 等必须逐条满足） |
| 规范性引用 | 本文件；`contracts/sdk/`（模型/能力/操作/profile/conformance）；`proto/middleware/runtime/v1/runtime.proto`；`contracts/app-ws.schema.json`；`docs/api/openapi.yaml` |
| 参考实现 | `sdk/python/src/levier_app/`、`sdk/levier/src/levier/`、`execution/runtime_sdk/src/levier_runtime/` |
| 冲突优先级 | 线格式字节以 `proto/`、`contracts/app-ws.schema.json`、`docs/api/openapi.yaml` 为准；SDK 行为、公共面、布局、错误码、分层约束以本文件与 `contracts/sdk/` 为准。实现与规范冲突时必须修正实现或同步升级规范主版本 |
| 历史文档 | 改造前的审查记录与演进过程见非规范性文档 `docs/logs/audits/SDK_CONVERGENCE_AUDIT.md`（不构成实现要求） |

> 规范用语：**必须**（MUST）是强制要求，违反即不合规；**应该**（SHOULD）是默认要求，
> 偏离必须在语言绑定文档中说明理由；**可以**（MAY）是允许的可选实现；**禁止**
> （MUST NOT）是不可违反的限制。

---

## 1. 范围与确定义

本规范定义“一个语言的 Levier SDK”必须提供的**包布局、模块边界、公共对象、数据模型、
操作语义、能力准入、上下文与检查点规则、配置解析、错误与事件契约、一致性验收**。
语言可以使用惯用命名（大小写/装饰器/结构体），但不得改变本规范定义的语义、能力名、
错误 code、事件字段与层级归属。

一个合规语言绑定由两部分组成，必须同时可独立安装/引入：

1. **App SDK**：声明并服务本地工具，同时提供 Run 与上下文客户端操作。
2. **Runtime SDK**：连接控制面、承接 Run、提供 `run(ctx)` 执行上下文与工具/模型/会话/事件能力。

仅实现 App 侧或仅实现 Runtime 侧时，分别按其范围验收对应章节；`G0` 为任何一侧 1.0
必须完成的最低范围。

---

## 2. 术语

| 术语 | 定义 |
|---|---|
| App | 持有业务状态与本地工具、通过 App Bridge 连接控制面的进程/服务 |
| Runtime | 声明能力、承接 `TaskAssign` 并执行 `run(ctx)` 的进程；一个进程服务一个 `runtime_name` |
| Run | 一次提交到终态（或非终态 `waiting`）的执行，标识 `run_id`，可绑定 `session_id`，有 `attempt`/`lease_epoch` |
| Session / Context（C3） | 跨多次 Run 的逻辑会话；身份与路由元数据归控制面，内容归 Runtime 的 SessionStore |
| Checkpoint（C4） | 某 Run 某 attempt 的中断/恢复快照（opaque bytes，≤1MiB），控制面只搬运不解释 |
| Event | Run 生命周期内的结构化事实；持久事件消耗 `seq`，ephemeral 事件（如 `MESSAGE_DELTA`）`seq=0` |
| Tool | 模型可调用的能力；来源为 App 本地、global、MCP、Runtime-local 四类之一 |
| ToolCall / ToolResult | 一次工具调用及其统一结果；`invocation_id` 是幂等键 |
| Capability | Runtime 执行能力（`checkpoint/waiting/session/custom_events/runtime_tools`） |
| Trait | 部署/策略属性（`sandbox`、`providers`、`labels`、容量、健康端口），不是代码执行能力 |
| App feature | App Bridge hello 协商的协议特性（`tool_call_v2/tool_progress/tool_cancel/idempotent_result/resume_cursor`） |
| L0–L4 | 传输协议层 / 规范模型层 / 内核操作层 / 语言组合层 / 工具脚手架层 |
| G0–G2 | 实现分级：G0 核心必选 / G1 标准常用 / G2 扩展可选 |

---

## 3. 分层、包布局与依赖规则

### 3.1 五层职责（强制）

```text
L4 工具与脚手架       CLI、init 模板、guide、conformance runner、示例
L3 语言惯用组合层      schema 推断装饰器、App 门面、Bridge 模板、ReactAgent/agent_core、
                      LangGraph/CrewAI helper、ProviderRouter、RuntimeHarness、MCP 客户端封装
L2 内核操作面          App: register/serve + run.* + context.* + tool.progress/cancel
                      Runtime: serve + run(ctx) + context/checkpoint + tool.* + event.* + model.chat
L1 规范数据模型        Identity/Credential/ToolSpec/ToolCall/ToolResult/Error/Message/
                      ModelProfile/Timeouts/Event/RunRef/SessionRef/Checkpoint/Resume
L0 传输与协议适配      App Bridge HTTP/WS、RuntimeChannel gRPC、认证/重连/租约/序号/编解码
```

| 层 | 必须负责 | 禁止 |
|---|---|---|
| **L0** | 凭据读取与安全；HTTP/WS/gRPC；hello/心跳/重连；ws_token；Ack/lease/attempt/fencing；事件序号；工具调用关联与幂等标识；线上 JSON/protobuf 编解码；错误响应解码 | 暴露传输细节给业务作者；承载业务判断；决定模型循环、会话内容格式或工具路由策略 |
| **L1** | 提供唯一规范数据模型与字段/空值/JSON 语义；线上类型到规范模型的单向转换；错误码词表 | 依赖任何具体语言框架/LLM SDK；包含 schema 推断、Bridge、Agent 循环等 helper 逻辑 |
| **L2** | 实现 G0 及已声明 G1/G2 操作；能力准入；统一发事件/错误；终态保证；存储接口 | 调用 L3；导入 LLM/框架包；偷偷持久化业务状态；重复实现传输细节 |
| **L3** | 用 L2 操作组合框架适配、Agent 循环、schema 推断、测试替身、门面 | 新增线上协议字段；绕过能力校验；自行再发一份工具/运行事件；自行维护第二份会话状态；成为 L2 语义的另一套定义 |
| **L4** | CLI、模板、guides、conformance runner、示例 | 成为唯一接入路径；在模板里引入区别于 L2 的语义 |

依赖方向**必须**严格单向：`L4 → L3 → L2 → L1 → L0`。L2 **禁止**导入 L3 包；App SDK 与
Runtime SDK **禁止**互相导入（App-only 安装不得引入 Runtime 的 gRPC/protobuf 或 LLM 依赖）；
导入核心 SDK **禁止**急切加载可选依赖（gRPC/YAML/LLM/MCP 客户端等必须按需加载）。

### 3.2 App SDK 必须的目录/模块布局

语言按自身惯例选择包名，但目录与模块职责**必须**存在且边界清晰：

```text
sdk/<lang>/app/
  <app_pkg>/
    __init__          # 公共导出清单（见 §6.1）
    errors            # 规范错误类型与 code 映射
    _profile_resolution  # 或等价共享模块：profile/凭据解析（见 §10；多语言可按 profile.md 实现）
    credentials       # 凭据加载/校验/保存；Secret 包装
    http              # HTTP 客户端与传输抽象、参数/消息校验
    websocket         # App Bridge 连接（或标准库/平台实现）
    app               # LevierApp / 生命周期 / 工具分发 / 取消与进度 / 取消上下文
    tools             # Handler/ToolSpec 定义
    cli               # （L4）标准 App CLI
  facade/             # （L3，可并入同包门面）App + @tool 类型推断 + 便捷方法
  bridge/             # （L3/L4，可选）框架无关 Bridge 模板
```

强制要求：

- `errors`/`credentials`/`http`/`websocket`/`app`/`tools` 必须位于 L2/L0 边界内，**禁止**
  依赖框架、Runtime SDK 或 LLM SDK。
- `@tool` 类型推断、`levier.App` 门面、Bridge 模板属于 L3/L4，**禁止**把其行为当作协议
  核心；它们必须组合 L2 操作并保持相同错误/事件/上下文语义。
- 公共导出（L2/L3 入口）必须稳定且可从包根导入；旧别名保留策略见 §11.4。

### 3.3 Runtime SDK 必须的目录/模块布局

```text
sdk/<lang>/runtime/
  <runtime_pkg>/
    __init__          # 公共导出清单（见 §7.1）
    types             # L1 规范模型（唯一字段定义）
    errors            # 规范异常/错误 code
    _profile_resolution  # 共享 profile 解析（见 §10）
    config            # runtime.yaml/env/profile 加载与校验
    channel/          # L0 RuntimeChannel 客户端、envelope 编解码
    events            # EventWriter：序号、delta 合并、checkpoint 发送
    context           # RunContext / Toolbox 路由 / SubagentContext
    manager           # TaskAssign/Ack/Cancel/Reconcile 生命周期与并发控制
    runtime           # Runtime 进程生命周期、能力合并、Health 接入
    driver            # RuntimeCapabilities/RuntimeDriver 与能力推导
    session           # SessionStore 协议、Memory/File store、SessionHandle、错误
    toolbox           # Toolbox/Tool 统一工具面
    profile           # 调用共享 profile 解析（薄封装）
    health            # /healthz /readyz（可等价实现）
    testing           # （L3，但 G1 必须）离线 RuntimeHarness
    react/            # （L3 可选）ReactAgent + checkpoint codec
    llm/              # （L3 可选）Provider 协议与 HTTP providers
    tools/            # （L3 可选）ToolProvider/ToolExecutor 适配
    mcp/              # （L3 可选）共享 MCP Runtime 客户端
    human             # （L3 可选）ask_human 注册与暂停工具
    cli               # （L4）Runtime CLI 外壳
```

强制要求：

- L2 核心模块（除 `testing`/`react`/`llm`/`tools`/`mcp`/`human`/`cli` 外）**禁止**导入
  可选 L3 模块；`react` 必须可在未安装 `agent_core` 时不被核心导入。
- `types` 是 Runtime 侧唯一 L1 模型定义；`llm`/`tools`/`react` 等必须复用或薄别名该
  模型，不得复制字段定义（agent_core 作为独立 L3 契约边界允许在 adapter 处做一次转换）。
- `testing` 属于 G1 验收工具，不启动控制面/模型即可运行 `run(ctx)`；其他语言必须提供
  等价 harness。

### 3.4 新语言绑定仓库交付布局

```text
sdk/<lang>/
  app/...              # App SDK 源码/包
  runtime/...          # Runtime SDK 源码/包
  tests/               # 单元测试 + G0/G1 行为测试
  conformance/         # 消费 contracts/sdk/conformance 的 runner
  README.md            # 仅写安装/包名/命名风格/L3 差异；语义引用本规范，禁止另立正文
```

**禁止**在新语言目录复制或改写本规范正文形成第二份语义来源。

---

## 4. L1 规范数据模型与错误契约

### 4.1 模型（强制字段）

字段名与空值规则以 `contracts/sdk/canonical-models.schema.json` 为准；语言绑定可用惯用
类型（struct/class/interface），但序列化到契约/线格式时字段语义必须一致：

| 模型 | 必须字段 | 规则 |
|---|---|---|
| `Identity`/`Credentials` | `app_id`, `app_name`, `api_key(secret)`, `server` | `api_key` 为 Secret，禁止出现在 repr/日志/错误文本；`server` 去尾 `/` |
| `ToolSpec` | `name`, `description`, `input_schema(object)`, `timeout_ms>=0`, `scope`, 可选 `approval` | 名称在 App 内唯一；schema 必须是 JSON Schema 对象；`timeout_ms=0` 表示未设置（App 注册工具默认超时为正值）；`scope ∈ {local, global, runtime, mcp}` |
| `ToolCall` | `call_id`, `name`（必填），可选 `arguments_json`, `invocation_id` | `arguments_json` 是 JSON object 字符串；`invocation_id` 是幂等键 |
| `ToolCallResult` / `ToolResult` | `ok`, 可选 `result_json`(成功), `error_code`/`error_message`/`retryable`(失败) | 成功/失败二选一；失败保留 code/retryable；`result_json` 空字符串视为无结果 |
| `Error` | `code`, `message`, `retryable`, 可选 `details`/`request_id` | 所有 SDK 传输/校验/运行时/协议异常必须映射到该结构；业务按 code 分支 |
| `Message` | `role ∈ {system,user,assistant,tool}`, `content`, 可选 `name`, `tool_call_id`, `tool_calls` | 输入消息与模型消息共用同一模型；映射转换必须保留 `tool_call_id/tool_calls` |
| `ModelProfile` | `provider`, `model`, 可选 `base_url`, `params` | provider 凭据由 L0 Secret 注入，规范模型不序列化 `api_key` |
| `Timeouts` | `run_ms`, `tool_ms`（整数毫秒，0=未设置） | 超时由 SDK/控制面强制执行并映射稳定错误码 |
| `Event` | `run_id`,`attempt`,`seq`,`source`,`event_type`,`ts_ms`,`data` | 持久事件 `seq≥1` 递增；ephemeral `seq=0`；`CUSTOM` 必须有 `name`/`schema_version` |
| `RunRef` | `run_id`, `status`, `attempt`, 可选 `session_id`/`trace_id`/时间戳 | 状态集合：`queued/running/waiting/completed/failed/cancelled/timeout`；终态集合：`completed/failed/cancelled/timeout`；`waiting` 为非终态可恢复；提交响应可使用 `queued` |
| `SessionRef` | `session_id`, `app_id`, `status`, 可选 `tenant_id/current_run_id/daemon_id/expires_at` | 控制面只保存元数据投影，不保存对话内容 |
| `Checkpoint` | `session_id`, `event_seq_watermark`, `state(opaque bytes)` | `state` 上限 1MiB；平台不理解内容，Runtime 负责版本校验 |

### 4.2 JSON 边界规则（强制）

- 线上协议 `arguments_json`/`result_json` 是 JSON 字符串；由 L0/L1 适配器在边界**转换一次**，
  业务/L2 作者操作对象/映射或语言原生结构；禁止业务代码反复手工 `json.loads/dumps`
  （提供 `ToolResult.json(default)` / `call_json` 等解析入口）。
- 序列化必须为 UTF-8 合法 JSON，**禁止 NaN/Infinity**（`allow_nan=false` 等价语义）；
  不可序列化的返回值必须映射为 `TOOL_EXEC_ERROR`，不得导致进程/循环崩溃。
- 空语义固定：缺少工具参数=`{}`；空结果字符串视为无结果/null；`resume` 的 JSON `null`
  与“未提供”必须有独立标志区分（`resume_value_set`）。
- 校验失败统一映射规范错误 kind/code：`INVALID_ARGUMENT`（客户端输入校验）以及各操作的
  稳定领域错误 code（见 §4.3）。

### 4.3 错误码词表（最小强制集合）

| 场景 | code | retryable |
|---|---|---|
| 客户端输入/消息格式非法 | `INVALID_ARGUMENT` | false |
| 鉴权失败/凭据缺失 | `UNAUTHORIZED` / `CREDENTIALS_ERROR` | false |
| App 未激活 | `APP_INACTIVE` | false |
| App 无可达连接 | `APP_UNREACHABLE` | true |
| 未知工具 | `TOOL_NOT_FOUND` | false |
| 工具参数非法 | `BAD_TOOL_ARGUMENTS` | false |
| 工具执行异常 | `TOOL_EXEC_ERROR` | false |
| 工具结果非法 JSON | `BAD_TOOL_RESULT` | false |
| 工具超时 | `TOOL_TIMEOUT` | true |
| 工具被取消 | `TOOL_CANCELLED` | false |
| 工具传输失败 | `TOOL_TRANSPORT_ERROR` | true |
| 工具未配置/不可用 | `TOOL_NOT_AVAILABLE` | false |
| MCP runtime 不可用/超时/错误 | `MCP_RUNTIME_UNAVAILABLE` / `MCP_RUNTIME_TIMEOUT` / `MCP_RUNTIME_ERROR` | 按来源 |
| Session 有活跃 Run | `SESSION_ACTIVE` | false |
| Session/Session 状态不存在或关闭 | `SESSION_NOT_FOUND` / `SESSION_CLOSED` | false |
| Runtime 未配置 Session 能力/store/session_id | `SESSION_UNAVAILABLE` | false |
| Session 内容不是合法 JSON 对象 | `SESSION_STATE` | false |
| Session store 读失败/运行期错误 | `SESSION_STORE_ERROR` | false |
| 非法 checkpoint | `INVALID_CHECKPOINT` / `CHECKPOINT_UNSUPPORTED` / `CHECKPOINT_NOT_PAUSED` | false |
| 未声明 waiting 或未保存 checkpoint 就返回 waiting | `WAITING_NOT_SUPPORTED` / `WAITING_WITHOUT_CHECKPOINT` | false |
| 缺少 resume 值 | `RESUME_VALUE_REQUIRED` | false |
| Runtime 未捕获异常 | `RUNTIME_ERROR` | false |
| Runtime 使用操作/能力不当 | `RUNTIME_USAGE` | false |
| 配置错误/启动失败 | `CONFIG_ERROR` | false |
| 传输/协议层失败 | `TRANSPORT_ERROR` / `PROTOCOL_ERROR` | 传输通常 true，协议 false |

控制面/线上错误响应可能返回更多业务 code；SDK **必须**原样保留 `code`/`message`/
`retryable`/`request_id` 与可选 `details`，禁止吞掉或改名。

---

## 5. 统一操作词表

`contracts/sdk/operations.json` 是操作名/侧别/等级的机器可读源；语言绑定可惯用命名，
但语义与错误必须一致：

| 组 | 规范操作 | 侧别 | 等级 | 必须语义 |
|---|---|---|---|---|
| 身份 | `identity.load` | 双方 | G0 | 按 §10 解析凭据/profile/服务器地址；秘密不泄漏 |
| 服务 | `app.serve` / `app.stop` | App | G0 | 连接并服务工具直到停止/信号；可重启；优雅停止 |
| 服务 | `app.start` / `app.close` | App | G1 | 后台连接/关闭；可重复 start/close |
| 运行时 | `runtime.serve` / `runtime.stop` | Runtime | G0 | 连接控制面、Hello/心跳/重连、服务 `run(ctx)`、优雅停机 |
| 工具 | `tool.declare` / `tool.register` | 双方 | G0 | 声明唯一工具（名称/描述-schema/超时/handler）；Runtime-local 需 `runtime_tools` 准入且必须早于首次 toolbox/chat |
| 工具 | `tool.progress` | App | G1 | 为当前调用发送 advisory 进度；无线程/协议异常不得影响最终结果 |
| 工具 | `tool.cancel` | App | G1 | 设置当前调用取消标志；取消异步任务；结果 `TOOL_CANCELLED` |
| 工具 | `tool.list` / `tool.call` | Runtime | G0 | 列出/调用统一工具路由（App/global/MCP/Runtime-local） |
| 工具 | `tool.call_json` | Runtime | G1 | `tool.call` + JSON 解码；失败抛携带规范字段的错误或返回 default |
| Run | `run.submit` | App | G0 | 提交 Run（prompt 或结构化 messages 互斥；params/model/timeouts/session）；支持幂等键；返回 `run_id/session_id/status` |
| Run | `run.get` / `run.wait` / `run.events` | App | G0 | 读取 Run；等待终态或 waiting；支持 `after_attempt/after_seq/limit` 分页及 `caught_up` |
| Run | `run.cancel` / `run.resume` | App | G0/G1 | 取消活跃 Run；恢复 waiting Run（外部恢复值） |
| 模型 | `model.chat` | Runtime | G1 | 用本次 Run 解析的模型补全/流式；保留完整消息字段；错误归一 |
| 事件 | `event.reply` / `event.finish` | Runtime | G0/G1 | 发 `MESSAGE_COMPLETED`；`finish` 先校验事件+能力再发一条最终回复后跟 custom events |
| 事件 | `event.emit` / `event.custom` / `event.error` | Runtime | G1 | 固定事件/CUSTOM（需 `custom_events`）/标准化 ERROR；序号由 SDK 分配 |
| 上下文 | `context.attach/open/list/get/events/close/rotate` | App | G1 | 见 §8.2；会话是身份/生命周期/事件投影，不读写 Runtime 内容 |
| 上下文 | `context.load/save/edit/delete/load_raw/save_raw` | Runtime | G1 | 见 §8.3；需 `session` 准入；错误映射 `SESSION_UNAVAILABLE/SESSION_STATE` |
| 检查点 | `checkpoint.save` | Runtime | G1 | 保存 opaque state ≤1MiB；需 `checkpoint`；C4 与 C3 分离 |
| 检查点 | `wait.pause` | Runtime | G1 | 保存 checkpoint 后返回 `"waiting"`；需 `waiting`（隐含 checkpoint） |
| 检查点 | `resume.read` | Runtime | G1 | 读取 `resume_from` 与 `resume_value(_set)`；区分 null 与未提供 |
| 组合 | `agent.sub` | Runtime | G2 | 同一 Run 内子代理；需 `custom_events`；事件带 `agent/agent_id`；随 Run 结束不持久化 |

---

## 6. App SDK 规范

### 6.1 必须公共面（导出与行为）

App SDK 必须暴露以下对象/操作（命名可按语言习惯，但语义与能力必须齐全）：

| 能力 | 必须行为 |
|---|---|
| 凭据/Profile | 按 §10 解析凭据路径、server、MCP refs；`Secret` 类型隐藏 key；POSIX 校验 0600；支持环境覆盖 |
| 低层 App | 构造时校验 `LEVIER_APP_ID` 与凭据 `app_id` 一致；读取凭据/server/transport/logger/on_event/mcp_refs |
| 工具声明 | 低层 `tool(name, *, description, schema, timeout_ms)` 装饰器 + 注册 `Tool` 对象；高层 `@tool` 从签名/类型/文档推断 schema（L3）；重复名/空名/非正超时拒绝 |
| 服务生命周期 | `serve()`/`run()`（无 prompt）、后台 `start(timeout)`/`close()`、`stop()`、`wait_connected(timeout)`、`run_cli(register)`；必须可重启且停止时取消在途调用 |
| Run 操作 | `submit_run`（prompt 或 messages 二选一；严格校验）、`wait_run`、`get_run`、`get_events`、`cancel_run`、`resume_run`、`list_model_providers`、`tools_manifest`、`pending_request` |
| 一次 Run | 高层 `run(prompt, *, runtime, runtime_type, session_id, provider, model, max_steps, run_ms, tool_ms, timeout, print_output, on_wait)`：临时后台服务→提交→等待/自动回答 `on_wait`→打印最终 `MESSAGE_COMPLETED`→关闭连接；无 callback 时 waiting 原样返回 |
| 上下文操作 | `list_sessions(limit)`、`get_session(id)`、`list_session_events(id, after_attempt, after_seq, limit)`、`get_session_events(...)`、`close_session(id)`、`rotate_session(id="", close=True)`（返回新不透明 session_id） |
| 调用上下文 | `current_call()` 返回 `ToolCallContext{invocation_id,run_id,correlation_id,cancelled,wait(timeout)}`；`cancelled` 属性；`progress(value)` |
| 错误类型 | `LevierError` 基类含 `code/message/retryable`；`HTTPError(status,code,message,retryable,request_id,details)`、`TransportError`、`ProtocolError`、`AppInactiveError`、`ToolExecutionError(code,message,retryable)`、`ToolCancelledError`、`CredentialsError(code=CREDENTIALS_ERROR)`；`INVALID_ARGUMENT` 可映射为输入校验异常但必须保留 code/kind 规则 |

### 6.2 生命周期（强制状态机）

```text
读取/校验凭据 → GET /api/v1/apps/{id} 校验 active → POST /api/v1/apps 注册工具(及 mcp_refs)
→ POST /api/v1/ws-token → 建 WebSocket → 发送 hello → 接收 hello_ack/读取循环
断线 → 指数退避(0.5s..30s, 含抖动) → 重新检查 active/注册/取 token/连接
停止信号或 stop() → 关闭 WS/取消在途调用/关闭异步循环/恢复信号处理器
```

强制规则：

- 鉴权/权限/未激活错误（HTTP 400/401/403/404/409 或 `AppInactiveError`）**必须**直接失败退出，
  不重试。
- 连接前**必须**以当前工具 manifest 注册；hello **必须**携带与进程实际可执行工具一致的
  `tools` 清单、`protocol/protocol_version=2`、`client/version`、`capabilities`（见 §9.2）
  与可选 `runner_id/spec_name/resume_cursor`。
- 重连后 **必须** 基于 `resume_cursor` 重发订阅（`subscribe` 携带 `last_attempt/last_seq`）；
  `run_completed` 对应 cursor **必须**清除。
- `run()` **必须**在入口复位停止状态，支持 `start()/close()` 后再次 `start()`；`stop()` 与
  `_connect()` 竞态时连接建立后必须立即关闭并退出。
- `idle_timeout` **必须**在有在途工具调用时暂停计时，并在在途调用完成后重新计满；`max_calls`
  **必须**等待在途 worker 把结果发完后再退出。
- 所有 WebSocket 写（hello/订阅/ping/pong/进度/结果/close）**必须**串行化（连接级发送锁），
  避免帧交错。

### 6.3 本地工具执行、进度与取消

- `local_tool_call` **必须**校验 `msg_id/invocation_id` 非空且 `arguments_json` 解析后为 JSON
  object；参数解析失败返回 `TOOL_EXEC_ERROR`；未知工具返回 `TOOL_NOT_FOUND`；`correlation_id`
  必须等于收到的 `msg_id`；`invocation_id` 原样返回；v2 结果带 `idempotent: true`。
- **并发**：读循环 **必须**不因 handler 执行阻塞；handler 在有界/可回收 worker 上执行，支持
  同时多个在途调用；重复的活跃 `invocation_id` **必须**拒绝（记录告警并忽略新调用），不得
  覆盖旧调用。
- **调用上下文**：handler 所在同步线程与异步任务 **必须**可获取当前调用上下文（线程本地 +
  `contextvars`/等价任务局部传播）；并发异步调用不得串台或丢失上下文。禁止用“全局唯一
  在途调用”推断上下文导致错误归属。
- **handler 签名**：`handler(arguments: Mapping) -> JSON-serializable`；允许 `async def`/返回
  awaitable。异步 handler 必须运行在 App 级常驻事件循环（loop-bound 资源跨调用复用，禁止
  每次 `asyncio.run` 新建循环）；循环关闭时需取消/回收未完成任务。
- **进度**：`progress(value)` 发送 `local_tool_progress{correlation_id,invocation_id,run_id,
  progress_json}`；可跨线程调用；JSON 不可序列化/连接断开返回失败但不影响最终结果。
- **取消**：收到 `{"type":"cancel","invocation_id","reason"}` 后：
  1. 设置该调用取消标志（`ToolCallContext.cancelled`/`app.cancelled` 立即为真）；
  2. 若为异步 handler，取消其任务 future；
  3. 同步 handler 为**协作式**：通过 `current_call().wait(timeout)` / `cancelled` 轮询并退出，
     或抛 `ToolCancelledError`；规范明确不检查标志的同步代码无法被安全强杀；
  4. 取消后无论 handler 返回正常值还是取消异常，结果 **必须**映射为
     `error.code="TOOL_CANCELLED"`；`asyncio.CancelledError` / `concurrent.futures.CancelledError`
     同样映射 `TOOL_CANCELLED`；
  5. 断线/重连/停止时 **必须**取消全部在途调用；取消前尚未开始的调用直接返回 `TOOL_CANCELLED`；
     已停止后 handler 不得再启动新的异步事件循环。
- **Node/JS 语言绑定同步 handler 条款**：由于 JS 无法把捕获主线程闭包的函数迁移到 worker
  线程，Node 绑定允许 `execution: "worker" | "inline"`。`execution: "worker"` 的自包含同步
  handler 必须在有界 worker 池执行并满足非阻塞/取消/进度要求；async handler 留在主事件循环
  并使用任务局部上下文传播；未标记 worker 的闭包同步 handler 走 inline 兼容路径，其阻塞
  限制必须在绑定 README 明确声明。该条款不改变其他语言或 async/worker handler 的 MUST 语义。
- **错误映射**：`ToolExecutionError` 保留 `code/message/retryable`；`ToolCancelledError`
  code=`TOOL_CANCELLED`；其他异常映射 `TOOL_EXEC_ERROR`；handler 异常/不可序列化结果必须变成
  工具结果而不是终止服务循环。

### 6.4 App Bridge 消息处理（与 `contracts/app-ws.schema.json` 一致）

| 消息 | 方向 | 必须行为 |
|---|---|---|
| Client `hello` | App→MW | `type=hello`, `protocol`/`protocol_version∈{1,2}`, `client`, `version`, `capabilities[]`, 可选 `resume_cursor/tools/runner_id/spec_name` |
| Server `hello_ack` | MW→App | 记录协商 `protocol`、`connection_id`、`capabilities[]`、`heartbeat_interval_ms`；`connected` 事件置位；重发待订阅 |
| Client `subscribe` | App→MW | `{type,run_id,last_attempt,last_seq}`；与 `resume_cursor` 一致 |
| Server `local_tool_call` | MW→App | 字段 `msg_id/invocation_id/run_id?/tool_name/arguments_json/timeout_ms/deadline_ms?/idempotent?` |
| Client `local_tool_result` | App→MW | `correlation_id=msg_id`, `invocation_id`, `ok`, `result_json` 或 `error{code,message,retryable}`, 可选 `run_id/idempotent` |
| Client `local_tool_progress` | App→MW | `correlation_id?/invocation_id/progress_json/run_id?`；Server schema `correlation_id` 可选，SDK 应发送 |
| Server `cancel` | MW→App | `{type,cancel,invocation_id,reason?}`；按 §6.3 处理 |
| Server `event` | MW→App | 记录 `(run_id,attempt,seq)` 为 `resume_cursor`；转发到 `on_event` |
| Server `run_completed` | MW→App | 与 cursor 的 run_id 一致则清空 cursor |
| `ping`/`pong` | 双向 | 收到 `ping` 回 `{"type":"pong"}`；读超时按 `ping_interval` 发 `{"type":"ping"}` |
| `caught_up`/`error` | MW→App | 转发到 `on_event`；未知类型/可选字段必须忽略，不得崩溃 |

### 6.5 App 客户端操作细节

- `submit_run(prompt=None, *, messages=None, runtime="", runtime_type="", session_id="",
  provider="", model="", max_steps=8, run_ms=60000, tool_ms=10000, idempotency_key="", params=None)`：
  `prompt` 与 `messages` 互斥；`messages` 必须是消息对象序列（禁止顶层 Mapping/str/bytes），
  每条必须有非空字符串 `role` 与存在且为字符串的 `content`，`name` 若存在必须为字符串；
  空 prompt/messages 拒绝；请求体 `input` 为规范化消息数组、`params` 合并 `{"max_steps":8,...}`、
  `timeouts:{run_ms,tool_ms}`；`runtime_name/runtime/session_id/model` 非空才发送；POST `/api/v1/runs`
  期望 202 并带幂等键头；返回体必须含 `run_id/status`（含 `session_id/ws_token` 时透传）。
- `wait_run` 轮询直到状态 ∈ `{completed,failed,cancelled,timeout,waiting}`，超时抛
  `TimeoutError` 或语言绑定等价异常，并映射规范错误 `TRANSPORT_ERROR`（`retryable=true`，
  TS 为 `WaitTimeoutError`）；`get_events` 支持 `after_attempt/after_seq/limit(1..1000)` 并校验非负整数；`list_events` 返回完整列表响应含 `caught_up`。
- `pending_request(run_id)` / `describe_pending_request(events, run_id)` **必须**按事件流算法：
  遍历所有事件的 `TOOL_CALL_BEGIN/TOOL_CALL_END`（`pending_request` 分页直到 `caught_up`），
  遇 `TOOL_CALL_END.error_code == "TOOL_APPROVAL_REQUIRED"` 记录 permission；否则返回最后
  一个仍未关闭的工具调用为 question（`question` 从参数 `question/prompt/reason/message`
  提取）；无可识别调用返回空 question（`kind="question", tool=""`）。
- `list_sessions(limit 1..1000)`、`get_session(session_id)`、`list_session_events(...)`、
  `close_session(session_id)`、`rotate_session(session_id="", close=True)`：session_id 必须
  为字符串并 strip 非空（rotate 允许空字符串但非字符串拒绝）；`rotate_session` 若旧 id 非空且
  `close=True` 必须先调用 close（`SESSION_ACTIVE` 等错误原样抛出），然后返回新 32 位不透明
  id（uuid4 hex 等价）；不得声称删除 Runtime 内容。
- `LevierApp` 与高层门面必须保持相同操作语义；高层 `App` 方法转发不得增加第二套状态或异常。

---

## 7. Runtime SDK 规范

### 7.1 必须公共面

包根必须导出（或语言等价类型/接口）：`Runtime`、`RunContext`（别名 `Context`）、
`RunFunction`、`RuntimeConfig`/`MiddlewareConfig`/`load_runtime_config`、`RuntimeCapabilities`、
`RuntimeDriver`、`Toolbox`、`Tool`、`ToolResult`、`ToolCall`、`ToolCallError`、`ToolSpec`、
`Message`、`ModelConfig`、`Timeouts`、`McpBinding`、`SessionHandle`、
`SessionUnavailableError`、`SessionStateError`、`RuntimeUsageError`、`ConfigError`、
`SubagentContext`/`SubagentInfo`/`SubagentRegistry`；`SessionStore`、`MemorySessionStore`、
`FileSessionStore`、`from_config` 必须由规定的 `session` 模块导出；`testing` 必须独立模块导入
且不随核心包根加载。
可选 L3 模块（`llm`/`react`/`tools`/`mcp`/`human`）不得在核心导入时加载。

### 7.2 进程生命周期与 RuntimeChannel

- 入口：`Runtime.start(run, *, capabilities=None, config=None, environ=None, handle_signals=True)`
  与 `Runtime.from_config(path=None, ...)` 构造后 `.run(run)` / `.serve(run, ...)` / `.serve_driver(driver)`；
  `run(ctx)` 异步返回 `"completed" | "failed" | "cancelled" | "waiting"`；其他返回值按
  `INVALID_RUNTIME_STATUS` 错误 + terminal `failed` 处理。
- 建立单一双向 gRPC 流 `RuntimeService.Channel`；首条消息必须 `Hello`：
  `daemon_id=instance_id`, `runtime_name`, `auth_token`, `runtime_type`（兼容字段）,
  `max_concurrent_runs>=1`, `version`, `labels`, `capabilities{name:"true"}`,
  `running_runs[{run_id?,lease_epoch}]`（重连时上报）。
- `connected`/`/readyz` 在 Hello 成功写入活跃流后置为已连接（v1 proto 无 Hello ack）；首次连接
  失败直接返回传输错误/退出码 4，不进入重连退避；重连退避仅用于已建立连接后的断线。
- 心跳默认每 10s 发送 `Heartbeat{running_count,cpu_load?,mem_mb?}`；出站使用有界队列（控制消息
  优先于事件流，避免事件拥塞饿死心跳/Ack/结果）；断线指数退避（初始 1s，最大 30s，含抖动，
  稳定连接≥5s 后重置）。
- 接收 `TaskAssign` 必须校验：`envelope.run_id==assign.run_id`、`run_id/app_id` 非空、
  `attempt/lease_epoch>=1`、接收中未 draining、`resume_value_json` 若存在必须是合法 JSON；
  校验失败或容量满（`len(active)>=max_concurrent_runs`）必须发送 `TaskAck{accepted:false,reason}`；
  重复同 epoch 的活跃 run 必须 ack accepted 且不重复执行；不同 epoch 活跃 run 拒绝。
  `TaskAck.accepted=true` 后才创建 RunContext 并发送 `RUN_STATUS running`。
- `Cancel{reason}`/`Reconcile.cancel_run_ids` **必须**设置取消事件并取消执行任务；`run(ctx)`
  被取消/抛 `CancelledError` → terminal `cancelled`；未捕获异常 → 发 `ERROR(code=RUNTIME_ERROR,
  message,retryable=false)` 且 terminal `failed`。terminal 后不得再发持久事件；执行结束
  **必须**关闭 toolbox/MCP 会话并移除活跃 run。
- `waiting` 规则：返回 waiting 前必须有成功 checkpoint（否则 `WAITING_WITHOUT_CHECKPOINT`）且
  若存在显式能力声明则必须声明了 `waiting`（否则 `WAITING_NOT_SUPPORTED`）；终态/超时由
  控制面/manager 决定，SDK 只回报状态。
- 健康端点：若配置 `health_address` 非空，必须提供 `GET /healthz`（进程存活 200）与
  `GET /readyz`（已连接控制面 200，否则 503），绑定失败只告警不导致 Runtime 退出。默认
  `0.0.0.0:8081`；空字符串禁用。
- 配置/profile 加载见 §10.3；非法配置必须抛 `ConfigError`（含 `code=CONFIG_ERROR`），
  禁止静默回退到不会持久化会话的错误状态（如声明 session 却无 store）。

### 7.3 `RunContext` 契约

每个 `TaskAssign` 创建一个新的 RunContext（每次 attempt 独立），必须提供：

| 成员 | 语义 |
|---|---|
| `runtime_name`, `run_id`, `app_id`, `attempt`, `trace_id`, `started_at` | 只读标识与时间 |
| `input: Message[]` | 本次 Run 输入（C1），保持输入顺序与字段 |
| `params: dict`, `model: ModelConfig|null`, `tools: ToolSpec[]`, `mcp_bindings: McpBinding[]`, `timeouts: Timeouts` | 控制面下发材料；`tools` 随 runtime-local 注册追加 |
| `session_id: str|null`, `session: SessionHandle` | C3 访问；见 §8.3 |
| `resume_from: bytes|null`, `resume_value`, `resume_value_set` | C4 恢复输入；严格区分 null 与未提供 |
| `cancel_event`, `cancelled: bool`, `task` | 取消信号；SDK 在任务取消时置位 |
| `logger` | 必须自动带 run_id/app_id/runtime_name/attempt/trace_id 的结构化 logger |
| `subagents: SubagentRegistry` | 当前 Run 的子代理注册表 |
| `reply(text, *, role="assistant")` | 发一条 `MESSAGE_COMPLETED`（SDK 生成 message_id、序号） |
| `finish(text, *, role="assistant", events=None)` | **先**校验事件形状/name 非空/JSON 可序列化/`custom_events` 能力，**再**发最终回复，随后按序发 CUSTOM；校验失败不得发出回复 |
| `emit(event_type, data, *, ephemeral=False, name="", schema_version="")` | 发固定事件；`CUSTOM` 必须受 `custom_events` 准入；未知类型/非法元数据抛 `RUNTIME_USAGE`/usage error |
| `emit_custom(name, data, *, schema_version="1", ephemeral=False)` | 发 `CUSTOM`；需 `custom_events`；name 非空 |
| `error(code, message, *, retryable=False, data=None)` | 发标准化 `ERROR` |
| `checkpoint(state: bytes|Mapping)` | 校验 `checkpoint` 能力 + 大小≤1MiB + JSON 无 NaN；发 Checkpoint（session_id 可空表示 run 域）与 `CHECKPOINT_SAVED`；记录已保存 |
| `wait(state)` | 校验 `waiting` 能力→保存 checkpoint→返回 `"waiting"` |
| `toolbox()` | 懒构建并缓存统一 Toolbox；打开 MCP 会话并注册路由；异常映射规则见 §7.4 |
| `chat(messages=None, *, tools=None, on_delta=None)` | 用本次 Run 的 `model` 调 provider；默认 messages=`ctx.input`、tools=可见 specs；无 model 抛 `RUNTIME_USAGE`；必须保留 `tool_call_id/tool_calls` 字段；流式 delta 回调；provider 错误归一为 `LLMError` |
| `register_tool(name, handler, *, description="", schema=None, timeout_ms=0)` / `tool(...)` | 注册 Runtime-local 工具；必须早于首次 `toolbox()/chat()/invoke()`；名称非空无空白、不可与已下发工具冲突；受 `runtime_tools` 准入；追加 scope=`runtime` 的 ToolSpec |
| `call_tool(name, arguments=None, *, timeout_ms=None, emit_events=True, invocation_id="")` | 统一路由器；支持 Mapping/JSON 字符串；非法参数映射 `BAD_TOOL_ARGUMENTS`（runtime-local）或 `TOOL_EXEC_ERROR`；超时默认 `timeout_ms > tool.timeout_ms > ctx.timeouts.tool_ms > 60000`；所有来源事件由本路由器单点发射并可去重；返回值 `ToolResult` |
| `call_json(name, arguments=None, ..., default=UNSET)` | `call_tool` + JSON 解析；失败无 default 抛 `ToolCallError{tool_name,error_code,error_message,retryable,result}`，有 default 返回 default；空结果返回 null；非法 JSON 抛 `BAD_TOOL_RESULT` |
| `invoke(call, *, toolbox=None)` / `invoke_all(response, *, toolbox=None)` | 解析模型 ToolCall（mapping/对象 `name/arguments_json|arguments/invocation_id/call_id`）并路由；`invoke_all` 顺序执行所有调用 |
| `close_toolbox()` | 关闭并幂等清理 toolbox/MCP 会话与路由；manager 在 run 结束自动调用 |
| `agent(name, *, agent_id=None)` | 异步上下文管理器；进入发 CUSTOM `AGENT_STARTED`，退出（正常/异常/取消）发 `AGENT_FINISHED` 并更新 registry；需 `custom_events`；事件带 `agent/agent_id`；子代理上下文视图包含 `name/agent_id/cancelled/reply/error/emit/emit_custom` 并委托父 ctx |

### 7.4 工具路由、Toolbox 与 MCP

- **来源与合并顺序**：控制面下发工具（local/global）→ Runtime-local → MCP（按 bindings 顺序）。
  同名冲突：控制面/已见工具优先；MCP 冲突跳过并告警，**禁止**为被跳过工具注册路由或覆盖已有
  路由。Toolbox 必须支持长度/迭代/索引、`find(name)`、`local()`（scope != mcp）、`mcp()`、
  `specs()`（模型 ToolSpec 列表）、`call(name, arguments, invocation_id="")`、`close()`。
- **单一事件发射者**：一次工具调用的 `TOOL_CALL_BEGIN/TOOL_CALL_END` 只能由统一工具路由器或
  （ReAct 事件桥）恰好一个所有者发出；同 Run 内按 `invocation_id` 去重，禁止 MCP 封装、
  ReactAgent、helper 重复发；`emit_events=False` 仅允许内部 helper 在自身负责事件桥时使用。
  事件字段：BEGIN 含 `invocation_id/tool_name/arguments_json`（+可选 `tool_scope`）；END 含
  `invocation_id/tool_name/ok/duration_ms` + 成功 `result_json` 或失败 `error_code/error_message/
  retryable`（+可选 `tool_scope`）。`tool_scope` 按来源为 `local/global/runtime/mcp`。
- **Runtime-local**：handler 可同步/async；在线程池执行同步 handler；结果 JSON 化失败 →
  `TOOL_EXEC_ERROR`；超时 → `TOOL_TIMEOUT`（retryable=true）；解析非 object 参数 → 错误；
  scope=`runtime`。Node/JS 绑定受 §6.3 同一语言约束：async handler 留在主事件循环；同步闭包
  handler 可内联执行（README 声明限制），需要非阻塞隔离时使用显式 worker 工具或外部 worker。
- **MCP**：`toolbox()` 首次打开时按 `ctx.mcp_bindings` 连接共享 MCP Runtime（socket 从
  `LEVIER_MCP_RUNTIME_SOCKET`/profile 解析）；有 bindings 但未配置 socket 时视为 MCP 未启用，
  仅告警并跳过（不当作 open 失败）；已配置 socket 时 `open` 失败发 `ERROR`（`McpRuntimeError.code`
  或 `MCP_RUNTIME_ERROR`）并跳过该 binding；返回无 session_id 同样报错；工具按服务端名称
  （含 `mcp__server__` 命名空间）加入；`call` 在路由层用 `asyncio.wait_for`/等价超时边界
  （`tool_ms + 1s` 宽限）强制 `TOOL_TIMEOUT`；关闭时逐 session close 失败仅告警并关闭客户端。
- **`ToolProvider`/`ToolExecutor`（L3 `tools`）**：若提供，`ToolProvider` 必须有
  `open(ctx)->Sequence[ToolSpec]`、`call(ctx, ToolCall, timeout_ms)->ToolResult`、
  `close(ctx)`；`ToolExecutor` 为 `call(ctx, call, timeout_ms)` 可调用适配成 provider；
  未配置时返回 `TOOL_NOT_AVAILABLE`。
- **L3 helper 约束**：ReactAgent/LangGraph 等执行工具时必须经 L2 路由，不得绕过能力/事件/
  会话契约。

### 7.5 模型调用与 Provider（L3 `llm`）

- 模型解析由控制面完成并下发 `ctx.model`（provider/model/api_key/base_url/params）；
  `providers` 只是部署 trait，不改变 `ctx.chat` 语义。`ctx.chat` 使用 `ProviderRouter`
  按 provider 路由：`anthropic` → Anthropic Messages provider；`deepseek/openai` →
  OpenAI-compatible provider；未知 provider 抛 `LLMError("BAD_REQUEST", retryable=false)`。
- `LLMProvider` 契约：`complete(messages, tools, model, *, on_delta=None) -> LLMResponse`；
  `LLMResponse{content, tool_calls, usage, model}`；`Message`/`ModelConfig`/`ToolSpec`/`ToolCall`
  必须复用 L1 模型；`LLMError{code,message,retryable,status}`。
- 流式文本经 `on_delta` 回调转为 ephemeral `MESSAGE_DELTA`；EventWriter **必须**合并连续
  delta（默认每 50ms 或 256 字符 flush；其他持久事件前先 flush），最终 `MESSAGE_COMPLETED`
  为权威记录。`ctx.chat` 本身只负责 provider 调用与 `MESSAGE_DELTA`；`MESSAGE_COMPLETED` 与
  `USAGE` 由调用方或 ReactAgent 等组合层发出。
- `ctx.chat` 的 mapping/对象消息转换 **必须**保留全部规范字段（`role/content/name/
  tool_call_id/tool_calls`），`None` 字段使用空值而非字符串 `"None"`。

### 7.6 事件契约与顺序（强制）

- 事件类型固定为 proto 枚举：`RUN_STATUS`, `MESSAGE_DELTA`, `MESSAGE_COMPLETED`,
  `TOOL_CALL_BEGIN`, `TOOL_CALL_END`, `USAGE`, `ERROR`, `CHECKPOINT_SAVED`, `CUSTOM`。
- 只有非 ephemeral 事件递增 `seq`（每 attempt 从 1 开始，持久事件不跳号/不回退）；
  ephemeral 事件 `seq=0`。envelope 必须携带当前 `run_id/attempt/lease_epoch`。
- 事件顺序：
  `RUN_STATUS(running)` → （模型步骤：`MESSAGE_DELTA`(ephemeral)* → `MESSAGE_COMPLETED`
  含可选 `tool_calls` → `USAGE`? → `TOOL_CALL_BEGIN` → `TOOL_CALL_END`）* →
  `ERROR`?（retryable=false 等）→ `RUN_STATUS(terminal)`；`waiting` 前必须有 checkpoint 保存
  成功事件；terminal 后禁止持久事件。模型步骤中的 `MESSAGE_COMPLETED`/`USAGE` 由调用方或
  ReactAgent 等组合层发出；`ctx.chat` 自身只发 `MESSAGE_DELTA` 并返回 provider 响应。
- 固定事件 payload 必须字段：
  - `RUN_STATUS`: `status`（`running|waiting|completed|failed|cancelled|timeout`），可选 `reason`。
  - `MESSAGE_COMPLETED`: `message_id`, `role`, `content`（assistant/tool），可选 `model/step/tool_calls[{call_id,tool_name,arguments_json}]`；`message_id` 在 delta/completed 间一致。
  - `MESSAGE_DELTA`: `message_id`, `delta`, 可选 `step`；ephemeral=true。
  - `TOOL_CALL_BEGIN/END`: 见 §7.4；END 含 `ok/duration_ms/result_json|error_code/error_message/retryable`。
  - `USAGE`: token 计数（input/output/total/cache_read/cache_write 等价字段）。
  - `ERROR`: `code`, `message`, `retryable`，可附加字段。
  - `CHECKPOINT_SAVED`: `session_id`, `event_seq_watermark`。
  - `CUSTOM`: 统一 envelope 带 `name` 非空与 `schema_version` 非空；data 为 JSON object；
    subagent 事件额外 `agent/agent_id`。
- SDK **必须**保证 Run 终止时发送恰好一个 terminal `RUN_STATUS`；未捕获异常/非法状态由
  manager 产生 `ERROR` + `failed`；取消优先产生 `cancelled`（不再发 ERROR）。`ctx.finish`
  保证“一条最终 MESSAGE_COMPLETED → 可选 CUSTOM”。

### 7.7 子代理与人工暂停（G2）

- `ctx.agent(name, agent_id=None)`：共享父 Run 的 channel/event writer/toolbox/model/cancel；
  仅内存、当前 Run 生命周期，不能独立恢复；`SubagentRegistry` 支持 `start/finish/get/all/
  running/as_dicts/len`；状态 `running/completed/failed/cancelled`；失败/取消必须正确更新最终
  event（不得因取消丢事件）。
- `ask_human` 工具（`levier_runtime.human` 等）：注册 Runtime-local 工具 `ask_human`
  （参数 `question` 必填、可选 `options`），调用时抛暂停信号（SuspendRun/等价）；指出 run
  进入 `waiting` 并在 checkpoint 记录 pending call；恢复 answer 后以 `{"answer": value}` JSON
  作为该工具结果回填并关闭对应工具事件；重复注册必须幂等。审批权限流程（`TOOL_APPROVAL_REQUIRED`）
  必须在暂停前发出 `TOOL_CALL_END{ok:false,error_code:"TOOL_APPROVAL_REQUIRED"}`；恢复时按原
  `invocation_id` 执行一次真实调用并继续模型循环。

### 7.8 可选 L3 辅助包最低契约

- **ReactAgent**：实现 `__call__/run(ctx)->status`、`capabilities()->RuntimeCapabilities`：
  `checkpoint=true, waiting=true, session=(session_store 非空), runtime_tools=human_tools,
  sandbox=sandbox`；默认 `human_tools=true`、`max_steps=32`、step timeout=120s、tool timeout=60s；
  支持 `params.max_steps/step_timeout_ms`；session 运行经 `ctx.session`（或未声明能力时的
  显式 store）读写 C3，C4 checkpoint 在 session 运行时不保存完整消息；支持 pending_call
  answer/permission 恢复、ask_human 暂停、工具事件单点发射（`_ContextToolProvider` 调路由时
  `emit_events=False`，由 agent event bridge 发）；C3 写入不得在未声明/禁用 session 时绕过门禁。
- **LangGraph helper**（可选包）：提供 `LANGGRAPH_CAPABILITIES`（checkpoint/custom_events/
  waiting/session）、`run_capabilities()`、`LevierSaver`（接 `ctx.checkpoint`/`ctx.session`）
  与 `run_graph(ctx, graph, *, store=None, thread_id=None, input_builder=None, resume_value=None,
  recursion_limit=50, include_node_output=False, final_builder=None)`：优先使用 `ctx.session`，
  显式 store 仅当未声明能力或已声明 session；错误发 `ERROR` 并返回 failed；图暂停无 saver 发
  `CHECKPOINT_UNSUPPORTED`；中断保存失败区分 `CHECKPOINT_*` 与 `SESSION_STORE_ERROR`；
  必须发出 `graph.completed`/`graph.interrupted`/`graph.node.started/finished` CUSTOM 事件。
- **`levier_runtime.testing`（G1 必须）**：提供 `RuntimeHarness(run, *, tools, model, session,
  runtime_name, app_id)`，`.run(input, session_id, params, tools)` / `.run_once(...)` 返回
  `HarnessResult{status, events, messages_completed, replies, custom_events, tool_calls,
  tool_results, model_calls, session_state, error}`；提供 `FakeTool(result|handler|error)`
  `ScriptedModel(responses)`；使用与生产相同的 RunContext/EventWriter/SessionStore，可离线
  验证工具/模型/自定义事件/session 持久化；`run` 抛异常时 status=failed 并记录 error。
- **CLI（L4）**：`run_cli(prog, version, default_config, serve, argv, ...)` 解析
  `--config/--check/--print-config/--version/--log-level`（App 另含 `--credentials/--server/
  --mcp-ref/--max-calls/--idle-timeout/--ping-interval/--reconnect-initial/--reconnect-max`）；
  `--check` 只验证配置；`--print-config` 必须脱敏 token；配置错误输出到 stderr 返回非零。

### 7.9 配置字段（runtime.yaml）

| 字段 | 默认 | 规则 |
|---|---|---|
| `middleware.address` | `127.0.0.1:3522`（profile/默认） | gRPC 地址 |
| `middleware.tls` | `false` | 布尔；true 使用 TLS channel |
| `middleware.auth_token` / `auth_token_file` | 必填（本地默认允许 profile token/`change-me` 且地址为本地） | 禁止日志打印；file 读取失败 `CONFIG_ERROR` |
| `runtime.name` | profile `runtime_name` 或 `local` | 稳定路由名 |
| `runtime.instance_id` | `<name>-<hostname>-<pid>` | 非空 |
| `runtime.type` | `normal` | 兼容值 `normal/sandbox/longterm`；不得替代能力声明 |
| `runtime.max_concurrent_runs` | `4` | 正整数 |
| `runtime.labels` | `{}` | string→string |
| `runtime.session.store` | `none` | `none/memory/file`（空串按 none）；file 必须提供 `path`；相对 path 按配置文件目录解析；非法值/缺路径必须 `ConfigError` |
| `runtime.session.path` | `""` | file store 目录 |
| `runtime.health_address` | `0.0.0.0:8081` | 空串禁用 |
| `runtime.sandbox.enabled` | `false` | 布尔；true 时 SDK 上报 `sandbox` trait |
| `logging.level` | `info` | 日志级别 |
| `runtime.capabilities` | — | **禁止**出现在配置/YAML/env（`LEVIER_RUNTIME_CAPABILITIES` 同样拒绝）；能力只能来自运行代码 |
| 环境覆盖 | `LEVIER_MIDDLEWARE_ADDRESS/TLS`, `LEVIER_RUNTIME_TOKEN/TOKEN_FILE/NAME/INSTANCE_ID/TYPE/MAX_CONCURRENT_RUNS/LABELS/LOG_LEVEL`, `LEVIER_SESSION_STORE/PATH`, `LEVIER_HEALTH_ADDRESS`, `LEVIER_RUNTIME_SANDBOX` | 环境变量优先级高于 YAML/默认；未知字段/非法类型/非法区域必须 `CONFIG_ERROR` |

---

## 8. 上下文与检查点模型（强制）

### 8.1 上下文分层

| ID | 名称 | 所有者 | 存储/生命周期 | 访问入口 |
|---|---|---|---|---|
| C0 | 业务状态上下文 | App 项目 | App 自己的 DB/内存；业务决定 | 业务模块 + App 工具；SDK 无存储 API |
| C1 | Run 输入上下文 | 控制面搬运 | Run 记录/TaskAssign；一次 Run 固定 | App `run.submit` input；Runtime `ctx.input` |
| C2 | 模型对话上下文 | Runtime 作者（单次 Run） | 默认不持久化，除非显式写入 C3/C4 | `ctx.chat(messages)` |
| C3 | 会话上下文（跨 Run） | Runtime 内容 + 控制面元数据 | Runtime `SessionStore`；控制面只存 SessionRef | Runtime `ctx.session`；App `context.*`（仅身份/生命周期/事件投影） |
| C4 | 尝试恢复上下文（Checkpoint/Resume） | Runtime 定义 schema，控制面搬运 | Run/session 域；每 attempt 恢复；≤1MiB | Runtime `ctx.checkpoint/resume_from/resume_value(_set)/wait`；App `resume_run/pending_request` |
| C5 | 子代理/局部上下文 | Runtime 进程内 | 仅内存、随 Run 结束 | `ctx.agent` / `SubagentContext` |
| C6 | 观测与轨迹上下文 | 控制面事件 + Runtime logger | 持久事件落库，ephemeral 不落库 | App `run.events`/`session.events`；Runtime `ctx.emit/logger` |

**边界规则（MUST）**：

1. App **禁止**直接读取/写入 C3/C4 内容字节；App 只管理 session 身份、生命周期与 C6 事件投影。
2. C3 内容只由 Runtime 的会话操作写；C4 只由 checkpoint 操作写；控制面不解释/不改写；
   L3 helper（ReactAgent/LangGraph 等）**必须**复用同一 C3/C4 路径，不得另建第二份存储。
3. App 业务状态参与模型上下文（C0）**必须**通过普通 App 工具（`@tool`）暴露，由 Runtime 经
   `tool.call/call_json/toolbox` 访问；禁止 SDK 提供跨进程读取 Runtime 内存的旁路。
4. 清空上下文 = 轮换 session 身份（`rotate_session` / 新 session_id）；`close_session` 只是
   逻辑过期，不等于清空或物理删除 Runtime 内容。物理清理由 Runtime store 保留策略/未来显式
   协议完成。
5. 同一 session 同时只允许一个活跃 Run；内容绑定持有 store 的 daemon。Runtime 声明 `session`
   必须有真实 store（启动时缺 store 必须失败）；运行时 `ctx.session` 不可用必须抛
   `SessionUnavailableError(code=SESSION_UNAVAILABLE)`。
6. 控制面永不存对话内容；SessionRef 仅元数据（`status/current_run_id/daemon_id/expires_at`）。

### 8.2 App 侧上下文操作规范（`context.*`）

| 操作 | 语义与强制行为 |
|---|---|
| `context.attach` | `run.submit` 携带 `session_id`（字符串 strip 非空）绑定已有会话；归属/状态冲突由服务端 `FORBIDDEN/SESSION_CLOSED` 等原样映射错误 |
| `context.open` | 需会话但未给 id 时由控制面创建并在提交响应返回 `session_id`（触发条件：`session_id` 非空或兼容 `runtime_type="longterm"`；也可先 `rotate_session()` 生成 id） |
| `context.list` | `GET /api/v1/sessions?limit=N`，`1≤limit≤1000`；返回 session 元数据列表 |
| `context.get` | `GET /api/v1/sessions/{id}`；返回单个 SessionRef 投影；仅元数据，无 Runtime 内容 |
| `context.events` | `GET /api/v1/sessions/{id}/events?after_attempt&after_seq&limit`；支持 `after_attempt/after_seq≥0`、`1≤limit≤1000`、返回 `{events,caught_up,next_attempt?,next_seq?}`；列表便捷接口返回 events 数组 |
| `context.close` | `POST /api/v1/sessions/{id}/close`；无活跃 Run 时标 closed，幂等；活跃/不存在分别保留 `SESSION_ACTIVE/SESSION_NOT_FOUND`；不删除 Runtime 内容 |
| `context.rotate` | 可选先 close 旧 session（`close=true` 且旧 id 非空；close 错误必须抛出），然后返回新的 32 位不透明 session_id（uuid4 hex 等价）；旧内容按保留策略处理 |
| `context.resume` | `resume_run(run_id, resume)`：向 waiting Run 提交外部恢复值；与 C3/C4 内容读写无关；`pending_request` 读模型按 §6.5 算法分页识别 question/permission |
| `context.business` | C0 业务上下文通过 `@tool` 普通工具；无额外 SDK API |

### 8.3 Runtime 侧上下文操作规范

- `SessionStore` 协议（强制）：`async load(session_id)->bytes|null`、`async save(session_id,
  bytes)->None`、`async delete(session_id)->None`。`MemorySessionStore` 进程内内存；
  `FileSessionStore(dir)` 每 session 一个文件、异步 I/O、原子写（唯一临时文件+替换）、同一
  session 的并发写串行化、拒绝路径穿越（`/`、`\`、`.`、`..` 等非法 session_id）；store
  读写/删除失败统一包装 `SESSION_STORE_ERROR`。`from_config(store,path)`：`none`→None、
  `memory`→Memory、`file`→需 path→File，其他抛 `CONFIG_ERROR`。
- `SessionHandle`（`ctx.session`）：
  - `session_id`、`available`（仅 store 存在且 session_id 非空且未被能力禁用）；
  - `load(default=None)`：无内容返回深拷贝 default（必须是 JSON object，否则 `SESSION_STATE`）；
    存储内容必须是 JSON object，否则 `SessionStateError(code=SESSION_STATE)`；空 default→`{}`；
  - `save(state)`：Mapping 深 JSON 编码（无 NaN，失败 `SESSION_STATE`）；`save_raw/load_raw`
    为 opaque bytes 通道；`delete()` 删除当前 session；
  - `edit(default)` 异步上下文/回调：正常退出保存，异常退出不保存；TS 另提供
    `withSessionEdit(default)` 可释放 `SessionEditScope`（`[Symbol.asyncDispose]`，显式
    `commit()` 才持久化，未 commit 退出即丢弃；callback overload 等价 `edit`）；所有失败必须有规范 code。
  - 能力/前置不满足统一抛 `SessionUnavailableError(code=SESSION_UNAVAILABLE)`（缺 session_id/
    store/未声明能力/被禁用），消息需含修复指引（`session_id` / `runtime.session.store` /
    `RuntimeCapabilities(session=True)`）。
- C4 与 C3 分工：session 运行时聊天历史归 C3（`ctx.session`），C4 checkpoint 只保存恢复所需
  元数据（step/pending_call 等）；无 session 的 Run 可将恢复消息放 C4。`ctx.checkpoint` 上限
  1MiB，超限本地 `RUNTIME_USAGE`，发送失败不得标记已保存。`wait` 保存 checkpoint 后返回
  `"waiting"`；manager 在 waiting 未声明或 checkpoint 未成功时拒绝。
- 组合层约束（MUST）：ReactAgent/LangGraph 在 `ctx.session.available` 时必须经
  `ctx.session.load_raw/save_raw` 读写 C3；显式 store 回退仅允许在“未传能力声明（legacy
  嵌入/测试）”或“显式声明了 `session` 且提供 store”时使用；未声明 `session` 时注入 store
  禁止绕过门禁。Runtime 构建/注入的 store 必须在 `ctx.session` 与组合层间共享同一实例。

---

## 9. 能力、协议特性与部署属性

### 9.1 四类词表（禁止混用）

| 类别 | 名称空间 | 声明方 | 规则 |
|---|---|---|---|
| 协议特性 | App hello `capabilities[]` / 服务端 hello_ack capabilities | App SDK 按实际实现逐项声明 | 词表仅 `tool_call_v2/tool_progress/tool_cancel/idempotent_result/resume_cursor`；声明即实现（见 §9.2） |
| 执行能力 | Runtime `capabilities{name:"true"}` | Runtime 代码（`RuntimeCapabilities`/driver），SDK 从实际装配推导 | 词表仅 `checkpoint/waiting/session/custom_events/runtime_tools` + 兼容 trait `providers/sandbox`；每项有依赖/准入/测试 |
| 部署属性 | `runtime.traits`/config | 部署配置 | `sandbox`、`providers`、`labels`、`max_concurrent_runs`、`health_address`；不是代码能力，可映射写到 Hello.capabilities 供控制面兼容 |
| Run 要求 | 控制面由请求推导 | 请求字段 | 客户端不直接传能力数组；`session_id` 非空→`session`；`runtime_type` 兼容翻译 `normal→[]`、`sandbox→[sandbox]`、`longterm→[session]` |

### 9.2 App feature 行为要求

| feature | 必须行为 |
|---|---|
| `tool_call_v2` | 支持协议 v2 hello/hello_ack/subscribe，工具调用带 run_id/deadline/idempotent，结果带 idempotent 标记 |
| `tool_progress` | `progress()` 发送 `local_tool_progress`（发送锁串行化、跨线程/异步任务可取当前调用） |
| `tool_cancel` | 处理 `cancel` 消息：取消标志 + 异步任务取消；同步协作式；结果 `TOOL_CANCELLED` |
| `idempotent_result` | 结果消息带 `idempotent: true`（v2）；重复 invocation 不重复执行 |
| `resume_cursor` | 保存最近事件 `(run_id,attempt,seq)` 作为 cursor；重连 subscribe 回放并在 run_completed 清理 |

### 9.3 Runtime 执行能力准入矩阵

| 能力 | 依赖 | 允许/门禁操作 | 未声明/违反时错误 |
|---|---|---|---|
| `checkpoint` | 无 | `ctx.checkpoint`、`ctx.wait(state)` 的 checkpoint 部分 | `RuntimeUsageError(code=RUNTIME_USAGE)` |
| `waiting` | 隐含 `checkpoint`（规范化自动补齐） | `ctx.wait`；manager 接受 `return "waiting"` | `RUNTIME_USAGE` / manager `WAITING_NOT_SUPPORTED` |
| `session` | 需真实 store；启动校验缺 store 失败 | `ctx.session.*` | 启动 `RuntimeStartupError/CONFIG_ERROR`；运行 `SESSION_UNAVAILABLE` |
| `custom_events` | 无 | `ctx.emit_custom`、`ctx.emit("CUSTOM",...)`、`ctx.finish(events=...)`、`ctx.agent` | `RUNTIME_USAGE` |
| `runtime_tools` | 无 | `ctx.register_tool/@ctx.tool`（首次 toolbox/chat 前） | `RUNTIME_USAGE` |
| `providers` | 部署 trait | 不改变 `ctx.chat`；平台仍下发 profile | 仅上报兼容 |
| `sandbox` | 部署 trait/`runtime.sandbox.enabled` | 由 SDK 推导上报，不改变业务循环 | 仅上报兼容 |

准入模式（强制）：

- 显式**非空**能力声明（`Runtime.start(run, capabilities=[...])` / `RuntimeCapabilities(...)` /
  driver 声明映射）启用严格准入：上表门禁必须拒绝未声明操作并带规范错误 code；
  `waiting` 必须规范化补齐 `checkpoint`。
- 未传能力声明（`capabilities=None` / legacy `Runtime.start(run)`）保持宽松兼容模式：SDK
  不阻断上述操作，但能力上报仍为空（控制面不会把需要能力筛选的 Run 调度到该 Runtime）。
- 显式**空**声明（`capabilities=[]`/`RuntimeCapabilities()`/`{}`）视为严格空集合：所有门禁
  拒绝。直接构造 RunContext 的测试/嵌入调用默认 `capabilities=None`（宽松）；传集合即按
  该集合严格准入。
- `driver_capabilities(driver)` 必须支持：`RuntimeCapabilities` 属性、零参 `capabilities()`
  方法（如 ReactAgent）、标签 mapping（仅 true 值生效）、能力名序列/Iterable；未知名称必须
  `ValueError/INVALID_ARGUMENT`。
- 配置/YAML/env 禁止声明 `runtime.capabilities`；`runtime.type` 仅兼容标签，不得替代能力集合。
- 控制面按 Run 要求匹配 Runtime 声明的能力；SDK 准入校验与控制面放置是双重保障，不能互相替代。

---

## 10. Profile / 凭据 / 配置解析基线

`contracts/sdk/profile.md` 是本节的规范性细则；Python 参考实现为
`contracts/sdk/profile_resolution.py`，三份 vendored 副本
（`sdk/python/src/levier_app/_profile_resolution.py`、
`execution/runtime_sdk/src/levier_runtime/_profile_resolution.py`、
`execution/mcp_runtime/src/levier_mcp_runtime/_profile_resolution.py`）必须与 canonical 逐字节一致
（`scripts/sync_sdk_profile.py --check` 与契约测试强制）。其他语言必须实现同一规则：

### 10.1 Profile 路径与扁平解析

- 路径：`LEVIER_HOME` 非空 → `$LEVIER_HOME/config.yaml`；否则按平台：
  Windows 用 `APPDATA/levier/config.yaml`（APPDATA 空则回退 `~/.config/levier/config.yaml`，
  不读 XDG）；macOS 用 `~/Library/Application Support/levier/config.yaml`（不读 XDG）；
  其他平台 `XDG_CONFIG_HOME/levier/config.yaml` 否则 `~/.config/levier/config.yaml`。
- 扁平 YAML 解析：逐行 strip；忽略空行/`#`/无 `:` 行；第一个 `:` 分割 key/value 并 strip；
  双引号按 JSON 字符串解码转义、单引号去一层并还原 `''`、非法引号行忽略；容忍 UTF-8 BOM/CRLF；
  后出现覆盖同名 key；文件缺失/不可读/非 UTF-8 返回空映射。
- 规范字段与写入格式、`runtime_name`（旧 `runtime` 只读兼容）规则以 `contracts/sdk/profile.md §2`
  为准；本节不另行定义第二套格式。

### 10.2 App 凭据/server/MCP 优先级

- 凭据路径：显式 override（CLI `--credentials`/SDK 显式参数）→ `LEVIER_APP_CREDENTIALS` → `LEVIER_CREDENTIALS`
  → 项目 `.levier.json.credentials` → profile `credentials` → profile 目录 `<app_name>.json`（默认 app.json）；
  支持 `~`。
- server：显式 override → `LEVIER_SERVER` → `LEVIER_APP_URL` → `LEVIER_URL` → 项目
  `.levier.json.server` → profile `server` → 凭据 `server` → `http://127.0.0.1:3520`；末尾去掉 `/`。
- MCP refs：`LEVIER_APP_MCP_REFS` → 项目 `.levier.json.mcp_refs` → profile `mcp_refs`；
  逗号分割并逐项 strip 去空。
- 项目配置从当前工作目录读取 `.levier.json`；仅接受 JSON object，否则空映射。

### 10.3 Runtime profile/配置默认

- 配置文件路径：显式 config/profile/env 以 `LEVIER_RUNTIME_CONFIG` 优先；无配置时由用户
  profile（`levier up`/`setup` 写入）推导本地默认：`middleware.address` 取
  `LEVIER_MIDDLEWARE_ADDRESS`/profile `middleware_address` 或 profile `server` 主机
  `host:3522`/`127.0.0.1:3522`；token 取 `LEVIER_RUNTIME_TOKEN`/profile `runtime_token`（仅
  本地默认允许开发凭据 `change-me`；这是 SDK Runtime 本地缺省配置的显式例外，CLI 控制面
  与管理 token 不合成弱默认值）；runtime.name 取 `LEVIER_RUNTIME_NAME` → 项目
  `.levier.json.runtime` → profile `runtime_name`（旧 profile `runtime` 只读兼容）→ `local`；
  app 名称取显式 override → `LEVIER_APP_NAME` → 项目 `.levier.json.app_name` → profile
  `app_name`（CLI 回退规则见 `CLI_PARADIGM.md`）；instance_id 取 `LEVIER_RUNTIME_INSTANCE_ID`
  或 `<name>-<host>-<pid>`。
- MCP socket：`LEVIER_MCP_RUNTIME_SOCKET` → profile `mcp_socket`。
- 缺凭据/runtime token 抛 `CredentialsError`/`MissingCredentialError`（`code=CREDENTIALS_ERROR`）；
  其他配置非法（非法 store/path、非法 type/sandbox 区段、未知能力声明、
  `LEVIER_RUNTIME_CAPABILITIES` 设置等）必须抛 `ConfigError`（`code=CONFIG_ERROR`），不得静默降级。
- 环境变量覆盖清单与 `runtime.yaml` 字段见 §7.9；`runtime.capabilities` 在 YAML/env 中均禁止。

---

## 11. 一致性、版本与变更门禁

### 11.1 分级验收范围

| 等级 | App SDK 必须实现/通过 | Runtime SDK 必须实现/通过 |
|---|---|---|
| **G0** | 凭据加载；tool.declare；serve 生命周期（含重连/停止）；run.submit/get/wait/events/cancel；`messages.json` 全部；`context_operations.json` 中 `run.submit`；App 协议 golden/schema | runtime.serve 生命周期/channel/hello/heartbeat/ack/cancel/reconcile；`run(ctx)` 输入/参数/超时；reply/error；统一工具路由 call；事件序号与终态；未捕获异常→ERROR+failed；能力声明模型；Runtime 协议 golden |
| **G1** | 上述 + context.list/get/events/close/rotate/attach/open；pending_request；结构化输入；provider.list/tools.manifest；progress；cancel 上下文；`capabilities.json` 中涉及的操作与 `context_operations.json` 中 `context.*`/pending | `ctx.chat`/模型路由/流式；toolbox/tools 全部（MCP/local/runtime-local）与 call_json；session helper/store 全部与错误；checkpoint/wait/resume；custom events；finish；RuntimeHarness 离线测试；配置/profile/health；能力准入正反例 |
| **G2** | 高层门面/@tool 推断、Bridge 模板、on_wait 审批自动化、流式订阅 helper 等可选组合 | 子代理/agent.sub、ask_human/permission 审批、RuntimeDriver 生命周期钩子、ReactAgent/agent_core、LangGraph/CrewAI helper、MCP 客户端、自研 providers、sandbox 部署、并行工具/多智能体 |

### 11.2 Conformance fixture 执行规则

- 基准 fixture 位于 `contracts/sdk/conformance/`：
  - `messages.json`：G0；`expect_error` 统一为规范 kind `INVALID_ARGUMENT`（Python 由
    `ValueError`/`TypeError` 校验异常映射，其他语言映射到带规范 code/kind 的输入错误）；
  - `capabilities.json`：G1；构造显式 `declared` 能力集合的上下文执行操作，正例成功/反例
    必须抛对应规范 code 且 `retryable=false`；`declared: []` 是严格空声明，未声明的 legacy
    宽松模式由各语言单元测试覆盖；
  - `context_operations.json`：G0 至少 `run.submit`，其余 G1；按操作断言线方法/路径/查询、
    请求体必要字段、结果形状及错误 code/retryable（如 `SESSION_ACTIVE`）。
- 语言 runner 若未实现某 G1 操作必须跳过该用例并在语言绑定 README 声明；已声明实现的操作
  不允许跳过。G0 用例不得跳过。
- 已有协议 golden/fixture 继续作为门禁：`contracts/app-ws.schema.json`（hello/hello_ack/
  subscribe/local_tool_call/result/progress/cancel/event/... 与 v2 additive 字段）、
  `sdk/python/tests/fixtures/*`、`tests/contract/envelopes.json`、
  `execution/agent_core/conformance/fixtures/*`。

### 11.3 基准文件清单（变更必须先改这里）

| 类别 | 文件 |
|---|---|
| 规范正文（本文件） | `docs/specs/SDK_PARADIGM.md` |
| L1 模型/能力/操作 | `contracts/sdk/canonical-models.schema.json`、`capabilities.json`、`operations.json` |
| profile 基线 | `contracts/sdk/profile.md`、`contracts/sdk/profile_resolution.py` + 三份 vendored 副本 |
| 一致性 fixture | `contracts/sdk/conformance/{messages,capabilities,context_operations}.json`、`conformance/README.md` |
| 协议源 | `proto/middleware/runtime/v1/runtime.proto`、`contracts/app-ws.schema.json`、`docs/api/openapi.yaml` |
| 参考实现 | `sdk/python/src/levier_app/`、`sdk/levier/src/levier/`、`execution/runtime_sdk/src/levier_runtime/`（含 `testing.py`） |
| 生成物 | `internal/ops/assistant/runtime_sdk_reference.txt`（由脚本生成，禁止手改） |
| 参照门禁 | `scripts/sync_sdk_profile.py`、`scripts/generate_runtime_sdk_reference.py`、`tests/contract/test_contract.py`、各 SDK `tests/` |

### 11.4 版本与兼容

- 三套版本独立：线上协议版本（App WS protocol 1/2、RuntimeChannel v1）、本规范基准版本
  （1.0）、各语言 SDK 包版本。
- 兼容变更（不升主版本）：新增可选字段/可选能力名/新操作（登记于 `contracts/sdk/` 且不改变
  已有语义）、新增事件字段（向后兼容）、新增 fixture 用例。
- 破坏性变更（必须升规范主版本并提供迁移期/新协议版本）：删除/重命名字段或操作、改变
  现有字段/能力/错误/事件含义、收紧已有宽松行为、删除兼容别名。
- 兼容别名：Python `submit_run/wait_run/call_tool/emit_custom` 等旧名继续可用；新语言直接
  按规范操作实现惯用 API，不为历史命名发明第二套同义操作。
- 基准修改流程：改本文件与 `contracts/sdk/*` → 同步 profile 副本/生成参考文档 → 更新参考
  实现与 runner/测试 → 跑通 §11.5 全部门禁 → 需要时更新语言绑定。
- 禁止：未在 `contracts/sdk/` 登记的新能力名/操作名；未同步副本的 profile 改动；手改生成物；
  新语言自建第二套语义或复制规范正文。

### 11.5 参考实现门禁（每个 PR/发布必须通过）

```sh
python scripts/sync_sdk_profile.py --check
python scripts/generate_runtime_sdk_reference.py --check
PYTHONPATH=execution/runtime_sdk/src python tests/contract/test_contract.py -v
PYTHONPATH=sdk/python/src:sdk/levier/src python -m unittest discover -s sdk/python/tests -v
PYTHONPATH=sdk/levier/src:sdk/python/src:execution/runtime_sdk/src:execution/agent_core/src \
  python -m unittest discover -s sdk/levier/tests -v
PYTHONPATH=execution/agent_core/src:execution/runtime_sdk/src \
  python -m unittest discover -s execution/runtime_sdk/tests -v
PYTHONPATH=execution/agent_core/src:execution/runtime_sdk/src:execution/react_runtime/src \
  python -m unittest discover -s execution/react_runtime/tests -v
PYTHONPATH=execution/agent_core/src python -m unittest discover -s execution/agent_core/tests -v
python -m compileall -q sdk/python/src sdk/levier/src execution/runtime_sdk/src execution/react_runtime/src execution/langgraph_runtime/src
```

新语言绑定的合规声明必须包含：包布局（§3.2/§3.3/§3.4）、导出清单（§6.1/§7.1）、G0/G1
实现清单、conformance runner 运行结果、L3 差异说明（只能说明命名/惯用 API，不得声明不同
语义）。满足本规范且通过对应 fixture 的绑定即视为 Levier SDK v1.0 合规实现。
