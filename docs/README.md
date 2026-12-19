<!-- Levier — documentation index. -->

# 文档入口

文档按**性质**分目录，避免规范、指南与历史记录混在一起：

```text
docs/
  specs/         现行规范性/技术规范（唯一语义来源，改行为先改这里）
  guides/        当前用户与运维指南（非规范性，描述怎么用）
  reference/     现行参考清单（CLI、SDK、HTTP/WS 操作面）
  development/   贡献者流程（代码风格、发布、服务器验收）
  logs/          历史记录：plans / checklists / audits / fixes / releases / notes（非规范性）
  adr/           架构决策记录（历史决策，非现行规范）
  api/           机器可读 HTTP 契约 docs/api/openapi.yaml（被代码/脚本引用）
  reports/       本地验证证据与历史实施报告（gitignored，非规范性）
  README.md      本索引
  MAP.md         仓库地图与“我想改 X 去哪里”
```

判断规则：**要按它实现/验收 → 看 `specs/`；要使用产品 → 看 `guides/` 与 `reference/`；
查过去发生了什么 → 看 `logs/`、`adr/`、`reports/`。**

---

## 1. 规范正文（`specs/`，现行）

| 文档 | 内容 |
|---|---|
| [`specs/SDK_PARADIGM.md`](specs/SDK_PARADIGM.md) | **SDK 规范 Baseline v1.0（规范正文）**：语言绑定的包布局、L0–L4 分层、G0–G2、模型/错误契约、App/Runtime 规范、上下文/检查点、能力准入、profile 解析、一致性门禁 |
| [`specs/CLI_PARADIGM.md`](specs/CLI_PARADIGM.md) | **CLI 控制面规范 Baseline v1.0（规范正文）**：命令表面/归属、L0–L4 共享内核、profile/token 解析与秘密边界、调用语法、输出/错误/退出码、确认/dry-run、包装器与 Python CLI 契约、验收门禁 |
| [`specs/ARCHITECTURE.md`](specs/ARCHITECTURE.md) | 当前架构：进程、控制面包、执行侧、依赖方向、Run 生命周期、工具路径 |
| [`specs/DESIGN.md`](specs/DESIGN.md) | 核心设计：领域模型、状态机、调度/租约、多副本角色、会话/检查点、模型/沙箱/Runner 边界 |
| [`specs/SCOPE.md`](specs/SCOPE.md) | 产品范围、责任矩阵与非目标 |
| [`specs/CONTRACT.md`](specs/CONTRACT.md) | RuntimeChannel v1 契约冻结与兼容规则 |
| [`specs/DAEMON_CONTRACT.md`](specs/DAEMON_CONTRACT.md) | RuntimeChannel / Daemon 接入契约（Hello、TaskAssign、事件、工具、取消、对账） |
| [`specs/APP_ADAPTER_CONTRACT.md`](specs/APP_ADAPTER_CONTRACT.md) | App Bridge HTTP/WS v1/v2 与适配器边界契约 |
| [`specs/AGENT_CORE_CONTRACT.md`](specs/AGENT_CORE_CONTRACT.md) | Agent Core v1 边界、数据模型与事件顺序 |
| [`specs/MCP.md`](specs/MCP.md) | MCP 共享进程、注册、引用、命名与失败语义 |
| [`specs/CONFIG.md`](specs/CONFIG.md) | 配置契约：控制面/runner/runtime/profile/凭据文件、优先级、校验与秘密规则 |
| [`specs/RUNNER_BEHAVIOR_MATRIX.md`](specs/RUNNER_BEHAVIOR_MATRIX.md) | Runner 身份/初始化/进程行为边界矩阵（Beta 行为规范） |

---

## 2. 用户与运维指南（`guides/`，现行）

| 文档 | 内容 |
|---|---|
| [`guides/QUICKSTART.md`](guides/QUICKSTART.md) | 五分钟接入黄金路径 |
| [`guides/USER_GUIDE.md`](guides/USER_GUIDE.md) | 按真实使用顺序：启动 → 配置 → App → Runtime → 排错 → 运维 |
| [`guides/ONBOARDING.md`](guides/ONBOARDING.md) | 从启动 Levier 到第一个 Run 的详细引导 |
| [`guides/APP_ONBOARDING.md`](guides/APP_ONBOARDING.md) | App 接入流程与底层协议细节 |
| [`guides/RUNTIME_ONBOARDING.md`](guides/RUNTIME_ONBOARDING.md) | Runtime 作者最小接入与可选能力 |
| [`guides/INSTALL.md`](guides/INSTALL.md) | CLI 安装、升级、卸载与镜像/离线说明 |
| [`guides/CONSOLE.md`](guides/CONSOLE.md) | Web 控制台使用与开发说明 |
| [`guides/MCP_EXAMPLE.md`](guides/MCP_EXAMPLE.md) | MCP 接入完整示例 |
| [`guides/PLAN_EXECUTE.md`](guides/PLAN_EXECUTE.md) | Counter App 的 Plan/Execute 演示 |
| [`guides/SINGLE_NODE.md`](guides/SINGLE_NODE.md) | 单节点部署与验收 |
| [`guides/LIFECYCLE.md`](guides/LIFECYCLE.md) | 备份、恢复、Docker volume 与 secret 轮换 runbook |
| [`guides/RUNTIME_OPS.md`](guides/RUNTIME_OPS.md) | 运行操作面：Run/daemon/task 视图与取消 |

---

## 3. 参考清单（`reference/`，非规范性派生参考）

- [`reference/CLI_REFERENCE.md`](reference/CLI_REFERENCE.md)：CLI 使用参考；**非规范性派生文档**，命令/参数/退出码以 [`specs/CLI_PARADIGM.md`](specs/CLI_PARADIGM.md) 与 `contracts/cli/commands.yaml` 为准。
- [`reference/OPERATIONS_SURFACE.md`](reference/OPERATIONS_SURFACE.md)：操作面历史/派生清单；CLI 段以 `CLI_PARADIGM.md` 为准，SDK/HTTP/WS/gRPC 段以各自规范为准，冲突不再以本文定义。
- `contracts/sdk/profile.md`：共享 profile/凭据解析唯一契约（CLI、SDK、Runtime 共同遵守）；`CONFIG.md §5` 与 `SDK_PARADIGM.md §10` 只引用不复制。
- `contracts/cli/`（规划/迁移资产目录）：`commands.yaml`、`commands.schema.json`、`traceability.yaml`、`profile-fixtures/`、`schemas/`、`architecture-exceptions.yaml`；落地后作为 CLI 机器可读枚举与门禁输入。

## 4. 开发与维护（`development/`）

- [`development/CODE_STYLE.md`](development/CODE_STYLE.md)：文件头、代码组织与评审约定。
- [`development/RELEASE.md`](development/RELEASE.md)：release 构建、checksums、tag 与发布流程。
- [`development/SERVER_TESTING.md`](development/SERVER_TESTING.md)：裸 Linux 服务器从零验收流程。

---

## 5. 历史与过程记录（`logs/`，非规范性）

> 以下内容只用于追溯历史决策/修复过程，**不是当前实现规范**；当前行为以 `specs/`、
> `contracts/`、`proto/`、`docs/api/` 与代码测试为准。

```text
logs/plans/       路线图、实施计划、设计讨论、命名/迁移记录（NAMING、MIGRATION-1D、TODO、INDUSTRIAL_ROADMAP 等）
logs/checklists/  执行清单与验收记录（I1/I2/I3、INDUSTRIAL_ACCEPTANCE、SANDBOX_ACCEPTANCE、ACCEPTANCE_ILLEGAL）
logs/audits/      审查/评估记录（SDK_CONVERGENCE_AUDIT、INTERVIEW_DESIGN_CHECKLIST）
logs/fixes/       修复日志（SANDBOX_FIXES，loop/ 开发循环记录）
logs/releases/    历史发布说明（RELEASE_NOTES_v0.2.0）
logs/notes/       零散笔记（configue.txt）
```

- [`logs/audits/SDK_CONVERGENCE_AUDIT.md`](logs/audits/SDK_CONVERGENCE_AUDIT.md)：SDK 收敛前审查与改造记录（历史，非规范）。
- [`logs/audits/CLI_CONVERGENCE_AUDIT.md`](logs/audits/CLI_CONVERGENCE_AUDIT.md)：CLI 控制面现状审查与子 agent 审查记录（非规范）。
- [`logs/plans/CLI_CONVERGENCE.md`](logs/plans/CLI_CONVERGENCE.md)：CLI 收敛迁移阶段、兼容矩阵、门禁实现与 DoD（非规范）。
- [`logs/plans/INDUSTRIAL_ROADMAP.md`](logs/plans/INDUSTRIAL_ROADMAP.md)：工业化阶段路线（历史计划）。
- [`logs/plans/NAMING.md`](logs/plans/NAMING.md)、[`logs/plans/MIGRATION-1D.md`](logs/plans/MIGRATION-1D.md)：命名与有状态迁移记录。
- [`logs/fixes/SANDBOX_FIXES.md`](logs/fixes/SANDBOX_FIXES.md) 与 [`logs/fixes/loop/`](logs/fixes/loop/)：Sandbox 修复过程。
- [`logs/checklists/I3_CHECKLIST.md`](logs/checklists/I3_CHECKLIST.md)：多副本控制面历史执行清单。

## 6. 架构决策（`adr/`）与机器可读契约（`api/`）

- `adr/0001`–`0007`：历史架构决策记录（部分被后续实现取代，保持原文并标注状态）。
- `api/openapi.yaml`：HTTP API 契约源（OpenAPI 3.1）；由 `console/package.json` 生成 TS 类型，
  由 `internal/app/httpapi` 契约测试校验。

## 7. 阅读顺序

```text
第一次接入        → guides/QUICKSTART.md
完整操作          → guides/USER_GUIDE.md
SDK 作者/多语言   → specs/SDK_PARADIGM.md + contracts/sdk/README.md
App 接入协议      → specs/APP_ADAPTER_CONTRACT.md + guides/APP_ONBOARDING.md
Runtime/Daemon    → specs/DAEMON_CONTRACT.md + guides/RUNTIME_ONBOARDING.md
产品/架构         → specs/SCOPE.md + specs/ARCHITECTURE.md + specs/DESIGN.md
配置/凭据         → specs/CONFIG.md + contracts/sdk/profile.md + specs/SDK_PARADIGM.md §10
CLI 规范/实现      → specs/CLI_PARADIGM.md + contracts/cli/（迁移后）+ cmd/levier
CLI 使用参考       → reference/CLI_REFERENCE.md（派生，以 CLI_PARADIGM.md 为准）
发布/贡献         → development/RELEASE.md + development/CODE_STYLE.md
查历史            → logs/（非规范）
```
