<!-- Levier — 0.1.0 → current main industrialization and feature acceptance checklist. -->
# 工业化与功能验收清单（0.1.0 → 当前 main）

> 基线：`v0.1.0`（`c16b272`，2026-11-22）
>
> 当前：`main`（`129996d`，`v0.1.0-182-g129996d`，2026-12-09）
>
> 目的：在做 GUI 之前，逐项确认“0.1.0 已有能力不回退 + 工业化承诺可交付 + 新增功能可验收”，避免把未收口的能力带进 GUI。
>
> 状态标记：
>
> - ✅ **已验证**：本轮有可复跑命令或真实运行证据。
> - 🟡 **已实现，待正式收口**：代码/测试存在，但退出评审、发布或全链路证据未完成。
> - ⛔ **缺口**：承诺未兑现或当前不可用。
> - ⏸ **明确延后**：路线图已判定不在本阶段，不作为本次门槛。

---

## 0. 结论摘要

| 维度 | 结论 |
|---|---|
| 0.1.0 核心能力 | ✅ 未回退；Go/Python/契约测试通过；干净 quickstart 尚未重跑 |
| I1 单机稳定 + 软多租户 | 🟡 代码与测试已落地；正式退出评审未收口 |
| I2 Runtime 扩展 | 🟡 实现项已通过测试；I2 退出评审未勾选 |
| I3 多副本控制面 | ✅ 11 场景真实故障矩阵通过 |
| R1 Runtime 接入层收敛 | ✅ 通过；默认镜像仍含 React，属于已记录的调整 |
| I4 Sandbox 切片 | ✅ P0/P1 全部通过，含真实 Docker + 完整栈 Hello |
| I4 其余部分 | ⛔ Workspace / Object Store / Artifact Store 未实现；长期会话生产化仍待补 |
| 发布与版本 | ⛔ 当前领先 v0.1.0 182 个提交；未准备新 tag、release notes、正式发布验收 |
| CI / 安全检查 | 🟡 `go vet`、secrets、structure、deps 通过；完整 `make lint` 需 POSIX CI |
| 观测面 | 🟡 `/meta`、`/status`、`/metrics`、selfcheck 可用；日志查询和跨服务 trace 未实现 |

**做 GUI 前建议先过的门：**

1. 关闭或明确豁免 I1/I2 的正式退出评审。
2. 重跑一次干净的单机 quickstart（`levier up` → `model connect` → `init` → `run --with-app`）。
3. 在 Linux/CI 跑完整 `make lint`，确认 secret/deps/structure/fmt/scripts 全绿。
4. 决定版本策略：继续 0.1.0，还是升到 0.2.0 并补 release notes/tag。
5. 明确 I4 剩余项是否在 GUI 前做；GUI 的 sandbox 草稿测试只依赖已完成的 Sandbox 切片。

---

## 1. 0.1.0 核心能力：不能回退

| 承诺 | 状态 | 证据 | 备注 |
|---|---|---|---|
| Python App SDK：`@tool`、`App`、`App.run/serve` | ✅ | `make sdk-test`：26 tests PASS（1 Windows skip） | 高层/低层适配器都在 |
| Python Runtime SDK：`run(ctx)`、`Runtime.start` | ✅ | `make runtime-sdk-test`：160 tests PASS（4 skip） | 含 channel、context、checkpoint、driver、React |
| 本地 CLI 控制面 | ✅ | `go test ./cmd/levier ./...` PASS | `up/status/init/dev/model/run/runtime/doctor/selfcheck` |
| Run 生命周期、事件、租约、取消、超时 | ✅ | Go tests + I3 matrix | 见 `internal/controlplane/control` |
| local / global 工具路由 | ✅ | `go test ./internal/runtime/gateway/...` PASS | local 定向、global HTTP/webhook executor |
| MCP 连接、会话、凭据占位、allowed_tools | ✅ | `make mcp-runtime-test`：28 tests PASS（5 Windows Unix-socket skip；stdio 集成 PASS） | Unix socket 用例在 Windows skip |
| App 认证、ws_token、WS hello/tools | ✅ | `go test ./internal/app/httpapi ./internal/runtime/connection` PASS | v1 App 兼容在 I3 matrix 通过 |
| 模型 provider CRUD / secret / check | ✅ | `go test ./internal/app/httpapi -run TestAdminModel` PASS | 全局共享、只写不读 |
| `/meta`、`/status`、`/metrics`、selfcheck | ✅ | `go test ./internal/ops/...` PASS | 面向操作员的基础面 |
| Compose 单机部署 | 🟡 | 历史 Compose smoke 已通过；本轮未从干净 volume 重跑 | 发布前需一次干净的 `up/down --volumes` 验收 |
| 干净 quickstart | 🟡 | 本轮做了完整栈 sandbox 验收，但不是 0.1.0 quickstart | 建议作为发版门禁重跑 |

结论：**0.1.0 的代码能力没有回退**；需要补一次干净 quickstart 和完整 Compose 回归。

---

## 2. I1：单机稳定 + 软多租户

| 承诺 | 状态 | 证据 | 备注 |
|---|---|---|---|
| apps/runs/sessions 带 tenant 归属 | ✅ | `0014_tenant_scope.sql`；Go/Postgres tests PASS | 默认 `default` |
| App 认证路径识别租户 | ✅ | `internal/app/httpapi/auth.go` + tests | |
| 查询路径按租户过滤 | ✅ | `runstore` `RunFilter.TenantID`；HTTP tests | |
| 日志/指标/审计带租户维度 | ✅ | `http_tenant_metrics_test.go`、`observe` 字段 | |
| 配额接口与默认值 | ✅ | `internal/ops/quota` + `cmd/levier/main.go` 接线；`LEVIER_QUOTA_*` 可配 | 0 表示不限制 |
| 跨租户访问拒绝 | 🟡 | 代码路径存在；I1 checklist 的负向用例未逐条勾选 | 退出评审需补负向证据 |
| 不引入 Redis/NATS | ✅ | 依赖与配置检查 | |
| 一进程一 Runtime 定义 | ✅ | Runtime SDK/Manager tests | |
| 正式 I1 退出评审 | 🟡 | `docs/I1_CHECKLIST.md` 复选框未收口 | 建议与本次清单一并关闭或豁免 |

I1 结论：**能力已落地，正式退出评审是文档/证据收口问题，不是代码阻塞。**

---

## 3. I2：Runtime 扩展

| 承诺 | 状态 | 证据 | 备注 |
|---|---|---|---|
| Runtime Driver + Capability Manifest | ✅ | `make runtime-sdk-test` driver tests PASS | 能力可叠加 |
| 自定义事件 | ✅ | `test_custom_events.py` PASS | 白名单投影 |
| Runtime-local 工具 | ✅ | `test_context.py` / `toolbox` PASS | 不经 App Gateway |
| Provider Registry | ✅ | `model_providers` + HTTP/Go tests | |
| Checkpoint 持久化 / 恢复 | ✅ | Python + Postgres tests PASS | run/session 两域 |
| Waiting / Resume | ✅ | Python + Go tests PASS | 含 ask-human / approval |
| Session 外部存储 + session 租约 | ✅ | `test_session.py` 13 PASS；Postgres `AcquireSessionRun` tests + race PASS | 换进程可续 |
| LangGraph 适配器 | ✅ | `make langgraph-runtime-test`：9 PASS | interrupt/resume |
| CrewAI 示例 | ✅ | `make crewai-agent-test`：4 PASS | 明确不承诺 checkpoint/resume |
| Subagents / 多 Agent 单 Run | ✅ | `test_subagents.py` PASS | `ctx.agent()` |
| Streaming delta | ✅ | SDK/React tests PASS | ephemeral 事件 |
| I2 正式退出评审 | 🟡 | `docs/I2_CHECKLIST.md` 最后两项未勾选 | 建议关闭 |
| R1 核心边界 | ✅ | 9 lazy-import tests；`import levier_runtime` 不加载 YAML/gRPC/MCP | 默认镜像仍含 React，已记录为调整 |

I2 结论：**功能已实现并通过测试；剩余是退出评审和文档收口。**

---

## 4. I3：多副本控制面

| 承诺 | 状态 | 证据 | 备注 |
|---|---|---|---|
| Control/API、Runtime Gateway、App Gateway 角色拆分 | ✅ | `make i3-multireplica` | |
| Runtime 连接租约 + epoch fencing | ✅ | I3 matrix runtime_gateway_failure | |
| App 连接租约 + 定向 local tool | ✅ | I3 matrix app_gateway_failure / local_tool_idempotency | |
| Capacity lease | ✅ | Go/Postgres tests | |
| PostgreSQL 通知 / outbox / claim | ✅ | I3 matrix notification_replay | |
| App Bridge v2 / v1 兼容 | ✅ | I3 matrix v1_app_compat；Go/WS tests | |
| 跨副本取消 | ✅ | I3 matrix cross_replica_cancel | |
| Control 故障切换 | ✅ | I3 matrix control_failure | |
| Worker lease 过期恢复 | ✅ | I3 matrix worker_lease_expiry | |
| Active run 恢复 | ✅ | I3 matrix active_run_recovery | |
| 不引入 Redis/NATS | ✅ | 依赖检查 | |

**本轮实测：**

```sh
python tests/e2e/i3_multireplica.py
# PASS (11 scenarios)
```

注意：直接跑脚本前要清掉 `.env.local` 导出的 `MIDDLEWARE_DATABASE_URL`/`LEVIER_DATABASE_URL`，否则会覆盖脚本的临时 PostgreSQL。

I3 结论：**可以作为已完成能力对外承诺。**

---

## 5. I4 / Sandbox：本轮新增重点

### 5.1 已通过的 Sandbox 承诺

| 承诺 | 状态 | 证据 | 备注 |
|---|---|---|---|
| 生产接线：`levier serve` 构造 launcher/provider/reaper | ✅ | `TestControlWiresEnsureDispatch`；完整栈启动 | |
| 容器 Hello 契约：instance id / runtime name / sandbox 能力 | ✅ | `TestSandboxContainerEnvContract`；`TestSandboxLiveHelloAndTerminal` | 需要由当前分支重建 runtime 镜像 |
| Docker API 版本协商 | ✅ | 真实 Docker 29.1.3 默认可用 | 不再固定 v1.43 |
| 会话卷可写 + 跨容器读回 | ✅ | `TestDockerProviderLiveSessionVolumeSurvivesContainerSwap` | init 容器 chown |
| 专用网络回连 / `network=none` 隔离 | ✅ | `TestDockerProviderLiveNetworkNoneCannotReachGateway`；完整栈 Hello | |
| 容器加固 | ✅ | `TestDockerProviderLiveHardening` | cap-drop ALL / no-new-privileges / ipc none |
| 孤儿回收 / 重启去重 | ✅ | `TestSandboxE2EMatrix` scenario1/6；restart tests | |
| Windows npipe | ✅ | 未设置 `LEVIER_DOCKER_TEST_HOST`，真实 Docker 默认通过 | |
| 真实 Docker E2E 矩阵 | ✅ | `TestSandboxE2EMatrix` PASS | 1/2/6/7；3–5 由确定性控制面用例覆盖 |
| 完整栈 Hello → TaskAssign → 终态 | ✅ | `TestSandboxLiveHelloAndTerminal` PASS（干净 daemon 状态） | |
| 验收清单 P0/P1 | ✅ | `docs/SANDBOX_FIXES.md` 第 8 节 | 额外发现并修复顶层 Mounts 被 Docker 忽略 |

### 5.2 I4 其余承诺

| 承诺 | 状态 | 说明 | 建议 |
|---|---|---|---|
| Longterm 会话可保存、恢复、过期 | 🟡 | session store + 租约 + waiting/resume 已有；生产级过期/配额/运维未完全收口 | GUI 前可接受，发版前补 |
| Workspace Service | ⛔ | 当前 sandbox 只有 `/workspace` tmpfs；没有可复用的 Workspace 服务 | 需要时再做 |
| Object Store | ⛔ | checkpoint 仍在 PostgreSQL；有大小上限，没有对象存储 | 触发条件未到可延后 |
| Artifact Store | ⛔ | 未实现 | 可延后 |
| 配额执行 | ✅ | `quota.Policy` 已接入 HTTP 准入；按 App 并发/每分钟 | 配置项 `LEVIER_QUOTA_*` |
| 物理租户隔离 | ⏸ | 路线图 I5 | 非本次门槛 |

I4 结论：**Sandbox 切片可以交付；I4 的 Workspace/Object/Artifact 仍未完成，不能把“I4 全部完成”作为承诺。**

---

## 6. 横切工业化能力

| 能力 | 状态 | 证据 | 缺口 / 下一步 |
|---|---|---|---|
| 单机故障矩阵（kill runtime / restart control / app disconnect / cancel / timeout） | 🟡 | 历史已通过；本轮未重跑 | 发版前跑 `make fault-matrix`（Linux/CI） |
| 多副本故障矩阵 | ✅ | I3 11 场景 PASS | 保持 CI job |
| 迁移 / schema | ✅ | `LEVIER_TEST_POSTGRES=1 go test ./...` PASS | |
| Retention / maintenance | ✅ | `internal/ops/maintenance` tests PASS | 默认 dry-run |
| 备份 / 恢复 / 轮换 | 🟡 | 文档与脚本存在；本轮未实际演练 | 发版前做一次恢复演练 |
| Admin 操作面 | ✅ | Go tests | 含 run/daemon/task/App/model/MCP |
| 配置外部化 | ✅ | `go test ./internal/platform/config` PASS；`config check/print` | |
| 安全扫描 | ✅ | `check_secrets.py` OK（修复了一个 env 名误报） | |
| 结构 / 依赖方向 | ✅ | `check_structure.py` OK；`check_deps.sh` OK（35 包/9 规则） | Windows 需 Git Bash |
| 容器加固 | ✅ | 真实 Docker inspect | |
| 工具审批 | ✅ | Go gateway tests；Python React approval tests | |
| 观测：status/meta/metrics/selfcheck | ✅ | Go tests | |
| 观测：日志查询 / 跨服务 trace | ⛔ | 当前只有事件流和进程日志，没有查询 API/span 模型 | GUI 观测面需要补 |
| 性能 / 容量目标 | ⏸ | 未定义目标；sandbox 冷启动约 450ms（本机） | GUI 前不阻塞；发版前定目标 |
| 多语言 SDK | ⏸ | Python 已交付；Node/Go/Java 在 Adapter Roadmap P2 | 路线图已延后 |

---

## 7. 发布与版本

| 项 | 状态 | 说明 |
|---|---|---|
| `v0.1.0` tag | ✅ | `c16b272`，2026-11-22 |
| 当前与 0.1.0 的差距 | — | 182 个提交、461 个文件、约 35.9k 行新增 |
| 新版本号 | ⛔ | 未决定 0.1.1 / 0.2.0 / 其他 |
| README 当前版本 | ⛔ | 仍写 0.1.0，未反映工业化能力 |
| Release notes | ⛔ | 未准备 |
| 二进制 / wheels / GHCR / installer 重验 | ⛔ | 本轮未重跑 `make release-dist` 和发布 workflow |
| 公开/私有仓库策略 | ⛔ | `docs/TODO.md` 的公开前清单仍未完成 |
| 文档一致性 | 🟡 | `TODO.md` 仍写“暂不创建正式 v0.1.0”，但 tag 已存在；需校正 |

**建议：** 在 GUI 开发前先决定“GUI 是否随下一个版本发布”。如果要，先把版本号和 release 门禁定下来；如果 GUI 是独立里程碑，至少保证 0.1.0 核心 quickstart 可复跑。

---

## 8. 做 GUI 前的 Gate 清单

### P0：必须满足

- [x] 0.1.0 核心 Go/Python/契约测试通过
- [x] I3 多副本 11 场景通过
- [x] Sandbox P0/P1 真实 Docker + 完整栈通过
- [x] `go vet`、secret、structure、deps 通过
- [ ] 干净 quickstart 重跑（`levier up` → `model connect` → `init` → `run --with-app`）
- [ ] 完整 `make lint` 在 POSIX CI 全绿
- [ ] I1/I2 退出评审关闭或书面豁免
- [ ] 决定版本策略并更新 README/release notes

### P1：GUI 前建议完成

- [ ] 单机 fault matrix 重跑
- [ ] 备份/恢复演练
- [ ] 明确 GUI 的观测面是否先只做“Run 时间线”，日志查询后置
- [ ] 明确 GUI 的 sandbox 草稿测试依赖重建 runtime 镜像和 `levier_sandbox` 网络

### 非阻塞（明确延后）

- I4 Workspace / Object Store / Artifact Store
- Node/Go/Java SDK
- 物理租户隔离、多区域、计费
- 性能/容量目标

---

## 9. 本轮验收命令与结果

```text
# Go 全量
go test ./...                                   PASS
LEVIER_TEST_POSTGRES=1 go test ./...            PASS
go vet ./...                                    PASS
go build ./...                                  PASS

# 契约
make contract-check                             PASS
  buf lint / buf build / buf breaking
  TestContractGolden                             PASS
  tests/contract/test_contract.py                PASS

# I3 多副本
python tests/e2e/i3_multireplica.py             PASS (11 scenarios)

# Python
make runtime-sdk-test                           160 PASS (4 skip)
make react-runtime-test                         5 PASS
make mcp-runtime-test                           28 PASS (5 Windows skip)
make langgraph-runtime-test                     9 PASS
make sdk-test                                   26 PASS (1 Windows skip)
make counter-agent-test                         4 PASS
make crewai-agent-test                          4 PASS
agent_core unittest                             19 PASS

# 检查
python tests/checks/check_secrets.py            OK（修复 env 名误报后）
python tests/checks/check_structure.py          OK
check_deps.sh (Git Bash, LF)                    OK（35 packages / 9 rules）

# Sandbox（本轮前的验收 + 本轮复验）
TestSandboxE2EMatrix                            PASS
TestDockerProviderLiveSessionVolumeSurvives...  PASS
TestDockerProviderLiveHardening                 PASS
TestDockerProviderLiveNetworkNone...            PASS
TestSandboxLiveHelloAndTerminal                 PASS
```

环境说明：

- Windows 上 Unix domain socket 相关用例会 skip（MCP runtime / runtime SDK client），Linux CI 需补跑。
- `make deps-check` 在 Windows 直接跑会被 CRLF/WSL 干扰；用 Git Bash + LF 脚本通过。
- `make lint` 的完整脚本检查未在本轮 Windows 环境重跑；建议在 Linux CI 作为发版门禁。
- I3 矩阵直接跑脚本前要清掉 `.env.local` 的数据库覆盖变量。

---

## 10. 建议的下一步顺序

1. **关闭 I1/I2 评审**：把 `docs/I1_CHECKLIST.md`、`docs/I2_CHECKLIST.md` 的证据和未勾选项收口；要么完成，要么明确豁免。
2. **重跑 quickstart + fault matrix + 完整 lint**：在 Linux 或 CI 上做一次干净回归。
3. **定版本**：决定 GUI 是否进入下一个版本；更新 README、release notes、tag 计划。
4. **开始 GUI M1–M2**：只读控制台 + Run 时间线，复用现有 `/status`、`/admin/*`、事件流。
5. **GUI M5–M6 前**：确认 sandbox runtime 镜像重建、`levier_sandbox` 网络、本机批准闸门。

这份清单的目标不是把所有事都做完，而是让“哪些承诺已经兑现、哪些还欠证据、哪些明确不做”一眼可见，避免把“已实现”误当成“已验收”。
