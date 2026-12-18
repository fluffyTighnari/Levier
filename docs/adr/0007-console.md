# ADR-0007：独立 console 进程与 Material 控制台

| 项目 | 内容 |
|---|---|
| 状态 | 已决定 |
| 日期 | 2026-12-10 |
| 决策者 | middleware 项目 |
| 关联 | `docs/guides/CONSOLE.md`、`docs/specs/ARCHITECTURE.md`、ADR-0006 |

---

## 1. 背景

`docs/guides/CONSOLE.md` 规划的 console 需要同时满足三件事：

1. 浏览器通过局域网页面看 Run、App、Runtime 和后续的绑定 / probe / 托管进程 / Runtime 编辑；
2. 浏览器永远拿不到 Admin token；
3. console 与控制面可以分开部署，控制面 Admin API 不直接暴露给局域网。

LoopForge 的架构形态提供了可借鉴的模式：依赖检查启动脚本、console 与控制面前后端分离、工作区使用持久化存储卷。视觉上不复制 LoopForge；外观采用 Material 风格参考（`C:\Users\lilex\design.md`），紫色在 Material Violet `#6200ee` 基础上提亮为 `#7c4dff`。

## 2. 决定

### 2.1 console 是独立监听

- `levier console` 是 `levier` 的子命令，但与 `levier serve` 分离运行。
- console 监听自己的地址（默认 `127.0.0.1:3000`），只向控制面发起请求。
- SPA 以同源方式请求 `/admin/*`、`/status`、`/healthz`、`/readyz`、`/metrics`、`/meta` 和后续明确需要的前端 API。
- 代理在服务端注入 `Authorization: Bearer <admin token>`；浏览器传入的 `Authorization`、`Cookie`、`X-Console-*` 和转发头全部剥离。
- 非 GET/HEAD 请求校验 `Origin`/`Referer`。跨站、`Origin: null`、`Sec-Fetch-Site: cross-site` 返回 403。
- 代理可附带 `X-Console-Token`；控制面只有配置了相同 token 时才信任 actor 元数据。M1 只读尚且不依赖 actor，M3 的绑定审计前必须落地。

### 2.2 SPA 构建与嵌入

- 前端位于 `console/`，使用 Vite + React + TypeScript。
- UI 使用 MUI 9，组件外观按 Material 规范覆写；不直接使用 MUI 默认主题。
- 视觉 token：
  - 主色 `#7c4dff`，hover `#6a3ff0`，浅底 `rgba(124,77,255,0.08)`；
  - 次色 teal `#03dac6`，错误 `#ff0266`，成功 `#00c853`，警告 `#ffde03`，严肃警告 `#c12700`；
  - 8dp 网格，卡片 / 按钮 / 输入 4px 圆角，FAB 999px；
  - 层级靠 elevation 阴影，不靠边框；
  - Roboto + 系统中文字体回退；标签 12px / 500 / 0.08em；
  - 动效 250ms `cubic-bezier(0.4, 0, 0.2, 1)`，按钮按下 `scale(0.98)`，卡片 hover 提升 elevation，全部遵循 `prefers-reduced-motion`。
- `make console-build` 输出到 `internal/console/dist`；`make build` 在 dist 存在时自动加 `consoleembed` 构建标签。干净检出没有 dist 时仍能构建，并服务占位页。

### 2.3 工作区存储卷

后续 M5/M6 的 runtime 工作区沿用 LoopForge 的“持久卷 + 容器只出不进”模式：

```text
data/
  workspaces/<runtime_name>/current/   # 可编辑工作区
  revisions/<source_hash>/             # 不可变快照
  logs/<date>/<source>.log             # 控制面 / App / Runtime 日志
```

- 这三个目录由宿主机持久卷提供，control plane、runner 和 console 通过挂载共享。
- 容器内不保存唯一副本；容器删除后工作区、快照和日志仍可恢复。
- console 只读写 API，不直接挂载宿主机 Docker socket；进程启动和代码应用仍由 runner 的本机批准闸门控制。
- M6.1 的 `apply`/`rollback` 只切换 active revision 元数据，不复制文件、不重启进程；把 active revision 交给宿主机执行属于 M6.3。
- M6.3 的 `apply?restart=true` 先要求宿主机写入 `data/approvals/<revision_id>.json`，再把重启请求写入控制面；Runner 停止进程后 checkout 快照到 `workspaces/<runtime>/current`，并按 `runtime_name` 映射重启已批准进程。

### 2.4 启动脚本

`start.sh`（M8）沿用“先检查依赖，再启动”的模式：

- 检查 Docker、Compose、Node、npm、Go（按需）、端口、`.env`、admin token、console token；
- 构建前端（如需要）和控制面；
- 启动 PostgreSQL / control plane，只 publish console 端口；
- 启动宿主机 runner；
- 通过 console 等待 `/readyz`；
- 打印 URL 并打开浏览器；失败时打印下一步命令。

### 2.5 前端信息架构

M1 先交付四个只读页：

| 路由 | 页面 | 数据 |
|---|---|---|
| `/` | 总览 | `/status`、`/admin/runs?limit=8`、`/admin/daemons` |
| `/runs` | Run 列表 | `/admin/runs`、`/admin/apps`、`/status` |
| `/runs/:runId` | Run 详情 | `/admin/runs/{id}`、`/api/v1/runs/{id}/events` |
| `/apps` | App 注册表 | `/admin/apps` |
| `/runtimes` | Runtime 实例 | `/admin/daemons` |

M1 不展示事件 payload：当前事件响应未做脱敏，M2 的时间线接口统一脱敏后再展示工具参数和结果。Run 详情目前只展示事件类型、attempt、seq、source 和时间。

### 2.6 App 生命周期与探针语义

App 同时支持两种生命周期，控制台必须区分它们：

- **常驻工具服务**（`levier dev`、`app.run()`）：WebSocket 跨 Run 常驻，控制台的在线/离线状态有资源语义。
- **临时伴生进程**（`levier run --with-app`、`app.run(prompt)`）：连接只在 Run 期间存在；离线是正常状态，不是故障。

控制台把常驻模式作为正式语义。`POST /admin/probes` 的 `app.connected` 只在 App 声明了本地工具时作为硬条件；只有 MCP 引用、没有本地工具的 App 不要求在线。Runtime 的本地 CLI 启动和容器内启动走同一个出站 gRPC 注册流程，探针只读注册表/租约，不扫描端口；MCP 是唯一由控制面主动拨号的检查。


### 2.7 本机 Runner

M5 的进程托管由宿主机上的 `levier runner` 完成，而不是由 Console 或控制面 `exec`：

- Runner 是出站代理，注册和心跳使用独立 runner token，不走 Admin token。
- 控制面只保存 runner 上报的 `spec_hash`、desired state 和 actual state；command/cwd/env 只存在宿主机 `runner.yaml`。
- Console 只能对已批准 `name` 发送 start/stop；不能新增规格或修改命令行。
- Runner 用进程组/Job Object 管理生命周期，停止先优雅终止、超时再强杀；日志按行批量上报并有界保留。
- App/Runtime 仍直接连接控制面的 WS/gRPC，Runner 不代理流量。

## 3. 安全不变量

1. Admin API 默认只监听本机或容器内部网络；console 是唯一对外入口。
2. 浏览器永远拿不到 admin token；token 不写入 HTML、JS、日志或错误响应。
3. 非 GET 必须通过 Origin/Referer/Fetch Metadata 校验。
4. `X-Console-Token` 只由 console 代理发送；控制面未配置时忽略 actor 头。
5. 工作区 API 拒绝 `..`、绝对路径和符号链接逃逸；写操作有大小上限。
6. 新代码应用到宿主机 Runtime 必须经本机批准；console 不能直接执行任意命令。
7. 事件、日志、错误和 AI prompt 全部脱敏；密钥只写不读。
8. 高危写操作记录 IP、昵称、动作、目标、时间和 request_id。

## 4. 后果

- OpenAPI 当前与 handler 有漂移，M1.3 必须先对齐契约再生成 TypeScript 类型；不能直接信任现有 `docs/api/openapi.yaml`。
- `AdminRunView` 不返回 `input`/`params`/`model`，M2 timeline 需要补充脱敏后的输入和模型选择。
- 控制面当前与公开 API 共用 `:8080`；上线 console 前必须改为独立 admin 监听，或在 compose 中只 publish console 端口并让控制面只绑内部网络。
- 前端构建需要 Node；Go 测试和普通 `go build` 不依赖 Node，通过占位页和构建标签保持可用。
- 视觉采用 Material 后，后续新增页面必须复用同一套 token 和组件，不再引入第二套设计系统。

## 5. 2026-12 视觉语言调整

原先的 Material Violet + Roboto 组合过于接近通用后台模板。Console 改为与 `site/` 共享的暖纸色编辑语言：

- 画布 `#fbfaf7`、内容面 `#ffffff`、浅层 `#f5f2ec`；
- 主操作色铁锈红 `#a4472c`，辅助信号色海军蓝 `#1a3a5c`；
- 标题 Newsreader，界面 IBM Plex Sans，数据 IBM Plex Mono；
- 6px 控件 / 10px 内容面圆角，细线分隔，取消装饰性阴影；
- 图标不再延续杠杆线条：使用墨色 `L.` 方块 + 铁锈红句点，见 `console/src/components/BrandMark.tsx`。

### 5.1 Apps 与 Runtime 的界面语义

- Apps 页面不创建 App 身份。主入口是“接入 App”，提供两种方式：CLI 交接生成 `levier init` 命令并等待 App 建立 WebSocket；Runner 初始化由 Console 排队受控 `app.init` 任务，Runner 只在已存在的项目目录写 `.levier.json`、`.levier/credentials.json` 和 `.levier/.gitignore`，不写 `app.py`、requirements 或 venv。连接后进入绑定、Pair、Probe 和生命周期管理。
- Runtime 页面区分 **Managed runtimes** 与 **Observed runtimes**，并提供三种创建方式：**直接建托管**（模板 + workspace + revision）、**宿主导入**（一次性 allowlist 文本快照进入托管 workspace）、**宿主直接建本地**（Runner 在 `runtime_roots` 下写 `runtime.py`、可选宿主 `.venv` 和 locator，生成 spec 建议但不修改 `runner.yaml`）。托管 Runtime 的 `.venv` 在 workspace 容器内创建，只用于额外依赖；镜像已内置 `levier` / `levier_runtime`。Observed 是 daemon 上报的只读身份；源码进入控制面要走导入或克隆，不再用“接入即变为可编辑”的含糊语义。
- Runtime 卡片分开显示 workspace、active revision、容器状态和 daemon 连接状态，避免把“容器 running”误读成“daemon healthy”。
