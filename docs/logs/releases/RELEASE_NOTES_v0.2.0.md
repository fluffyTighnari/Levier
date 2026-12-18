# Levier v0.2.0 Release Notes

> 状态：Release 文档（2026-12-09）
>
> 基线：`v0.1.0`（2026-11-22）
>
> 主题：**工业化能力** —— 多副本控制面、Runtime 扩展、软多租户、Sandbox，以及 App Bridge v2。

---

## 1. 这一版是什么

v0.1.0 是“单机、单 Runtime、Python App + Python Runtime 的本地控制面”。

v0.2.0 在不改变 `run(ctx)` 和 `@tool` 简单写法的前提下，把 Levier 推进到可运营的控制面：

- 控制面可以拆角色、跑多副本；
- Runtime 可以声明能力、发自定义事件、注册本地工具、保存/恢复 checkpoint；
- App 连接可以跨副本、定向投递 local tool；
- Sandbox 可以用一次性容器执行 Run；
- 软多租户、配额、配置外部化、状态/自检/指标进入正式路径。

---

## 2. 主要能力

### 2.1 多副本控制面（I3）

- Control/API、Runtime Gateway、App Gateway 角色拆分。
- Runtime/App 连接租约、capacity lease、epoch fencing。
- PostgreSQL notification / outbox / claim，保持单一状态源。
- App Bridge v2：并发、进度、取消、幂等、v1 兼容。
- 11 场景真实故障矩阵通过：control 故障、gateway 故障、跨副本取消、active run 恢复、local tool 幂等、v1 App 兼容等。

### 2.2 Runtime 扩展（I2 / R1）

- Runtime Driver + Capability Manifest，能力可叠加。
- 自定义事件、Runtime-local 工具、Provider Registry。
- Checkpoint / waiting / resume；session 状态在 Runtime 外部存储，session 租约串行化。
- LangGraph 适配器（interrupt/resume）；CrewAI 示例（不承诺 checkpoint/resume）。
- 子 Agent（`ctx.agent()`）与流式 delta。
- 核心 SDK 延迟加载 MCP/LLM/React helper；基础安装不带 Agent 框架依赖。

### 2.3 软多租户与配额（I1 / I4 配额）

- apps/runs/sessions 带 tenant 归属；认证/查询/指标按租户追踪。
- 按 App 的并发 Run 和每分钟 Run 配额，可通过配置启用。

### 2.4 Sandbox（I4 切片）

- 共享 Docker 宿主，每个 Run 一个一次性容器。
- launch-on-miss、临时 daemon token、容器回收、孤儿清理。
- 会话卷跨容器持久化；非 root runtime + root init chown。
- 专用 sandbox 网络回连网关；`network=none` 严格隔离。
- 加固：read-only rootfs、非 root、tmpfs、cap-drop ALL、no-new-privileges、ipc none、资源限制。
- Docker API 版本协商；Windows named pipe 支持。
- 完整栈验证：容器 Hello → TaskAssign → 终态。

### 2.5 运维与交付

- `/meta`、`/status`、`/metrics`、`levier selfcheck`。
- 配置外部化：`config check/print`，secret 脱敏。
- retention / maintenance / backup / restore 路径。
- 工具审批（ask-human / approval）与结构化错误。
- 协议契约检查、依赖方向检查、secret/structure 检查。

---

## 3. 升级说明

- 数据库迁移：`0001`–`0026`。升级前先备份，执行 `levier migrate up`。
- 配置：新增 `sandbox:` 段，默认 `enabled: false`；不启用不会启动容器。
- Runtime 镜像：Sandbox 需要由当前版本构建的 runtime 镜像；旧镜像不包含 `sandbox_enabled`，不会 advertise `sandbox`。
- 网络：Sandbox 默认使用 `levier_sandbox` 用户定义网络；控制面/网关需加入同一网络。Compose 已声明 `internal: true`。
- App 兼容：App Bridge v1 仍可用；v2 在 hello/ack、resume cursor、进度、幂等结果上扩展。
- Runtime 兼容：`run(ctx)` 写法不变；旧 `runtime_type` 字段仍可读，但新能力通过 capability 表达。

---

## 4. 已知限制 / 未完成

- **I4 未全部完成**：Workspace Service、Object Store、Artifact Store 未实现；大 checkpoint/artifact 仍不转对象存储。
- **多语言 SDK**：当前正式交付 Python；Node/Go/Java 在 Adapter Roadmap 中延后。
- **观测**：Run 事件流、工具调用、指标可用；日志查询 API 和跨服务 trace 尚未实现。
- **GUI**：v0.2.0 不包含 GUI；控制台计划见 `docs/guides/CONSOLE.md`。
- **可靠性**：单机 fault matrix 需在 POSIX CI 重跑；多副本矩阵已通过。
- **发布**：正式 tag / GHCR / wheel / installer 需在 release workflow 中完成。

---

## 5. 验证命令

```sh
go test ./... -count=1
LEVIER_TEST_POSTGRES=1 go test ./... -count=1
go vet ./...
make contract-check
python tests/e2e/i3_multireplica.py
make runtime-sdk-test
make react-runtime-test
make mcp-runtime-test
make langgraph-runtime-test
make sdk-test
make counter-agent-test
make crewai-agent-test
```

Sandbox（需要 Docker）：

```sh
LEVIER_DOCKER_E2E_IMAGE=<runtime image with /bin/sh> make sandbox-e2e
```

详细验收矩阵见 `docs/logs/checklists/INDUSTRIAL_ACCEPTANCE.md`。

---

## 6. 当前验证状态

- `go test ./...`、Postgres 集成、契约、Python 全套、I3 11 场景、Sandbox 真实 Docker：通过。
- 干净单机 quickstart：基础设施 + echo run 通过；React/模型路径因 DeepSeek 账户余额被阻断。
- 完整 lint 等价项：gofmt、vet、secrets、structure、scripts 通过。
- 备份 + restore dry-run：通过。
- 单机 fault matrix：Linux 服务器 5/5 通过（`make fault-matrix-stub`，使用本地 stub，不需要真实模型 key）。
- Sandbox Docker E2E：Linux 服务器通过（生命周期、会话卷跨容器、回收、冷启动、加固）。
- 发布产物与 tag：待执行。

