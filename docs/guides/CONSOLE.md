<!-- Levier — console development plan. -->
# Levier 控制台开发计划

> 状态：计划稿（2026-12-08）；M1–M4 初版已实现，M5.1–M5.4 初版已实现（2026-12-10），M5.5 Runner 加固已实现，M6.1 工作区与不可变版本、M6.2 沙箱测试、M6.3 应用与本机批准已实现，M6.4 DB Runtime Studio 已被 M6.5 的 canonical Runtime + workspace 统一替代，M6.6 Runtime 容器执行（P1）、M6.7 workspace 容器与终端（P2 初版）、M6.8 只读 revision Runtime 容器、M6.9 外部 Runtime 接入与克隆、M6.10 容器状态 Reconcile、M6.11 workspace 空闲回收与资源配额、M6.12 受控宿主路径导入、M6.13 GUI Models/Pairs、M6.14 GUI Metrics/Traces、M6.15 Pair 编辑与一键启动、M6.16 App/Runtime/MCP 管理闭环、M6.17 AI 解释与审计日志、M6.18 Tools 目录、M8.1 start.sh/start.ps1、M8.4 console-security 已实现（2026-12-13）
>
> 架构与视觉决策见 `docs/adr/0007-console.md`。OpenAPI 已与 handler 对齐，console 类型由 `openapi-typescript` 生成；平台日志来自进程内有界日志环。M3 的关系图当前是只读二部关系列表；M4 的 App 在线检查按“常驻工具服务”语义设计，一次性 App 模式仍保留；M5 Runner 只执行本机 `runner.yaml` 已批准的规格。
>
> 目标：把“两端都要写代码、敲 CLI”收敛成“打开一个局域网页面，能看、能配、能测、能管本机进程、能改 runtime”。
>
> 本文只描述**可交付的功能**和**可执行的验收**。每个步骤都必须能独立演示、独立测试、独立回滚。

---

## 0. 落地形态

### 0.1 进程视图

```text
Browser（局域网）
   │  http://<host>:3521
   ▼
levier console（SPA + 很薄的代理，独立端口）
   │  服务端注入 Admin 凭据；浏览器看不到
   │  X-Console-Token 共享头；Origin/CSRF 校验
   ▼
levier serve（控制面，Admin API 只监听本机/内部网络）
   ├─ PostgreSQL
   ├─ levier runner（宿主机常驻代理，出站连接）
   │     ├─ 启动/停止本机 app、runtime
   │     ├─ 采集 stdout/stderr
   │     └─ 执行一次性沙箱容器
   └─ 现有 Runtime Gateway / App Gateway
```

### 0.2 三个角色，一个二进制

| 角色 | 命令 | 职责 |
|---|---|---|
| 控制面 | `levier serve` | 现有调度、注册、事件、Admin API |
| 控制台 | `levier console` | 托管 SPA 静态资源 + 反向代理 + 认证注入 |
| 本机代理 | `levier runner` | 进程生命周期、日志采集、一次性沙箱 |

`console` 和 `runner` 作为 `levier` 的子命令实现，不新增发布二进制；前端仍然是独立构建的 `console/` Vite 应用，通过 `go:embed` 进二进制。这样满足“独立前端地址 + 前端代为访问”，同时保持发布简单。

### 0.3 安全不变量

这些是硬约束，所有步骤都必须满足：

1. **Admin API 不直接暴露给局域网**。默认只监听 `127.0.0.1` 或容器内部网络。
2. **浏览器永远拿不到 Admin token**。由 `levier console` 在服务端注入。
3. **非 GET 请求必须校验 Origin/Referer**，并带 `X-Console-Token`。否则代理注入的凭据会被跨站请求借用。
4. **控制面不执行用户代码**。进程和沙箱只由 `levier runner` 执行。
5. **局域网写操作不能直接获得宿主机代码执行**。新代码/新命令要落到宿主机，必须有本机批准（见 M5/M6 的安全闸门）。
6. **密钥只写不读**；日志、事件、错误响应都要脱敏。
7. **所有高危写操作写审计**：来源 IP、可选昵称、动作、目标、时间、request_id。

---

## 1. 里程碑总览

| 里程碑 | 用户可见结果 | 规模 | 依赖 |
|---|---|---|---|
| **M1 可看的控制台** | 局域网打开页面，看到健康、App、Runtime、Run | S | — |
| **M2 单次运行可追溯** | 点开一个 Run，看到完整时间线、工具调用、控制面日志 | M | M1 |
| **M3 配对默认目标** | 在页面上给 App 设默认 Runtime；提交 Run 不必再写 `runtime_name` | M | M1 |
| **M4 连通性与 MCP 检查** | 页面上一键检查 App↔Runtime、MCP 是否可用，不产生 Run | M | M3 |
| **M5 本机托管** | 页面启动/停止本机 App、Runtime，看到进程状态和日志；M5.5 加自动重启与 OS 服务 | L | M1、M4 |
| **M6 Runtime 在线编辑** | 草稿、差异、沙箱测试、应用、回滚 | L | M5 |
| **M7 AI 辅助** | 解释失败原因、生成待确认的改动 | M | M2、M6 |
| **M8 一键启动与收口** | `./start.sh` 从零到可用；审计、保留期、安全检查 | M | M1–M7 |

规模：S ≈ 1–2 天，M ≈ 3–5 天，L ≈ 1–2 周。L 必须拆成多个 PR，但每个子步骤仍按本文的验收独立通过。

---

## 2. 详细步骤

### M1 可看的控制台（只读骨架）

**结果**：局域网打开 `http://<host>:3521`，能看到健康、App、Runtime、Run；不能写。

#### M1.1 `levier console` 代理

**改动**

- 新增 `cmd/levier/console.go`、`internal/console/`。
- `levier console --listen 0.0.0.0:3521 --upstream http://127.0.0.1:3520 --admin-token-file PATH`。
- 代理 `/admin/*`、`/api/v1/*`、`/status`、`/healthz`、`/readyz`、`/metrics`。
- 服务端注入 `Authorization: Bearer <admin token>`。
- 剥离客户端传入的 `Authorization`、`X-Console-*`。
- 非 GET 请求校验 `Origin` / `Referer`；不匹配返回 403。
- 不返回 token；不设置 `Access-Control-Allow-Origin: *`。
- 给控制面带 `X-Console-Token`，控制面只信任带该头的 actor 信息。

**验收**

```sh
go test ./internal/console/...
make build
```

- 测试覆盖：注入凭据、剥离伪造头、跨站 POST 403、响应不含 token。
- 手动：启动 `levier serve` + `levier console`，浏览器请求 `/admin/apps` 成功；DevTools 里搜不到 admin token。

**不做**：不写任何数据；不新增数据库表。

#### M1.2 SPA 外壳与四个只读页

**改动**

- 新增 `console/`（Vite + React + MUI，复用现有视觉语言）。
- 页面：Overview、Apps、Runtimes、Runs。
- 统一 API client、加载/空/错误状态、状态徽章。
- `make console-build` 构建到 `internal/console/dist`，`go:embed` 进 `levier`。

**验收**

```sh
cd console && npm test
make console-build && make build
```

- Vitest + Testing Library：四个页面各覆盖 loading、empty、error、正常数据。
- 手动：页面能看到现有 `counter-agent`、`echo1`、最近 Run。

**不做**：不做写操作；不做 Run detail。

#### M1.3 契约与冒烟

**改动**

- 从 `docs/api/openapi.yaml` 生成 TypeScript 类型（`openapi-typescript`）。
- `make console-contract` 检查生成物是否最新。
- 新增 `tests/e2e/console_smoke.py`：启动栈后，通过 console 代理断言 `/status`、`/admin/apps`、`/admin/daemons`、`/admin/runs`。
- `make console-smoke`。

**验收**

```sh
make console-contract
make console-smoke
```

- 冒烟输出每一步 `ok`；任一步失败退出非 0。
- `make lint` 仍通过。

---

### M2 单次运行可追溯

**结果**：点开一个 Run，看到按时间排列的事件、工具调用、状态变化、控制面日志。

#### M2.1 `GET /admin/runs/{id}/timeline`

**改动**

- 新增 `internal/app/httpapi/timeline.go`。
- 聚合 `run`、`run_events`、`tool_invocations`，按 `attempt`、`seq`、`ts_ms` 排序。
- 返回稳定结构：`run`、`events[]`、`tool_invocations[]`、`has_more`、`next_cursor`。
- 新增 `runstore.ListToolInvocations`（按 `run_id` 查询）。
- 事件和工具参数/结果走现有脱敏。

**验收**

```sh
go test ./internal/app/httpapi -run TestAdminTimeline
LEVIER_TEST_POSTGRES=1 go test ./internal/state/runstore -run TestListToolInvocations
```

- 测试覆盖：顺序、空 Run、404、`has_more`、无密钥泄露。
- 手动：对 echo Run 调接口，能看到 `RUN_STATUS`、`MESSAGE`、`TOOL_CALL_BEGIN/END`。

#### M2.2 Run 详情页

**改动**

- Runs 列表 → Run 详情。
- 时间线组件：事件类型过滤、展开工具参数/结果、状态头部、耗时。
- 取消/恢复按钮复用现有 Admin API；取消需二次确认。

**验收**

```sh
cd console && npm test
make console-e2e   # 可选：Playwright golden path
```

- 组件测试：给定 fixture，时间线顺序正确、空状态正确。
- 手动：打开一个失败 Run，能看到失败在哪一步。

#### M2.3 控制面日志环 + `GET /admin/logs`

**改动**

- `internal/platform/observe/ring.go`：有界结构化日志环（例如 10k 行）。
- `GET /admin/logs?since=&limit=&level=&run_id=`。
- 脱敏后返回；不返回 DSN、token、secret。
- 前端新增 “Platform logs” 页，支持按 `run_id` 过滤。

**验收**

```sh
go test ./internal/platform/observe -run TestRing
go test ./internal/app/httpapi -run TestAdminLogs
```

- 测试覆盖：环形覆盖、过滤、脱敏、上限。
- 手动：制造一次失败 Run，在日志页按 `run_id` 找到对应错误。

**不做**：App/Runtime 进程日志要等 M5 的 Runner。

---

### M3 配对默认目标

**结果**：在页面上给 App 设默认 Runtime；提交 Run 不写 `runtime_name` 也能走对；显式指定仍然覆盖。

#### M3.1 `app_bindings` 迁移与 store

**改动**

- 新增迁移 `0027_app_bindings.sql`：

```sql
CREATE TABLE IF NOT EXISTS app_bindings (
  app_id        TEXT PRIMARY KEY REFERENCES apps(app_id) ON DELETE CASCADE,
  tenant_id     TEXT NOT NULL,
  runtime_name  TEXT NOT NULL,
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_by_ip TEXT NOT NULL DEFAULT '',
  updated_by_nickname TEXT NOT NULL DEFAULT ''
);
```

- `internal/state/register/bindings.go`：`GetAppBinding`、`UpsertAppBinding`、`DeleteAppBinding`、`ListAppBindings`。

**验收**

```sh
LEVIER_TEST_POSTGRES=1 go test ./internal/state/register -run TestAppBinding
```

- 测试覆盖：upsert、get、delete、级联删除、租户隔离、更新审计字段。

#### M3.2 配对 Admin API

**改动**

- `GET /admin/apps/{app_id}/binding`
- `PUT /admin/apps/{app_id}/binding`（body: `runtime_name`）
- `DELETE /admin/apps/{app_id}/binding`
- 写入时记录 actor IP / 昵称（只信任 `X-Console-Token` 匹配的请求）。
- 如果当前没有在线 Runtime 匹配该名字，返回警告而不是拒绝。

**验收**

```sh
go test ./internal/app/httpapi -run TestAdminAppBinding
```

- 测试覆盖：鉴权、校验、幂等、审计头、无 token 时拒绝 actor 头。

#### M3.3 Run 解析默认配对

**改动**

- `handleCreateRun`：`runtime_name` 为空时读取 App 的 binding；没有 binding 返回 400/422，并给出“去设置默认 Runtime”的提示。
- 显式 `runtime_name` 仍然优先。
- `RunView` 和 Admin Run 视图显示解析后的 `runtime_name`。

**验收**

```sh
go test ./internal/app/httpapi -run TestCreateRunUsesBinding
```

- 测试覆盖：无 binding 报错、有 binding 命中、显式覆盖、跨租户不命中。
- E2E：echo Runtime 在线时，不传 `runtime_name` 提交 Run，`/admin/runs/{id}` 显示 `runtime_name=echo1`。

#### M3.4 配对页面与关系图

**改动**

- Apps 页：默认 Runtime 选择器、保存确认、当前绑定展示。
- Runtimes 页：显示哪些 App 绑定到它。
- 关系图：App → Runtime 的二部图；先只读，再支持拖拽连线。
- 拖拽保存走 M3.2 的 API；保存前二次确认。

**验收**

```sh
cd console && npm test
```

- 组件测试：绑定映射、空状态、保存失败提示、图节点/边渲染。
- 手动：拖一条线，刷新后仍在；非法目标给出错误。

**不做**：不做权重、灰度、按比例分流。

---

### M4 连通性与 MCP 检查

**结果**：页面一键检查 App↔Runtime、MCP 是否可用；不产生 Run、不调模型、不执行工具。

#### 连接模型（M4 前提）

App 和 Runtime 都是**出站长连接**，控制台不能反向拨号；探针读取控制面持有的连接注册表，只有 MCP Runtime 是真正的主动 dial。

App 有两种生命周期：

| 模式 | 入口 | 连接语义 | 探针判定 |
|---|---|---|---|
| 常驻工具服务（正式语义） | `levier dev`、`app.run()` | 跨 Run 常驻、断线重连 | 在线状态是资源健康度 |
| 临时伴生进程 | `levier run --with-app`、`app.run(prompt)` | 仅 Run 期间在线 | 仅检查当前是否在线 |

因此 `app.connected` 只在 App 声明了本地工具（`tool_defs.scope='local'`）时作为硬条件；只有 MCP 引用、没有本地工具的 App 不需要在线。一次性模式仍然可用，但控制台不把它当作常驻资源。

Runtime 的本地 CLI 启动和容器内启动走同一个 gRPC 注册流程，探针不区分部署形态；绑定到离线 Runtime 仍然有效，Run 会留在 `queued`，探针只报 warning。

#### M4.1 `POST /admin/probes`

**改动**

- 新增 `internal/ops/probe/`。
- 请求：`{app_id?, runtime_name?, capabilities?}`；允许只带 `runtime_name` 检查 Runtime。
- 连接注册表：
  - 单进程：`AppHub.Count` + `DaemonHub.List`。
  - split 控制面/API：`app_connections` + `runtime_connections` 租约。
  - 由启动时注入 `Presence` 实现，不能在 handler 里用 `AppHub != nil` 猜测。
- 检查项：
  - `app.registered`：App 存在且 active。
  - `app.catalog`：本地工具数、MCP 引用数。
  - `app.connected`：有本地工具时必须至少 1 个活跃 WebSocket；没有本地工具时仅提示。
  - `runtime.requested`：显式 `runtime_name` 或 M3 的 App binding。
  - `runtime.online` / `runtime.healthy`：至少 1 个在线且心跳新鲜的实例。
  - `runtime.capabilities`：单个实例满足全部要求，不能跨实例取并集。
  - `runtime.capacity`：可满足能力要求的实例至少 1 个可用槽位。
- 返回 `{ok, app_id?, runtime_name?, runtime_source?, checks[], duration_ms}`；每项带 `severity`、`detail` 和 `fix`。
- `runtime.online/healthy/capacity` 失败是 warning；能力不匹配和配置缺失是 error。只要任一检查失败，`ok=false`。
- 不创建 Run、不写事件、不调模型、不启动进程。

**验收**

```sh
go test ./internal/ops/probe/...
go test ./internal/app/httpapi -run TestAdminProbe
```

- 测试覆盖：App 未连接、无本地工具、Runtime 离线、能力不匹配、默认配对、仅 Runtime 探针、全部通过。
- 手动：停掉 echo Runtime，probe 返回 `ok=false`、`runtime.online` warning 和修复提示。

#### M4.2 `POST /admin/mcp/{name}/check`

**改动**

- 新增 `internal/ops/mcpcheck/`：读取 MCP 定义、通过 Unix socket/TCP 调 MCP Runtime JSON-RPC；secret 仍由 mcp_runtime 解析。
- 控制面配置 `mcp.runtime_addr`（`unix:/path` 或 `tcp://host:port`）和 `mcp.timeout`；env 为 `LEVIER_MCP_RUNTIME_ADDR` / `LEVIER_MCP_SOCKET`。
- 步骤：`mcp.health` → `mcp.open`（列出全部 tools）→ 本地计算 allowed/rejected → `mcp.close`。
- 返回 `{reachable, tools[], allowed[], rejected[], error?, fix?, duration_ms}`。
- 不实际调用任何工具；`mcp.open` 失败时返回可读的 secret/server 修复提示。

**验收**

```sh
go test ./internal/ops/mcpcheck/...
```

- 用假 JSON-RPC server 覆盖：成功、health 失败、不可达、未配置地址、catalog 缺失。
- 手动：`levier mcp add` 示例后 check 返回工具列表；停掉 mcp-runtime 返回不可达。

#### M4.3 前端检查面板

**改动**

- Apps/Runtimes 页“检查连接”按钮，复用检查项列表；失败项显示 `fix`。
- 新增 MCP 页：列出 `/admin/mcp`，每个 server 有“测试”按钮。
- 结果明确标注“未执行工具、未调用模型”。
- Runtime 离线的结果用 warning 样式，不显示成绑定配置错误。

**验收**

```sh
cd console && npm test
```

- 组件测试：成功/失败/超时/空检查项。
- 手动：检查通过后，页面不出现新 Run。

---

### M5 本机托管

**结果**：页面能启动/停止本机 App、Runtime，看到进程状态和日志。

> **安全闸门**：局域网用户不能通过页面提交任意命令。`levier runner` 只接受**本机已批准**的启动规格（例如宿主机的 `runner.yaml` 或 `levier runner add` 创建）。页面只能在已批准清单里选择“启动/停止”，不能自由编辑命令行。新命令/新代码要落到宿主机，必须在宿主机执行批准动作。否则“局域网 + 免登录 + 任意进程启动”就是远程代码执行。

#### M5.1 Runner 注册与在线状态

**已实现**

- 新增 `cmd/levier/runner.go`、`internal/runner/`、`internal/state/runnerstore/`。
- `levier runner --config runner.yaml --server http://127.0.0.1:3520 --token-file PATH`。
- 迁移 `0028_runners.sql`：runner 注册、版本、主机、能力、心跳租约。
- API：`POST /runner/register`、`POST /runner/{id}/heartbeat`、`GET /admin/runners`。
- Runner 端点使用独立的 `runner.token` / `LEVIER_RUNNER_TOKEN`，与 Admin token 分离；Console 代理不转发 `/runner/*`。
- 后台每 2 秒心跳；租约过期后 `GET /admin/runners` 计算为 offline。

**验收**

```sh
go test ./internal/state/runnerstore/...
go test ./internal/app/httpapi -run TestAdminRunner
```

- 测试覆盖：注册、心跳、离线租约、错误 token。
- 手动：启动 runner，页面显示在线；kill 后租约过期变离线。

#### M5.2 已批准启动规格与 reconcile

**已实现**

- 迁移 `0029_managed_processes.sql`：`managed_processes` 保存 runner、kind、name、spec_hash、期望/实际状态、PID、退出码和错误。
- Runner 本地 `runner.yaml` 是唯一可执行命令行来源；控制面只保存 `spec_hash`，不接收 command/cwd/env。
- API：
  - `GET /admin/managed-processes?runner_id=&kind=`
  - `POST /admin/managed-processes/{name}/start|stop` body `{"runner_id":"..."}`
  - `GET /runner/{id}/desired` 及 heartbeat 响应返回期望状态。
- Runner 按 desired state reconcile：
  - running + stopped → 启动；
  - stopped + running/starting → 优雅停止，超时后强杀进程组；
  - failed/exited 不会自动无限重启；页面再次 Start 会以新的 `updated_at` 触发重试。
- Windows 使用进程组 + `taskkill /T`，Unix 使用 `SIGTERM` → `SIGKILL`。
- Runner 离线时 Start/Stop 仍然可以保存期望状态；响应带 warning，Runner 重新上线后应用。

**验收**

```sh
go test ./internal/runner -run TestManager
go test ./internal/app/httpapi -run TestAdminManagedProcess
```

- 测试覆盖：启动、停止、失败不自动重启、未知规格拒绝、runner 离线 warning。
- E2E：启动一个受管进程，`/admin/managed-processes` 出现 running/PID；停止后进程退出。

#### M5.3 日志采集与查看

**已实现**

- Runner 采集 stdout/stderr，按行批量上传 `POST /runner/{id}/logs`。
- 控制面写入 `0030_managed_process_logs.sql` 的 `managed_process_logs`，每个进程保留最近 2000 行；16 KiB 以上行截断并标记。
- API：`GET /admin/managed-processes/{name}/logs?runner_id=&limit=&after_seq=`。
- Runners 页提供进程日志弹窗，打开后自动刷新；stderr 用错误色显示。
- 日志只在控制面脱敏范围内展示；不在浏览器暴露 runner token。

**验收**

```sh
go test ./internal/runner -run TestReadLogLines
go test ./internal/state/runnerstore -run TestRunner
```

- 测试覆盖：长行截断、多行、顺序、未知进程日志丢弃。
- 手动：启动一个会输出日志的进程，Runners 页能看到 stdout/stderr；停止后日志仍在。

#### M5.4 托管 App

**已实现**

- `runner.yaml` 支持 `kind: app`、`kind: runtime` 和 `kind: process` 规格。
- `kind: app` 先在宿主机做预检：读取 `.levier.json` 和 credentials，核对 App/server；
  缺 locator、server 不一致或重复 `app_id` 时显示 `blocked`/待初始化，不启动进程。
  普通脚本使用 `kind: process`，不会被误显示为 App。
- Runner 为 App 注入 `LEVIER_RUNNER_ID` / `LEVIER_SPEC_NAME` / `LEVIER_APP_ID`；
  App WebSocket hello 回传 runner/spec，Runners 页面显示“App 已连接/App 未连接”和连接
  来源，而不是把进程 `running` 当成 App 在线。
- 页面启动 App → App 自己按规格连接控制面 WebSocket → Apps 页显示在线、工具清单出现。
- 页面停止 App → WS 断开，probe 的 `app.connected` 变红。
- Runner 不代理 App WS 或 Runtime gRPC；它只负责进程生命周期。

**验收**

- `examples/counter_agent` 先执行 `levier init`，再作为 `kind: app` 规格启动；
  Apps 页在线；停止后 probe 显示本地工具 App 未连接。
- 未初始化的 App 目录显示 `blocked`，Console 能看到缺失 `.levier.json` 的原因。

**配置示例**

见仓库根目录 `runner.example.yaml`。控制面需要共享 runner token：

```yaml
runner:
  token: "change-me"
  lease_ttl: "30s"
```

#### M5.5 Runner 加固

**已实现（2026-12-11）**

- **自动重启策略**：每个 spec 新增 `restart`、`restart_backoff`、`restart_max_backoff`。
  - `restart: never`（默认）保持 M5 行为：失败后等待新的 Start。
  - `restart: on-failure` 在非零退出或启动失败后自动重启。
  - `restart: always` 连正常退出也重启。
  - 指数退避从 `restart_backoff`（默认 1s）增长到 `restart_max_backoff`（默认 30s）；进程连续运行满 1 分钟后重置退避。
  - 显式 Stop、desired stopped、Runner 关闭都会取消待执行的重启；新的 Start 会立即重试并重置退避。
- **退出码修复**：迁移 `0032_managed_process_exit_code_bigint.sql` 把 `managed_processes.exit_code` 改为 `BIGINT`，避免 Windows `0xffffffff` 退出码让心跳返回 500。
- **OS 服务**：新增 `levier runner service install|uninstall|status`。
  - Windows 使用服务控制管理器，服务进程通过 `svc.Run` 响应 Stop/Shutdown；安装需管理员权限，默认 LocalSystem。可用 `sc.exe config` 改为用户账号。
  - 服务账号没有登录用户的 PATH/venv 环境；spec 建议使用解释器绝对路径，或把服务改为用户账号。
  - Linux 生成 systemd unit；默认系统服务（root），`--user` 安装用户级 unit。
  - 安装时把绝对 `--config`、`--service-name` 和可选 `--log-file` 写入服务参数；Windows 默认把 Runner 自身诊断写到 `runner.log`。
  - `runner --service-name` 是服务启动时使用的内部参数；普通前台运行忽略它。
- **App 规格 e2e**：`examples/counter_agent/app.py` 通过 Runner 启动后连接控制面；`POST /admin/probes` 的 `app.connected` 为真。强杀进程后 Runner 按 `on-failure` 策略重启并产生新 PID。

**验收**

```sh
go test ./internal/runner -run 'TestManagerRestart|TestManagerCleanExit|TestManagerStopCancels'
go test ./cmd/levier -run TestRunnerService
go build ./cmd/levier
GOOS=linux GOARCH=amd64 go build -o /tmp/levier-linux ./cmd/levier

# 前台（当前用户环境，适合开发）
levier runner --config runner.yaml

# 安装为 OS 服务（root / 管理员）
levier runner service install --config runner.yaml
levier runner service status
levier runner service uninstall
```

```yaml
specs:
  - name: "counter-agent"
    kind: "app"
    restart: "on-failure"
    restart_backoff: "1s"
    restart_max_backoff: "30s"
```

**配置示例**

见仓库根目录 `runner.example.yaml`。控制面需要共享 runner token：

```yaml
runner:
  token: "change-me"
  lease_ttl: "30s"
```

---
### M6 Runtime 在线编辑

**结果**：在页面上编辑 Runtime 草稿，查看差异，在隔离容器里测试，应用/回滚。

> **安全闸门**：沙箱测试可以在控制台发起；但把新代码**应用到宿主机托管的 Runtime** 必须经过本机批准。页面可以生成“待批准”的 revision，宿主机执行 `levier runner approve <revision>` 后才可启动。这样局域网用户不能直接获得宿主代码执行。

#### M6.1 工作区与不可变版本

**改动**

- 迁移 `0030_runtime_revisions.sql`：`revision_id, runtime_name, parent_id, source_hash, source_path, manifest_json, status, created_at, created_by`。
- 工作区：`data/workspaces/<runtime_name>/current`；每次快照写入 `data/revisions/<hash>/`。
- API：
  - `GET /admin/runtimes/{name}/workspace`（文件树）
  - `GET/PUT /admin/runtimes/{name}/workspace/file?path=`
  - `POST /admin/runtimes/{name}/revisions`
  - `GET /admin/runtimes/{name}/revisions`
  - `GET /admin/runtimes/{name}/revisions/{id}/diff?against=`
  - `POST /admin/runtimes/{name}/revisions/{id}/apply`
  - `POST /admin/runtimes/{name}/revisions/{id}/rollback`
- 路径穿越防护、单文件/总大小限制、并发编辑用内容哈希做乐观锁。
- Apply/rollback 写审计。

**验收**

```sh
LEVIER_TEST_POSTGRES=1 go test ./internal/state/register -run TestRuntimeRevision
go test ./internal/app/httpapi -run TestRuntimeWorkspace
```

- 测试覆盖：创建、编辑、快照、diff、apply、rollback、路径穿越、并发冲突。
- 手动：改一行，看到 diff；保存 revision；apply 后 active 变更。

**M6.1 实现记录（2026-12-11）**

- 迁移实际编号为 `0031_runtime_revisions.sql`（M5 已占用 `0028`–`0030`），字段为 `revision_id, runtime_name, parent_id, source_hash, source_path, manifest_json, message, file_count, total_bytes, status, created_at, created_by, applied_at, applied_by`。
- 工作区根目录由 `workspace.root` 配置，默认 `data`；`data/workspaces/<runtime>/current` 可编辑，`data/revisions/<source_hash>` 为内容寻址的不可变快照。Docker Compose 把 `./data/workspaces`、`./data/revisions` 挂载到控制面 `/data`，与宿主机 runner 共享。
- 默认限制：单文件 512 KiB、工作区总计 16 MiB、最多 2000 个文件、最多 16 层。路径必须是斜杠分隔的相对路径；拒绝 `..`、绝对路径、Windows 盘符/保留名、隐藏文件/目录和 `.git`、`node_modules`、`__pycache__`、`.venv` 等生成目录。
- 所有文件访问都经 `os.Root`，符号链接不能逃出当前工作区；写入使用 sha256 内容哈希做乐观锁，`base_hash` 为空表示“必须新建”。
- `apply`/`rollback` 只切换 `runtime_revisions.status` 的 active/superseded 标记，不复制文件、不重启进程。宿主机批准与重启留在 M6.3。
- Console 的 Runtimes 页新增“编辑 / 打开工作区”入口；工作区页支持文件树、纯文本编辑、新建文件、创建版本、diff、应用和回滚。diff 以当前工作区或父版本为基准，由 `pmezard/go-difflib` 生成 unified diff。
- 验证命令：

```sh
LEVIER_TEST_POSTGRES=1 LEVIER_TEST_DATABASE_URL=... go test ./internal/platform/db ./internal/state/register -run 'TestMigrate|TestRuntimeRevision'
go test ./internal/ops/workspace ./internal/app/httpapi
cd console && npm run test && npm run build
```


#### M6.2 沙箱测试与静态检查降级

**改动**

- Runner 新增一次性任务：`POST /runner/{id}/sandbox`（镜像、命令、工作区挂载、超时、资源限制）。
- 控制面 API：`POST /admin/runtimes/{name}/revisions/{id}/test`。
- 默认无网络或白名单；工作区只读挂载，临时目录可写；非 root；CPU/内存/PID 限制。
- Docker 不可用时：降级为静态检查（Python `py_compile`，其他语言返回 `unsupported`），响应标注 `mode: static`。
- 返回 `{mode, exit_code, logs, duration_ms}`。

**验收**

```sh
go test ./internal/runner -run TestSandboxSpec
LEVIER_DOCKER=1 go test ./internal/runner -run TestSandboxE2E
```

- 无 Docker 环境自动 skip E2E，但静态检查用例必须通过。
- 手动：好代码 exit 0；坏代码非 0 并返回日志。

**M6.2 实现记录（2026-12-11）**

- 迁移 `0033_sandbox_tasks.sql`：任务由控制面排队，Runner 通过 heartbeat 领取并把有界结果写回。控制面不主动拨号 Runner。
- Admin API：
  - `POST /admin/runtimes/{name}/revisions/{id}/test` → 202 任务视图。
  - `GET /admin/sandbox-tasks/{task_id}` → 轮询状态与结果。
- Runner API：`POST /runner/{id}/sandbox/{task_id}/result`。请求体是 `{mode, exit_code, logs, duration_ms, error}`；非零退出码仍算 completed，只有执行基础设施错误才 failed。
- Runner 只需 `sandbox.workspace_root` + revision 的 `source_hash` 解析快照目录；请求不能指定任意宿主路径。工作区、路径和大小限制仍由 workspace 包负责。
- Docker 模式固定 `--network none --read-only --user 65534:65534 --cap-drop ALL --security-opt no-new-privileges --ipc none`，挂载 `/workspace:ro`，`/tmp` 为受限 tmpfs，并应用 CPU/内存/PID/超时限制。
- Docker 不可用时自动降级 `mode: static`，用宿主机 Python 对快照内 `.py` 文件执行 `py_compile`（不执行代码）；没有 Python 文件时返回 `mode: unsupported`。
- Runner 配置新增 `sandbox.workspace_root/python/network/memory_bytes/nano_cpus/pids_limit/timeout`；`runner.example.yaml` 已更新。
- Console 版本列表新增“测试”按钮；对话框支持静态检查与 Docker 镜像/命令/资源参数，并轮询展示 mode、exit code、耗时和日志。

**M6.2 验证记录**

- `go test ./internal/runner -run TestSandbox` 通过（静态检查、Docker 参数、E2E skip 路径）。
- `LEVIER_DOCKER=1 go test ./internal/runner -run TestSandboxE2E` 通过。
- 真实 Runner e2e：好代码 static/docker 均 `exit 0`；语法错误 static/docker 均非零并返回 `SyntaxError`；heartbeat 队列领取和结果回写正常。

#### M6.3 应用、回滚与本机批准

**改动**

- `apply` 只切换 active revision；不自动重启。
- `POST .../apply?restart=true` 需要本机批准标记；Runner 只重启已批准 revision。
- 页面提供“应用”“应用并重启”两个动作，后者二次确认。
- 回滚同理；审计记录 revision id。

**验收**

```sh
go test ./internal/runner -run TestRevisionApproval
go test ./internal/app/httpapi -run TestApplyRevision
```

- 测试覆盖：未批准不能重启、批准后可重启、回滚、审计。
- E2E：改 runtime 输出 → 测试 → 应用并重启 → 新 Run 体现变化 → 回滚恢复。

**M6.3 实现记录（2026-12-11）**

- 迁移 `0034_runtime_process_mapping.sql`：`managed_processes.runtime_name` 把控制面的 Runtime 名映射到本机 Runner 规格；新增 `restart_requested_at`、`restart_revision_id` 作为显式重启请求。
- Runner 规格新增 `runtime_name`；`kind: runtime` 未填写时默认取 spec `name`。`runner.example.yaml` 的 `echo-runtime` 映射到 `echo1`。
- 本机批准：
  - 宿主机执行 `levier runner approve <revision-id> --config runner.yaml`，写入共享卷 `data/approvals/<revision_id>.json`（0600）。
  - `levier runner revoke` 删除批准；批准文件不在 workspace 可编辑目录内，Console/Admin API 不能创建。
- `POST /admin/runtimes/{name}/revisions/{id}/apply?restart=true`（rollback 同理）：
  1. 校验批准文件和映射到的 Runner 进程；多个 Runner 时可用 `runner_id=` 选择。
  2. 切换 active revision 元数据，并把 revision id、source hash 写入重启请求。
  3. Runner heartbeat 收到后再次检查本机批准，先 Stop，再把快照 checkout 到 `data/workspaces/<runtime>/current`，最后 Start。
  - 不带 `restart=true` 时仍只切换 active 标记，不复制文件、不重启。
  - checkout 在进程停止后执行，避免 Windows 上运行中的进程锁住 current 目录。
- 审计动作区分 `runtime_revision.apply` / `apply_restart` / `rollback` / `rollback_restart`。
- Console：版本列表显示“本机已批准/待本机批准”，提供“应用并重启”“回滚并重启”；未批准时按钮禁用并提示宿主机命令。

**M6.3 验证记录**

- `go test ./internal/ops/workspace -run TestApprovalAndCheckout`：批准、撤销、checkout、回滚内容。
- `go test ./internal/runner -run TestManagerRestartRequiresApproval`：未批准拒绝、批准后 Stop→Start。
- `go test ./internal/state/runnerstore -run TestSetRestartRequest`：重启请求持久化。
- `go test ./internal/app/httpapi -run TestApplyRevisionRestartRequiresApproval`：403、apply+restart、rollback+restart、workspace checkout。
- 真实 Runner e2e：批准 revision → apply+restart → 进程读取新快照并重启 → rollback+restart 恢复旧内容。

#### M6.4 DB Runtime Studio（历史）

初版把 Runtime 文件存进 PostgreSQL 的 `runtime_projects` / `runtime_files`，提供
创建、编辑和 AI diff。这个方案只适合短暂验证；它把“存储位置”做成了新的 Runtime
类型，和 workspace/revision/apply 没有统一。M6.5 已把事实源切回 workspace，并迁移
旧项目数据；`runtime-projects` API 不再注册。

#### M6.5 Runtime 身份与 Workspace 统一（P0，2026-12-11）

**结果**：Runtime 由 `runtime_name` 唯一标识；控制台创建的 Runtime 直接使用托管
workspace，创建时生成 `runtime.py` 和初始 revision。DB 项目文件迁移到 workspace，
AI 修改也作用于同一个 workspace。

**改动**

- 迁移 `0037_runtimes.sql`：
  - `runtimes`：`runtime_name`、`display_name`、`source_kind`、`execution_kind`、
    `editable`、`entrypoint`、`active_revision_id`、labels、并发上限。
  - `runtime_workspaces`：Runtime 与 workspace kind/root/status 的绑定。
  - 从 `runtime_projects`、`runtime_revisions`、`managed_processes`、`app_bindings`
    回填身份；大小写冲突会让迁移失败并列出冲突名称。
  - 名称使用 `lower(runtime_name)` 唯一索引；创建时再检查在线 daemon 名。
- 新增 canonical store：`internal/state/runtimestore/runtimes.go`。
- 旧 DB 项目迁移：`internal/ops/runtimeimport` 在启动时把 `runtime_files` 写入
  `data/workspaces/<runtime>/current`，创建初始 revision，并标记 `migrated_at`；
  迁移幂等。
- Admin API：
  - `GET/POST /admin/runtimes`
  - `GET/DELETE /admin/runtimes/{name}`
  - `POST /admin/runtimes/{name}/assist`
  - workspace/revision 继续使用 `/admin/runtimes/{name}/workspace` 和
    `/admin/runtimes/{name}/revisions`。
- 创建 Runtime 自动：
  1. 写 canonical identity + workspace binding；
  2. 写入与 `levier runtime init` 相同的 `runtime.py` 与 `RUNTIME_GUIDE.md`；
  3. 生成初始 revision 并设为 active。
- 删除 Runtime 会删除 revision 元数据和 current workspace；内容寻址的 revision
  目录保留给后续 GC。在线 daemon 同名时拒绝删除。
- AI 端点改为 `POST /admin/runtimes/{name}/assist`，读取 workspace 当前文件，
  返回完整内容和 unified diff，不自动保存。
- Console：
  - Runtimes 页使用 canonical Runtime 列表，支持创建、删除、打开 Runtime。
  - Runtime 页复用 workspace 的文件树、编辑、版本、diff、测试、apply/rollback，
    并加入 AI 建议对话框。
  - 旧的 `/runtimes/projects/:name` 和 DB 文件 Studio 已移除。

**验收**

```sh
LEVIER_TEST_POSTGRES=1 LEVIER_TEST_DATABASE_URL=... go test ./internal/state/runtimestore ./internal/ops/runtimeimport ./internal/app/httpapi
cd console && npm run typecheck && npm run test && npm run build
```

- 测试覆盖：canonical 创建/大小写重名、在线 daemon 冲突、workspace 初始文件、
  初始 revision、workspace 编辑、revision/apply 更新 active、AI diff、旧项目迁移。
- 手动：创建 `demo` → 编辑 `runtime.py` → 创建版本 → 应用 → AI 生成/修改 →
  应用并保存。
- Docker 迁移到 37 后，旧 `react1` 项目文件已自动迁移到
  `data/workspaces/react1/current`，并生成 active revision。

**M6.5 验证记录（2026-12-11）**

- `go build ./...`、`go test ./...`（含 PostgreSQL）通过。
- `npm run typecheck`、`npm run test`（48 个用例）、`npm run build` 通过。
- Docker 部署到迁移 37，`levier`/`console` 健康。
- 通过 console 代理实测：创建 `demo`、重复/大小写重名 409、workspace 文件读写、
  revision/apply 更新 canonical active revision、删除后 workspace 移除。
- 浏览器实测：Runtimes 列表、Runtime 页文件编辑、AI diff 对话框、应用并保存。
- AI 流程使用 OpenAI-compatible 假 provider 验证；真实默认 provider 仍按部署配置。

#### M6.6 Runtime 容器执行（P1，2026-12-11）

**结果**：Console 创建的 Runtime 不再只是 workspace；控制面会为它启动一个长期运行的容器，
注册为普通 Runtime daemon。调度、Probe、容量、Run 和 apply/restart 与 echo/react 走同一条链路。

**改动**

- 新增 `internal/ops/runtimecontainer`：
  - 每个 Runtime 一个容器，名称 `levier-runtime-<runtime_name>`。
  - 容器标签：`levier.managed=runtime`、`levier.runtime=<name>`、`levier.revision=<hash>`。
  - `Ensure` / `Stop` / `Restart` / `Status` / `Logs`。
- 复用 `internal/runtime/sandbox` 的 Docker Engine 客户端，新增通用
  `ContainerSpec` / `LaunchContainer` / `ContainerLogs`；沙箱仍保持独立的一次性策略。
- 容器默认值：
  - workspace bind 到 `/workspace`，入口 `python /workspace/<entrypoint>`。
  - 非 root `65534:65534`，只读 rootfs，`/tmp` tmpfs。
  - `cap-drop ALL`、`no-new-privileges`、`ipc none`。
  - 512 MiB、1 CPU、256 PIDs。
  - 只加入 Compose 的 `levier_default` 网络，出站连接 Gateway，无 inbound 端口。
- 运行时进程环境：
  - `LEVIER_MIDDLEWARE_ADDRESS`、`LEVIER_RUNTIME_TOKEN`、`LEVIER_RUNTIME_NAME`、
    `LEVIER_RUNTIME_INSTANCE_ID`、`LEVIER_RUNTIME_MAX_CONCURRENT_RUNS`。
  - 修复了 SDK 无 `runtime.yaml`、仅靠环境变量启动时的 `middleware is required` 和
    数字环境变量解析问题。
- Compose：
  - 新增 `docker-socket-proxy`，只开放 containers/images/volumes/networks 和
    POST/DELETE，不开放 exec/build。
  - `levier` 通过 `tcp://docker-socket-proxy:2375` 访问 Docker。
  - 托管 Runtime 使用 `levier-react-runtime:latest` 作为基础镜像。
- Admin API：
  - `GET /admin/runtimes/{name}/container`
  - `POST /admin/runtimes/{name}/container/start`
  - `POST /admin/runtimes/{name}/container/stop`
  - `POST /admin/runtimes/{name}/container/restart`
  - `GET /admin/runtimes/{name}/container/logs`
- apply/rollback 的 `?restart=true`：
  - `execution_kind=container` 时直接重启托管容器，不需要宿主机批准。
  - `execution_kind=runner` 时保留原 M6.3 的 Runner 批准与重启流程。
- Console Runtime 页新增“容器”面板：状态、revision、启动/停止/重启、日志对话框。
  容器 Runtime 的版本列表不再显示“待本机批准”。

**验证记录**

- `go build ./...`、`go test ./...`、`go vet ./...` 通过。
- `npm run typecheck`、前端测试、`npm run build` 通过。
- Docker 中创建 `container-demo` 后：
  - 容器 `levier-runtime-container-demo` 启动并注册为
    `runtime-container-demo` daemon。
  - `/admin/probes` 报告 online/healthy/capacity 通过。
  - 修改 workspace → 创建 revision → `apply?restart=true`：
    active revision 更新，容器 ID 变化，日志出现新的启动记录。
  - 通过 smoke 脚本向 `container-demo` 提交 Run 并完成：PASS。

**限制**

- 当前是一个 Runtime 一个容器（workspace + runtime 同容器）；workspace 容器与只读
  Runtime 容器拆分、终端、`pip install` 属于 P2。
- 容器依赖基础镜像中已有的 Python 包；安装任意依赖后续需要 lockfile/派生镜像。
- Docker socket proxy 仍需宿主 Docker；生产 compose 默认关闭 Runtime 容器，需显式配置真实
  token 和 host workspace path。

#### M6.7 Workspace 容器与浏览器终端（P2 初版，2026-12-11）

**结果**：每个容器 Runtime 额外有一个 workspace 容器，Runtime 页内可以直接打开 shell，
创建 venv、安装依赖和运行 CLI。Runtime 容器保持只读 rootfs 和非 root 用户。

**改动**

- `runtimecontainer` 新增 workspace 容器：
  - 名称 `levier-runtime-workspace-<runtime>`。
  - workspace bind 到 `/workspace`，以 root 运行以便写入文件；`cap-drop ALL`、
    `no-new-privileges`、只读 rootfs、`/tmp` tmpfs。
  - 通过终端按需启动；删除 Runtime 时一并停止。
- Runtime 容器入口改为：
  - 如果 `/venv/bin/python` 存在且能 `import levier_runtime`，使用 venv；
  - 否则回退到基础镜像的 `python`。
  - 避免空 venv 导致 Runtime 启动失败。
- Docker API 新增 interactive exec：
  - `StartExec` 创建并 hijack `/exec/{id}/start`。
  - 支持 stdin/stdout/stderr、TTY 和窗口 resize。
- Admin WebSocket：
  - `GET /admin/runtimes/{name}/workspace/terminal`
  - 浏览器 → console proxy（注入 Admin token）→ `levier` → Docker exec。
  - 文字帧：`input`、`resize`、`output`。
- Console：
  - 新增 xterm.js `RuntimeTerminal` 组件。
  - 容器 Runtime 页显示“终端”面板，支持重连、resize、清屏。
  - 提示使用 `python -m venv --system-site-packages .venv`，否则需要先安装 SDK 依赖。
- Docker socket proxy 开放 `EXEC=1`，但只允许控制面通过 admin WebSocket 使用。

**验证**

- `go build ./...`、`go test ./...`、`go vet ./...` 通过。
- `npm run typecheck`、前端测试、`npm run build` 通过。
- Docker 实测：
  - 创建 `terminal-demo`，Runtime 容器与 workspace 容器同时运行。
  - 浏览器终端 WebSocket 返回 101，显示 shell prompt。
  - workspace 容器可创建 `.venv`，Runtime 容器能读取/执行 venv。
  - 空 venv 时 Runtime 自动回退系统 Python 并正常注册。
  - `apply?restart=true` 重启 Runtime 容器，daemon 恢复 online/healthy。

**限制**

- workspace 容器和 Runtime 容器仍共享同一个 `current` 目录；Runtime 容器不是只读挂载
  revision，代码修改后仍需 apply/restart。
- 终端目前为 root shell；后续可以改为 workspace 用户 + 文件属主同步。
- 依赖安装没有 lockfile/构建流水线；`pip install` 是开发态行为。
- 外部 Runtime adoption、内置 Runtime clone 尚未实现。

#### M6.8 Runtime 容器只读挂载 active revision（2026-12-11）

**结果**：workspace 容器继续编辑 `current`；Runtime 容器不再挂载可写 `current`，而是只读挂载
active revision 的内容寻址快照。代码修改只有 apply/restart 后才进入运行容器。

**改动**

- `runtimecontainer` 新增 revision resolver：
  - 通过 `runtimes.active_revision_id` 读取 `runtime_revisions.source_hash`。
  - Runtime 容器挂载 `<host_revision_root>/<source_hash>` 到 `/workspace`，`ReadOnly=true`。
- 新增配置：
  - `runtime.host_revision_root` / `LEVIER_RUNTIME_CONTAINER_HOST_REVISION_ROOT`。
  - Compose 映射 `data/revisions`。
- workspace 与 runtime 分工：
  - workspace 容器：`data/workspaces/<runtime>/current`，可写，终端/pip。
  - runtime 容器：`data/revisions/<source_hash>`，只读，运行代码。
- venv 例外：
  - 如果 workspace `current/.venv` 存在，会额外只读挂载到 `/venv`。
  - Runtime 入口优先使用可 import `levier_runtime` 的 venv，否则回退系统 Python。
- 启动/重启流程：
  - apply/rollback 更新 active revision；
  - `Restart` 停止旧 Runtime 容器；
  - 新容器挂载新 revision 的快照启动。
- Runtime 页提示改为“应用并重启会重启托管 Runtime 容器；容器只读挂载 active revision”。

**验证**

- `go build ./...`、`go test ./...`、`go vet ./...` 通过。
- 前端 typecheck/test/build 通过。
- Docker 实测：
  - `revision-demo` 的 Runtime 容器只读挂载 `data/revisions/<source_hash>`。
  - workspace 容器仍挂载 `data/workspaces/revision-demo/current`。
  - 修改 current 文件后，未 apply 的 Runtime 容器内容仍是旧 revision。
  - 创建 revision → `apply?restart=true` 后，新容器挂载新的 source hash。
  - daemon 恢复 online/healthy。

**限制**

- venv 仍是开发态挂载，不是生产依赖构建。
- runtime 容器和 workspace 容器的资源配额相同；后续可以分别配置。

#### M6.9 外部 Runtime 接入与克隆（2026-12-11）

**结果**：在线 daemon 会自动出现在 canonical Runtime 列表；外部 Runtime 可以接入为可编辑
workspace，任意 Runtime（包括内置 echo/react）可以克隆成新的托管 Runtime。

**改动**

- `GET /admin/runtimes` 现在会先把在线 daemon 的 `runtime_name` 观察为 canonical Runtime：
  - `source_kind=external`、`execution_kind=runner`、`editable=false`。
  - `workspace_kind=runner-path`、`workspace_status=missing`。
  - 只补齐缺失身份，不覆盖已存在的 managed Runtime。
- 新增：
  - `POST /admin/runtimes/adopt`：把观察到的 Runtime 标记为可编辑，绑定
    `managed-root` workspace；若 workspace 已有文件则创建初始 revision。
  - `POST /admin/runtimes/{name}/clone`：创建新的托管 Runtime。
    - 源 Runtime 可编辑：复制其 workspace 源文件。
    - 源 Runtime 只读/内置：写入与 `levier runtime init` 相同的 `runtime.py` 与 `RUNTIME_GUIDE.md` 模板。
    - 克隆后创建初始 revision，容器执行启用时自动启动容器。
- Console Runtimes 页：
  - 顶部新增“接入 Runtime”对话框。
  - 只读 Runtime 行显示“接入”。
  - 所有 Runtime 行显示“克隆”按钮。
  - 克隆/接入成功后刷新列表。

**验证**

- `go build ./...`、`go test ./...`、`go vet ./...` 通过。
- 前端 typecheck、10 个 Runtimes 页用例、构建通过。
- Docker 实测：
  - `GET /admin/runtimes` 自动出现 `echo1`，`editable=false`。
  - `POST /admin/runtimes/echo1/clone` 创建 `echo-copy`：
    - 模板写入成功；
    - 容器启动；
    - daemon online/healthy。
  - `POST /admin/runtimes/adopt` 创建 `adopt-demo`：
    - `editable=true`、`workspace_kind=managed-root`；
    - workspace 目录创建成功。
  - 测试 Runtime 和容器已清理。

**限制**

- 接入不会自动复制外部 Runtime 的源码；它只是把已有 workspace 绑定为可编辑。
- 内置 Runtime 没有源码快照，克隆会生成模板而不是原样复制。
- 外部宿主路径 adoption 尚未支持；后续需要受控的 workspace agent 或挂载路径配置。

#### M6.10 容器状态与 Reconcile（2026-12-11）

**结果**：Runtime/workspace 容器的期望状态持久化；控制面启动和周期 sweep 会重建缺失容器、
停止已标记 stopped 的容器，并清理不在 canonical Runtime 中的孤儿容器。

**改动**

- 迁移 `0038_runtime_containers.sql`：
  - `runtime_name + role` 主键，`role` 为 `runtime` / `workspace`。
  - `desired_state`：`running` / `stopped`。
  - `container_id`、`revision_id`、`actual_state`、`last_error`、`updated_at`。
  - Runtime 删除时级联删除。
- `runtimecontainer.Manager`：
  - `Ensure` / `Stop` / `EnsureWorkspace` / `StopWorkspace` 同步 desired/actual state。
  - `Ensure` 检查运行中容器的 `levier.revision` 标签；revision 不匹配时自动重建。
  - `Reconcile`：
    1. 读取 `runtime_containers` 和 canonical Runtimes；
    2. 对缺失状态行的现有容器按当前状态“收养”；
    3. 删除 Runtime 已不存在的容器和状态行；
    4. 按 desired_state 重建/停止 runtime 和 workspace 容器；
    5. 清理未知 label / 未知 Runtime 的孤儿容器。
  - `RunReconciler` 启动时立即执行一次，之后每 30 秒执行。
- `cmd/levier/main.go` 启动 reconcile goroutine；HTTP 关闭时取消。
- Docker client：
  - `Inspect` 返回容器 labels。
  - `ListByLabel` 支持按任意 managed label 列出容器。

**验证**

- `go build ./...`、`go test ./...`、`go vet ./...` 通过。
- Docker 实测：
  - 创建 `reconcile-demo` 后 `runtime_containers` 记录
    `desired_state=running`、`actual_state=running`。
  - `docker rm -f` 删除 Runtime 容器后，30 秒内自动重建并恢复 daemon online/healthy。
  - 手动创建一个 `levier.runtime=ghost-runtime` 的孤儿容器，30 秒内被清理。
  - `POST /container/stop` 后 desired_state 变为 stopped，reconcile 不会重启。
  - 删除 Runtime 后状态行级联删除。
  - 原有 echo smoke：PASS。

**限制**

- 状态收敛是单控制面进程内的 goroutine；多控制面需要租约或 leader election。
- 没有独立的容器日志持久化；日志仍按需从 Docker 读取。

#### M6.11 Workspace 空闲回收与资源配额（2026-12-11）

**结果**：Workspace 容器在无终端活动一段时间后自动停止；Runtime 与 workspace 容器可以使用
不同的 CPU/内存/PID 配额。

**改动**

- 迁移 `0039_runtime_container_idle.sql`：
  - `runtime_containers.last_used_at`。
  - `(role, last_used_at)` 索引。
- 状态 API：
  - `TouchContainerState` 更新 workspace 最近活动时间。
  - `runtimecontainer.TouchWorkspace` 在终端连接和每次输入时调用。
- Reconcile：
  - Workspace `desired_state=running` 且超过 `workspace_idle_timeout` 未使用时，
    自动 `StopWorkspace`，desired_state 变为 stopped。
  - Runtime 容器不参与空闲回收。
- 配置：
  - `runtime.workspace_memory_bytes` 默认 1 GiB；
  - `runtime.workspace_nano_cpus` 默认 1 CPU；
  - `runtime.workspace_pids_limit` 默认 256；
  - `runtime.workspace_idle_timeout` 默认 30m，0 表示关闭。
- 对应 `LEVIER_RUNTIME_CONTAINER_WORKSPACE_*` 环境变量。

**验证**

- `go build ./...`、`go test ./...`、`go vet ./...` 通过。
- 单元测试：reconcile 会将超过空闲阈值的 workspace 状态改为 stopped 并删除容器。
- Docker 实测：
  - Runtime 容器内存 512 MiB，workspace 容器内存 1 GiB。
  - 终端连接/输入后 `last_used_at` 更新。
  - 手动把 `last_used_at` 改为 2 小时前，30 秒 sweep 后 workspace 容器停止，
    desired/actual 均为 stopped；Runtime 容器保持 running。
  - 测试 Runtime 和容器已清理。
- 原有 echo smoke：PASS。

**限制**

- 空闲回收粒度是 reconcile interval（30 秒）。
- Workspace 容器停止后再次打开终端会重新创建。
- 多控制面仍需要 leader election。

#### M6.12 受控宿主路径导入（2026-12-11）

**结果**：管理员可以把 allowlist 宿主目录导入为新的 managed Runtime，而不是做实时
bind mount。导入后源码进入 managed workspace，继续使用 revision、终端和容器流程。

**改动**

- 配置：
  - `runtime.import_roots` / `LEVIER_RUNTIME_CONTAINER_IMPORT_ROOTS`。
  - Compose 把 `./data/imports` 只读挂载到 `/data/imports`，并默认作为导入根。
- 新增 `POST /admin/runtimes/import`：
  - `source_path` 必须位于 allowlist 根下，且不能是根目录本身；
  - 复制 UTF-8 文本文件到 `data/workspaces/<name>/current`；
  - 跳过隐藏文件、`.git`、`.venv`、`node_modules` 等生成目录、符号链接和二进制文件；
  - 创建 canonical Runtime、初始 revision；容器执行开启时启动容器；
  - 返回 `{runtime, imported_files, skipped_files}`。
- Console Runtimes 页新增“导入 Runtime”对话框。
- `workspace.IsIgnoredName` 统一导入时的忽略规则。

**验证**

- `go build ./...`、`go test ./...`、`go vet ./...` 通过。
- 单元测试：
  - allowlist 内通过、根目录/外部路径拒绝；
  - 文本文件复制、`.git`/二进制跳过。
- HTTP 测试：
  - 201 导入并创建 active revision；
  - 未配置导入根时返回 501；
  - 外部路径返回 400。
- 前端 typecheck、11 个 Runtimes 页用例通过。
- 原有 echo smoke：PASS。

**限制**

- 导入是快照复制，不会持续同步外部目录；需要重新导入或后续显式 sync。
- 非 UTF-8/二进制文件会跳过，超大文件/总量仍受 workspace 限制。
- 宿主路径实时 bind mount 仍不支持，也不建议作为默认模式。

---

### M6.13 GUI 配置面与连接面（Models / Pairs）

**结果**：GUI 新增 Models 页面和 Pairs 页面。Pair 成为可编辑的 App↔Runtime 路由对象；
默认绑定继续作为 fallback，Run 没有显式 runtime 时会优先从健康、有容量的 pair 中选择。

**改动**

- 迁移 `0040_app_runtime_pairs.sql`：
  - `app_runtime_pairs(pair_id, app_id, tenant_id, runtime_name, weight, enabled, ...)`。
  - `UNIQUE(app_id, runtime_name)`。
- `register.Registry`：
  - `UpsertAppRuntimePair` / `ListAppRuntimePairs` / `GetAppRuntimePair` / `DeleteAppRuntimePair`。
- Admin API：
  - `GET/POST /admin/pairs`
  - `DELETE /admin/pairs/{pair_id}`
  - `POST /admin/pairs/{pair_id}/probe`
- Run 路由：
  - 显式 `runtime_name` 优先；
  - 否则如果 App 有启用且健康的 pair，按 weight + 可用容量选择；
  - 没有可用 pair 时回退 `app_bindings` 默认绑定。
- Console：
  - 新增 Models 页面：provider 列表、创建/编辑、secret、检查、默认标记。
  - 新增 Pairs 页面：连接矩阵、候选路由表、添加 pair、删除、Probe、测试 Run。
  - Apps 页面新增“注册 App”向导，创建后一次性展示 App ID 和 API key。
  - 导航新增 Pairs 和 Models。

**验证**

- `go build ./...`、`go test ./...`、`go vet ./...` 通过。
- 前端 typecheck、Pairs/Models 页面用例、构建通过。
- Docker 实测：
  - 为 `counter-agent` 创建到 `echo1` 的 pair（weight=3）；
  - Pair probe 返回 `ok=true`；
  - 不传 `runtime_name` 提交 Run，路由到 `echo1` 并 completed；
  - Pairs 页面“测试”提交 Run，状态 completed 并显示 Run 链接；
  - Apps 页面注册 App 后一次性显示 API key；
  - 删除 pair 后列表清空。
- 浏览器实测 Pairs 矩阵、Models 列表、Pair 测试 Run、App 注册对话框无 console error。

**限制**

- 当前 Pair 页面是矩阵/表格，不是拖拽图。
- App 注册向导只生成凭据，不负责启动外部 App。

---

### M6.14 GUI 可观测性（Metrics / Traces）

**结果**：GUI 可以直接查看控制面指标，并按 `trace_id` 聚合 Run 与日志。

**改动**

- Run 列表新增 `trace_id` 过滤（`GET /admin/runs?trace_id=...`）。
- Console：
  - 新增 Metrics 页面：读取 `/metrics`，展示关键 KPI、指标族和原始样本，每 10 秒刷新。
  - 新增 Traces 页面：按 `trace_id` 查询 Run，切换 Run 查看日志，并跳转 Run 时间线。
  - 导航新增 Metrics 和 Traces。
  - Metrics 页面路由使用 `/observability`，避免与原始 `/metrics` 端点冲突。

**验证**

- `go build ./...`、`go test ./...`、`go vet ./...` 通过。
- 前端 typecheck、Metrics/Traces 页面用例、构建通过。
- Docker 实测：
  - Metrics 页面读取控制面 `/metrics` 并渲染 KPI 与指标族；
  - Traces 页面按 trace_id 查询 Run，并显示该 Run 日志。
- 浏览器实测 Metrics 页面无 console error，导航与图表正常。

**限制**

- Traces 页面依赖 Run 的 `trace_id` 过滤；跨服务 span 级链路尚未接入。
- Local Tools 页面尚未实现。

---

### M6.15 Pair 编辑与一键启动

**结果**：Pair 不再只能添加/删除；可以编辑权重、启用/停用，并且能从 Pair 页一键启动
容器 Runtime、等待 daemon 健康、执行 Probe，再提交测试 Run。

**改动**

- `PUT /admin/pairs/{pair_id}`：
  - 部分更新 `weight`、`enabled`。
  - 未传字段保持不变。
- `register.Registry` 新增 `UpdateAppRuntimePair`。
- Console Pairs 页面：
  - Pair 列表新增启用开关和编辑对话框。
  - 停用的 Pair 在连接矩阵中显示为“已停用”，路由自动跳过。
  - 新增“启动”流程：
    1. 容器 Runtime 调用 `POST /admin/runtimes/{name}/container/start`；
    2. 轮询容器状态直到 running；
    3. 轮询 daemon 直到健康且有可用容量；
    4. 调用 Pair Probe；
    5. Probe 通过后可直接打开测试 Run。
  - 测试 Run 新增“按 Pair 路由选择 Runtime”模式：不传 `runtime_name`，
    由控制面按权重和容量选择，并显示实际落到的 Runtime。
- 当前权重语义仍是“高权重优先，没容量才使用低权重”，不是按比例分流。

**验证**

- `go test ./internal/state/register -run TestAppRuntimePairs` 通过。
- `go test ./internal/app/httpapi -run TestRuntimePairAPI` 通过。
- 前端 typecheck 和 Pairs 页面用例通过。
- 浏览器实测待 Docker 部署后执行。

**限制**

- 非容器 Runtime 的“启动”只做健康等待和 Probe，不启动 Runner 进程。
- Probe 通过不代表模型一定能返回结果；实际执行仍以测试 Run 为准。

---

### M6.16 App / Runtime / MCP 管理闭环

**结果**：App 可以轮换 key、启用/禁用、在无 Run 历史时删除；Runtime 可以编辑显示名、
说明、最大并发和 labels；MCP Server 可以在 GUI 中增删改并读取配置。

**改动**

- App：
  - `PUT /admin/apps/{app_id}/status`：`active` / `disabled`；禁用后 API key 不再能认证。
  - `DELETE /admin/apps/{app_id}`：仅允许没有 Run 历史的 App；有历史返回 `APP_HAS_RUNS`，
    提示改用禁用。
  - Console 操作列：轮换 API key（一次性展示）、启用/禁用、删除。
- Runtime：
  - `PATCH /admin/runtimes/{name}`：部分更新 `display_name`、`description`、
    `max_concurrent_runs`、`labels`。
  - Console Runtime 列表新增“编辑元数据”对话框；labels 使用每行 `key=value`。
- MCP：
  - `GET /admin/mcp/{name}`：返回管理端编辑所需的 connection descriptor。
  - Console 新增添加/编辑/删除 MCP Server 对话框；被 App 引用时支持二次确认强制删除。
  - 配置提示使用 `${secret:name}` 占位符，不直接写入密钥。

**验证**

- Go：`go build ./...`、`go vet ./...`、`go test ./...` 通过。
- 前端：typecheck、64 个用例、build 通过。
- 浏览器实测：
  - 创建临时 App → 禁用/启用 → 轮换 key 并一次性展示 → 删除；
  - 创建临时 Runtime → 修改显示名/并发/labels → 删除；
  - 编辑 `mcp-echo` 读取配置；创建临时 MCP → 删除。
- 无 console error。有 Run 历史的 App 删除返回 409。

**限制**

- App 删除不是软删除；有 Run 历史时只能禁用，避免丢失审计和 Run 关联。
- MCP 配置会返回给已认证管理员用于编辑；配置中应使用 secret 占位符，不存放裸密钥。
- Runtime labels 目前是简单 `key=value` 文本，不是键值编辑器。

---

### M6.17 AI 解释失败 Run 与审计日志

**结果**：失败 Run 可以用默认模型生成结构化解释；高危管理操作写入持久化审计表，
并可在 Audit 页面按动作、目标、操作者过滤。

**改动**

- AI 解释：
  - `POST /admin/assistant/explain`：输入 `run_id`，聚合 Run 元数据、事件、
    工具调用和平台日志。
  - `assistant.ExplainRun` 使用默认模型 provider，提示词要求严格 JSON：
    `explanation`、`likely_cause`、`next_steps[]`、`citations[]`。
  - 事件 payload、工具错误和日志属性先做脱敏（api_key/token/secret/password/
    authorization），再进入提示词。
  - Run 详情页在 `failed`/`timeout` 时显示“AI 解释”按钮，结果只读展示。
- 审计：
  - 迁移 `0041_audit_log.sql`：`audit_log` 表记录动作、目标、操作者、
    来源 IP、request_id 和 detail JSON。
  - `internal/state/auditstore` 提供 `Append` / `List`。
  - `logAdminAction` 同时写进程日志和审计表；已覆盖 App、Binding、Pair、
    Runtime、Revision、Model Provider、MCP、Run cancel/resume、进程启停等操作。
  - `GET /admin/audit` 支持 action/target_type/target_id/actor/since/limit 过滤。
  - Console 新增 Audit 页面和导航。

**验证**

- Go：`go build ./...`、`go vet ./...`、全量 `go test ./...` 通过。
- 前端：typecheck、67 个用例、build 通过。
- 单元测试：
  - `assistant.ExplainRun` 覆盖 JSON 解析、文本降级和脱敏；
  - HTTP explain 成功/未配置路径；
  - audit store 写入/过滤；
  - `logAdminAction` 的 actor、target、request_id 和 detail。
- 浏览器实测：
  - App 创建/禁用后，Audit 页面出现 `app.create`、`app.status`；
  - 失败 Run 的 AI 解释对话框能展示后端错误；
  - 当前 DeepSeek 账户余额不足，真实 provider 返回 402，API 映射为 502。

**限制**

- AI 解释依赖默认模型 provider 的可用额度和网络；失败时只返回通用错误，
  详细原因保留在控制面日志。
- 审计写入失败不会阻塞主操作，只记录 WARN。
- Audit 页面当前按最新 N 条展示，没有游标分页。

---

### M6.18 Tools 目录

**结果**：Console 新增 Tools 页面，可以查看 App 本地工具和全局工具目录，包括 schema、
超时、版本、审批策略和 App 归属。

**改动**

- `register.Registry.ListTools`：返回 local/global 工具，关联 App 名称，
  不返回 executable config。
- `GET /admin/tools`：
  - `scope=local|global`；
  - `app_id=` 过滤；
  - 返回 `tool_id, scope, app, name, description, schema, timeout_ms,
    executor_ref, acl, approval, version, created_at, updated_at`。
- Console：
  - 新增 Tools 页面和导航；
  - 默认显示 Local 工具，可切换 Global/全部；
  - 按 App 过滤、按名称/说明搜索；
  - schema 可展开查看；
  - 显示“需人工批准”标记。

**验证**

- `go test ./internal/state/register -run TestListTools` 通过。
- `go test ./internal/app/httpapi -run TestAdminToolsList` 通过。
- 前端 typecheck、Tools 页面用例、build 通过。
- Docker 实测：
  - `counter-agent` 的 3 个本地工具正常显示；
  - 全局工具 `ping_service` 显示“需人工批准”；
  - schema 展开正常；无 console error。

**限制**

- Tools 页面只读；本地工具仍由 App WebSocket hello 或 App API 写入。
- 全局工具的 executor/config/ACL 编辑界面尚未提供。
- `config_json` 不返回给浏览器，避免执行配置泄露。

---

### M7 AI 辅助

**结果**：失败 Run 可以“解释”；Runtime 编辑器可以“生成待确认的改动”。

#### M7.1 解释失败 Run

**改动**

- `POST /admin/assistant/explain`：输入 `run_id`，读取 timeline + 日志 + 配置，调用全局模型 provider。
- 返回 `{explanation, likely_cause, next_steps[], citations[]}`。
- Prompt 经过脱敏；不包含密钥。
- 前端 Run 详情页“Explain”按钮；结果只读展示。

**验收**

```sh
go test ./internal/ops/assistant -run TestExplain
```

- 假 provider：返回固定解释；断言 prompt 不含 secret；超时/上游错误处理。
- 手动：对一个失败 Run 生成解释。

#### M7.2 生成 Runtime 改动

> 已由 M6.5 的 `POST /admin/runtimes/{name}/assist` 提供初版：读取 workspace 当前文件，按目标逻辑返回完整文件与 unified diff，确认后才保存。原计划的 `revision_id` 版本化建议在宿主机工作区流程中仍可作为后续增强。

**改动**

- `POST /admin/assistant/suggest`：输入 `runtime_name`、`revision_id`、`goal`。
- 返回 `{summary, diff, warnings[]}`；**不自动应用**。
- 前端在编辑器里展示 diff，用户确认后走 M6.1 的保存流程。
- 不允许 AI 读密钥；不允许 AI 调用运维写接口。

**验收**

```sh
go test ./internal/ops/assistant -run TestSuggestDiff
```

- 测试覆盖：diff 解析、非法 diff 拒绝、脱敏、超时。
- 手动：让 AI 加一行日志，确认后保存为草稿，再走沙箱测试。

---

### M8 一键启动与安全收口

**结果**：`./start.sh` 从零到可用；审计、保留期、安全检查全部到位。

> 统一说明（2026-12-18）：本地栈逻辑已全部并入 `levier up/down/logs/ps`；`start.sh`/`start.ps1` 现为薄包装，只定位或构建 `bin/levier` 并转发参数。下文为 M8.1 初始交付记录，当前行为以 `levier` CLI 与站点文档为准。

#### M8.1 `start.sh` / `start.ps1`

**结果**：源码 checkout 可以直接从零启动本地栈，Windows 与 Linux/macOS 使用各自的脚本入口。

**改动**

- 根目录新增：
  - `start.sh`：POSIX shell，适用于 Linux、macOS、WSL、Git Bash。
  - `start.ps1`：Windows PowerShell 5.1+。
- 默认流程：
  1. 检查 Docker、Compose、curl、Compose 文件。
  2. 检查 `3520/3521/3522/3523` 端口；已有 console 时跳过，支持幂等重启。
  3. 创建 `data/` 目录。
  4. 生成或补齐 `.env`：
     - `POSTGRES_PASSWORD`
     - `LEVIER_ADMIN_TOKEN`
     - `LEVIER_CONSOLE_TOKEN`
     - `LEVIER_RUNNER_TOKEN`
     - `LEVIER_RUNTIME_TOKEN`
     - 不覆盖已有值，不打印 secret。
     - 已有 `pgdata` 时保留原数据库密码；不匹配则拒绝启动。
  5. 仅在镜像缺失或显式 `--build` 时构建。
  6. `docker compose up -d --wait`，然后等待 `http://127.0.0.1:3521/readyz`。
  7. 可选 `--demo` 初始化 counter-agent 并启动 agent 容器。
  8. 可选 `--mode host` 启动宿主机 `levier runner`。
  9. 打开浏览器并打印下一步；`--no-open` 可关闭。
- 支持命令：
  - `up`（默认）
  - `down`
  - `status`
  - `logs [-f]`
  - `reset --yes`
- 支持模式：
  - `containers`：Compose 内置 react/echo/mcp runtime。
  - `host`：只启动核心服务，使用 `runner.yaml` 的宿主机 specs。
- 安全：
  - `.env` 权限 0600。
  - 拒绝 `change-me` / `admin-change-me` 等弱 token，除非 `--allow-weak-secrets`。
  - Admin API 仍只发布到 loopback。
  - 不自动生成 `runner.yaml`，不绕过本机批准。
  - 失败不自动 down，保留现场并打印 compose ps/logs。

**验收**

```sh
./start.sh --dry-run
./start.sh --no-open
./start.sh          # 第二次应快速通过
./start.sh status
./start.sh down

# Windows
.\start.ps1 -DryRun
.\start.ps1 -NoOpen
.\start.ps1 status
.\start.ps1 down
```

- 从 `docker compose down` 后重新启动成功。
- 已有 pgdata 时不会错误轮换数据库密码。
- 端口占用、Docker 未启动、弱 token 给出可执行错误。
- `--mode host` 不启动 echo/react 容器。
- 浏览器拿不到 Admin token。

**限制**

- `start.sh` / `start.ps1` 现在只调用 `levier`；Windows 路径处理（host workspace/revision 根目录）由 CLI 传给 Compose。
- Host runner 模式需要已有 `runner.yaml` 和本机批准 specs。
- `reset` 会删除 named volumes，必须显式 `--yes`/`-Yes`。

#### M8.2 审计日志

**改动**

- 迁移 `0031_audit_log.sql`：`audit_log(id, at, actor_ip, actor_nickname, action, target_type, target_id, request_id, detail_json)`。
- 高危端点写审计：绑定、apply/rollback、start/stop、cancel/resume、secret 写入、MCP 增删、App 创建/轮换。
- 只信任 `X-Console-Token` 匹配的 actor 头。
- 前端 Audit 页：按动作/目标/时间过滤。

**验收**

```sh
go test ./internal/app/httpapi -run TestAudit
```

- 测试覆盖：写审计、伪造头拒绝、无 token 拒绝、查询过滤。
- 手动：改一次绑定，审计页出现 IP + 昵称 + 动作。

#### M8.3 30 天保留期

**改动**

- 扩展 `internal/ops/maintenance`：runs、events、logs、revisions 的 30 天清理；默认 dry-run。
- 日志文件与 `log_segments` 同步删除。
- 测试用假时钟，不依赖真实等待。

**验收**

```sh
go test ./internal/ops/maintenance -run TestConsoleRetention
```

- 测试覆盖：边界日期、dry-run、真删、日志索引一致。
- 手动：`levier maintenance prune --dry-run` 显示将要删除的数量。

#### M8.4 安全与端到端收口

**改动**

- 新增 `tests/e2e/console_security.py`：
  - 直接访问控制面 Admin API 应失败（默认绑定）。
  - 跨站 POST 到 console 应 403。
  - 响应和前端 bundle 不含 admin token。
  - 密钥接口只返回“已配置”。
  - 路径穿越、未批准 revision 重启、未批准进程规格都应拒绝。
- `make console-security`。

**M8.4 实现记录（2026-12-13）**

- `tests/e2e/console_security.py` 使用 Python 标准库，对已部署的 console/control plane 做只读检查。
- `make console-security` 自动从 `.env` 读取 `LEVIER_ADMIN_TOKEN`，不打印 token。
- 覆盖 30 项检查：
  - Console CSP、`X-Frame-Options`、无 wildcard CORS。
  - Admin token 不出现在 index、JS bundle、`/meta`、`/status`、`/admin/*` 响应。
  - Admin API 仅 loopback；未认证、伪造 console 头、legacy bearer 都被拒绝。
  - Admin API 不能从本机 LAN IP 连接。
  - 跨站 POST 到 console 返回 403。
  - Model provider 列表不返回 secret 值；MCP list/detail 不返回裸 secret。
  - workspace `../`、绝对路径、编码穿越都被拒绝。
  - 未批准 revision 的 `apply?restart=true` 返回 `REVISION_NOT_APPROVED`。
  - 未知/未批准 managed process 启动被拒绝。
- 失败项会打印检查名、实际响应和修复建议。
- 当前实测：`console security: PASS (30 checks, 0 skipped)`。

**限制**

- LAN 暴露检查使用本机非 loopback IPv4；IPv6 和防火墙策略不在脚本范围内。
- 密钥检查是只读的，不会创建临时 provider 或写入 secret。
- 未批准 revision 检查只使用已存在的 `approved=false` revision；没有则跳过。
- 浏览器端 localStorage/DevTools 检查不在脚本范围内，bundle 泄漏已覆盖。

**验收**

```sh
make console-security
make console-smoke
make lint
```

- 全部通过；失败项打印修复建议。

---

## 3. 测试矩阵

| 层 | 命令 | 覆盖 |
|---|---|---|
| Go 单元 | `go test ./...` | 代理、timeline、probe、runner、MCP check、assistant |
| Go + PostgreSQL | `LEVIER_TEST_POSTGRES=1 go test ./...` | binding、revisions、audit、retention |
| 契约 | `make contract-check` | 现有协议不回归 |
| 前端 | `cd console && npm test` | 页面、状态、图、diff |
| 前端构建 | `make console-build` | 静态资源可构建 |
| 冒烟 | `make console-smoke` | 真实栈 + 代理 + 只读 API |
| 端到端 | `make console-e2e` | 浏览器 golden path（可选 Playwright） |
| 安全 | `make console-security` | Origin、token、脱敏、路径穿越、批准闸门 |
| 全量 | `make lint && make test && make console-test` | 回归 |

原则：

- 每个新端点至少一个 HTTP 测试。
- 每个数据库变更至少一个 Postgres 测试。
- 每个页面至少一个 loading/empty/error/正常态测试。
- 每个安全不变量至少一个负向测试。
- E2E 只覆盖黄金路径，不追求覆盖率。

---

## 4. PR 切分与提交顺序

建议每个子步骤一个 PR，按顺序合并：

1. `docs/adr/0007-console.md` + 本文（范围冻结）。
2. `console-proxy`：`levier console` + 代理测试。
3. `console-ui-shell`：SPA 外壳 + 四个只读页 + Vitest。
4. `timeline-api`：Aggregation + 测试。
5. `timeline-ui`：Run 详情 + 时间线。
6. `platform-logs`：日志环 + 日志页。
7. `app-bindings`：迁移 + store + API。
8. `run-binding-resolution`：Run 默认目标。
9. `pairing-ui`：选择器 + 关系图。
10. `probe-api` + `probe-ui`。
11. `mcp-check`。
12. `runner-register`。
13. `runner-reconcile`。
14. `runner-logs`。
15. `managed-app`。
16. `runtime-workspace`。
17. `runtime-sandbox`。
18. `runtime-apply-rollback`。
19. `assistant-explain`。
20. `assistant-suggest`。
21. `start-script`。
22. `audit-log`。
23. `retention`。
24. `console-security`。

每个 PR 的合并条件：

- 本文对应步骤的验收命令通过。
- 无新增未脱敏的日志/响应。
- 新增端点有 OpenAPI 或契约说明。
- 新增表有迁移和 Postgres 测试。
- 前端改动有 Vitest；关键路径有 E2E 或冒烟。

---

## 5. 安全闸门（必须实现，不是可选）

1. **Admin API 绑定**：默认 `127.0.0.1`；容器部署时只绑内部网络，不 publish 到宿主机。
2. **代理认证**：`levier console` 注入凭据；浏览器无 token；`X-Console-Token` 只允许代理使用。
3. **Origin/CSRF**：非 GET 必须校验来源；否则代理注入的凭据会被跨站请求借用。
4. **进程启动白名单**：Runner 只接受本机批准的启动规格；页面不能提交任意命令。
5. **代码应用批准**：Sandbox 测试可远程发起；应用新代码到宿主机 Runtime 必须本机批准。
6. **路径穿越**：工作区文件 API 规范化路径，拒绝 `..`、绝对路径、符号链接逃逸。
7. **密钥边界**：只写不读；日志/事件/错误/AI prompt 全部脱敏。
8. **审计**：高危写操作记录 IP + 昵称 + 动作 + 目标 + 时间；昵称是自填，不作为强身份。
9. **资源限制**：沙箱 CPU/内存/PID/超时/网络策略；日志和 revision 有大小上限。
10. **保留期**：30 天后清理 runs、events、logs、revisions；默认 dry-run。

---

## 6. 风险与回滚

| 风险 | 影响 | 缓解 |
|---|---|---|
| 局域网无登录 + 进程控制 | 远程代码执行 | 启动白名单 + 本机批准；读写分级；审计 |
| 代理成为信任边界 | 凭据被借用 | `X-Console-Token`、Origin/CSRF、Admin API 不发布 |
| 日志量过大 | 磁盘/查询变慢 | 文件分片、索引、30 天保留、单条截断 |
| 沙箱逃逸 | 宿主被影响 | 非 root、只读 FS、无网络、资源限制、E2E 加固 |
| 版本漂移 | 前端/后端不匹配 | OpenAPI 类型生成、`/meta` 版本、契约测试 |
| 在线编辑误操作 | 线上 Runtime 坏掉 | 草稿 + diff + 沙箱 + 本机批准 + 一键回滚 |
| 迁移失败 | 控制面不可用 | 只加表/列、向前兼容；迁移前备份；`migrate status` 检查 |

回滚策略：

- 代码回滚：每个 PR 独立，可单独 revert。
- 数据回滚：新增表/列不删除旧结构；保留期清理默认 dry-run。
- Runtime 回滚：保留不可变 revision，切回上一个 revision 并重启。
- 配置回滚：绑定、模型、MCP 的写操作都有审计，可按审计恢复。

---

## 7. v1 明确不做

- 登录、SSO、多用户角色、多团队隔离（只预留结构）。
- 灰度、权重、按比例分流。
- 一次请求广播到多个 Runtime。
- 管理容器或远程集群里的 App/Runtime。
- 生成 App 代码、托管 App、在线编辑 App。
- 本地工具执行。
- 分布式跨服务追踪（只做“一次运行的完整链路”）。
- 查看密钥明文、AI 自动应用改动。
- 日志搜索平台、历史指标趋势。

---

## 8. 第一周可直接开工的 5 个 PR

1. **ADR + 本计划**：冻结范围、边界、安全不变量。
2. **`levier console` 代理**：静态资源 + 反向代理 + 注入凭据 + Origin 校验 + Go 测试。
3. **只读 SPA 外壳**：Overview/Apps/Runtimes/Runs + Vitest + 构建进二进制。
4. **`/admin/runs/{id}/timeline`**：聚合事件 + 工具调用 + Postgres/HTTP 测试。
5. **Run 详情页**：时间线 + 取消二次确认 + 冒烟脚本。

完成这 5 个 PR 后，应该能做到：

```sh
./start.sh
# 打开 http://<host>:3521
# 看到所有 App / Runtime / Run
# 点开一个 Run，定位失败步骤
# 不需要敲任何 CLI
```

这就是 M1–M2 的最小可用版本，也是后续配对、probe、托管的稳定地基。
