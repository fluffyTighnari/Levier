<!-- Levier — SDK 改造历史记录（非规范性）. -->

# Levier SDK 收敛过程与审查记录（非规范性历史文档）

> 本文件保留 2026-12 SDK 收敛过程中的现状审查、路线图与实施记录，**不构成实现规范**。
> 当前规范性正文（baseline v1.0）见 [`SDK_PARADIGM.md`](../../specs/SDK_PARADIGM.md)。

| 项目 | 内容 |
|---|---|
| 状态 | 历史记录（非规范性；规范正文见 `docs/specs/SDK_PARADIGM.md`） |
| 范围 | App SDK（`sdk/python`、`sdk/levier`）与 Runtime SDK（`execution/runtime_sdk`）及其可选组合层 |
| 目标 | 收敛能力边界；固定一套语言无关的操作范式；明确 App 侧 / Runtime 侧的上下文管理语义；为 TypeScript / Go / Java 等语言绑定提供唯一依据 |
| 基准文件 | 本文 + `contracts/sdk/*`（模型/能力/操作/profile/conformance）+ 协议源文件；完整清单与变更门禁见第 11 节 |
| 相关文档 | `ARCHITECTURE.md`、`SDK_DX_PLAN.md`、`APP_ADAPTER_CONTRACT.md`、`DAEMON_CONTRACT.md`、`AGENT_CORE_CONTRACT.md`、`CONTRACT.md`、`NAMING.md` |

> 规范用语：**必须**（MUST）是跨语言契约的一部分；**应该**（SHOULD）是默认实现，
> 偏离时需要说明；**可以**（MAY）是可选项，不影响互操作。
>
> 第 2 节保留**改造前审查发现**作为历史溯源；当前真实行为以第 4–9 节、第 11 节基准文件和
> `contracts/sdk/conformance/` 可执行 fixture 为准。遗留非阻塞项见第 10.2 节。

---

## 0. 结论摘要

当前两个 SDK 的**外层最小路径已经清晰**：App 侧是 `@tool` + `App`，Runtime 侧是
`run(ctx)` + `Runtime`；协议、生命周期、重连、事件序号和工具传输基本都由 SDK 承担。
真正的困难不在“最小示例”，而在**最小示例之外的任意针对性改造**：

1. **层次没有封口**：传输、协议、内核操作、高阶组合、脚手架混在 `levier.App` /
   `LevierApp` / `RunContext` / `ReactAgent` 中。作者很难判断“这件事属于 SDK
   还是我的项目”，改一个行为常常要穿过多个封装。
2. **同一概念存在多份表示**：工具、结果、错误、消息、模型配置在 App 适配器、Runtime
   核心、LLM helper、Agent Core 中各有一套 dataclass，靠手工 `_to_*` 转换维持；
   新语言若照搬，会复制全部胶水与漂移风险。
3. **上下文语义分裂**：一次 Run 的输入、模型对话消息、跨 Run 的 session 内容、
   attempt checkpoint、resume value、子代理上下文都以不同接口存在；`ctx.session`、
   `ctx.checkpoint`、`ReactAgent(session_store=...)`、`run_graph(store=...)` 各自
   负责一部分，并存在重复写入与双重装配。
4. **能力声明与真实行为没有一一对应**：`RuntimeCapabilities` 有 7 个名字，但 SDK
   入口只对 `session` 做了强制校验；`sandbox` / `providers` 同时属于部署属性和能力
   集合；`runtime.type` 旧枚举与能力映射并存；App hello 声明的 capabilities 中
   `tool_cancel` 目前只被记录日志，无法真正中止同步 handler。能力表读起来像“承诺”，
   实际只是调度提示。
5. **App 侧角色混杂且上下文操作不完整**：App 既是**工具提供方**（serving），又是
   **Run 客户端**（submit/wait/events/session）。公共方法把两者平铺在一个对象上；
   上下文侧只有 `list_sessions` / `close_session`，控制面已有的 `GET /sessions/{id}`
   与 `GET /sessions/{id}/events` 没有 SDK 封装；`close_session` 只把元数据标为
   closed，**不会删除** Runtime store 里的会话字节；也没有明确的“清空/轮换上下文”
   操作。

目标范式一句话：

> **协议在内，语义在外；内核最小，能力分级；语言只做绑定，不造第二套语义。**

- **L0–L4 五层**：L0 传输/协议适配（SDK 内部）；L1 语言无关数据模型；L2 内核操作面
  （按 G0/G1/G2 分级）；L3 语言惯用组合层（可选 helper）；L4 工具与脚手架。
- **一份能力词表**：区分协议特性、执行能力、部署属性三类，禁止继续混用。
- **一套操作词表**：`run.*` / `tool.*` / `event.*` / `model.*` / `context.*` 等规范动词，
  各语言绑定只是命名风格不同，语义、幂等、错误和事件结果一致。
- **上下文五层模型**（C0–C6）：App 负责上下文**身份、生命周期、读模型**；Runtime 负责
  上下文**内容与持久化**；App 的业务状态通过**普通工具**进出模型，而不是新增 SDK
  存储钩子。

---

## 1. 审查范围

| 区域 | 主要文件 |
|---|---|
| App 低层适配器 | `sdk/python/src/levier_app/{app,http,websocket,credentials,cli,errors}.py` |
| App 高层门面 | `sdk/levier/src/levier/{app,tools,__init__}.py` |
| App 桥接模板 | `internal/ops/appproject/{bridge_template.py,app_guide.md}` |
| Runtime 核心 | `execution/runtime_sdk/src/levier_runtime/{runtime,manager,context,types,events,driver,session,toolbox,testing,human,subagents,config,profile,cli,health}.py` |
| Runtime 可选层 | `llm/`、`mcp/`、`react/`、`tools/`、`channel/` |
| 内置 Runtime / 参考实现 | `execution/{react_runtime,echo_runtime,langgraph_runtime,mcp_runtime,agent_core}`、`examples/{counter_agent,crewai_agent,node_counter_agent}` |
| 跨侧契约 | `proto/middleware/runtime/v1/runtime.proto`、`contracts/app-ws.schema.json`、`docs/api/openapi.yaml`、`internal/contract/capability/capability.go` |

不在本次审查内：控制面调度/存储实现细节、Console、MCP Runtime 内部协议；仅在与
SDK 语义或契约直接相关时引用。

---

## 2. 现状审查（改造前基线；发现项均已在第 9 节处理或记入第 10.2 节）

### 2.1 App 侧

#### 当前分层

```text
业务代码（工具函数 + 业务状态 + 自己的 HTTP/UI）
        │
   ┌────┴───────────────────────────┐
   │ levier (sdk/levier)             │  @tool 类型推断、App 门面、一次 Run、后台 start/close
   │  └─ levier_app (sdk/python)     │  凭据、HTTP、ws_token、WebSocket、重连、工具分发
   └─────────────────────────────────┘
                 │ HTTP + WebSocket(App Bridge v1/v2)
        控制面（Run/Session/Tool 目录）
```

#### 做得好的部分

- App Bridge v2 的 hello 工具清单与本地实际可执行工具一致，避免“目录里有、进程里没有”。
- 凭据文件 0600、`Secret` 包装、错误码结构化，安全边界清楚。
- 重连退避、鉴权失败不重试、取消/进度/游标订阅等协议细节都在适配器里。
- `@tool` 从函数签名推断 schema，是很好的 L3 体验层；`LevierBridge` 模板给出了 Web 框架
  接入组合方式。

#### 核查发现（按影响排序）

| 编号 | 现象与证据 | 根因 | 对改造/多语言的影响 |
|---|---|---|---|
| A1 | **两个门面加一份模板，职责重叠**：`levier.App` 包装 `LevierApp`，把 `Tool` 再注册为 `LevierApp` 的 `handler(dict)`；`levier.App` 又把所有 Run/Session 方法透传一遍。`LevierBridge` 是第三套组合逻辑，且不在 SDK 内。 | 体验层和适配层没有分层；`App` 同时承担工具服务端和 Run 客户端。 | 改一个 App 行为要判断改哪一层；每种语言都要重做“门面 + 低层 + 模板”三层设计。 |
| A2 | **上下文操作不完整**：`LevierApp` 只有 `list_sessions` / `close_session`；`LevierClient` 没有 `GET /sessions/{id}`、`GET /sessions/{id}/events` 封装，虽然 OpenAPI 已有。 | 只按“关闭/列举”做了最小封装，没有把上下文当作一等操作组。 | App 想展示/恢复/清理上下文时被迫绕到原始 HTTP 或自己读事件；语言绑定难以对齐。 |
| A3 | **App 提交输入只支持单条 prompt**：`LevierClient.submit_run(prompt)` 固定构造 `[{"role":"user","content":prompt}]`；结构化消息、附件、system 上下文只能通过 `params` 约定（如 `LevierBridge` 的 `user_input`/`attachments`）。OpenAPI `CreateRunRequest.input` 本身是消息数组。 | 把“一次 Run”简化成“一次聊天输入”。 | 多轮/多模态/非聊天 App 只能塞 `params`，与协议表达不一致，各语言实现会各自发明约定。 |
| A4 | **同步工具模型 + 协议能力被高估**：handler 同步执行，WebSocket 读循环在 handler 返回前无法处理 `local_tool_call`/`cancel`/`ping`；`cancel` 消息只记录 warning，不会中止 handler；`progress` 依赖单一 `_current_invocation`（不可并发）；hello 仍声明 `tool_cancel` 等特性。 | 最小依赖（标准库）优先，能力列表按协议版本整体声明，而非按实际实现逐项声明。 | 长耗时/可取消/异步工具在 Python 适配器中无法正确表达；其他语言要么照抄缺陷，要么与声明不一致。 |
| A5 | **返回原始 dict，无稳定类型层**：`submit_run` / `wait_run` / `get_events` / `list_sessions` 返回 `dict[str, Any]`；`wait_run` 在 `waiting` 时返回、超时抛 `TimeoutError`；错误为 HTTP/协议异常混合。 | 适配器直接透传 OpenAPI JSON。 | 语言绑定无法从 SDK 得到稳定模型，类型定义各自维护；等待/恢复分支难写。 |
| A6 | **凭据/profile 解析重复实现**：`levier_app/credentials.py` 与 `levier_runtime/profile.py` 各自实现 profile 路径、扁平 YAML 读取和项目 `.levier.json` 读取。 | App 与 Runtime 包刻意解耦，但共享契约没有独立模块。 | 多语言每种都要复制平台路径规则；一处改环境变量优先级就漂移。 |
| A7 | **注册逻辑保留遗留字段与空列表歧义**：`update_tools` 固定发送 `"multiagent": False`；工具为空时不发送 `tools`，因此无法显式清空目录。 | 兼容旧控制面字段。 | 新语言实现难以区分“必须兼容的字段”和“历史包袱”。 |
| A8 | **一次 Run 的等待/审批逻辑写在门面中**：`App.run(prompt, on_wait=...)` 每次轮询事件扫描 `TOOL_CALL_BEGIN/END` 推断 `question/permission`，再调 `resume_run`。 | 等待语义在控制面没有单独的 `pending request` 查询/事件投影。 | 各语言绑定要复刻同一套事件回溯算法，容易不一致；也是一种应该收敛的“事件读模型”能力。 |

### 2.2 Runtime 侧

#### 当前分层

```text
run(ctx)（业务：模型循环、工具决策）
  ├─ L3 可选：ReactAgent / agent_core / LangGraph helper / llm providers / tools.base
  └─ L2 内核：Runtime、RunContext、Toolbox、SessionHandle、EventWriter、SubagentContext
        └─ L0：ChannelClient(gRPC RuntimeChannel)、protobuf、health、profile/config
```

#### 做得好的部分

- `Runtime.start(run)` 无 YAML 也能运行，`run(ctx)` 返回终态字符串，心智负担小。
- 通道重连、心跳、Hello、Ack、lease_epoch/fencing、事件序号、取消信号、工具请求关联都
  在 SDK 内；自定义 runtime 不需要理解 protobuf。
- `ctx.toolbox()` 把 App/global/MCP/Runtime-local 工具统一成同一调用面，`ToolResult.json()` /
  `ctx.call_json()` / `ctx.finish()` 等已明显减少业务样例。
- `levier_runtime.testing.RuntimeHarness` 提供离线测试，方向正确。

#### 核查发现（按影响排序）

| 编号 | 现象与证据 | 根因 | 对改造/多语言的影响 |
|---|---|---|---|
| R1 | **核心数据模型多套并存**：`types.Message/ModelConfig/ToolSpec/ToolResult`、`llm.base.Message/ModelConfig/ToolSpec`、`tools.base.ToolResult`、`toolbox.Tool`、`agent_core.*` 语义相同或重叠，`react/agent.py` 用 `_to_core_*` / `_to_react_*` / `_message_from_context` 等大量转换。 | 可选层先于统一模型成长；每层为了不互相依赖各自复制类型。 | 这是多语言移植最大的成本：每种语言都要实现 3–4 套模型和转换层；字段漂移难以发现。 |
| R2 | **上下文/恢复职责分裂且重复写入**：`ctx.session` 提供 JSON 会话 helper，但 `ReactAgent` 不走它——它自己持有 `session_store`，`_save_checkpoint` 同时写 `ctx.checkpoint(...)` 和 `session_store.save(...)`，会话内容用 `CheckpointState` 编码；`langgraph_runtime.run_graph` 又接收独立的 `store` 参数。`react_runtime/__main__.py` 与 `langgraph_runtime/__main__.py` 需手动构建 store；`Runtime.serve()` 内部还会再次从配置构建 `Runtime._session_store`。 | “会话上下文”和“attempt checkpoint”的概念没有先定义清楚，helper 是后加的；组合层各自维护存储。 | 用户改上下文行为时要同时理解 3 套路径；新语言极易把 session/checkpoint 写成两套不一致语义。 |
| R3 | **能力声明未在 SDK 行为层强制/对应**：`RuntimeCapabilities` 定义 7 项，`Runtime.serve()` 只检查了 `session` 是否有 store；`ctx.emit_custom`、`ctx.register_tool`、`ctx.checkpoint`、`ctx.chat` 不检查对应 capability；`providers` / `sandbox` 无运行时语义。控制面 `capability.go` 注释明确 `providers` 只是描述性。 | 能力最初只用于调度过滤（“调度提示”），没有定义成“能力 = 契约行为 + 准入校验 + 测试矩阵”。 | 作者不知道声明后 SDK 会保证什么；有的声明纯属标签，有的（session）会启动失败；多语言实现更无法判断该校验什么。 |
| R4 | **能力/部署属性/旧枚举三类混在一起**：`runtime.capabilities` 在 YAML 中已被拒绝（正确），但仍保留 `runtime.type: normal/sandbox/longterm` 并翻译成能力；`sandbox` 同时来自 `runtime.sandbox.enabled`、`ReactAgent(sandbox=...)`、`RuntimeCapabilities(sandbox=...)`；`providers` 既像能力又像模型来源策略。 | 旧单值 `runtime.type` 向能力集合迁移时做了兼容叠加，没有区分“代码能力 / 部署属性 / 运行请求要求”。 | 文档、配置、调度和真实现象可能互相矛盾；新增能力时不知道放哪一轴。 |
| R5 | **事件发射责任分散，存在重复风险**：`ctx.call_tool` 发 `TOOL_CALL_BEGIN/END`；`toolbox._open_mcp` 内部再发一遍；`ReactAgent` 在自定义 ToolProvider 时又发 `ToolStarted/Finished`（如果 provider 内部调用 `ctx.call_tool` 还会重复）；靠 `emit_events=False` / `emit_tool_events` 布尔开关规避。 | 没有规定“一次调用只有一个事件发射者”。 | 修改事件字段/顺序要跨层改；新语言绑定需要复刻绕开关；观测方可能看到双份工具事件。 |
| R6 | **入口与配置注入方式过多**：`Runtime.start(run)`、`Runtime.from_config(...).run(run)`、`Runtime.run_driver`、`Runtime.start_driver`、`Runtime.serve(...)`、`runtime.cli.run_cli(serve=...)`；模板 `runtime.py` 又自己写 `argparse` 调 `Runtime.start`；内置 `echo_runtime`/`react_runtime` 用 `run_cli`。`runtime.yaml` 配置、profile 默认、环境变量、构造参数四种来源并存。 | 历史演进中逐步增加入口，没有定义“唯一推荐装配路径”。 | 用户做针对性改造时不知道哪条路径会被 Runner/CLI/Console 使用；多语言 SDK 生命周期契约难以统一。 |
| R7 | **Run 输入/工具调用 JSON 边界反复转换**：协议传 `arguments_json` / `result_json` 字符串；`ctx.toolbox().call`、`ctx.call_tool`、`Tool.invoke`、`_tool_call`、Runtime-local tool handler 各自接受 mapping/str；本地工具 handler 接收 `arguments` 映射，但 schema 推断和能力约束只存在于 Python 侧 App `@tool`。 | 没有定义统一“线格式字符串 vs SDK 对象”的转换边界。 | TS/Go/Java 对同一字段可能给出不同 API 形态，工具 handler 签名也不一致。 |
| R8 | **基础配置/辅助模块重复**：`profile.py` 与 App 的 `credentials.py` 重复；`CLI` 基础参数解析分散；`health.py` 自写 HTTP 端点合理但生命周期接入只在 `Runtime.serve`。 | 与 A6 同源：跨包共享的平台契约没有独立模块。 | 每新增语言重复实现 profile/路径/health/CLI。 |
| R9 | **`RunContext` 同时暴露原语与高阶 helper，且部分通过动态属性/强约定耦合**：`ctx` 上既有 `tools`/`mcp_bindings`/`channel` 细节，又有 `toolbox/chat/invoke_all/call_json/finish`；`SubagentContext` 用 `__getattr__` 委托父级；`RuntimeHarness` 直接替换 `ctx.chat` 方法；`human.py` 通过 `ctx._runtime_tool` 私有方法判断已注册。 | 渐进式加 helper，没有显式标记“内核原语 / 标准组合 / 扩展”。 | 阅读一个 ctx 方法列表无法判断哪些是必须实现的内核、哪些是可选 helper；新语言容易把可选 helper 当内核或反过来。 |

### 2.3 跨侧契约与能力

| 编号 | 现象 | 影响 |
|---|---|---|
| X1 | **能力命名空间混用**：App hello 的 `capabilities`（`tool_call_v2` 等）是**协议特性**；Runtime Hello 的 `capabilities`（`session/checkpoint/...`）是**执行能力**；`runtime.type` 是**兼容放置枚举**；`runtime.labels`/`sandbox` 是**部署属性**；请求里的 `runtime_type` / `session_id` 推导出的又是**Run 要求**。四类都用 `capability`/`type` 称呼。 | 文档和代码讨论“能力”时经常指的其实不是同一层。 |
| X2 | **跨侧模型没有单一映射表**：App `ToolSpec`/`Tool` → 控制面 `ToolDefinition` → proto `ToolManifest` → Runtime `types.ToolSpec` → `toolbox.Tool` → `llm.ToolSpec` → `agent_core.ToolSpec`；每一步都有字段裁剪或命名差异。 | 新增一个工具字段必须改多处，语言绑定容易漏。 |
| X3 | **错误语义只有局部统一**：proto `ErrorInfo{code,message,retryable}` 是清晰基线；但 App `ToolExecutionError`、Runtime `ToolCallError`、`LLMError`、`McpRuntimeError`、`RuntimeUsageError`、`SessionUnavailableError`、HTTP `HTTPError` 各自定义；事件 `ERROR` payload 又一套。 | 业务代码无法用同一套分支逻辑处理失败；多语言绑定错误映射不一致。 |
| X4 | **上下文数据面与元数据面边界尚未写成规范**：实现上“控制面只存 session 元数据、内容在 Runtime store”，但没有文档把 App 侧可做/不可做、清晰语义写成契约（`close` 不删内容、内容绑定 daemon、清空需轮换）。 | 用户误以为 `close_session` 会清空历史；或试图从 App 侧直接读 Runtime 会话内容。 |
| X5 | **测试/契约资产分散但已具备基础**：`tests/contract/envelopes.json`、`sdk/python/tests/fixtures/*`、`contracts/app-ws.schema.json`、`docs/api/openapi.yaml`、`agent_core/conformance/fixtures/*`、`levier_runtime.testing`。缺一份“语言无关、按能力分级的 SDK 操作一致性套件”。 | 新语言 SDK 无法用同一验收门槛证明与 Python 等价。 |

### 2.4 为什么“针对化改造”困难

| 你遇到的体感 | 直接根因 | 收敛方向 |
|---|---|---|
| 不知道某个回调/方法该放在 SDK 还是项目 | 层次未封口；L2 内核和 L3 helper 在同一个对象上 | 按 L0–L4 标注出口，helper 只组合内核操作 |
| 只改一个小行为，改完影响其他 runtime/示例 | 模型多份、转换多份、事件发射多处 | L1 单一规范模型；每层只在边界转换一次 |
| 想加“让 App 能管理上下文”，发现无从下手 | 上下文语义分裂；App 侧只有 session 元数据操作 | 先按 C0–C6 定义上下文层，再提供固定 `context.*` 操作组 |
| 加一种工具来源/取消/进度，要改多个开关 | 工具路由与事件发射没有单一责任者 | 工具路由器统一发事件；helper 禁止重复发 |
| 声明了一个能力，不知道 SDK 会不会兑现 | 能力 = 调度标签，不是行为契约 | 每项能力绑定：依赖、准入、SDK 校验、测试、摆放 |
| 想写 TypeScript/Go SDK，发现要复刻 Python 大量内部类 | Python 特有便利与核心模型未分离 | 只实现 L0/L1/L2 G0；L3 各语言自由发挥；用一致性套件验收 |

---

## 3. 收敛原则

1. **协议在内，语义在外**：传输、重连、序号、租约、幂等关联、序列化细节属于 L0，业务
   代码不应看到；但所有影响行为的语义必须在 L1/L2 明文定义，不能藏在某个 helper 里。
2. **内核最小且稳定**：L2 只包含实现一次 Run 与一次 App 服务所必需的操作；能由 L2 组合
   出来的东西放到 L3。
3. **单一事实来源**：线上模型以 `proto/`、`docs/api/openapi.yaml`、`contracts/app-ws.schema.json`
   为源；SDK 规范模型/能力/操作/profile/一致性 fixture 以 `contracts/sdk/` 与本文第 6–8 节
   为源（基准清单见第 11 节）。实现与文档冲突时先改契约。
4. **能力即契约**：每个能力名字都对应“依赖 + 准入校验 + 允许的操作 + 测试用例”，不承认
   纯标签能力；部署属性和协议特性使用独立命名空间，不混入执行能力。
5. **一个调用只有一个事件发射者**：工具事件由 SDK 工具路由器发；组合层只消费结果，
   不重复发事件。类似地，会话/检查点内容每层只有一个写入者。
6. **App 与 Runtime 共享词表，不共享对象**：两侧可以用相同的操作动词与数据模型，但
   App 不需要也不应该拿到 `RunContext`；Runtime 不需要模拟 App 连接。
7. **兼容优先、增量收敛**：Python 现有公开类和方法保留为别名/委托；新范式用于新语言
   和新增操作；破坏性修改另起主版本或新协议版本。

---

## 4. 分层模型（L0–L4）

```text
L4 工具与脚手架       CLI、init 模板、guide、doctor/conformance
L3 语言惯用组合层      @tool schema 推断、LevierBridge、ReactAgent、agent_core、
                      LangGraph/CrewAI helper、RuntimeHarness、ProviderRouter
L2 内核操作面          App: register/serve + run.* + context.*
                      Runtime: serve + run(ctx) + context/checkpoint + tool.* + event.*
L1 规范数据模型        Identity/Credential、Tool、ToolCall、ToolResult、Error、Message、
                      ModelProfile、Timeouts、RunRef、Event、SessionRef、Checkpoint、Resume
L0 传输与协议适配      App Bridge HTTP/WS v1/v2、RuntimeChannel gRPC、认证/重连/租约/序号
```

### 各层职责与禁止项

| 层 | 必须负责 | 禁止 |
|---|---|---|
| **L0 传输与协议** | 凭据解析与刷新、HTTP/WS/gRPC、hello/心跳/重连、ws_token、Ack/lease/attempt/fencing、事件序号、工具调用关联与幂等标识、JSON/protobuf 编解码、错误响应解码 | 暴露给业务作者；承载业务判断；决定让 LLM、会话存储格式或工具路由 |
| **L1 规范模型** | 为 L2 与对外契约提供唯一模型；字段语义、空值规则、JSON 编码；提供从协议类型到规范模型的单向转换；可选生成类型 | 依赖任何具体语言运行时/框架；包含 helper 逻辑（如 schema 推断、bridge） |
| **L2 内核操作** | 实现 G0 必选操作及声明的 G1/G2 操作；执行能力准入校验；统一发事件/错误；提供终态保证；提供可替换存储接口 | 调用 L3；导入 LLM SDK/框架；偷偷持久化业务状态；重复实现协议细节 |
| **L3 组合层** | 用 L2 操作组合出框架适配、Agent 循环、schema 推断、测试替身、桥接模板；可以语言惯用、API 不等价 | 新增线上协议字段；绕过能力校验；自行再发一份工具/运行事件；自行维护第二份会话状态 |
| **L4 工具层** | `levier init/runtime init/app init`、模板、guides、doctor/conformance、示例 | 成为唯一接入路径；在模板中引入与 L2 不同的语义 |

依赖方向必须单向：`L4 → L3 → L2 → L1 → L0`，且 L2 不得导入 L3 的包。Python 现状中
`levier_runtime.react`、`levier_runtime.llm`、`levier_runtime.tools`、`levier_runtime.mcp`
属于 L3（MCP 传输本身可视为 L0/L2 实现细节，客户端封装属于 L3），`RuntimeHarness` 属于
L3。

---

## 5. 分级能力（G0 / G1 / G2）与能力词表

### 5.1 等级定义

| 等级 | 含义 | 多语言 SDK 要求 |
|---|---|---|
| **G0 Core** | 任何 App 或 Runtime 能接入并完成一次 Run 所必需 | 新语言 1.0 必须全部实现并通过一致性套件 |
| **G1 Standard** | 生产常用：受管模型、标准工具路由、会话/检查点、等待恢复、自定义事件、离线测试 | 建议 1.0 覆盖；缺失时必须在文档中声明 |
| **G2 Extended** | 可选组合能力：子代理、询问人工/审批、流式 helper、自研 provider、langgraph/crewai 等 | 按需实现，不影响 G0/G1 互操作 |

### 5.2 App 侧操作分级

| 等级 | 能力 |
|---|---|
| G0 | 凭据加载；`tool.declare`（名称/描述/schema/超时）；`app.serve` 保持连接并分发本地工具；`run.submit/get/wait/cancel/events`；错误码与终态；重连与心跳 |
| G1 | `context.attach/list/get/events/close`；结构化 Run 输入（消息数组/params）；一次 Run 便捷入口（`App.run(prompt, on_wait=...)`）；后台 `start/close`；`provider.list`、`tool.manifest`；进度上报 |
| G2 | 异步/可取消 handler、并发工具、审批/提问事件的读模型 helper、框架桥接模板、MCP 引用快捷配置、流式事件订阅 helper |

### 5.3 Runtime 侧操作分级

| 等级 | 能力 |
|---|---|
| G0 | `runtime.serve` 生命周期；`run(ctx)` 调用；输入/参数/超时读取；`send reply/error`；工具调用路由（App/global + Runtime-local）；事件序号与终态；取消响应；未捕获异常转 ERROR+failed；能力声明与准入 |
| G1 | 受管模型 `ctx.chat`/流式；`ctx.toolbox()` 统一工具面与 JSON 解析 helper；`context.load/save/edit/delete`；`checkpoint.save`、`wait/resume`；自定义事件；`ctx.finish()`；`RuntimeHarness` 离线测试；配置/profile/health |
| G2 | 子代理、`ask_human`、RuntimeDriver 生命周期钩子、ReactAgent/agent_core、LangGraph/CrewAI helper、MCP 客户端、`providers` 自研模型、sandbox 部署、并行工具/多智能体 |

### 5.4 三类“能力”必须拆开命名

| 类别 | 例子 | 谁声明 | 谁使用 | 规则 |
|---|---|---|---|---|
| **协议特性** `app.features` / hello capabilities | `tool_call_v2`、`tool_progress`、`tool_cancel`、`idempotent_result`、`resume_cursor` | App SDK 在 hello 中按**实际实现**逐项声明 | 控制面决定是否发对应消息/字段 | 声明即实现；未实现的特性**必须**从列表移除，不得作为版本整体声明 |
| **执行能力** `runtime.capabilities` | `checkpoint`、`waiting`、`session`、`custom_events`、`runtime_tools`、`streaming`(建议新增/未来)、`subagents`(可选) | Runtime 代码（`RuntimeCapabilities` 或 driver），由 SDK 从实际组装配线推导 | 控制面按 Run 要求筛选；SDK 在 L2 做准入校验 | 每项有明确依赖与操作集；SDK 强制校验；配置不得声明 |
| **部署/运行属性** `runtime.traits` / config | `sandbox`、`providers`（模型来源策略）、`labels`、`max_concurrent_runs`、`health_address` | 部署者/配置 | 调度/运算符 | 不是代码能力；可以同时上报到既有 Hello.capabilities 映射以兼容，但语义上单独归类，不与执行能力混写 |
| **Run 要求** `run.requires` | 由 `session_id` 推导 `session`；由 `runtime_type` 兼容翻译 | 控制面由请求推导 | 调度器匹配 Runtime 能力 | 客户端**不直接**传能力数组（当前 OpenAPI 也拒绝未知字段）；新增需求只能来自已定义字段或新契约 |

### 5.5 既有执行能力规范矩阵

| 能力名 | 含义 | 依赖 | SDK 准入/行为要求 | 控制面作用 |
|---|---|---|---|---|
| `checkpoint` | 保存 opaque state 供同一 Run 重试/恢复 | 无 | `ctx.checkpoint` 可用；超 1MiB 拒绝；无 session 时写 run 域 | 持久化 checkpoint，供 retry 下发 `resume_from` |
| `waiting` | 暂停并可外部恢复 | 隐含 `checkpoint` | 返回 `waiting` 前必须有成功 checkpoint 且已声明 `waiting` 能力；`ctx.wait` 是标准入口 | 释放容量、暂停超时；resume 时重新入队并下发 `resume_value` |
| `session` | 跨同一 session 的多次 Run 保持内容 | 需配置 session store（memory/file）或显式注入 | 启动时缺 store 拒绝；`ctx.session` 受 `session` 能力门禁；`ctx.session` 失败抛 `SessionUnavailableError`/`SessionStateError`；**内容格式由 Runtime 拥有** | 只存 session 元数据/路由/绑定 daemon；不解释内容；同一 session 单活跃 Run |
| `custom_events` | 发送 Runtime 自定义事件 | 无 | `ctx.emit_custom` / `ctx.emit("CUSTOM", ...)` / `ctx.finish(events=...)` / `ctx.agent` 均受准入校验 | 持久化 CUSTOM(name/schema_version) 并推送 |
| `runtime_tools` | 进程内工具加入模型工具面 | 无 | `ctx.register_tool/@ctx.tool` 在首次 toolbox/chat 前注册；名称不与控制面工具冲突；本地执行不经过网关 | 无需感知；run 工具清单由 Runtime 本地合并 |
| `providers` | 部署属性：Runtime 自行接入模型来源（可忽略平台下发模型 profile） | 部署/策略 | 不改变 `ctx.chat` 语义；由 SDK 上报到 Hello.capabilities 兼容控制面 | 描述性；平台仍解析并下发模型 profile |
| `sandbox` | 部署属性：运行在隔离执行环境 | 部署环境保证 | 不应改变业务循环；由 SDK 从部署配置推导并上报 | 调度/隔离约束 |
| `runtime_tools`/未来 `streaming`/`subagents` | 见上 | | | |

> 收敛要求：**未在 SDK 中校验/未在测试中覆盖的能力，不得出现在公开能力表中当作承诺**。
> 当前实现：声明了非空能力集合的 Runtime 对 `custom_events`、`runtime_tools`、`checkpoint`、
> `waiting`、`session` 执行严格准入；未传能力声明的 `Runtime.start(run)` 保持宽松兼容。
> 一致性套件为每项能力写正反用例；`providers`、`sandbox` 归类为部署属性（仍写出到
> Hello.capabilities 以兼容控制面）。

---

## 6. 统一操作范式

### 6.1 规范动词与命名

所有语言绑定使用同一组语义动词；语言可以用惯用命名（`snake_case` / `camelCase` / 方法挂载），
但操作身份必须是以下规范名，且文档、错误、一致性用例以规范名为准。

| 组 | 规范操作 | 语义 | 幂等/边界 |
|---|---|---|---|
| 身份 | `identity.load` | 从凭据/profile/环境解析身份与服务器地址 | 只读；秘密不可打印 |
| App 工具 | `tool.declare` / `tool.register` | 声明工具名称、描述、JSON Schema、超时与 handler | 名字在 App 内唯一；重名拒绝 |
| App 工具 | `tool.progress` | 当前调用进度（advisory） | 不属于最终结果；无当前调用时忽略/返回 false |
| App 工具 | `tool.cancel` | 控制面取消当前调用（协作式；异步任务直接取消） | 设置取消标志并取消异步 future；结果映射 `TOOL_CANCELLED`；纯同步且不检查标志的 handler 无法被强制终止 |
| 服务生命周期 | `app.serve` / `app.start` / `app.close` / `app.stop` | 连接并持续服务；后台启动/关闭；请求停止 | `serve` 可被信号/stop 中断；重连退避 |
| Runtime 生命周期 | `runtime.serve` / `runtime.stop` | 连接控制面并服务 `run(ctx)`；优雅停机 | 由 SDK 负责 Hello/心跳/重连/终止 |
| Run | `run.submit` | 提交一次 Run（结构化输入、参数、模型覆盖、超时、session 绑定） | 支持幂等键；返回 `run_id`、初始状态、所属 `session_id`、事件订阅游标 |
| Run | `run.get` / `run.wait` / `run.events` | 读取视图；等待终态或 `waiting`；分页/增量拉事件 | 只读；`events` 支持 after_attempt/after_seq 与 caught_up |
| Run | `run.cancel` / `run.resume` | 取消活跃 Run；向 `waiting` Run 提交恢复值 | 终态不可逆；resume 语义由 Runtime 解释 |
| 工具调用 | `tool.call` | 经统一路由器调用 App/global/MCP/Runtime-local 工具 | 必须携带 `invocation_id`（幂等键）；返回统一 `ToolResult`；由路由器发工具事件 |
| 工具调用 | `tool.call_json` | `tool.call` + JSON 解码；失败抛/返回统一错误 | 失败保留 `error_code/error_message/retryable` |
| 工具面 | `tool.list` / `tool.specs` | 列出本次 Run 可见工具及模型规格 | 合并来源顺序固定，重名跳过并告警 |
| 模型 | `model.chat` | 使用本次 Run 解析的模型做一次补全/流式 | 工具规格与消息由 L1 模型转换一次；错误归一化 |
| 回复/事件 | `event.reply` / `event.finish` | 发一条 `MESSAGE_COMPLETED`；`finish` 保证一条最终回复后跟自定义事件 | 一次 Run 的最终回复由作者/helper 保证只发一次；序号由 SDK 分配 |
| 回复/事件 | `event.emit` / `event.custom` / `event.error` | 固定事件；自定义事件（需 `custom_events`）；标准化 ERROR | 事件名/类型由契约校验；ephemeral 不占 seq |
| 上下文 | `context.*` | 见第 7 节 | 区分 App 元数据/生命周期操作与 Runtime 内容操作 |
| 检查点/暂停 | `checkpoint.save` / `wait.pause` | 保存不透明状态；保存并返回 `waiting` | 大小上限、必须先于 waiting |
| 组合 | `agent.sub` | 同一 Run 内子代理视图 | 仅内存、随 Run 结束、事件带 agent 标记 |
| 可观测 | `log` / `trace` | 带 run/app/runtime/attempt/trace 字段的结构化日志 | 不得记录秘密/API key |

**命名映射规则**：现有 Python 名保留；新增规范名可以作为 alias 或仅用于跨语言文档。
例如 `submit_run` ↔ `run.submit`、`wait_run` ↔ `run.wait`、`get_events` ↔ `run.events`、
`ctx.call_tool` ↔ `tool.call`、`ctx.reply/finish` ↔ `event.reply/event.finish`。后续新语言
直接按规范名设计惯用 API，不再发明同义不同名的操作。

### 6.2 规范数据模型（L1，语言无关）

| 模型 | 必须字段 | 规则 |
|---|---|---|
| `Identity` | `app_id` / `app_name` / `server` / `api_key(secret)` | 秘密类型不可序列化；profile/环境变量优先级只在 L0 解析一次 |
| `ToolSpec` | `name`、`description`、`input_schema`（对象）、可选 `timeout_ms`、可选 `scope`、可选 `approval` | 工具名唯一；schema 必须是 JSON Schema 对象；`scope` 是观测/路由标签，不是调用方分区逻辑 |
| `ToolCall` | `call_id`、`name`、`arguments`（对象或 JSON 字符串在边界适配）、`invocation_id` | `invocation_id` 由调用方/SDK 生成，贯穿事件、网关、App 去重 |
| `ToolResult` | `ok`、`result_json`（规范化对象/字符串）、`error{code,message,retryable}` | 唯一结果模型；`tools.base.ToolResult` 等重复定义必须最终合并/别名到它 |
| `Error` | `code`、`message`、`retryable`、可选 `details` | 所有异常映射到该结构；业务代码按 code 分支而不是按异常类名 |
| `Message` | `role`、`content`、可选 `name`、`tool_call_id`、`tool_calls` | 区分“Run 输入消息”与“模型消息”仅在于是否携带 tool_calls 字段；统一一份定义 |
| `ModelProfile` | `provider`、`model`、`api_key(secret)`、`base_url`、`params` | 只由平台解析下发；`providers` 能力不改变此字段存在 |
| `Timeouts` | `run_ms`、`tool_ms` | 毫秒整数；0 表示未设置/使用默认 |
| `Event` | `seq`、`type`、`ephemeral`、`name`、`schema_version`、`data`、`source` | `seq` 仅持久事件递增；CUSTOM 必须带 name/schema_version |
| `RunRef` | `run_id`、`status`、`attempt`、`session_id`、`trace_id`、时间戳 | 终态集合固定 `completed/failed/cancelled/timeout`；`waiting` 是可恢复非终态 |
| `SessionRef`（上下文元数据） | `session_id`、`app_id`、`status`、`current_run_id`、`daemon_id`、`expires_at` | 控制面不保存对话内容；`daemon_id` 提示内容绑定位置 |
| `Checkpoint` | `session_id`、`event_seq_watermark`、`state`（opaque bytes） | 平台不理解内容；Runtime 负责版本校验与 schema |

**JSON 边界规则（必须）**：

- 线上协议里的 `arguments_json` / `result_json` 保持 JSON 字符串（兼容既有协议），由 L0/L1
  适配器在边界转换**一次**；业务作者在 L2 使用 JSON 对象/映射或语言原生结构，不再手动
  `json.loads/dumps`（现有 `ToolResult.json()` / `ctx.call_json` 是正确方向）。
- 所有 JSON 必须是 UTF-8、无 NaN/Infinity、无未定义的非 JSON 类型；无法序列化的返回值
  必须转为 `TOOL_EXEC_ERROR`，不得让 Run 崩溃。
- 空对象 `{}`、空字符串、`null` 的语义在规范模型中固定：缺少参数= `{}`；工具结果为
  空字符串视为无结果/`null`；resume 的 `null` 与未提供必须有区分标志（现有
  `resume_value_set` 是正确实现）。

### 6.3 事件与工具调用单一发射规则（必须）

1. **工具调用事件唯一发射者**：统一工具路由器（`ctx.call_tool` / `Toolbox.call` 同一实现）
   负责发 `TOOL_CALL_BEGIN` / `TOOL_CALL_END`。MCP 适配、ReactAgent 的 ToolProvider、
   App 适配器、LangGraph helper **不得**再发同一次调用的工具事件。需要补充上下文时通过
   事件字段（如 `tool_scope`）由路由器写入。
2. **Run 生命周期事件由管理器发**：`RUN_STATUS running` 与终态由 `RunManager`/Runtime SDK
   发；作者不发 `RUN_STATUS`。`ctx.reply/finish` 只发消息事件，不直接发终态。
3. **错误归一**：可恢复工具失败→`ToolResult.error`；Run 级失败→`ctx.error(code,msg,retryable)`
   或未捕获异常由 SDK 映射 `RUNTIME_ERROR`；业务异常不直接作为裸字符串事件。
4. **事件顺序固定**：`RUN_STATUS running → MESSAGE_DELTA(ephemeral)* → MESSAGE_COMPLETED*
   / CUSTOM* → RUN_STATUS terminal`；工具调用在 `TOOL_CALL_BEGIN → TOOL_CALL_END` 之间；
   完成消息前先 flush 增量；`finish` 必须保证 `MESSAGE_COMPLETED` 在自定义事件之前；
   terminal 后不得再发持久事件。
5. **错误码词表统一**：`ToolResult`/`ERROR`/HTTP 错误共用同一个 code 词表（例如
   `TOOL_NOT_FOUND`、`TOOL_TIMEOUT`、`TOOL_EXEC_ERROR`、`BAD_TOOL_ARGUMENTS`、
   `BAD_TOOL_RESULT`、`TOOL_TRANSPORT_ERROR`、`APP_UNREACHABLE`、`RUNTIME_ERROR`、
   `INVALID_CHECKPOINT` 等）；各语言 SDK 必须保留原始 code 与 retryable，不得吞掉或改名。

### 6.4 工具来源统一模型

| 来源 | 谁执行 | 对模型可见 | 事件/记录 | 说明 |
|---|---|---|---|---|
| App 本地工具 | App 进程 | 是 | 经工具网关，写调用记录 | 通过 App Bridge `local_tool_call/result`；由 SDK 隐藏 |
| global 工具 | 控制面执行器（HTTP/webhook） | 是 | 经工具网关，写调用记录 | Runtime 只看到 `ToolSpec`，调用走 `tool.call` |
| MCP 工具 | 独立 MCP Runtime，经 Runtime 打开会话 | 是 | Runtime 侧发工具事件；不经过网关、不写 `tool_invocations` | 由 `ctx.toolbox()` 在每次 Run 按 `mcp_bindings` 打开/关闭 |
| Runtime-local 工具 | Runtime 进程内 | 是 | Runtime 侧发工具事件；不经过网桥 | 在首次 `toolbox/chat` 前注册；scope 固定 `runtime` |

统一约束：模型看到的工具列表永远来自一个合并后的 `Toolbox`/`ToolSpec` 序列；合并时
按固定顺序（控制面下发顺序 → Runtime-local → MCP），同名冲突跳过并告警/报错。
`Toolbox.local()` 等查询方法语义必须明确按 scope 区分，不再把 `runtime` 混入“经桥接”
的模糊概念。

### 6.5 App 本地工具：进度、取消与并发（基准行为）

Python App 适配器的基准实现（`sdk/python/src/levier_app/app.py`）：

- **读循环不阻塞**：`local_tool_call` 分发到 daemon worker 线程执行，主读循环继续处理
  `cancel` / `ping` / `local_tool_call`；多个工具调用可并发执行。`_dispatch_local_tool`
  保留同步返回能力，兼容直接调用/测试。
- **调用上下文**：handler 内可调用 `app.current_call()` 获取 `ToolCallContext`
  （`invocation_id`、`run_id`、`correlation_id`、`cancelled`、`wait(timeout)`）；
  `app.cancelled` 是 `current_call().cancelled` 的便捷属性。进度通过 `app.progress(value)`
  在当前调用所属连接上发送 `local_tool_progress`，发送由 WS 发送锁串行化。
- **取消语义**：收到服务端 `{"type":"cancel","invocation_id":...}` 后设置该调用取消标志；
  如果 handler 是 `async def`，其对应的 future 会被取消。同步 handler 属于**协作式取消**
  （应轮询 `app.cancelled` / `call.wait()` 或抛出 `ToolCancelledError`）；不检查标志的同步
  代码无法被安全强杀，这是语言边界而非 SDK 遗漏。
- **结果映射**：取消前已返回正常值时若取消标志已置位，统一返回
  `{"ok": false, "error": {"code": "TOOL_CANCELLED", ...}}`；`asyncio.CancelledError` /
  `concurrent.futures.CancelledError` 同样映射 `TOOL_CANCELLED`；`ToolCancelledError`
  保留同 code。
- **能力声明一致**：hello 的 `app.features` 中 `tool_call_v2/tool_progress/tool_cancel/
  idempotent_result/resume_cursor` 均有对应实现路径；`tool_cancel` 对应上述协作/异步取消。
- **连接生命周期**：断线、重连或 serve 停止时取消所有在途调用；`idle_timeout` 在有在途
  调用时不退出，避免取消正在执行的工具。

---

## 7. 上下文模型与上下文管理操作（重点）

### 7.1 先定义“上下文”是哪几层

| ID | 名称 | 所有者 | 存放位置 / 生命周期 | 读/写入口 | 现状接口 |
|---|---|---|---|---|---|
| **C0** | 业务状态上下文 | **App 项目** | App 自己的数据库/进程状态，跨 Run 由业务决定 | 业务模块 + App 工具 | 任意业务代码 |
| **C1** | Run 输入上下文 | 控制面随 Run 传递 | Run 记录/TaskAssign；一次 Run 固定 | 提交时 `input`；Runtime `ctx.input` | `submit_run(prompt)`→`ctx.input` |
| **C2** | 模型对话上下文 | Runtime 作者（单次 Run 内） | 由 Runtime 自己组装并传给模型；除非显式保存，否则不持久化 | `ctx.chat(messages, ...)` 的 `messages` | 数组/字典，无持久化保证 |
| **C3** | 会话上下文（跨 Run） | **Runtime**（内容）+ 控制面（元数据/路由） | Runtime 配置的 `SessionStore`（memory/file/自定义）；控制面仅存 SessionView | Runtime：`ctx.session`；App：仅身份/生命周期/读模型 | `ctx.session.load/save/edit/delete/raw`；App `list_sessions/get_session/list_session_events/close_session/rotate_session` |
| **C4** | 尝试恢复上下文（Checkpoint/Resume） | Runtime 定义 schema；控制面搬运 | Run/session 域；每 attempt 恢复；上限 1MiB | Runtime：`ctx.checkpoint`、`ctx.resume_from`、`ctx.resume_value(_set)`、`wait`；App：`resume_run`/`pending_request` | 已实现；ReactAgent/LangGraph 统一使用 `ctx.session` + `ctx.checkpoint` |
| **C5** | 子代理/局部上下文 | Runtime 进程内 | 仅内存、随 Run 结束 | `ctx.agent(name)` / `SubagentContext` | 已实现，事件带 agent 标记 |
| **C6** | 观测与轨迹上下文 | 控制面事件 + Runtime logger | 持久事件落库、ephemeral 不落库；trace/attempt | App/Runtime `events`；Runtime `ctx.emit/logger` | 已实现；跨 Run 需 `GET /sessions/{id}/events` |

**边界规则（必须）**：

1. **App 不直接读写 C3/C4 的字节内容**。App 拥有的是上下文**身份（session_id）、生命周期
   （attach/close/rotate）、读模型（events/元数据）**；会话内容格式与存储归 Runtime。
2. **每个上下文层只有一个写入者**：C3 内容只能由 Runtime 的会话操作写；C4 checkpoint 只能
   由 Runtime 的 checkpoint 操作写；控制面不解释、不改写；L3 helper（ReactAgent/LangGraph）
   必须落到同一 C3/C4 操作上，不得另建第二份存储路径。
3. **App 要参与模型可见的业务上下文（C0），用普通 App 工具**：在 App 里 `@tool` 暴露
   `context_get` / `context_set` 或领域工具（如 `load_user_memory`），由 Runtime 通过
   `ctx.toolbox()`/`ctx.call_tool()` 调用。SDK 不新增“App 直连 Runtime 内存”的后门。
4. **清空上下文 = 轮换 session 身份**（推荐）或未来的显式 `context.delete` 协议；仅修改
   前端状态或调用 `close_session` 都不等于清空 Runtime 里的内容。
5. **同一 session 同时只允许一个活跃 Run**；内容绑定持有 store 的 daemon（`SessionView.daemon_id`）。
   `Runtime.serve` 对声明了 `session` 能力但缺 store 的 Runtime 在启动时失败；
   `ctx.session` 在能力未声明/无 store/无 session_id 时抛出带修复指引的
   `SessionUnavailableError`（code=`SESSION_UNAVAILABLE`）。
6. **控制面永不成为对话数据库**：session 记录只是路由/生命周期投影；`expires_at`/close
   是逻辑过期，不保证立即物理删除 Runtime 文件；物理清理应由 Runtime store 的保留策略
   或未来显式删除契约完成。

### 7.2 App 侧上下文管理操作（规范）

这是 App 侧要管理上下文时的**完整操作清单**。语义固定，各语言 SDK 按此暴露；没有对应
能力的操作必须给出明确错误，而不是静默成功。

| 规范操作 | 必须语义 | 基准实现（Python） | 约束/后续 |
|---|---|---|---|
| `context.attach` | 在一次 `run.submit` 上绑定已有 `session_id`，让本次 Run 继续该上下文；前置校验 session 属于当前 App 且未关闭 | `submit_run(..., session_id=...)`；客户端校验/裁剪 session 字符串，服务端 `EnsureSession` 做归属与状态校验 | 客户端不预读 session 元数据，归属/关闭冲突以服务端 `FORBIDDEN/SESSION_CLOSED/SESSION_ACTIVE` 错误码为准 |
| `context.open` / 自动创建 | 当请求需要会话但未提供 `session_id` 时，控制面分配新 session 并在提交响应返回 `session_id` | `submit_run(..., session_id="", runtime_type="longterm")` 由控制面生成并返回 `session_id`；也可由 `rotate_session()` 先生成新 id | 服务端仍以 `session_id` 非空或兼容 `runtime_type=longterm` 推导 `session` 要求 |
| `context.list` | 列出本 App 的 session 元数据，支持 `limit`（1..1000） | `list_sessions(limit=...)`，参数客户端校验 | 返回 `SessionRef` 形状的原始 JSON；后续可加 typed model |
| `context.get` | 读取单个 session 的元数据（状态、当前 Run、绑定 daemon、过期时间） | `LevierClient.get_session` / `LevierApp.get_session` / `levier.App.get_session` | 只返回元数据，不返回 Runtime 内容 |
| `context.events` | 读取该 session 跨 Run 的持久事件流（用于恢复 UI 历史/审计），支持 `after_attempt/after_seq/limit` 与 `caught_up` | `list_session_events` / `get_session_events` 已在 client / app / facade 暴露 | 事件投影读模型，不算上下文内容写入 |
| `context.close` | 在无活跃 Run 时将 session 标记为 closed；幂等；不删除也不清空 Runtime 内容 | `close_session(session_id)`，校验/裁剪 id；保留 `SESSION_ACTIVE`/`SESSION_NOT_FOUND` 错误码 | 逻辑关闭≠清空；物理清理归 Runtime store 保留策略 |
| `context.rotate` / `context.clear` | 为后续 Run 切换到新 session_id，使模型不再看到旧会话内容；旧会话按保留策略过期 | `LevierClient/LevierApp/levier.App.rotate_session(session_id, close=True)`：可选逻辑关闭旧 session 并返回新 32 位不透明 id | 下次 `submit_run(..., session_id=new_id)` 即创建新上下文；**不得**假定服务端删除文件 |
| `run.resume`（恢复上下文） | 对 `waiting` Run 提交外部答案/审批，让同一 Run 在 checkpoint 基础上继续；与 C3 读取/写入不同 | `resume_run(run_id, resume)` + `App.run(on_wait=...)` + `pending_request(run_id)` / `describe_pending_request` | pending 读模型自动分页全部 Run 事件，按 approval-required 结束识别 permission，否则返回最新未关闭工具调用 |
| `context.business.*`（C0） | App 业务状态读写由业务工具完成 | `@tool` 注册任意工具 | 不新增 SDK 存储 API；推荐“上下文即工具”模式（见 7.4 示例） |

**App 侧上下文管理规则**：

- App 代码里只出现 `session_id`（不透明标识），不得读取/拼接 Runtime session 文件或
  `daemon_id` 内部细节；`daemon_id` 仅用于展示/诊断。
- `context.events` 读到的是**事件投影**（`MESSAGE_COMPLETED`、`CUSTOM`、`TOOL_CALL_*` 等），
  不是 Runtime 会话字节；不同 Runtime 的会话内部结构可以不同，App 不应解析 Runtime
  checkpoint/会话格式。
- 前端多轮对话所需历史，要么由 App 自己从事件投影/自己的数据库维护（推荐，现状
  `LevierBridge` 的 `on_turn` 即此模式），要么查询 App 自己暴露的业务工具；不要在 SDK
  中发明 `get_context_state` 之类需要跨进程读取 Runtime 文件的操作。
- `context.close` / `context.rotate` 需要处理并发：有活跃 Run 时 close 返回 `SESSION_ACTIVE`；
  rotate 产生的旧会话与新 Run 无引用关系，适合作为“用户点击清空对话”的标准动作。

### 7.3 Runtime 侧上下文操作（规范）

| 规范操作 | 语义 | 要求 | 基准行为 |
|---|---|---|---|
| `context.load(default)` / `context.save(state)` | 读写当前 Run 所属 session 的 JSON 对象（C3） | 需要 `session` 能力 + 非空 `session_id` + 已配置 store；否则 `SessionUnavailableError(code=SESSION_UNAVAILABLE)`；非 Mapping/非合法 JSON 抛 `SessionStateError(code=SESSION_STATE)`；`default` 深拷贝 | `ctx.session` 为 C3 唯一内容入口；ReactAgent/LangGraph 在 `ctx.session.available` 时经 `load_raw/save_raw` 读写 |
| `context.edit(default)` | 原子加载-变更-正常退出时保存 | 异常退出不保存 | 已实现；并发同一 session 的防护由控制面“单活跃 Run”保证 |
| `context.delete()` | 逻辑删除当前 session 内容 | 需要 store/session_id | 已实现；控制面 `close_session` 不触发它，由 Runtime 保留策略或调用方决定 |
| `context.load_raw/save_raw` | 读取/写入 opaque bytes（自定义编码） | 不走 JSON helper；格式由 Runtime 拥有 | 已实现；兼容自定义格式/组合层使用 |
| `checkpoint.save(state)` | 保存 attempt 恢复状态（C4） | 必须 ≤1MiB；mapping 编码为紧凑 JSON（禁止 NaN/Inf）；不依赖 session 是否存在；需要 `checkpoint` 能力 | 已实现；ReactAgent/LangGraph 中 C3 内容写 `ctx.session`，C4 只存恢复所需 step/pending/元数据 |
| `wait.pause(state)` | 保存 checkpoint 后返回 `"waiting"` | `waiting` 能力隐含 `checkpoint`；未保存 checkpoint 或未声明 `waiting` 能力时 manager 拒绝 waiting | `ctx.wait` 是标准入口；直接返回 `"waiting"` 也会接受 manager 门禁（`WAITING_NOT_SUPPORTED` / `WAITING_WITHOUT_CHECKPOINT`） |
| `resume.read` | 读取 `resume_from`（本次 attempt 的 checkpoint）与 `resume_value(_set)`（外部答案） | 区分“未提供”与 JSON `null` | 已实现；ReactAgent 处理 `permission`（发出 TOOL_CALL_END approval-required 后暂停，恢复时执行调用）与普通 answer 两种 pending_call |
| `close_toolbox()` | 关闭本次 Run 打开的 MCP 会话并清理工具路由 | 由管理器在 Run 结束时自动调用 | 已实现；作者无需手动关闭，重复关闭幂等 |

**Runtime 基准约束**：

- `ReactAgent`/`langgraph_runtime` 优先使用 `ctx.session`（即 Runtime 共享的 `session_store()`）；
  仅在未提供能力声明（直接嵌入/测试）或明确声明了 `session` 且提供了 `store` 的兼容路径下
  使用显式 store；未声明 `session` 时注入 store **不得**绕过门禁。
- `Runtime.serve_driver` 会把 driver 自带的 `session_store` 交给 Runtime/`ctx.session` 作为
  同一实例；`react_runtime`/`langgraph_runtime` 均使用 `runtime.session_store()`。
- 所有上下文/能力操作失败必须映射到带规范 `code` / `retryable` 的错误类型
  （`RuntimeUsageError`/`SessionUnavailableError`/`SessionStateError`/`ConfigError`/
  `RuntimeStartupError` 等）。

### 7.4 示例：App 侧如何“管理上下文”

**场景 1：继续同一会话并读取历史投影**

```python
# App 侧（所有语言同构：attach → submit → wait → read model）
result = app.submit_run(
    "继续上次的话题",
    runtime="my-runtime",
    session_id=current_session_id,   # context.attach
)
run_id = result["run_id"]
status = app.wait_run(run_id, timeout=60)
events = app.get_events(run_id)
# 历史投影可用 app.list_session_events(session_id) / get_session_events(session_id)
```

**场景 2：清空对话 = 轮换 session 身份**

```python
old_id = current_session_id
current_session_id = app.rotate_session(old_id)   # close 旧上下文 + 返回新 session_id
new_run = app.submit_run(
    "重新开始",
    runtime="my-runtime",
    session_id=current_session_id,
)
# 注意：旧 session 的 Runtime 文件由 Runtime store 保留策略清理，不由 close 立即删除
```

**场景 3：App 业务状态参与模型上下文（C0）——用工具，不用 SDK 私有钩子**

```python
from levier import App, tool

memory = {"profile": {}}

@tool
def context_read() -> dict:
    """Read the user's business memory for this conversation."""
    return {"profile": memory["profile"]}

@tool
def context_merge(patch: dict) -> dict:
    """Merge fields into the user's business memory."""
    memory["profile"].update(patch)
    return {"profile": memory["profile"]}

app = App(tools=[context_read, context_merge], runtime="my-runtime")
# Runtime 侧只需统一调用：
#   data = await ctx.call_json("context_read")
#   await ctx.call_json("context_merge", {"patch": {...}})
```

这条规则的收益：业务上下文的格式、权限、事务完全由 App 拥有，Runtime 只通过统一工具
路由访问；换语言/换 Runtime/调整模型都不需要 SDK 增加上下文 API。

---

## 8. 多语言 SDK 规范

### 8.1 包与角色

- 每种语言提供两个角色或一个包内的两个命名空间：**App SDK**（工具提供服务 + Run/上下文
  客户端）与 **Runtime SDK**（`run(ctx)` 执行服务）。不要把 Runtime 核心强塞进 App
  安装包（Python `levier` 通过懒加载做到这一点，应保持）。
- L0/L1/L2 是每个语言**必须**实现的部分；L3/L4 可以按语言生态不同（例如 Python 的
  decorator schema 推断、TS 的类型/装饰器、Java 的注解、Go 的 struct tag 都属于 L3，
  不得影响 L2 操作语义）。
- 建议仓库布局（后续落地时再移动文件）：

```text
sdk/
  python/      levier-app（低层适配器） + levier（门面，现有）
  typescript/  app / runtime（待建设，首个试点）
  go/          app / runtime（按需）
  java/        app / runtime（按需）
contracts/
  sdk/         L1 规范模型、能力/操作词表、profile 基线与 conformance fixtures（已建成）
  app-ws.schema.json
  ...
scripts/
  sync_sdk_profile.py       profile 参考实现同步/校验
  generate_runtime_sdk_reference.py  Runtime SDK 参考文档生成/校验
```

### 8.2 语言绑定必须遵守的约定

1. **模型由契约生成或与契约逐字段对齐**：`ToolSpec/ToolResult/Error/Message/ModelProfile/
   Event/SessionRef` 的 JSON 字段名与空值语义跨语言一致；禁止各语言 SDK 增加只在自己
   生态存在的字段含义。
2. **L0 适配器一次转换**：线上 JSON 字符串到对象/结构体只转一次；不要求业务作者手动
   `JSON.parse` / `json.loads`（除非显式使用 `call_raw` 风格 API）。
3. **异步模型按宿主语言**：Python 既有同步 App handler 与 async Runtime；新语言应保持
   “Runtime 自然异步、App 服务可并发/可取消”。无论同步或异步 API，语义一致：取消
   必须能送达 handler（或至少在文档中明确当前语言的可取消级别），进度属于当前调用。
4. **错误统一**：每个语言提供规范 `LevierError{code,message,retryable,details?}` 基础
   异常/错误类型；工具结果失败是值（`ToolResult.ok=false`），`call_json` 失败是异常；
   Run 失败是终态 + `ERROR` 事件；传输错误可重试标志必须保留。
5. **上下文操作按第 7 节命名/语义**：不提供直接读取 Runtime session 文件内容的 API；
   `context.close` 不承诺删除内容；`context.rotate` 由 SDK 提供标准 helper。
6. **能力声明按第 5 节分类**：协议特性逐项声明；执行能力由 SDK 从实现装配推导（不靠
   手写字符串表）；部署属性由配置推导。新语言不得把 `runtime.type` 当作主模型。
7. **不引入协议外行为**：L3 helper（Bridge/Agent/框架适配）生成的请求、事件、工具
   调用必须仍走 L2 操作；不能为了某个框架新增私有 HTTP 端点/WS 消息。
8. **profile / 凭据解析单一基线**：所有语言 App 与 Runtime 绑定必须实现
   `contracts/sdk/profile.md` 的路径与优先级规则；Python 两份 vendored 副本必须与
   `contracts/sdk/profile_resolution.py` 逐字节一致（`scripts/sync_sdk_profile.py --check`
   与契约测试门禁）。
9. **App 工具取消语义**：`tool.cancel` 必须设置当前调用取消标志；异步任务必须被取消；
   结果映射 `TOOL_CANCELLED`；同步 handler 采用协作式检查（`current_call().cancelled` /
   `app.cancelled` / `wait()`），文档必须明确“不检查标志的同步代码无法被安全强杀”。

### 8.3 一致性套件（跨语言门禁）

新语言 SDK 上线前必须通过以下**共享 fixture**（当前已建成骨架）：

| 套件 | 覆盖 | 基准文件 |
|---|---|---|
| App 协议 golden | hello/handshake、local_tool_call/result、progress、cancel、关联 ID、错误码、重连/订阅游标 | `contracts/app-ws.schema.json`、`sdk/python/tests/fixtures/*`、`sdk/python/tests` |
| Runtime 协议 golden | 枚举/字段 snake_case、Envelope/TaskAssign/Event/Checkpoint 编解码 | `tests/contract/envelopes.json`、`tests/contract/test_contract.py`、`proto/` |
| 能力矩阵 | 声明/未声明能力的准入正反例、稳定错误 code | `contracts/sdk/conformance/capabilities.json` + `execution/runtime_sdk/tests` |
| 消息输入规范化 | prompt/messages 互斥与类型校验 | `contracts/sdk/conformance/messages.json` |
| 上下文/客户端操作 | list/get/events/close/rotate/run.submit/pending 读模型线请求与结果 | `contracts/sdk/conformance/context_operations.json` |
| profile/凭据解析 | 路径、优先级、扁平 profile 解析 | `contracts/sdk/profile.md` + `profile_resolution.py` + 契约测试 |
| Agent/工具语义 | 单工具、多工具、工具失败/超时、max_steps、取消、checkpoint 恢复 | `execution/agent_core/conformance/fixtures/*` |
| 离线测试能力 | 不启动控制面即可验证 `run(ctx)` 的工具/模型/session 事件 | `levier_runtime.testing`（其他语言应移植同类 harness） |

**通过标准**：G0 全绿 + G1 已声明操作全绿 + 事件序列/错误码与 golden 完全一致；测试以
真实 HTTP/WS/gRPC 契约或同一协议 fixture 驱动，而不是只测语言内部 mock。

### 8.4 版本与兼容

- 三套版本分开：线上协议版本（App WS protocol / RuntimeChannel v1）、契约规范版本
  （L1 模型/操作，本文）、各语言 SDK 包版本。
- 仅允许增量变更：新增可选字段、新增能力名（需在规范中登记）、新增事件类型、新增
  操作（新增操作不得改变已有操作语义）。破坏性变更必须提升协议/规范主版本并提供迁移期。
- 兼容别名：Python 的 `submit_run`/`wait_run`/`call_tool`/`emit_custom` 等保留；文档中
  同时标注规范操作名，新语言不再沿用不一致的历史命名。

---

## 9. 收敛路线图（不破坏现有用法的增量实施）

### P0 文档与契约登记（已完成）

- [x] 本文 `docs/specs/SDK_PARADIGM.md`：分层、分级、能力词表、操作词表、上下文模型。
- [x] 在 `docs/README.md` / `docs/MAP.md` 加入本文入口；`APP_ONBOARDING`、
  `RUNTIME_ONBOARDING`、两个 SDK README 顶部链接到本文作为上位规范。
- [x] 新建 `contracts/sdk/` 登记 L1 模型 schema、能力词表、操作词表；`tests/contract/test_contract.py`
  校验注册表与 Runtime `CAPABILITY_NAMES`、App hello fixture 一致。
- [x] 审核所有文档中的“能力”措辞，按第 5.4 节区分协议特性/执行能力/部署属性/Run 要求。

### P1 Runtime SDK 语义收敛（已实施第一轮，保持 API 兼容）

1. [x] 合并/别名重复模型：以 `levier_runtime.types` 为规范模型，新增规范 `ToolCall` 并
   扩展 `Message`/`ModelConfig`/`ToolSpec`；`llm.base`、`tools.base` 改为 re-export/别名，
   `toolbox`、`react` 使用同一模型，减少复制转换。
2. [x] 单一工具事件发射：MCP 调用、ReactAgent ToolProvider、`ctx.call_tool` 统一经路由器
   并由每 Run invocation 集合去重；`ctx.call_tool` 仍是直接调用时的唯一事件来源，
   `emit_events=False` 仅作为 helper 内部兼容参数保留。
3. [x] 上下文单写入者：`ReactAgent` 优先通过 `ctx.session.load_raw/save_raw` 读写 C3，保留
   显式 `session_store` 作为嵌入回退；`react_runtime` / `langgraph_runtime` 共用
   `runtime.session_store()`，`run_graph` 支持 `ctx.session`；C4 checkpoint 仍只保存恢复
   元数据与 pending call。
4. [x] 能力准入：`Runtime.serve` 把**非空**声明能力传入 `ManagerConfig`/`RunContext`，对
   `checkpoint`、`waiting`、`session`、`custom_events`、`runtime_tools` 建立准入校验；
   未声明能力的 `Runtime.start(run)` 与直接构造保持宽松兼容；`sandbox` 由配置声明推导上报，
   `providers` 文档定位为部署策略属性；`driver_capabilities` 支持 `capabilities()`
   可调用形式（覆盖 `ReactAgent`）。
5. [x] 统一生命周期入口：文档推荐 `Runtime.start(run)` 与 `Runtime.from_config(...).serve`/
   driver；`run_cli` 作为 L4 封装保留；模板继续兼容。
6. [x] 错误归一：`RuntimeUsageError`/`SessionUnavailableError`/`ConfigError`/`ToolCallError`
   暴露规范 `code` 与 `retryable` 字段；App `LevierError` 体系同样暴露规范字段。

**验收**：现有 `make runtime-sdk-test`、`agent-core-test`、`react-runtime-test` 通过；
新增 `test_capabilities.py` 覆盖能力正反例与 MCP 单发射者；`ReactAgent` 下 runtime-local
工具事件断言单对。

### P2 App SDK 收敛（已完成）

1. [x] 新增规范操作封装：`get_session`、`list_session_events`、`get_session_events`、
   `rotate_session`（close + 生成并返回新 session_id，下一次提交带上它即开新上下文）已加入
   `LevierClient` / `LevierApp` / `levier.App`；`close_session` 文档明确逻辑关闭≠清空；
   `context.attach` 由提交时的 `session_id` 承载（客户端校验/裁剪字符串，服务端 EnsureSession 校验归属/状态）。
2. [x] 结构化输入：`submit_run(prompt=None, messages=[...])` 支持消息数组（prompt 与
   messages 互斥）；保留 `prompt` 便捷参数；`messages` 严格校验 role/content 为字符串、可选 name。
3. [x] 工具执行模型：`async def` handler 使用常驻事件循环线程（loop-bound 资源跨调用复用）；
   读循环与 handler 线程分离，支持并发调用；每调用 `ToolCallContext`（`current_call()` /
   `app.cancelled` / `wait()`）与 `app.progress()`（WS 发送锁串行化）；服务端 `cancel` 设置取消
   标志并取消异步 future；取消/`ToolCancelledError`/`CancelledError` 统一映射 `TOOL_CANCELLED`；
   hello `tool_cancel` 声明与实现对齐；断线/停止取消在途调用，空闲超时不误杀在途调用。
4. [x] 共享 profile/credential 解析：`contracts/sdk/profile.md` 为规范；`profile_resolution.py`
   为参考实现；`sdk/python/src/levier_app/_profile_resolution.py` 与
   `execution/runtime_sdk/src/levier_runtime/_profile_resolution.py` 由
   `scripts/sync_sdk_profile.py` 同步并通过契约测试锁定逐字节一致；`credentials.py` /
   `profile.py` 全部委托共享实现。
5. [x] `pending request` 读模型：`describe_pending_request()` 与
   `LevierApp.pending_request(run_id)` 成为公开 helper（自动分页全部事件），
   `levier.App._pending_request` 委托它，其他语言可照此实现。
6. [~] 旧方法全部保留为兼容入口；`multiagent` 遗留字段、原始 dict 返回与历史 helper
   按兼容窗口逐步收敛，当前不阻塞 G0/G1 互操作。

**验收**：`sdk-test` 全绿；上下文操作/结构化输入/pending helper/异步 handler/协作取消/并发
progress 测试通过。

### P3 多语言基础（基础已就位，语言绑定待建）

1. [x] 语言无关一致性 fixture 骨架：`contracts/sdk/conformance/{messages,capabilities,
   context_operations}.json` + README；Python 参考 runner 纳入 `tests/contract/test_contract.py`；
   `contracts/app-ws.schema.json` 补齐 v2 additive 字段/消息。
2. [x] profile 解析基线与同步/校验脚本。
3. [ ] 从 `proto/` + `openapi.yaml` + `contracts/app-ws.schema.json` + `contracts/sdk/` 生成/校验
   L1 模型；至少为 TypeScript 提供参考实现（G0 全量 + G1 已验证部分）。
4. [ ] 一致性套件作为每个新语言 CI 门禁（当前 Python 参考 runner 已在契约测试中执行）。
5. [ ] 文档为每种语言只维护“安装/命名风格/L3 API”，语义全部引用本文，避免多语言文档漂移。

### P4 生态扩展

- 其他语言（Go/Java 等）按同一门槛增量上线；Sidecar/HTTP manifest 接入形态复用同一
  规范操作与上下文边界，不新增语义层。

---

## 10. 附录

### 10.1 现有公开面到范式映射（速查）

| 现有入口 | 角色 / 层 | 规范操作 | 等级 | 备注 |
|---|---|---|---|---|
| `levier.app.App` / `levier_app.LevierApp` | App L2/L3 门面 | `tool.declare`、`app.serve`、`run.*`、`context.*` | G0/G1 | 两个门面最终应共用同一内核操作集 |
| `@levier.tool`、`schema_from_function` | App L3 | `tool.declare` 的语言惯用声明 | G1 | schema 推断不是协议核心；其他语言可用类型系统/注解 |
| `App.run(prompt, on_wait=...)` | App L3 便捷组合 | `app.start` + `run.submit/wait/resume` + `app.close` | G1 | 等待/审批读模型应下沉到规范 helper |
| `LevierApp.run_cli(register)` | App L4 | 启动 CLI 包装 | G2 | 不属于业务内核 |
| `LevierBridge` 模板 | App L3 模板 | `app.start/close` + 事件投影 + `context.rotate` | G2 | 稳定后可考虑进入 SDK 作为可选 helper |
| `levier_runtime.Runtime.start(run)` | Runtime L2 + L4 便利 | `runtime.serve` + `run.invoke` | G0 | 推荐入口之一 |
| `levier_runtime.Runtime.from_config(...).run/serve` | Runtime L2 | `runtime.serve` | G0 | 推荐显式配置入口 |
| `Runtime.start_driver(driver)` / `RuntimeDriver` | Runtime L2 扩展 | `runtime.serve` + lifecycle hooks | G2 | 不是另一套内核 |
| `RunContext` 输入字段 | Runtime L1/L2 | 读 C1/C4/元数据 | G0/G1 | 字段语义固定；helper 不改变含义 |
| `ctx.reply/finish/emit/emit_custom/error` | Runtime L2 | `event.*` | G0/G1 | `finish` 是标准组合糖 |
| `ctx.call_tool/call_json/invoke/invoke_all`、`ctx.toolbox()` | Runtime L2 | `tool.call/tool.call_json/tool.list` | G0/G1 | 统一路由器是唯一事件发射者 |
| `ctx.register_tool` / `@ctx.tool` | Runtime L2 | `tool.declare`（runtime-local） | G1 | 需 `runtime_tools` 准入 |
| `ctx.chat` | Runtime L2（调用 L3 provider） | `model.chat` | G1 | 模型解析仍由平台下发 |
| `ctx.session.*` | Runtime L2 | `context.load/save/edit/delete/raw` | G1 | C3 唯一内容入口 |
| `ctx.checkpoint/wait/resume_from/resume_value` | Runtime L2 | `checkpoint.save` / `wait.pause` / `resume.read` | G1 | C4 与 C3 分工见第 7 节 |
| `ctx.agent` / `SubagentContext` | Runtime L2/L3 | `agent.sub` | G2 | 内存态、随 Run 结束 |
| `levier_runtime.react.ReactAgent`、`agent_core` | Runtime L3 | 组合 `model.chat` + `tool.call` + `event.*` + `context/checkpoint` | G2 | 不得另建 C3 存储/重复发工具事件 |
| `levier_runtime.llm` / `tools` / `mcp` | Runtime L3（`mcp` 含传输封装） | provider/client/tool adapters | G1/G2 | 可选依赖，不进核心包 |
| `levier_runtime.testing` | Runtime L3 | 离线 `RuntimeHarness` | G1 | 其他语言应移植同类工具 |
| `levier_runtime.cli.run_cli` | Runtime L4 | CLI 外壳 | G2 | 模板/入口共用即可 |
| `runtime_guide.md` / `APP_GUIDE.md` / `bridge_template.py` | L4 | 脚手架与指南 | — | 由模板指向本文语义，不复制规范细节 |

### 10.2 基准后的非阻塞遗留项（不阻塞 G0/G1 与多语言试点）

1. **物理 session 清理**：`context.close` 仍是逻辑过期；Runtime store 文件按保留策略/显式
   `ctx.session.delete` 清理，未来可加控制面→Runtime 的关闭/删除通知协议（需协议变更）。
2. **同步工具强杀**：纯同步 handler 不检查 `app.cancelled` / `current_call().wait()` 时无法
   被安全强制终止；这是协作式取消的语言边界，已在第 6.5 节明确。
3. **App 返回类型**：`submit_run`/`wait_run`/事件/会话查询仍返回原始 JSON dict/列表（字段
   语义由 OpenAPI + L1 schema 固定）；typed model 可按语言按需在 L3 提供。
4. **遗留兼容字段**：`update_tools` 的 `"multiagent": False`、`runtime.type` 旧枚举和
   `runtime.yaml` 兼容字段保留以兼容现有控制面；待主版本窗口再清理。
5. **事件 payload schema 校验**：固定事件字段目前由 SDK 构造保证，CUSTOM 数据由 Runtime
   作者负责（只校验 JSON 可序列化与 name/schema_version）；尚未引入每类 event 的 JSON Schema
   运行时校验。
6. **多语言绑定/代码生成**：`contracts/sdk/` 与 conformance fixture 已就位；TypeScript/Go/Java
   包、从 proto/OpenAPI 生成 L1 模型与各语言 CI runner 尚未建设（P3 后续）。
7. **仓库卫生（非语义但影响改造）**：部分 Python 包下存在 `build/lib/` 旧构建副本与
   `*.egg-info`，以及旧包名残留（如 `middleware_agent_core.egg-info`、`agent_core/__init__.py`
   的改动/删除状态），容易让 `PYTHONPATH` 与文档示例指向过时代码；建议清理/忽略并统一
   可编辑安装路径。

### 10.3 术语表

| 术语 | 含义 |
|---|---|
| Run | 一次从提交到终态（或 `waiting`）的执行，拥有 `run_id`、`attempt`、`session_id` 可选 |
| Session / Context（C3） | 跨多次 Run 的逻辑会话；身份/元数据在控制面，内容在 Runtime store |
| Checkpoint（C4） | 某 Run 某 attempt 的中断/恢复快照，opaque bytes，控制面只搬运 |
| Capability | 本文特指执行能力（`checkpoint/waiting/session/custom_events/runtime_tools/...`），须有准入/测试 |
| Trait | 部署或运行属性（sandbox、providers 策略、labels、容量），不作为代码能力声明 |
| App feature | App Bridge 协议协商特性（hello capabilities） |
| L0–L4 | 传输 / 规范模型 / 内核操作 / 语言组合 / 工具与脚手架 |
| G0–G2 | 跨语言实现分级：核心必选 / 标准常用 / 扩展可选 |

---

## 11. 基准文件清单与维护门禁（baseline v1.0）

以下文件合并构成 SDK 基线；任何影响 SDK 语义的修改都**必须**先改对应契约/基准文件，再改实现，
并跑通门禁。实现与基准冲突时以基准为准，或同步提升基准版本。

### 11.1 文件清单

| 类别 | 文件 | 角色 |
|---|---|---|
| 规范正文 | `docs/specs/SDK_PARADIGM.md` | 分层/分级/操作/上下文/profile/门禁的唯一基准说明 |
| L1 模型 | `contracts/sdk/canonical-models.schema.json` | 跨语言规范模型 JSON Schema |
| 能力/操作 | `contracts/sdk/capabilities.json`、`contracts/sdk/operations.json` | 能力分类与依赖、规范操作词表与等级 |
| profile | `contracts/sdk/profile.md`、`contracts/sdk/profile_resolution.py` | 共享 profile/凭据解析规范与参考实现 |
| 一致性 fixture | `contracts/sdk/conformance/{messages,capabilities,context_operations}.json`、`conformance/README.md` | 语言无关行为用例 |
| 协议源 | `proto/middleware/runtime/v1/runtime.proto`、`contracts/app-ws.schema.json`、`docs/api/openapi.yaml` | 线上协议唯一来源 |
| Python 基准实现 | `sdk/python/src/levier_app/*`、`sdk/levier/src/levier/*`、`execution/runtime_sdk/src/levier_runtime/*` | 参考 SDK（含 vendored `_profile_resolution.py`） |
| 生成物 | `internal/ops/assistant/runtime_sdk_reference.txt` | 由 `scripts/generate_runtime_sdk_reference.py` 生成，禁止手改 |
| 自动化 | `scripts/sync_sdk_profile.py`、`scripts/generate_runtime_sdk_reference.py`、`tests/contract/test_contract.py`、各 SDK `tests/` | 同步/校验与参考 runner |

### 11.2 变更门禁（必须全部通过）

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

若新增/变更能力、操作或 fixture：

1. 更新 `docs/specs/SDK_PARADIGM.md`、`contracts/sdk/*.json` 与 conformance fixture；
2. 更新 Python 参考实现与参考 runner，并补充测试；
3. 若改变 profile/凭据解析，运行 `python scripts/sync_sdk_profile.py` 同步两份副本；
4. 若改变 Runtime SDK 公开面，重新生成 `runtime_sdk_reference.txt`；
5. 破坏性变更提升基准主版本与协议版本，提供兼容别名/迁移说明。

### 11.3 基线完成标准（v1.0）

- Python App/Runtime SDK 通过上述全部门禁；每个已公开能力都有准入正反例与一致性 fixture；
- App 侧上下文管理操作完整（attach/open/list/get/events/close/rotate/resume/pending/business tools）；
- profile/凭据解析仅由 `contracts/sdk/profile_resolution.py` 定义，两份 vendored 副本逐字节一致；
- 取消/进度/并发工具语义明确并有测试；能力声明与真实行为一致；
- 新语言 SDK 只需实现 L0–L2 并按 `contracts/sdk/conformance/` 验收，无需阅读 Python 内部实现。
