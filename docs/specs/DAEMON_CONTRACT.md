<!-- Levier — RuntimeChannel / daemon protocol contract (v1). -->

# Daemon / RuntimeChannel 接入契约（v1）

面向任何接入 Levier 的执行侧 daemon（内置 React Runtime 或自定义 Runtime）。
线格式的唯一事实来源是 `proto/middleware/runtime/v1/runtime.proto`；SDK 语言规范见
[`SDK_PARADIGM.md`](SDK_PARADIGM.md)，契约冻结规则见 [`CONTRACT.md`](CONTRACT.md)。

## 1. 传输与身份

```text
gRPC  RuntimeService.Channel（单个双向流，所有控制/数据消息封装在 Envelope）
认证  Hello.daemon_id + Hello.auth_token（控制面按配置的 daemon_tokens 校验）
```

- 连接后首条消息**必须**是 `Hello`；`daemon_id` 预分配，不支持 daemon 自助注册。
- `runtime_name` 是调度路由名；`max_concurrent_runs>=1`；`labels` 参与 placement；
  `capabilities` 映射能力名→`"true"`（词表与语义见 `SDK_PARADIGM.md` §9，能力只能来自运行代码）。
- `runtime_type` 是兼容枚举（`NORMAL/SANDBOX/LONGTERM`），调度以 `capabilities` 为准；
  `version` 为 SDK/harness 版本；重连时 `running_runs[{run_id,lease_epoch}]` 必须上报当前仍在执行的 Run。

## 2. 生命周期

```text
daemon                                  control plane
  | ---- Hello -----------------------> |
  | <--- TaskAssign ------------------- |  (按 runtime_name/capabilities/labels/容量选择)
  | ---- TaskAck(accepted) -----------> |  相关 correlation_id = TaskAssign.msg_id
  | ---- RUN_STATUS running ----------> |
  | ---- 0..N 事件/工具调用 ----------> |
  | ---- RUN_STATUS terminal ---------> |  completed/failed/cancelled/waiting
  | <--- Cancel (user/timeout/reconcile)|  尽快停止、释放资源
  | <--- Reconcile{cancel_run_ids} ---- |  重连后对账，必须取消这些 Run
  | ---- Heartbeat (每 10s) ----------> |  running_count/cpu_load/mem_mb
```

`TaskAssign` 校验失败、超过 `max_concurrent_runs`、重复 run 的不同 `lease_epoch`、或 daemon 正在
draining 时必须 `TaskAck{accepted=false,reason}`；同 run 同 epoch 的重复分配可以 ack accepted 且不重复执行。
`Cancel.reason ∈ user|timeout|reconcile|daemon_lost`，无需 ack；`Reconcile` 中的 Run 必须取消，
之后不得再发非终态事件。

## 3. Envelope 与 TaskAssign

`Envelope`：`msg_id`(ULID)、`correlation_id`（响应对应的请求 `msg_id`）、`run_id`、`attempt`、
`lease_epoch`、`ts_ms`、`payload`（oneof：`hello/heartbeat/task_assign/task_ack/event/tool_call_request/
tool_call_result/cancel/reconcile/checkpoint/error`）。

`TaskAssign` 字段：

| 字段 | 说明 |
|---|---|
| `run_id` / `app_id` | 必填且非空；必须与 `Envelope.run_id` 一致 |
| `params` | `Struct`，Runtime 私有参数 |
| `input` | `ChatMessage[]`（role/content/name，role ∈ system/user/assistant/tool） |
| `model` | `ModelProfile{provider,model,api_key,base_url,params}`；无模型时为空 |
| `tools` | `ToolManifest{name,description,input_schema_json,scope,approval}`；App/global 工具（Runtime-local/MCP 由 Runtime 自行合并） |
| `mcp_bindings` | `McpBinding{server_name,transport,command,args,env,url,headers,allowed_tools,namespace}` |
| `timeouts` | `TimeoutProfile{run_timeout_ms,tool_timeout_ms}` |
| `session_id` | 可选；会话能力 Run 的会话标识 |
| `resume_from` | 可选 `Checkpoint{session_id,event_seq_watermark,state}`（resume/retry 下发） |
| `trace_context` | W3C traceparent 字符串 |
| `resume_value_json` | 可选外部恢复值（opaque JSON bytes；可为 JSON null） |

`Envelope.attempt >=1`、`lease_epoch >=1` 由控制面分配；daemon 所有事件/工具请求/检查点必须回填
当前 `run_id/attempt/lease_epoch`。旧 attempt/epoch 的输入会被控制面 fencing。

## 4. 事件契约

`Event{seq,type,ephemeral,source,data,name,schema_version}`：

- `seq`：每个 `(run_id, attempt)` 从 1 递增，仅非 ephemeral 事件计数；禁止跳号回退；
  ephemeral 事件（`MESSAGE_DELTA`）固定 `seq=0`；`source="daemon"`。
- 固定事件类型（proto `EventType`）：`RUN_STATUS`、`MESSAGE_DELTA`、`MESSAGE_COMPLETED`、
  `TOOL_CALL_BEGIN`、`TOOL_CALL_END`、`USAGE`、`ERROR`、`CHECKPOINT_SAVED`、`CUSTOM`。
- `CUSTOM` 必须带非空 `name` 与 `schema_version`；固定事件不得携带自定义 name/schema_version。
- `RUN_STATUS.data.status ∈ running|waiting|completed|failed|cancelled|timeout`；SDK 必须在结束时
  发送恰好一个 terminal `RUN_STATUS`；terminal 后禁止持久事件。
- 事件字段/顺序要求见 [`SDK_PARADIGM.md`](SDK_PARADIGM.md) §7.6（包含工具事件单发射者、
  `MESSAGE_DELTA` 合并、`CHECKPOINT_SAVED` 字段、`ERROR` 规范化等）。

### waiting / checkpoint

- daemon 返回/发送 `waiting` 之前必须先发 `Checkpoint`（写入 checkpoint 域）；控制面收到
  `waiting` 后释放 daemon 容量并暂停 Run 超时，之后通过 resume API 重新入队并下发 `resume_from`/
  `resume_value_json`。
- 无 checkpoint 发送 waiting → 控制面/manager 拒绝为 `WAITING_WITHOUT_CHECKPOINT`；未声明
  `waiting` 能力 → `WAITING_NOT_SUPPORTED`（SDK 准入）。

## 5. 工具调用

daemon 主动发起：

```text
Envelope.payload = ToolCallRequest
  invocation_id    幂等键（daemon 生成，跨重试保持/可推理）
  tool_name
  arguments_json   JSON object 字符串
  timeout_ms       工具超时（>0）
```

控制面返回 `ToolCallResult`：

```text
invocation_id
ok
result_json        成功时的 JSON 字符串（空串表示无结果）
error{code,message,retryable}  失败（可为空）
```

- 控制面 `correlation_id` 回填请求 `msg_id`；超时/App 不可达返回 `TOOL_TIMEOUT` / `APP_UNREACHABLE`。
- local（App）与 global 工具经过 Gateway 记录；MCP/Runtime-local 工具不经过该路径（由 Runtime 直接执行）。
- Runtime SDK 负责工具 CALL_BEGIN/END 事件、超时与错误映射（见 `SDK_PARADIGM.md` §7.4）。

## 6. Checkpoint / Cancel / Reconcile / Heartbeat

- `Checkpoint{session_id,event_seq_watermark,state}`：`state` ≤1MiB，控制面只存储不解释；
  session 非空写入 session 域，否则写入 run 域。
- `Cancel`：取消对应 Run；daemon 应尽快停止并只发终态 `cancelled`（或按控制面要求终态）；
  已取消的 Run 不得再发持久事件。
- `Reconcile`：控制面在重连对账后下发 `cancel_run_ids`，daemon 必须取消这些仍在执行的 Run。
- `Heartbeat`：每 10s 上报 `running_count`、可选 `cpu_load/mem_mb`；长时间无心跳视为不健康/离线。
- `ErrorReport`：协议/Runtime 级错误，包含 `code/message`。

## 7. 容量与 placement

- `max_concurrent_runs` 是上限，超过时控制面不再分配（或 daemon 可拒绝 `capacity`）。
- Run 所需能力必须被 Runtime 声明；`runtime_name`/`labels` 必须匹配；`session` Run 优先绑定
  持有该会话内容的 daemon（`last_daemon_id`）；`sandbox` trait 由沙箱部署/配置推导。
- 多副本控制面下，daemon 连接归属由 presence/connection 层跟踪，控制面通过内部角色路由派发。

## 8. 错误与重试

```text
TaskAck 拒绝/超时        → 排除 daemon 换一个或 RUN_RETRY 退避重试
事件 epoch 过期/旧尝试   → 丢弃（fencing）
工具调用失败             → ToolCallResult.error{code,message,retryable}
流断开                   → 控制面按 daemon 离线处理（重排队/失败策略）
非法 Hello/认证失败      → 关闭连接，不进入就绪
```

常见错误码见 [`SDK_PARADIGM.md`](SDK_PARADIGM.md) §4.3；具体错误码以
`internal/platform/errs/errors.go` 与 proto 定义为准。

## 9. 参考实现与自检

- 参考实现：`execution/runtime_sdk`、`internal/testing/testutil/fakedaemon`。
- 契约 golden：`tests/contract/envelopes.json`、`tests/contract/test_contract.py`、
  `proto/middleware/runtime/v1/runtime.proto`。
- 自检命令：`levier daemon check --grpc 127.0.0.1:3522 --server http://127.0.0.1:3520`
  （输出 PASS/FAIL；`--json` 可机读）。
- 常见错误：Hello 后不 ack、seq 从 0/回退、旧 lease_epoch 发事件、terminal 后继续发事件、
  Cancel 后继续发事件、重连不上报 running_runs、runtime_name/capabilities 不匹配。
