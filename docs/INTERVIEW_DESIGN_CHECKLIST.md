# Levier 面试设计剖析清单

> 基于当前仓库 `0.1.0` 单机 MVP 实现整理。  
> 目标不是复述代码，而是用 50 个大问题检验候选人是否真正理解这套系统的**选型依据、链路不变量、失败语义、并发边界和演进代价**。  
> 第二部分只给问题，不给答案；每题标注考察维度，建议单题展开 3–5 分钟。

---

## 一、核心依赖、技术栈与亮点

| 层 | 技术 / 依赖 | 版本 / 形态 | 一句话具体使用分析 | 设计亮点 / 代价 |
|---|---|---|---|---|
| 控制面 | Go + `net/http` | Go 1.26.0 | 单二进制同时提供 App HTTP/WS 与 Runtime gRPC，不引入 Gin/Chi 等 Web 框架。 | 亮点：部署简单、依赖少；代价：路由、中间件、连接管理都要自己写。 |
| 持久化 | PostgreSQL | 16-alpine | 唯一持久化依赖，同时承担 `runs` 状态、`run_events` 事件日志、`run_tasks` 队列、`tool_invocations` 幂等账本。 | 亮点：一个事务边界内完成状态与任务一致性；代价：单库写放大、无 HA。 |
| 数据访问 | `pgx/v5` + `pgxpool` | 5.12.0 | 直接 SQL 实现 `FOR UPDATE SKIP LOCKED`、`ON CONFLICT`、事务内行锁和 CAS，没有 ORM 隐藏锁语义。 | 亮点：锁、索引、执行计划可控；代价：SQL 与 schema 手工维护。 |
| Runtime 传输 | gRPC 双向流 | 1.85.0 | 单条 `RuntimeChannel` 承载 Hello、心跳、TaskAssign、Ack、Event、ToolCall、Cancel、Reconcile 等 11 类 oneof 消息。 | 亮点：一条长连接、全双工；代价：单流队头阻塞与背压必须自己处理。 |
| 契约 | Protobuf + buf | proto3 / buf | `buf lint/build/breaking` 加 Go/Python 黄金样本冻结 v1，字段语义变更必须新开 v2。 | 亮点：跨语言契约稳定；代价：结构兼容不等于语义兼容。 |
| App 通道 | WebSocket（`x/net/websocket`） | v0.60.0 | App 用一条 WS 同时接收事件和 `local_tool_call`，短期 `ws_token` 鉴权，发送端有界队列。 | 亮点：全双工、低依赖；代价：慢消费者、重连、回放复杂度都在应用层。 |
| Runtime SDK | Python `asyncio` + `grpc.aio` | Python ≥3.12 / grpcio ≥1.75 | 单事件循环并发多个 Run，SDK 负责重连、心跳、Ack、事件 seq、取消与 checkpoint 传输。 | 亮点：Runtime 作者只写 `run(ctx)`；代价：Python 单循环和 GIL 限制 CPU 型 Runtime。 |
| LLM 接入 | 自研 OpenAI-compatible / Anthropic provider | Python 标准库 HTTP + SSE | 用 `http.client` 在辅助线程中实现流式请求与 SSE 解析，不依赖 OpenAI/Anthropic SDK。 | 亮点：依赖少、协议可控；代价：重试、流式解析、供应商兼容性都要自己维护。 |
| App SDK | Python 标准库 | 低层 ≥3.11、零第三方依赖 | 自实现 HTTP/WS 适配器，`@tool` 从函数签名生成 JSON Schema，工具 handler 同步执行。 | 亮点：接入成本低、无依赖；代价：同步 handler 会阻塞 WS 读循环。 |
| MCP | MCP Python SDK + JSON-RPC | mcp ≥2.3.0 | 独立 `mcp_runtime` 进程管理 stdio/SSE/streamable_http 会话，集中解析 `${secret:...}` 与 `allowed_tools`。 | 亮点：故障域和凭据边界隔离；代价：多一跳、会话内串行。 |
| Agent 循环 | 自研 Agent Core | 零依赖 | 语言无关的有界 ReAct 循环：串行工具、`max_steps`、step/tool 双超时、取消钩子、conformance fixtures。 | 亮点：可测试、可替换；代价：无并行工具、无自动重试。 |
| 标识 | ULID | `oklog/ulid` v2.1.2 | run/task/message/invocation 统一使用时间有序 ID，便于按时间排序、排查和索引。 | 亮点：可排序、可读；代价：非严格单调，依赖时钟质量。 |
| 观测 | `slog` + 自研 metrics registry | 标准库 | JSON 结构化日志、`request_id`/`trace_id`、敏感字段脱敏；`/metrics` 输出 Prometheus 文本。 | 亮点：零外部依赖；代价：没有 OTel/分布式追踪。 |
| 配置 / 密钥 | YAML + env + 0600 secret file | `yaml.v3` 3.0.1 | 配置分层加 `production` 占位符校验；secret 支持环境变量、只读 JSON、可写 managed JSON 与 `${secret:name}`。 | 亮点：本地体验好；代价：密钥轮换仍需重启。 |
| 部署 | Docker Compose | postgres / levier / mcp-runtime / react-runtime / echo-runtime / agent | 单机 6 服务加 smoke profile，是 MVP 的实际部署单元。 | 亮点：一键起栈；代价：没有多实例/HA。 |
| 测试 | Go test + Python unittest + shell e2e + fault matrix | — | 用真实进程执行 `kill -9`、控制面重启、App 断线、cancel、timeout，并配合契约黄金样本。 | 亮点：故障语义有证据；代价：未覆盖 PG 停机、长工具、多实例。 |
| 明确未引入 | Redis / Kafka / OTel / ORM / K8s | — | 用 PostgreSQL 事务加内存 Hub 换单机可解释性，代价是 HA、压测基线和分布式追踪缺口。 | 亮点：边界清晰；代价：规模化要补课。 |

**一句话总结：** 这套栈的核心不是“用了什么”，而是把 PostgreSQL 事务、gRPC 长流、WebSocket 回放和内存有界队列拼成一条**可恢复的 Run 链路**；同时明确把 HA、压测、分布式追踪和 exactly-once 推迟到 MVP 之后。

---

## 二、分模块设计剖析问题（50 题）

### A. 定位、边界与总体架构（Q1–Q5）

**代码/文档锚点：** `README.md`、`docs/DESIGN.md`、`docs/ARCHITECTURE.md`、`internal/`。

1. Levier 把自己定义为“run 之外的控制面”，而不是 Agent 框架。这个边界如何反向约束 API、数据模型和 Runtime 契约？如果让 Runtime 直接读写 PostgreSQL，或让 App 直连 Runtime，分别会破坏哪条不变量？  
   `【选型/需求】`

2. MVP 明确不做多实例/HA、sandbox、longterm 续跑、工具 exactly-once 和高并发压测。按真实生产化的先后顺序，你会先补哪两项？判断依据是故障半径、数据一致性，还是接入成本？  
   `【需求/演进】`

3. 控制面用 Go、执行面用 Python、App SDK 只依赖标准库、MCP 独立进程——这条多语言/多进程边界是按生态、团队能力还是故障域切的？跨语言契约靠什么机制防止漂移？  
   `【选型/架构】`

4. 代码分层是 `httpapi → register/runstore/connection/workflow`、`control → ...`，`runstore` 不依赖任何内部包，并由 `check_deps.sh` 强制。这个依赖图解决的具体耦合是什么？有没有为了分层而过度抽象、或该拆未拆的包？  
   `【架构】`

5. 从 `POST /runs` 到 App 收到 `run_completed`，完整链路经过哪些持久化点、网络跳和状态转换？哪一跳最可能成为端到端延迟或故障的瓶颈？如果画一张时序图，你会把哪个队列或锁标红？  
   `【架构/链路】`

---

### B. App → 控制面端到端（Q6–Q11）

**代码/文档锚点：** `sdk/python`、`internal/httpapi`、`internal/connection`、`docs/APP_ONBOARDING.md`。

6. App 用一条 WebSocket 同时承载事件接收和 local tool 调用，而不是 HTTP 回调、独立双向流或消息队列。这个选择把哪些故障模式集中到了一个连接上？多连接广播加 App 侧 `invocation_id` 幂等，是设计还是妥协？  
   `【选型/权衡】`

7. 创建 Run 时把 `RUN_DISPATCH` 和 `RUN_TIMEOUT` 放进同一个 PostgreSQL 事务，失败整体回滚。为什么连超时任务也要进创建事务？事务持锁时间与创建吞吐如何取舍？如果入队成功但 HTTP 响应丢失，客户端重试会发生什么？  
   `【架构/稳定性】`

8. 底层 App SDK 的 local tool handler 是同步函数，直接在 WebSocket 读循环里执行。一个 40 秒的工具会阻塞同一 App 的哪些消息？为什么没有线程池或异步执行？如果要做，幂等和调用顺序如何保持？  
   `【并发/稳定性】`

9. App 断线时 pending local tool 立即以 `APP_UNREACHABLE` 失败，Run 不暂停。为什么选择 fail-fast，而不是等待重连或把调用重新入队？这与 at-least-once、用户体验和成本控制之间如何权衡？  
   `【稳定性/权衡】`

10. WebSocket 发送端有 4096 条/4MB 的 `wsSink` 队列，replay 期间还有 1024 条/4MB 的缓冲。这两个有界队列分别防什么？为什么慢消费者被断开而不是降级或丢弃？断开后由谁负责恢复？  
    `【稳定性/背压】`

11. HTTP 层用 `Idempotency-Key` 加 request hash 保证同 key 不同 body 冲突；工具层用 `invocation_id` 去重；Run 层用 attempt 重跑。三层幂等各自覆盖什么、不覆盖什么？为什么不能只保留一层？  
    `【设计/一致性】`

---

### C. RuntimeChannel 与连接平面（Q12–Q17）

**代码/文档锚点：** `proto/middleware/runtime/v1/runtime.proto`、`internal/connection`、`execution/runtime_sdk/src/levier_runtime/channel`。

12. 一条 gRPC 双向流承载 Hello、心跳、TaskAssign、Ack、Event、ToolCall、Cancel、Reconcile。为什么不是多个 RPC 或消息队列？单流如何避免队头阻塞，哪些消息必须保序、哪些可以丢？  
    `【选型/架构】`

13. Daemon 出站队列默认 256、非 ephemeral 发送 100ms 超时、慢消费者 5 秒断开。这三个数字共同定义了什么背压策略？为什么控制消息和 ephemeral 事件要走不同发送路径？  
    `【稳定性/并发】`

14. Hello 必须首条、3 秒超时、`daemon_id` 唯一、心跳每 10 秒发送、30 秒未收到判离线；重连 Hello 携带 `running_runs` 与 `lease_epoch` 做对账。这个“重连即对账”如何避免双执行和孤儿 Run？哪些竞态仍然存在？  
    `【稳定性】`

15. `attempt` 与 `lease_epoch` 双 fencing：事件落库验 epoch，状态 CAS 验 attempt 加 epoch，旧 daemon 事件丢弃。为什么需要两个版本号而不是一个？它们分别防哪种脑裂？  
    `【设计/一致性】`

16. Daemon 被判定慢消费者后直接断连，并由 OnOffline 重排其所有 active Run。断连是“惩罚”还是“恢复手段”？会不会误杀只是短暂 GC 或网络抖动的健康 Runtime？  
    `【稳定性/权衡】`

17. Runtime SDK 把 `_control`（64）与 `_outbound`（256）分离，心跳、Ack、工具结果优先。这如何防止事件洪峰把心跳挤掉？如果 control 队列也满，Runtime 应该阻塞、丢弃还是断连？  
    `【并发/稳定性】`

---

### D. Run 生命周期、调度与状态机（Q18–Q23）

**代码/文档锚点：** `internal/control`、`internal/runstore`、`docs/DESIGN.md` 状态机与恢复章节。

18. Run 状态机是 `queued → assigned → running → terminal`，终态不可逆，状态迁移用 CAS。为什么 cancel/timeout 由控制面直接写 `source=mw` 终态事件，而不是等 Runtime 确认？控制面已判取消、Runtime 仍在跑时，系统如何收敛？  
    `【设计/一致性】`

19. 调度器按 `runtime_name`、`runtime_type`、labels 过滤，longterm 粘性，其余按 `running/max` 负载比最小选择。为什么不做全局最优或队列感知？异构 Runtime 容量下，这个贪心策略的盲点是什么？  
    `【选型/权衡】`

20. 派发前 `Reserve` 占坑，Ack 拒绝或超时后释放并换 daemon；Ack 默认等 5 秒、最多换 3 次，且 attempt/lease_epoch 递增。Reserve 与心跳 `running_count` 如何共同防止超卖？为什么 Ack 超时也要递增 epoch？如果 daemon 实际已接受但 Ack 丢失，会发生什么？  
    `【并发/稳定性】`

21. Daemon 断线把 assigned/running Run 重新排队，旧执行被新 epoch fencing；但 normal React Runtime 没有 checkpoint 续跑，重跑从头发起。at-least-once 的边界在哪里？有副作用的工具如何真正幂等？  
    `【语义/权衡】`

22. 启动恢复分成两个阶段：先给 queued Run 补 dispatch/timeout 任务，再在 grace period 后重排不在线 daemon 的 assigned/running Run。为什么需要两个阶段和 `recovery_delay`？如果控制面在恢复窗口内再次崩溃，会怎样？  
    `【稳定性】`

23. Cancel 路径先 CAS 到 cancelled，再发 Cancel、写 MW 事件、取消 tasks、失败 local tools、发布 completed。这些动作不是原子的，哪一步失败会造成最坏的不一致？如何补偿？  
    `【稳定性/一致性】`

---

### E. PostgreSQL、RunTaskQueue 与数据模型（Q24–Q30）

**代码/文档锚点：** `internal/db/migrations`、`internal/workflow`、`internal/runstore`。

24. 用 PostgreSQL 承担任务队列：`FOR UPDATE SKIP LOCKED` 认领、租约 token、`available_at` 延迟、reaper 回收。相比 Redis/Kafka，这个选择在什么负载和一致性要求下是正确解，什么时候会成为瓶颈？如果 PostgreSQL 出现复制延迟或连接池耗尽，队列语义会怎样退化？  
    `【选型】`

25. `run_tasks` 用部分唯一索引 `(run_id, task_type) WHERE status IN ('PENDING','LEASED')` 让 Enqueue 幂等，冲突时回查已有 active task。为什么幂等键不是 `task_id`？这个设计对“同一 Run 的 dispatch 重试”和“取消后重新入队”分别意味着什么？  
    `【设计】`

26. Claim 一次只取一条、worker 默认 200ms 轮询、租约 30 秒、心跳 10 秒、reaper 10 秒/100 条。吞吐上限由哪些因素共同决定？如果 handler 阻塞超过租约，Extend 失败取消 handler 后，这个取消如何传导到正在执行的工具和 Runtime？  
    `【并发/稳定性】`

27. 同一 Run 的事件写入通过对 `runs` 行加锁串行化，并更新 `last_event_attempt/last_event_seq` watermark。这保证了 seq 间隙检测，但把同一 Run 的所有事件写入变成串行。事件洪峰下这是否是最大热点？如何优化而不破坏顺序？  
    `【并发/优化】`

28. Nack 走指数退避，超过 `max_attempts` 进入 DEAD；DEAD 任务目前只有指标和可选回调，没有自动重放或管理 UI。运维如何发现“Run 卡死但没人知道”？死信应该自动重放、人工审批还是直接告警？  
    `【稳定性/运维】`

29. `runs/events/tasks/invocations` 全在一个 PostgreSQL，retention 按 terminal `updated_at` 批量删除并级联。大表删除、索引膨胀、VACUUM 如何影响在线调度？为什么默认关闭 retention，生产开启前需要哪些保护？  
    `【运维/优化】`

30. 项目文档把“高并发/压测指标”列为非目标，但代码里已经固化了 4 个 worker、64 个工具并发槽、256 的事件缓冲、4096 条/4MB 的 WS 队列等默认值。这些数字来自实测、容量估算还是经验值？如果让你设计一组可复现实验，分别压 `POST /runs`、事件持久化、工具并发和 WS fan-out，你会用什么指标定义单机拐点，又如何证明瓶颈在 PostgreSQL 而不是 Go 调度或 Python Runtime？  
    `【并发/实测/优化】`

---

### F. 工具网关：local / global / MCP（Q31–Q34）

**代码/文档锚点：** `internal/gateway`、`internal/connection/localtool.go`、`docs/DESIGN.md` 工具路径章节。

31. local/global/MCP 三条工具路径：local 经 Gateway 到 App WebSocket，global 经 HTTP/webhook executor，MCP 完全绕过 Gateway。为什么 MCP 不写 `tool_invocations`？这会给审计、计费、限流和排障留下什么盲区？  
    `【架构/权衡】`

32. Gateway 先去进程内结果缓存，再做 single-flight，最后用 PostgreSQL `tool_invocations` 抢占。三层去重分别解决并发重复、跨进程重复和崩溃恢复中的哪一种？两个控制面实例同时收到同一 `invocation_id` 时，谁会赢，输的一方看到什么？  
    `【并发/一致性】`

33. `tool_invocations` 用 `in_flight` 加 5 分钟 stale 窗口允许接管；接管时原执行可能仍在跑。工具会不会双执行？这个“至少一次”与 App 侧按 `invocation_id` 幂等如何配合？如果工具没有幂等能力，应该拒绝接管还是接受重复？  
    `【稳定性/语义】`

34. 每次 TaskAssign 都重新查库组装工具目录和 ACL，local 同名工具优先于 global，global 再用 `acl_json` 过滤。为什么不缓存或订阅工具变更？在工具多、派发频繁时，这条热路径查询与权限实时性如何权衡？  
    `【设计/优化】`

---

### G. 事件模型、回放与一致性（Q35–Q39）

**代码/文档锚点：** `internal/runstore/events.go`、`internal/runstore/mw_events.go`、`internal/connection/appconn.go`、`docs/DESIGN.md` 事件模型。

35. 事件主键是 `(run_id, attempt, seq)`，daemon seq 从 1 递增，MW seq 从 2^62 分配，且 MW 事件不推进 daemon watermark。为什么要留出两段 seq 空间？如果让 MW 事件也消耗 daemon seq，会破坏哪些回放和对账不变量？  
    `【设计】`

36. 事件允许 16 的乱序窗口，超过窗口只记录 gap 但仍然落库。为什么选择“记录 gap”而不是拒绝、等待或触发重同步？下游如何区分正常乱序、永久丢失和重复投递？  
    `【一致性】`

37. `MESSAGE_DELTA` 是 ephemeral，不落库、不消耗 seq。流式输出与可回放事件如何共存？如果客户端只依赖 WebSocket 实时流，断线后会丢失什么，产品上如何解释这种“不保证”？  
    `【设计/权衡】`

38. 事件缓冲默认 256：普通事件满则丢弃并计数，终态/ERROR 满则等待 500ms，仍满则断连 daemon 并 requeue。为什么普通事件可以丢、终态不能丢？这种分级策略在事件洪峰下会不会把“丢事件”放大成“丢 daemon”？  
    `【稳定性】`

39. WebSocket 补拉以 1000 条分页、cursor 去重，replay 期间实时事件进入 1024 条/4MB buffer。如果 Run 产生百万级事件，补拉延迟、内存和客户端追赶速度如何控制？为什么没有做服务端快照、压缩或从 checkpoint 恢复？  
    `【优化】`

---

### H. 观测性、运维与故障演练（Q40–Q43）

**代码/文档锚点：** `internal/observe`、`internal/status`、`internal/selfcheck`、`tests/e2e/fault_matrix.py`。

40. 项目自研 metrics registry 输出 Prometheus 文本，日志用 `slog` 加 `request_id/trace_id`，但没有 OTel/分布式追踪。跨 Go 控制面、Python Runtime、MCP runtime 的一次工具调用，如何仅凭现有 ID 和日志还原完整链路？`trace_id` 目前只是 Run 关联 ID，够吗？  
    `【观测性/选型】`

41. `/healthz` 只报进程存活，`/readyz` 只检查 PostgreSQL；当 daemon 全断、MCP runtime 挂掉或 App 全断时，readyz 仍可能 ready。这个就绪语义是否足够？哪些依赖应该纳入 readiness，哪些应该留在 `/status` 或告警里？  
    `【稳定性/运维】`

42. `levier selfcheck` 做逐跳只读检查，`--deep` 才创建临时 App/Run。为什么自检不暴露为公共 HTTP？逐跳诊断、端到端 smoke 和真实业务监控三者的边界如何划分？  
    `【运维/设计】`

43. 故障矩阵覆盖 Runtime `kill -9`、控制面重启、App 断线、cancel、timeout，但没有 PostgreSQL 整体停机、40 秒长工具、多 Runtime/多控制面、Compose 真实构建。下一个最该补的故障场景是什么？判断依据是发生概率、爆炸半径还是恢复代价？  
    `【稳定性/测试】`

---

### I. 安全、MCP Runtime、Runtime SDK、Agent Core 与演进（Q44–Q50）

**代码/文档锚点：** `internal/httpapi/auth.go`、`internal/register/secrets.go`、`execution/mcp_runtime`、`execution/runtime_sdk`、`execution/agent_core`、`docs/CONTRACT.md`。

44. 四类凭据：Admin token、App key（数据库存 hash、只返回一次）、daemon token（配置文件中预配置、内存中常量时间比较）、`ws_token`（10 分钟、绑定 `app_id`）。为什么 App key 用 hash 而 daemon token 用预配置明文比较？分别对应什么威胁模型和轮换策略？  
    `【安全/选型】`

45. MCP secret 用 `${secret:name}` 占位，由独立 `mcp_runtime` 解析，Runtime 只拿到带 `${secret:...}` 占位的 binding。凭据边界真的成立吗？哪些字段仍可能泄漏到 TaskAssign、事件、日志或数据库？如何证明没有？  
    `【安全/架构】`

46. `mcp_runtime` 每个 Run 打开 session，并用 per-session lock 串行执行工具调用。为什么 MCP 调用要串行？多 Agent/多工具并发时这是否成为瓶颈？在不破坏 MCP 会话状态的前提下，能否并发？  
    `【并发/设计】`

47. Runtime SDK 把重连、心跳、Ack、seq、取消都收进 SDK，runtime 作者只写 `run(ctx)`。这种“薄 Runtime”如何限制复杂 Agent 的表达能力？checkpoint/longterm 设计为何没有真正闭环，缺的是传输、存储还是恢复语义？  
    `【设计/权衡】`

48. Agent Core 串行执行 tool calls、不重试；ReactAgent 默认 `max_steps=32`，并有 step/tool 双超时。为什么不做并行工具调用或自动重试？对延迟、模型行为和故障语义各有什么影响？  
    `【设计/权衡】`

49. 契约用 `buf breaking` 加 Go/Python 黄金样本冻结 v1，新增字段容易，改变 `attempt/lease_epoch` 语义被禁止。契约测试能发现“结构漂移”，但能发现“语义漂移”吗？你会补什么测试？  
    `【契约/质量】`

50. 单机 MVP 的部署单元是 Docker Compose，文档明确不做 HA。如果明天要上 K8s/多实例，现有哪些设计会先碎：内存态 DaemonHub、Reserve、WebSocket 订阅、worker 竞争、事件缓冲，还是 PostgreSQL 行锁？请按修复成本排序。  
    `【演进/架构】`

---

## 三、最终验收：50 题逐题过筛记录

### 1. 验收标准

每题都按以下五条过筛，缺一即替换：

1. **有真实锚点**：对应一个具体机制、不变量或失败语义，能在代码/文档/故障矩阵中找到证据，而不是泛泛而谈。
2. **不是函数流水**：不问“某个函数之后发生了什么”，而问选型依据、链路不变量、失败路径、并发边界和代价。
3. **至少覆盖两个维度**：选型/需求、架构/链路、模块设计、稳定性、并发实测、权衡取舍、优化方向。
4. **能展开 3–5 分钟**：候选人可以画图、给数字、做取舍；不是背字段或背配置。
5. **亮缺结合**：既触及项目亮点（PG 队列、fencing、回放、MCP 隔离、selfcheck），也触及已知缺口（HA、压测、OTel、exactly-once）。

### 2. 分模块验收结果

| 模块 | 题号 | 数量 | 主要覆盖维度 | 验收结论 |
|---|---|---:|---|---|
| A. 定位、边界与总体架构 | Q1–Q5 | 5 | 选型/需求、架构/链路、演进 | 通过 |
| B. App → 控制面端到端 | Q6–Q11 | 6 | 架构、稳定性、并发、幂等 | 通过 |
| C. RuntimeChannel 与连接平面 | Q12–Q17 | 6 | 选型、背压、fencing、恢复 | 通过 |
| D. Run 生命周期、调度与状态机 | Q18–Q23 | 6 | 状态机、调度、租约、恢复 | 通过 |
| E. PostgreSQL、RunTaskQueue 与数据模型 | Q24–Q30 | 7 | 选型、队列、并发实测、优化 | 通过 |
| F. 工具网关 | Q31–Q34 | 4 | 路径、幂等、接管、热路径 | 通过 |
| G. 事件模型、回放与一致性 | Q35–Q39 | 5 | 一致性、背压、回放、优化 | 通过 |
| H. 观测性、运维与故障演练 | Q40–Q43 | 4 | 观测、就绪、自检、故障覆盖 | 通过 |
| I. 安全、MCP、SDK、契约与演进 | Q44–Q50 | 7 | 安全、隔离、运行时设计、演进 | 通过 |
| **合计** | **Q1–Q50** | **50** | 七个维度全覆盖 | **通过** |

### 3. 被淘汰或改写的题型

- **函数流水题**：“某个函数之后发生了什么” → 改为 Q23 取消路径的非原子性、Q27 事件写入的行锁热点。
- **配置记忆题**：“`ws_token` 默认 TTL 是多少” → 改为 Q44 四类凭据的威胁模型与轮换策略。
- **泛泛选型题**：“为什么用 Go” → 改为 Q3 多语言/多进程边界与契约漂移。
- **流程复述题**：“Ack 超时怎么处理” → 合并进 Q20 的 Reserve、Ack、epoch 联合追问。
- **指标罗列题**：“列出所有 metrics” → 改为 Q40 跨进程排障与 Q43 故障覆盖判断。
- **MCP 知识题**：“MCP 支持哪些 transport” → 改为 Q45 凭据边界与 Q46 会话串行瓶颈。

### 4. 保留的亮点锚点

1. PostgreSQL 单库同时承担队列、状态机、事件日志与幂等账本。
2. `attempt` / `lease_epoch` 双 fencing 加重连对账。
3. 有界出站队列、慢消费者断开、WebSocket replay 与 cursor 去重。
4. HTTP 幂等键、工具 `invocation_id`、Run attempt 三层幂等。
5. MCP 独立进程、secret 占位解析、per-session 串行。
6. 逐跳 selfcheck、fault matrix、契约黄金样本与依赖方向检查。
7. 明确的非目标：HA、sandbox、longterm、exactly-once、压测、OTel。

### 5. 面试使用建议

- **45–60 分钟建议选 12–15 题**：Q1/Q5 热身 → Q6/Q7/Q8/Q10 走通 App 到控制面 → Q12/Q14/Q15/Q20 深挖连接与状态机 → Q24/Q26/Q30 看数据与并发 → Q31/Q32/Q38 看工具与事件 → Q41/Q43/Q50 看运维与演进。
- **高级候选人重点**：Q2、Q20、Q21、Q24、Q29、Q30、Q32、Q43、Q50。
- **评分观察点**：能否先给不变量，再给实现；能否主动说“这里没有实测/这里会双执行/这里没有 HA”；能否把优化建议与当前故障语义对齐，而不是只堆中间件。
- **不要按顺序念完 50 题**：每题允许 3–5 分钟，追问“证据在哪、失败会怎样、代价是什么”，比追求题量更重要。
