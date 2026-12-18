<!-- Levier — configuration contract (current). -->

# 配置契约（CONFIG）

| 项目 | 内容 |
|---|---|
| 状态 | 现行配置规范（Levier 1.0.x） |
| 相关 | [`SDK_PARADIGM.md`](SDK_PARADIGM.md) §7.9/§10、`levier.example.yaml`、`runner.example.yaml`、`contracts/sdk/profile.md`、[`../reference/CLI_REFERENCE.md`](../reference/CLI_REFERENCE.md) |

## 1. 原则与优先级

```text
命令行 flag > 环境变量 > 配置文件 > 内置默认值
秘密不进入日志、错误文本、release 产物或 App 运行时
启动时校验；非法配置立即失败（ConfigError / 非零退出），不静默降级
生产环境（environment=production）不接受示例默认 token/密钥
```

配置文件分布：

| 使用方 | 文件 | 说明 |
|---|---|---|
| 控制面 / Console 代理 / CLI serve | `levier.yaml`（示例 `levier.example.yaml`，CLI 可用 `--config`/`LEVIER_CONFIG`） | HTTP/gRPC/DB/队列/Redis 无/角色/Sandbox/工作区/Runner/MCP/Retention 等 |
| 主机 Runner | `runner.yaml`（示例 `runner.example.yaml`，`levier runner --config`） | runner_id/server/token/specs/roots/sandbox |
| Runtime SDK 进程 | `runtime.yaml`（可缺省，profile/env 推导；`Runtime.from_config`/`LEVIER_RUNTIME_CONFIG`） | 连接地址/token/runtime 身份/容量/labels/session store/health/sandbox |
| App / CLI / SDK 用户配置 | 用户 profile `config.yaml`、项目 `.levier.json`、App 凭据 JSON | server/credentials/runtime/runtime_name/mcp 等；优先级见 §6 与 SDK 规范 §10 |
| 部署 | `docker-compose.yml` + `.env`（示例 `.env.example`） | 容器参数与环境变量注入；不是代码内默认配置文件 |

## 2. 控制面配置（`levier.example.yaml`）

入口：`levier serve --config levier.yaml`（或 `LEVIER_CONFIG`，默认按 CLI 规则查找）。
字段按 `internal/platform/config` 结构校验；未知字段/非法类型/非法值应在启动报错。

### 2.1 顶层与网络/身份

| YAML | 默认 | 说明 / 环境变量 |
|---|---|---|
| `config_version` | `1` | 配置版本，必须为 1 |
| `environment` | `development` | `development/production`；不可变？按配置校验；env `LEVIER_ENVIRONMENT`（兼容 `LEVIER_ENV`） |
| `http.addr` | `:3520` | App/Admin HTTP 监听；`LEVIER_HTTP_ADDR` |
| `http.read_timeout` / `write_timeout` / `shutdown_timeout` | `15s` / `30s` / `10s` | 超时；env `LEVIER_HTTP_*_TIMEOUT` |
| `http.admin_token` / `admin_token_file` | 空（生产必填） | Admin bootstrap/Admin API 凭据；`LEVIER_HTTP_ADMIN_TOKEN/_FILE` |
| `http.bearer_token` / `bearer_token_file` | 空 | 兼容旧 Bearer；`LEVIER_HTTP_BEARER_TOKEN/_FILE` |
| `http.allow_legacy_bearer` | `false` | 兼容开关；生产应保持 false；`LEVIER_HTTP_ALLOW_LEGACY_BEARER` |
| `http.console_token` | 空 | Console 可信操作者凭据（与 `levier console`/`LEVIER_CONSOLE_TOKEN`/`LEVIER_HTTP_CONSOLE_TOKEN` 共享） |
| `http.ws_token_ttl` | `10m` | App WS 短期 token TTL；`LEVIER_HTTP_WS_TOKEN_TTL` |
| `http.ws_token_secret` | 空 | 多副本共享签名密钥；空时进程内 token 仅单副本安全；`LEVIER_HTTP_WS_TOKEN_SECRET` |
| `http.public_ws_url` | 空 | 经代理/LB 时对 App 暴露的 wss URL；`LEVIER_HTTP_PUBLIC_WS_URL` |
| `gateway.instance_id` | hostname-pid | 本进程唯一 ID（presence/role routing）；`LEVIER_GATEWAY_INSTANCE_ID` |
| `gateway.roles` | `["all"]` | `all/control/api/runtime-gateway/app-gateway`；env `LEVIER_GATEWAY_ROLES`（逗号分隔） |
| `gateway.heartbeat_interval` | `10s` | presence 心跳；`LEVIER_GATEWAY_HEARTBEAT_INTERVAL` |
| `gateway.lease_ttl` | `30s` | presence 租约，必须大于心跳；`LEVIER_GATEWAY_LEASE_TTL` |
| `grpc.addr` | `:3522` | Runtime Gateway gRPC 监听；`LEVIER_GRPC_ADDR` |
| `grpc.internal_addr` | 空 | 角色间内部 gRPC 监听（多副本拆分时配置）；`LEVIER_GRPC_INTERNAL_ADDR` |
| `grpc.internal_token` / `internal_token_file` | 空 | 内部 gRPC 鉴权；`LEVIER_GRPC_INTERNAL_TOKEN/_FILE` |
| `grpc.max_recv_msg_bytes` / `max_send_msg_bytes` | `16777216` | gRPC 消息上限；`LEVIER_GRPC_MAX_*_MSG_BYTES` |
| `grpc.shutdown_timeout` | `10s` | 优雅停机；`LEVIER_GRPC_SHUTDOWN_TIMEOUT` |
| `grpc.daemon_tokens` | 空 | `daemon_id -> token` 映射；本地开发见示例（`"*"` 允许本地自定义 runtime 注册，生产移除） |
| `grpc.daemon_tokens_file` | 空 | JSON secret 文件；`LEVIER_GRPC_DAEMON_TOKENS_FILE` |
| `database.url` / `url_file` | 空（运行必填） | PostgreSQL URL 或 secret 文件；`LEVIER_DATABASE_URL/_FILE` |
| `database.max_conns` / `min_conns` | `20` / `2` | 连接池；`LEVIER_DATABASE_MAX_CONNS/MIN_CONNS` |
| `database.connect_timeout` / `health_timeout` | `5s` / `2s` | DB 连接/健康检查超时；env 对应 |
| `log.level` / `log.format` | `info` / `json` | 日志级别/格式；`LEVIER_LOG_LEVEL`、`LEVIER_LOG_FORMAT` |

### 2.2 调度/工作流/配额/保留/模型

| YAML | 默认 | 说明 |
|---|---|---|
| `workflow.workers` | `4` | RunTaskQueue worker 数（`LEVIER_WORKFLOW_WORKERS`） |
| `workflow.lease_ttl` | `30s` | 任务租约；`LEVIER_WORKFLOW_LEASE_TTL` |
| `workflow.poll_interval` | `200ms` | 队列轮询；`LEVIER_WORKFLOW_POLL_INTERVAL` |
| `workflow.max_attempts` | `5` | 任务最大尝试；`LEVIER_WORKFLOW_MAX_ATTEMPTS` |
| `workflow.reap_interval` / `reap_limit` | `10s` / `100` | 过期租约回收；env 对应 |
| `workflow.recovery_delay` | `10s` | daemon 离线/启动恢复宽限；`LEVIER_WORKFLOW_RECOVERY_DELAY` |
| `workflow.event_buffer` | `256` | 每 shard 事件处理缓冲；`LEVIER_WORKFLOW_EVENT_BUFFER` |
| `workflow.event_shards` | `1` | 事件处理分片数（按 run 保持顺序）；`LEVIER_WORKFLOW_EVENT_SHARDS` |
| `workflow.waiting_timeout` | `0` | paused/waiting Run 最长等待；0 禁用；`LEVIER_WORKFLOW_WAITING_TIMEOUT` |
| `quota.max_concurrent_runs` | `0` | 每 App 并发 Run 上限（0 禁用）；`LEVIER_QUOTA_MAX_CONCURRENT_RUNS` |
| `quota.runs_per_minute` | `0` | 每 App 每分钟提交上限；`LEVIER_QUOTA_RUNS_PER_MINUTE` |
| `retention.enabled` | `false` | 离线数据清理开关（`levier maintenance prune` 显式执行）；`LEVIER_RETENTION_ENABLED` |
| `retention.run_days` / `session_days` / `batch_size` / `interval` | `30` / `7` / `1000` / 默认 | 清理保留策略；`LEVIER_RETENTION_*` |
| `log.*` | 见 2.1 | 结构化日志 |

> 模型 Provider 不在此 YAML 中硬编码；通过 `levier model connect`/Admin API/Console 写入 provider 目录
> 与托管 secret，并由 Run 解析为 `ModelProfile` 下发 Runtime。生产密钥优先文件或 managed secrets。

### 2.3 MCP / Runner / Workspace / Runtime / Sandbox

| YAML | 默认 | 说明 |
|---|---|---|
| `mcp.runtime_addr` | 空（禁用检查） | 共享 MCP Runtime 地址（如 `tcp://127.0.0.1:3523`/`unix:...`）；`LEVIER_MCP_RUNTIME_ADDR`（兼容 `LEVIER_MCP_SOCKET`） |
| `mcp.timeout` | `5s` | MCP 联通检查超时；`LEVIER_MCP_TIMEOUT` |
| `runner.token` / `token_file` | 空 | Runner 注册/心跳凭据；`LEVIER_RUNNER_TOKEN/_FILE` |
| `runner.lease_ttl` | `30s` | Runner 在线租约；`LEVIER_RUNNER_LEASE_TTL` |
| `workspace.root` | `"data"` | 工作区与 revisions 根目录（共享持久卷）；`LEVIER_WORKSPACE_ROOT` |
| `workspace.max_file_bytes` / `max_total_bytes` / `max_files` / `max_depth` | `524288` / `16777216` / `2000` / `16` | 工作区文件限制；`LEVIER_WORKSPACE_*` |
| `runtime.enabled` | `false` | 控制面管理常驻 Runtime 容器开关；`LEVIER_RUNTIME_CONTAINER_ENABLED` |
| `runtime.image` / `gateway_addr` / `token` | 示例值/空 | 常驻 Runtime 容器镜像、回连地址、Runtime token（生产用 token_file/secret）；`LEVIER_RUNTIME_CONTAINER_*` |
| `runtime.docker_host` / `docker_api_version` / `network` | 空（平台默认） | Docker 端点/API 版本/网络；`LEVIER_RUNTIME_CONTAINER_DOCKER_HOST` 等 |
| `runtime.host_workspace_root` / `host_revision_root` | 空 | Docker host 上对应 `workspaces/`/`revisions/` 绝对路径（Compose 设置）；env 对应 |
| `runtime.import_roots` | `[]` | 允许 `POST /admin/runtimes/import` 的主机路径白名单；`LEVIER_RUNTIME_CONTAINER_IMPORT_ROOTS`（逗号分隔） |
| `runtime.container_prefix` / `instance_prefix` / `user` | `levier-runtime-` / `runtime-` / `65534:65534` | 容器/实例命名与运行用户；env 对应 |
| `runtime.memory_bytes` / `nano_cpus` / `pids_limit` | `536870912` / `1000000000` / `256` | 常驻 Runtime 容器资源限制；env 对应 |
| `runtime.workspace_memory_bytes` / `workspace_nano_cpus` / `workspace_pids_limit` / `workspace_idle_timeout` | 见示例 | 工作区测试/预览容器限制与空闲回收；env 对应 |
| `sandbox.enabled` | `false` | 启用按 Run 拉起的 Docker Sandbox 容器；`LEVIER_SANDBOX_ENABLED` |
| `sandbox.image` / `gateway_addr` | 空 | sandbox 镜像与容器回连 gRPC 地址；`LEVIER_SANDBOX_IMAGE/GATEWAY_ADDR` |
| `sandbox.docker_host` / `docker_api_version` / `network` | 空（默认 `levier_sandbox`） | Docker 端点（支持 unix/tcp/http(s)/Windows npipe）、API 版本、网络模式；env 对应 |
| `sandbox.memory_bytes` / `nano_cpus` / `pids_limit` | 0=默认 | 单容器限制；`LEVIER_SANDBOX_*` |
| `sandbox.orphan_age` / `max_age` / `reap_interval` | `30m` / 0禁用 / `10s` | 孤儿/超龄容器清理；env 对应 |

### 2.4 凭据与 secret 文件规则

- `*_token`/`*_token_file`、`*_secret`、`admin_token_file`、`database.url_file`、
  `grpc.daemon_tokens_file` 等：指定 file 时读取文件内容（去首尾空白）；显式环境变量优先于 file。
- 日志、`--print-config`、错误输出不得包含明文 token/key/secret；日志必须脱敏。
- `levier.example.yaml` 中 `change-me`/`admin-change-me` 仅用于本地开发；生产配置校验应拒绝默认值。
- MCP `${secret:<name>}` 占位由 `mcp_runtime` 解析（`LEVIER_SECRET_<NAME>` 或 `--secrets-file`/`LEVIER_SECRETS_FILE`），不进入 Runtime/App。

## 3. 主机 Runner 配置（`runner.example.yaml`）

```yaml
runner_id: "local-1"
server: "http://127.0.0.1:3520"
token: "..."            # 或 token_file: 0600 文件（生产推荐）
interval: "2s"
specs:
  - name: "counter-agent"
    kind: "app"          # app | runtime | process
    command: ["python", "app.py"]
    cwd: "./examples/counter_agent"
    env: {}
    stop_timeout: "10s"
    restart: "on-failure" # never(default) | on-failure | always
    restart_backoff: "1s"
    restart_max_backoff: "30s"
    # kind: runtime 可含 runtime_name
app_roots: ["./apps"]        # 可选：Console 初始化任务允许创建的目录（省略则受 runner 用户可访问目录约束）
runtime_roots: ["./runtimes"] # 可选
sandbox:                     # 可选：revision test 覆盖项
  workspace_root, python, network, memory_bytes, nano_cpus, pids_limit, timeout
```

规则：Runner 只启动本机 `runner.yaml` 中已批准 spec，控制面不能下发命令行/env；同一 `runner_id`
每主机只允许一个进程（文件锁）；`kind: app` 要求 cwd 内已有 `.levier.json` 与匹配的 credentials
（未初始化则 `blocked`/needs setup），`kind: process` 是不接 Levier 的通用进程；`kind: runtime`
以 `runtime_name` 关联；server/host 环境变量可来自 `runner.yaml` 显式 env。行为矩阵见
[`RUNNER_BEHAVIOR_MATRIX.md`](RUNNER_BEHAVIOR_MATRIX.md)。

## 4. Runtime SDK 配置（`runtime.yaml` + env + profile）

完整字段/默认值/校验见 [`SDK_PARADIGM.md`](SDK_PARADIGM.md) §7.9，关键摘要：

```yaml
middleware:
  address: "127.0.0.1:3522"      # LEVIER_MIDDLEWARE_ADDRESS / profile
  tls: false                     # LEVIER_MIDDLEWARE_TLS
  auth_token: ""                 # LEVIER_RUNTIME_TOKEN（或 auth_token_file）
  auth_token_file: ""
runtime:
  name: "react1"                 # LEVIER_RUNTIME_NAME / profile runtime_name / default local
  instance_id: "react-local-1"   # LEVIER_RUNTIME_INSTANCE_ID 或 name-host-pid
  type: "normal"                 # normal|sandbox|longterm（兼容标签）
  max_concurrent_runs: 4
  labels: { pool: "local" }
  session:
    store: "file"                # none|memory|file（空串等同 none）；file 必须提供 path
    path: "sessions"             # 相对路径按 runtime.yaml 所在目录解析；env 覆盖按 cwd
  health_address: "0.0.0.0:8081" # 空串禁用 /healthz /readyz；LEVIER_HEALTH_ADDRESS
  sandbox:
    enabled: false               # LEVIER_RUNTIME_SANDBOX；true 时上报 sandbox trait
logging:
  level: "info"
# runtime.capabilities 禁止出现在 YAML/env（LEVIER_RUNTIME_CAPABILITIES 也会被拒绝）；
# 能力必须由 Runtime 代码（RuntimeCapabilities/driver）声明。
```

`Runtime.start(run)` 在无 YAML 时从用户 profile（`levier up`/`setup` 写入）与环境变量推导；
profile 路径/优先级详见 `contracts/sdk/profile.md` 与 SDK 规范 §10。

## 5. App / 项目 / 用户 Profile

### 5.1 用户 profile（`levier` CLI 与 SDK 共享）

路径：`LEVIER_HOME/config.yaml` → 平台默认位置（Windows `%APPDATA%/levier/config.yaml`；
macOS `~/Library/Application Support/levier/config.yaml`；其他 `$XDG_CONFIG_HOME/levier/config.yaml`
或 `~/.config/levier/config.yaml`）。扁平 YAML 键（见 Go `cmd/levier/profile.go`）可包含：
`server`、`admin_token`、`credentials`、`app_name`、`mcp_refs`、`runtime`、`runtime_token`、
`middleware_address`、`runtime_config`、`mcp_socket`、`control_config`、`stack_file`。
`levier setup`/`levier up` 维护该 profile；SDK 只读不写（除授权保存凭据工具）。

### 5.2 项目 `.levier.json`

由 `levier init`/`levier app init` 写入当前项目，用于固定：`app_id`、`credentials`（项目内凭据路径）、
`server`、`runtime`、`mcp_refs` 等。SDK 从 cwd 读取；`levier dev`/`levier init` 优先使用项目配置。

### 5.3 App 凭据文件

`levier app init`/`levier init` 生成 0600 JSON：

```json
{
  "credential_version": 1,
  "app_id": "...",
  "app_name": "counter-agent",
  "api_key": "mw_...",
  "server": "http://127.0.0.1:3520",
  "created_at": "...",
  "updated_at": "..."
}
```

- 权限在 POSIX 必须为 0600（校验 group/world 位）；key 只在创建/轮换时返回一次，DB 存 hash。
- 选择优先级：`LEVIER_APP_CREDENTIALS` > `LEVIER_CREDENTIALS` > 项目 `.levier.json.credentials` >
  profile `credentials` > profile 目录 `<app_name>.json`。
- server 优先级：显式 override > `LEVIER_SERVER` > `LEVIER_APP_URL` > `LEVIER_URL` > 项目
  `.levier.json.server` > profile `server` > 凭据 `server` > `http://127.0.0.1:3520`（去尾 `/`）。
- MCP refs：`LEVIER_APP_MCP_REFS` > 项目 `mcp_refs` > profile `mcp_refs`（逗号分割）。
- 完整语言无关规则见 `contracts/sdk/profile.md`。

## 6. 环境变量总览（按前缀）

```text
LEVIER_CONFIG                         控制面配置文件路径（CLI serve/console 等）
LEVIER_HOME                           用户 profile 目录覆盖
LEVIER_ENVIRONMENT / LEVIER_ENV       控制面环境
LEVIER_HTTP_*                         控制面 HTTP 地址/超时/token/ws 设置
LEVIER_GATEWAY_*                      网关角色/presence
LEVIER_GRPC_*                         控制面 gRPC/内部 gRPC/daemon tokens
LEVIER_DATABASE_*                     PostgreSQL URL/连接池/超时
LEVIER_WORKFLOW_* / LEVIER_QUOTA_* / LEVIER_RETENTION_*
LEVIER_SANDBOX_*                      Sandbox 容器配置
LEVIER_RUNTIME_CONTAINER_*            常驻 Runtime 容器配置
LEVIER_MCP_RUNTIME_ADDR / LEVIER_MCP_SOCKET / LEVIER_MCP_TIMEOUT
LEVIER_RUNNER_*                       Runner token/租约
LEVIER_WORKSPACE_*                    工作区限制/根
LEVIER_LOG_LEVEL / LEVIER_LOG_FORMAT

# Runtime SDK
LEVIER_RUNTIME_CONFIG / LEVIER_MIDDLEWARE_ADDRESS / LEVIER_MIDDLEWARE_TLS
LEVIER_RUNTIME_NAME / INSTANCE_ID / TYPE / TOKEN / TOKEN_FILE / MAX_CONCURRENT_RUNS / LABELS
LEVIER_SESSION_STORE / SESSION_PATH / LEVIER_HEALTH_ADDRESS / LEVIER_RUNTIME_SANDBOX / LEVIER_RUNTIME_LOG_LEVEL
LEVIER_MCP_RUNTIME_SOCKET

# App SDK / CLI
LEVIER_APP_CREDENTIALS / LEVIER_CREDENTIALS / LEVIER_APP_ID / LEVIER_SERVER / LEVIER_APP_URL / LEVIER_URL
LEVIER_APP_NAME / LEVIER_APP_MCP_REFS / LEVIER_ADMIN_TOKEN / LEVIER_PYTHON
LEVIER_SECRETS_FILE / LEVIER_SECRETS_WRITE_FILE / LEVIER_SECRET_<NAME>
```

## 7. 配置校验与错误

- 非法 YAML/JSON、未知字段（严格解码处）、类型错误、非法 enum/duration、缺失必填项、
  非法端口/地址、非法 store/path、配置中声明 `runtime.capabilities`、未知 runner spec 等
  必须在启动前失败并给出可操作错误；退出码非零。
- 本地默认值/示例 secret 只允许在受控本地开发场景；生产环境拒绝 `change-me`/`admin-change-me`。
- 改配置契约需同步更新本文件、`levier.example.yaml`/`runner.example.yaml`、`contracts/sdk/profile.md`
  （如涉及 SDK）与相关测试。
