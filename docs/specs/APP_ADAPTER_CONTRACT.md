<!-- Levier — App Bridge / adapter contract (v1/v2). -->

# App Bridge / 适配器契约

| 项目 | 内容 |
|---|---|
| 状态 | 现行契约（与 `SDK_PARADIGM.md` §6、`contracts/app-ws.schema.json` 同步） |
| 版本 | HTTP API `/api/v1`；App WebSocket protocol 1（服务端兼容）/ 2（additive，当前参考 SDK 使用 2） |
| 参考实现 | Python：`sdk/python/src/levier_app`（低层）、`sdk/levier/src/levier`（门面） |
| 线格式 | `docs/api/openapi.yaml`、`contracts/app-ws.schema.json`、`sdk/python/tests/fixtures/*` |

本文件描述 App Bridge 与适配器边界；**语言绑定的公共 API、包布局与完整语义**以
[`SDK_PARADIGM.md`](SDK_PARADIGM.md) §6 为准，本文件不重复定义另一套语义。

## 1. 边界

App 业务/项目负责：

```text
业务状态与持久化
定义工具名称、描述、JSON Schema、超时与 handler 实现
自己的 HTTP/UI/进程入口与配置
```

App SDK/适配器负责：

```text
按 CONFIG.md / SDK_PARADIGM.md §10 读取 profile、凭据、server、MCP 引用
HTTP 认证与错误归一
检查 App 状态为 active；注册工具 manifest；获取短期 ws_token
建立/重连 WebSocket；hello/hello_ack/ping/pong；订阅与游标恢复
本轮 local_tool_call 校验、并发 worker、handler 执行、参数解析与 JSON 结果序列化
进度与协作/异步取消；将 handler 异常映射为结构化错误结果
优雅停止与资源回收
```

业务 handler 不得直接处理 `Authorization`、`ws_token`、`msg_id/invocation_id/correlation_id`、
重连、心跳或 socket 帧。

## 2. 工具 manifest

每个工具注册/hello 声明的形状：

```json
{
  "name": "counter_add",
  "description": "Add an integer to the counter.",
  "schema": {
    "type": "object",
    "properties": {"delta": {"type": "integer"}},
    "required": ["delta"],
    "additionalProperties": false
  },
  "timeout_ms": 10000
}
```

约束：`name` 在 App 内唯一且非空；`schema` 必须是 JSON Schema 对象（名字/描述可由 SDK 类型推断
作为 L3 便利，但发送到线上前必须是该对象）；`timeout_ms` 正整数；注册工具列表应与进程当前
实际可执行工具一致（hello v2 可携带完整 `tools` 列表作为该连接权威目录）。

## 3. 握手与能力协商

客户端连接后立即发送 `hello`（protocol=2；v1 客户端仍可只发 protocol=1）：

```json
{
  "type": "hello",
  "protocol": 2,
  "protocol_version": 2,
  "client": "levier-app-<lang>",
  "version": "<sdk-version>",
  "capabilities": [
    "tool_call_v2",
    "tool_progress",
    "tool_cancel",
    "idempotent_result",
    "resume_cursor"
  ],
  "tools": [ /* 可选工具 manifest 列表 */ ],
  "resume_cursor": { "run_id": "...", "last_attempt": 1, "last_seq": 7 },
  "runner_id": "...",
  "spec_name": "..."
}
```

服务端在 v2 下返回 `hello_ack`：

```json
{
  "type": "hello_ack",
  "protocol": 2,
  "connection_id": "...",
  "app_id": "...",
  "capabilities": ["..."],
  "heartbeat_interval_ms": 20000,
  "server_version": "..."
}
```

规则：

- `capabilities` 只声明实际实现的特性，逐项与 [`SDK_PARADIGM.md`](SDK_PARADIGM.md) §9.2 对应
  （`tool_call_v2/tool_progress/tool_cancel/idempotent_result/resume_cursor`）；未实现特性不得声明。
- v1 客户端忽略未知字段/未知事件；v2 客户端在收到 `hello_ack` 后可以把待订阅 Run 以
  `subscribe{run_id,last_attempt,last_seq}` 重发。
- 连接失败/认证失败/App 非 active/HTTP 4xx 不允许进入半连接状态；鉴权类错误（400/401/403/404/409）
  直接失败退出，不重试；暂时性错误按指数退避重连（默认 0.5s..30s）。
- 事件可观察到 `(run_id, attempt, seq)` 时更新 `resume_cursor`；`run_completed` 对应 run 清空 cursor。

## 4. 本地工具调用

服务端发送：

```json
{
  "type": "local_tool_call",
  "msg_id": "01...",
  "invocation_id": "01...",
  "run_id": "01...",
  "tool_name": "counter_add",
  "arguments_json": "{\"delta\": 2}",
  "timeout_ms": 10000,
  "deadline_ms": 1790000000000,
  "idempotent": true
}
```

（`run_id/deadline_ms/idempotent` 是 v2 增量；v1 客户端可忽略。服务端只会把一次 invocation
投递给一个执行连接，不向同 App 所有连接广播。）

适配器必须：

```text
校验 msg_id 与 invocation_id 非空；arguments_json 解析后必须是 JSON object
未知工具 → TOOL_NOT_FOUND；参数非法/handler 异常 → 结构化错误（TOOL_EXEC_ERROR 等）
handler 主动抛 ToolExecutionError/ToolCancelledError 时保留 code/message/retryable
correlation_id == 收到的 msg_id；invocation_id 原样返回；v2 成功/失败结果带 idempotent: true
同活跃 invocation_id 的重复 local_tool_call 必须忽略/拒绝，不覆盖在途调用
```

成功结果：

```json
{
  "type": "local_tool_result",
  "correlation_id": "<msg_id>",
  "invocation_id": "<invocation_id>",
  "run_id": "<run_id>",
  "ok": true,
  "result_json": "{\"value\": 2}",
  "idempotent": true
}
```

失败结果：

```json
{
  "type": "local_tool_result",
  "correlation_id": "<msg_id>",
  "invocation_id": "<invocation_id>",
  "run_id": "<run_id>",
  "ok": false,
  "idempotent": true,
  "error": { "code": "TOOL_EXEC_ERROR", "message": "...", "retryable": false }
}
```

### 进度

handler 运行期间可发送（advisory）：

```json
{
  "type": "local_tool_progress",
  "correlation_id": "<msg_id>",
  "invocation_id": "<invocation_id>",
  "run_id": "<run_id>",
  "progress_json": "{\"percent\": 50}"
}
```

服务端 schema 中 `correlation_id` 可选，SDK 应发送；`progress_json` 为 JSON 文本。发送应与结果
共用连接级发送锁串行化，且跨线程/异步任务可定位当前调用。

### 取消

服务端取消一个 Run 的本地工具时发送：

```json
{"type": "cancel", "invocation_id": "<invocation_id>", "reason": "run cancelled"}
```

适配器取消语义（强制，见 [`SDK_PARADIGM.md`](SDK_PARADIGM.md) §6.3/§6.5）：

- local_tool_call 在 worker 执行，读循环保持响应 `cancel/ping/后续调用`；支持并发调用。
- 收到 cancel 设置调用取消标志；异步 handler 的任务 future 被取消；同步 handler 协作式检查
  （当前调用上下文 `cancelled`/`wait(timeout)` 或 `ToolCancelledError`）。
- 取消后返回（含正常返回但标志已置位）统一映射 `error.code="TOOL_CANCELLED"`；`asyncio.CancelledError`
  等等价取消异常同样映射。未检查标志的同步代码无法被安全强杀。
- 断线/重连/停止时取消所有在途调用；有在途调用时 `idle_timeout` 不应提前退出；`max_calls`
  应等待在途结果发送完成再退出。

## 5. 服务端消息与游标

客户端必须处理：`hello_ack`、`event`、`local_tool_call`、`cancel`、`run_completed`、`pong`、
`caught_up`、`error`、`ping`；未知消息类型或未知可选字段必须忽略。收到 `ping` 回
`{"type":"pong"}`；读超时按 `ping_interval` 发 `{"type":"ping"}`。

## 6. 兼容与契约测试

- App WS schema 见 `contracts/app-ws.schema.json`（v1 + v2 additive）；HTTP 路由/请求校验见
  `docs/api/openapi.yaml`；契约测试在 `tests/contract/test_contract.py` 与 `sdk/python/tests/`。
- 兼容变化（允许）：新增可选字段、新事件/能力标记、新增错误码；禁止改变 `correlation_id` 规则、
  `arguments_json/result_json` 字符串语义或删除已有字段；破坏性变更必须新协议版本。
- 通用语言适配器的公共面/布局/上下文管理以 `SDK_PARADIGM.md` §6 与 `contracts/sdk/conformance/` 为准。
