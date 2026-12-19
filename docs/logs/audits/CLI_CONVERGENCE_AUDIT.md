<!-- Levier — CLI 收敛现状审查（非规范性历史记录）. -->

# Levier CLI 控制面收敛审查记录（非规范性）

> 本文件记录 2026-12-19 对 CLI 控制面的现状审查、子 agent 审查意见与收敛依据，
> **不构成实现规范**。规范性正文见 [`docs/specs/CLI_PARADIGM.md`](../../specs/CLI_PARADIGM.md)；
> 阶段与验收见 [`docs/logs/plans/CLI_CONVERGENCE.md`](../plans/CLI_CONVERGENCE.md)。
>
> 历史文档中与 CLI 相关的旧记录（`CLI_ACTIONS.md`、`CLI_DISTRIBUTION_PLAN.md`、`DX.md`、
> `ONBOARDING_CREDENTIALS_PLAN.md`、`START_HERE.md` 等）均不再定义规范；冲突以
> `CLI_PARADIGM.md` 与 `contracts/sdk/profile.md` 为准。

| 项目 | 内容 |
|---|---|
| 审查日期 | 2026-12-19 |
| 基线提交 | `39f026e`（`feat(cli): unify local stack bootstrap in levier up`） |
| 审查范围 | `cmd/levier`（53 生产 Go 文件 / 约 9.3k 行；22 测试文件）、`cmd/migrate`、`cmd/mw-daemon-check`、`start.sh`/`start.ps1`、Python 产品 CLI（`levier_app.cli`、`levier_runtime.cli`、echo/react/mcp/langgraph）、`contracts/sdk/profile*`、`docs/reference/CLI_REFERENCE.md`、`docs/reference/OPERATIONS_SURFACE.md`、`CONFIG.md`、`SDK_PARADIGM.md §10` |
| 验证方式 | 只读代码/文档/测试快照 + 定向命令验证（未运行 Docker/PostgreSQL E2E） |
| 当前测试状态 | `go test ./cmd/...` 通过；`cmd/migrate`、`cmd/mw-daemon-check` 无测试文件 |
| 规范基线 | [`CLI_PARADIGM.md`](../../specs/CLI_PARADIGM.md) Baseline v1.0；共享 profile 契约已同步 `contracts/sdk/profile.md` + `profile_resolution.py` + 两份 vendored 副本 |

---

## 1. 结论摘要

CLI 在**命令名层面**做了部分收敛（`up/down/logs/ps` 收口、`admin` 命名空间、旧别名转调、`start.*` 改为包装器），但**控制面语义没有收敛**：分发/help、凭据/服务器解析、输出/退出码、确认/dry-run、包装器各自维护逻辑，文档与实现互相矛盾。

核心缺口：

1. **无共享 CLI 内核与注册表**：`cmd/levier` 53 个文件全部在 `package main`，`cli.go` 手写 switch，usage 分散在 15+ 文件，无命令注册表。
2. **秘密边界失效**：`selfcheck --help` 会把 `LEVIER_ADMIN_TOKEN`/`LEVIER_DAEMON_TOKEN` 环境值作为 flag 默认值打印；多处硬编码弱默认 token（`admin-change-me`/`change-me`）。
3. **解析多套并存**：server/admin token/runtime token/profile 字段在 CLI 内部有多套顺序；Go CLI 与 Python SDK 的 profile 字段/解析漂移（审查时 Go 写 `runtime`，Python 读 `runtime_name`；此次已先同步共享契约与 Python 参考实现，Go 实现待迁移）。
4. **命令表面漂移**：`provider` 文档列出但主分发不可达且保留死代码；`mcp update` 语义歧义；`runner help` 可误启动；分组无参/多余参数行为不一致。
5. **输出/退出码/确认不一致**：`waiting=8` 未在旧参考文档；HTTP 409→2；检查/诊断类命令把认证/网络压成 1；无统一 JSON error envelope/`ok` 字段；破坏性操作确认策略不一致（`init --rotate`/`force`/`down --volumes` 无确认，`start.sh reset` 自行确认）。
6. **独立入口/包装器/ Python CLI 各自为政**：`cmd/migrate`、`cmd/mw-daemon-check` 不是薄包装；`start.sh`/`start.ps1` 仍做校验、默认值、`--tail 200`、确认；Python runtime/MCP/langgraph CLI 参数与退出码不统一。
7. **文档仍在定义第二套语义**：`CLI_REFERENCE.md`、`OPERATIONS_SURFACE.md` 含与规范冲突的命令/优先级/退出码/token 说明；`CONFIG.md §5`、`SDK_PARADIGM.md §10` 原有独立 profile 优先级副本（此次已改为引用共享契约）。

目标范式（见规范 §4/§5/§7-§10）：

> **一个注册表，一套内核解析，一种输出/退出契约；命令只做业务，入口只做转发，秘密永不作为默认值或输出。**

---

## 2. 审查发现与证据

### 2.1 安全与契约（P0）

| 编号 | 现象与证据 | 影响 | 对应规范条款 |
|---|---|---|---|
| P0-1 | `cmd/levier/selfcheck.go:21-25` 把 `LEVIER_ADMIN_TOKEN`/`LEVIER_DAEMON_TOKEN` 作为 flag 默认值；`flags.go:53-58` 的 `PrintDefaults()` 在 `--help` 输出；实测 `LEVIER_ADMIN_TOKEN=admin-super-secret go run ./cmd/levier selfcheck --help` 打印 `(default "admin-super-secret")`；`cli_test.go:159` 只测 `app init`/`daemon check` | 运行时秘密泄露；违背 `CLI_ACTIONS.md` “help 不打印 token 默认值” | `CLI-ARG-011`, `CLI-SEC-001`, `CLI-GATE-002` |
| P0-2 | 弱默认与隐式回退：`profile.go:172-189`（loopback 硬编码 `admin-change-me`）、`daemon.go:66-67`（无条件 `admin-change-me`/`change-me`）、`cmd/mw-daemon-check/main.go:28-29`、`dev.go:146-148`、`init.go:195-196`、`setup.go:97-100`、`up.go:219-220`、`stack_env.go:210` | 安全边界不清晰；开发默认被带进任意目标 | `CLI-SEC-003`, `CLI-SEC-004`, `CLI-SEC-005`, `CLI-RES-023/024` |
| P0-3 | Admin token 多套解析：`profile.go:172`（env→profile→loopback 默认）、`ops.go:44-52` 与 `app_list.go:32-35`（flag→env，不读 profile）、`provider.go:339-350`（flag→defaultAdminTokenValue）、`doctor.go:122-127`（env/config）、`console.go:155-203`（flag→file→env→profile，与“file preferred”相反）、`selfcheck.go:22`（仅 env）、`daemon.go:66-67`（hardcode） | `levier up` 写入 profile 的 token 多数管理命令不可用；不同命令可命中不同 token/默认值 | `CLI-RES-021..029`, `CLI-GOV-002` |
| P0-4 | Server 解析两套：`profile.go:97-108`（env→project→profile→默认）与 `credentials.go:160-174`（flag→env→profile→credentials→默认，忽略项目 `.levier.json`，优先级与 `contracts/sdk/profile.md §5` 不一致） | 项目/凭据/环境配置在不同命令下结果不同 | `CLI-RES-001`, `CLI-RES-028`, `CLI-GATE-004` |
| P0-5 | Profile 契约漂移（审查时）：Go `profile.go:22` 写 `runtime`；Python `profile_resolution.py` 的 `default_runtime_name` 只读 `runtime_name`，实测 Go 格式 profile 得到空值；Go 不识别 `LEVIER_APP_CREDENTIALS`/`LEVIER_APP_URL`/`LEVIER_URL`；Go 用 `yaml.Marshal` 与 Python 扁平解析器格式不一致；`--admin-token-file`/token source 文件环境变量缺失 | 多语言/多入口解析不一致；round-trip 不可对齐 | `CLI-GOV-002/003`, `CLI-RES-001..015` |
| P0-6 | Profile 是否保存 token 自相矛盾：`CLI_REFERENCE.md` L39-40 说 locators only、never admin token；L78-80/L266-268 又说 loopback profile 保存 token；`profile.go:14-15` 注释说 locators not secrets 但字段含 token；`setup` 文档说 token 仅在显式传入保存但代码自动写 `runtime_token: change-me` | 安全策略与用户预期冲突 | `CLI-GOV-007`, `CLI-SEC-005` |

### 2.2 命令表面、交互与输出（P1）

| 编号 | 现象与证据 | 影响 | 对应规范条款 |
|---|---|---|---|
| P1-1 | `levier provider` 在 `cli.go` 顶层无分发，但 `provider.go` 保留整套 `runProvider*`、`provider_test.go` 直接调用内部函数通过；`CLI_REFERENCE.md:299` 说 provider 不再公开，同文 `:318` 又写 `levier provider check`；`OPERATIONS_SURFACE.md:73` 列出 `provider` 兼容别名 | 用户命令不可达、文档冲突、测试掩盖死代码 | `CLI-CMD-004`, `CLI-CMD-012/013` |
| P1-2 | `mcp update` 在 `mcp.go:22` 与 `add` 共用 handler；规范草案/旧文档对 canonical/别名定位不一致；`mcp update`/`delete` 未出现在帮助；`model delete`/`run submit` 等隐藏别名无统一弃用规则 | 命令表面枚举不可机器验证 | `CLI-CMD-002/005/006/008/014/015` |
| P1-3 | 无参/多余参数/help：`runtime.go:12-15`、`provider.go:16-22` 无参 stdout 0；其他分组 stderr 2；`runner.go:31-43` 无 `help` 分支且不检查 `NArg()`，`levier runner help` 可能继续加载 `runner.yaml` 并启动；`console.go`、`up.go`、`migrate.go` 等不拒绝多余位置参数 | 脚本/用户行为不可预测 | `CLI-ARG-002/007/008/009`, `CLI-CMD-009/010/011` |
| P1-4 | `cli.go:95-99` 任何前置 `-` 参数都会走 `runServer`（包括 `levier --json status` 或未知 flag）；`serve` 使用 `flag.ExitOnError`（`main.go:73-75`）绕过统一退出/help 约定 | 无法有全局前置规范；入口行为分裂 | `CLI-ARG-010`, `CLI-CMD-017`, `CLI-LAY-006` |
| P1-5 | 破坏性确认不一致：`app.go:423`、`run.go:677` TTY 交互/`--yes`；`mcp.go:137-140`、`provider.go:484-487`、`ops_runs.go:175-178` 强制 `--yes`；`init.go:97-108/158` 与 `app.go:132-198` 的 `--force`/`--rotate` 无确认；`up.go:247-280` `down --volumes` 无确认；`start.sh`/`start.ps1` 自行弹 `reset` 且不转发 `--yes` | 同一破坏等级行为不同，可能绕过确认或脚本卡住 | `CLI-RUN-004/005/006`, `CLI-SEC-008`, `CLI-WRAP-003/004` |
| P1-6 | 退出码/错误：`run.go:341` `exitWaiting=8` 旧参考仅 0-5；`app.go:487-488` 把 HTTP 409 映射 2；`doctor.go`/`selfcheck.go`/`app_check.go`/`status.go`/`describe.go` 基本 0/1；`stack.go:268-271` 透传 Compose 原始码；`dev.go`/`runtime start` 透传 Python 退出码；`reportAPIError` 无统一 JSON envelope/`fix`；`--json` 失败仍人类文本 | 自动化脚本无法稳定分支；错误不可恢复 | `CLI-EXIT-001..010`, `CLI-OUT-001..010` |
| P1-7 | `run.go:78` 声明 `--watch` 但丢弃值；根 `run` 无 `--idempotency-key`/`--request-id`，而 `run submit` 有；`run.go:318-324` waiting 交互/退出行为仅部分实现；无 `waiting` 独立 JSON 形态 | 快捷/低层路径语义不一致 | `CLI-RUN-010`, `CLI-OUT-004`, `CLI-EXIT-005` |
| P1-8 | `--json` 覆盖不一致（如 `version/init/run/status/doctor/...` 有；`up/down/logs/ps`、`runner*`、`runtime init/start`、`dev`、`stack` 无）；无 success `ok` 字段、无统一 JSON error envelope | 机器可读面不可预测 | `CLI-OUT-001..009` |
| P1-9 | API/HTTP 双客户端：`apiclient.go`（4MB、envelope 解析、auth）与 `clihttp.go:23-41`（1MB、原始状态码）并存；`status/doctor/describe/dev` 直接 raw；`provider.go:316-323`/`mcp.go:45-52`/`ops.go:44-53` 重复 flag/client 工厂 | 超时/错误/脱敏/重试语义分裂 | `CLI-LAY-004/007`, `CLI-RUN-001/002` |
| P1-10 | `console.go:29` help 说 prefer `--admin-token-file`，实现 `resolveConsoleSecret`（`182-203`）先 `--admin-token`；`CONFIG.md:45` 说 console token 支持 `LEVIER_HTTP_CONSOLE_TOKEN`，`console.go:174` 只读 `LEVIER_CONSOLE_TOKEN` | 认证行为与文档不一致 | `CLI-RES-021/022` |

### 2.3 独立入口、包装器与 Python CLI（P1/P2）

| 编号 | 现象与证据 | 影响 | 对应规范条款 |
|---|---|---|---|
| P2-1 | `cmd/migrate/main.go` 直接 `config.Load`/`db.Open`/`db.Migrate`，只认 `--config` 默认 `levier.example.yaml`，所有错误退出 1；与 `levier admin migrate` 路径解析/退出码/脱敏不同 | 双实现漂移；无法保证 CLI 契约 | `CLI-WRAP-001`, `CLI-RUN-008` |
| P2-2 | `cmd/mw-daemon-check/main.go` 自建 flag（`--http` 非 `--server`）、无 env 支持、总是 JSON、所有错误 `os.Exit(1)`、硬编码弱 token；文档称薄封装但实际不是 | 旧入口绕过全部安全/输出/退出规则 | `CLI-WRAP-002`, `CLI-SEC-003`, `CLI-EXIT` |
| P2-3 | `start.sh`/`start.ps1` 仍做参数校验（mode/profile）、默认值（compose/env/runner/180s）、`logs --tail 200`、`reset` 交互确认、`--verbose` 回显；不转发 `--yes`；PowerShell 帮助宣称 `-Verbose` 但参数块未声明、`Timeout` 仅 int 秒 vs POSIX 支持 duration；解析错误退出 1 | 包装器是第二个控制面；跨平台语义不一致 | `CLI-WRAP-003/004/010` |
| P2-4 | Python CLI：`levier_runtime/cli.py:29-89` 配置错误统一退出 1、stdout/stderr/exit 未按规范；`levier_langgraph_runtime/__main__.py:88-101` 只支持 `--config` 且无 `--check/--print-config/--version/--log-level`；`levier_mcp_runtime/__main__.py` 无 `--version`、自有 argparse；`sdk/python/src/levier_app/cli.py:65-68` 凭据错误退出 2（规范要求 3）；`mcp`/`langgraph` 不读统一 profile 默认边界 | 产品进程 CLI 行为分裂；用户脚本错误处理不一致 | `CLI-WRAP-005/006/007`, `CLI-EXIT-011..013`, `CLI-LAY-008` |
| P2-5 | 共享 profile 契约：本次已同步 `contracts/sdk/profile.md`（canonical 字段/格式/`runtime_name` 兼容/token 绑定）与 `contracts/sdk/profile_resolution.py` + 两份 vendored 副本（`scripts/sync_sdk_profile.py` 校验通过）；`CONFIG.md §5`、`SDK_PARADIGM.md §10` 已改为引用。**仍待实现**：Go `cmd/levier/profile.go/credentials.go` 仍写 `runtime`、仍缺失 `LEVIER_APP_*`/`LEVIER_*_URL`/token-file env、仍用 `yaml.Marshal`、仍有多套 token/server 解析 | 规范已定但 Go 实现与规范冲突（属于迁移计划 Phase 0/3 必须修复） | `CLI-GOV-002/003`, `CLI-RES-001..029` |

### 2.4 文档与测试缺口

- `docs/reference/CLI_REFERENCE.md`：审查时仍含 `provider duplicate`、`--admin-token-file preferred`、loopback `admin-change-me` 默认、只列退出码 0–5、profile token 说明自相矛盾（见 P0-6/P1-10）；已在本次基线更新中降级为派生参考并修正冲突条目。
- `docs/reference/OPERATIONS_SURFACE.md`：审查时为 2026-11-21 旧快照，列 `provider` 顶层别名、缺 6/8 退出码、分类标记与规范不一致；已降级为历史/派生清单。
- `docs/logs/audits/SDK_CONVERGENCE_AUDIT.md`/`docs/specs/SDK_PARADIGM.md`：SDK 侧已有基线参考；CLI 此前只有历史设计稿 `CLI_ACTIONS.md`/`CLI_DISTRIBUTION_PLAN.md`，无现行规范。
- 测试：`cmd/levier` 22 个测试文件多为直接调用内部 `runXxx`，未覆盖分发层/全部 help/别名/隐藏命令/包装器/Python 入口；`cmd/migrate`、`cmd/mw-daemon-check` 无测试；无 `contracts/cli/`、`profile-fixtures`、`traceability`、golden 资产；`tests/contract/test_contract.py` 只校验 Python 两份 vendored 副本一致，不校验 Go CLI。`selfcheck` help 泄露未被现有 `TestHelpDoesNotLeakTokenDefaults` 捕获（该测试只测 `app init`/`daemon check`）。

---

## 3. 预期效果与子 agent 审查记录

### 3.1 设立的预期效果（审查输入）

初始 8 条预期效果：项目基准级规范正文、CLI 分层与共享内核、统一解析契约与秘密边界、命令表面与归属决定、统一调用/输出/退出/确认语义、验收门禁、非规范性现状/迁移文档分离、条款 ID 可追溯。经两轮子 agent 审查后采用并落入 `CLI_PARADIGM.md`：

1. 唯一规范正文 `docs/specs/CLI_PARADIGM.md`，带冲突优先级、治理规则、稳定条款 ID、版本规则与门禁。
2. Go `internal/cli` 共享内核 + 薄 `cmd/*` + Python 产品 CLI 共享外壳；分层职责与静态边界检查写入规范 §4。
3. 共享解析以 `contracts/sdk/profile.md` 为唯一权威；CLI 只补充 token 来源/目标绑定/秘密边界（§7）；`runtime_name` 为 canonical，旧 `runtime` 只读兼容；已同步共享契约与 Python 参考实现。
4. 命令表面 canonical/alias/compat 明确，`provider` 移除、`model` 唯一；顶层 admin 别名/`stack`/`run submit`/`mcp` 别名保留为 deprecated（`remove_in:"3.0"`）；`cmd/migrate`/`cmd/mw-daemon-check` 保留为 deprecated 薄包装；`start.*` 仅固定翻译转发；Python CLI 纳入统一契约。
5. 统一语法/help/version/位置参数、JSON 三形态、错误 code→退出码总表（0/1/2/3/4/5/6/8）、确认与 dry-run 模型（含 `maintenance prune` 默认 plan carve-out）、超时/重试/子进程/长驻服务规则。
6. 机器可读注册表 schema 字段、共享 profile fixture、离线 stub/fake 测试策略、Makefile/CI 接线、逐条款验证标签与机器追溯清单。
7. 现状证据与迁移阶段分别落在本文件与 `CLI_CONVERGENCE.md`，不写进规范正文。
8. 每个 MUST/SHOULD 条款带 `验证：` 门禁标签；注册表/测试/文档按 ID 追溯；`CLI-GATE-008` 校验覆盖与悬空引用。

### 3.2 子 agent 审查轮次与处理

| 轮次 | 审查对象 | 主要意见 | 处理结果 |
|---|---|---|---|
| 第 1 轮 | 预期效果 8 条 | 需明确权威来源/冲突优先级；秘密边界需可判定、弱默认与 loopback 判定错误；profile canonical 与 Go/Python 漂移；命令归属需先决定（provider/migrate/mw-daemon-check/start/Python）；退出码/envelope/waiting 需总表；需 requirement ID 与可执行门禁；审计与计划分离；文档降级 | 采纳全部结构化建议；据此起草规范正文与共享 profile 修订 |
| 第 2 轮 | `CLI_PARADIGM.md` 初稿 | 发现 P0：优先级表重复且与共享契约冲突；profile 格式/字段/弱默认/目标绑定与 SDK 冲突；退出码/等待 JSON 矛盾、缺 error.code→exit 表；破坏性条件模型与 maintenance prune 冲突；`mcp update`/`run` 无参矛盾；alias vs compatibility 混淆；cmd/migrate、mw-daemon-check、start.* 缺自足决定/完整映射；Python 入口名与 MCP/LangGraph 配置边界；注册表 schema 字段不足；service/长驻规则缺失；引用章节缺失；门禁映射不可执行；文档尚含冲突条目 | 已：同步共享 profile 契约与 Python 参考实现 + `CONFIG.md §5`/`SDK_PARADIGM §10`；重写规范正文：删除重复优先级表并由共享契约承载；补全 token 来源/绑定/错误分类/弱默认例外；定义 JSON 三形态、error.code→exit 总表、waiting=8；补条件破坏性 + maintenance prune carve-out；明确 `mcp update`/`run`、canonical/compat 区分与 legacy 决定；补注册表完整字段、长驻/Python 规则、完整 wrapper 翻译表；修章节交叉引用；逐条款加验证标签；更新派生文档顶部与冲突条目；本审计与计划文档落地 |
| 第 3 轮 | 修订后规范 + 共享契约 + 审计/计划/文档降级 | 发现：profile 显式 `--credentials` 覆盖缺失、runtime/app 名称规则未进共享契约、MCP env 与共享 `mcp_socket` 冲突、破坏性定义过宽且漏 `runtime init --force`/`setup --reset`、`destructive_when` 格式未定义、注册表缺双形态/角色/legacy_mapping/summary/flag description、GATE-008 连续性与 CLI-RES 保留区冲突、GATE-004 token 对比范围不可实现；P1 派生文档断链/`runtime` 残留、`remove_in` 弃用期不足、计划/审计索引与复核状态未更新 | 已：profile 契约/参考实现加入显式 override 与 `resolve_runtime_name`/`resolve_app_name` 并补契约测试；规范重写对应条款（`CLI-RES-001/005/006/024`、`CLI-RUN-004/010`、`CLI-WRAP-004/005/006/008`、`CLI-CMD-009/016`、`CLI-GATE-001/004/008` 等）；`remove_in` 统一为 3.0；文档断链/残留、MAP 索引、计划 DoD 修正 |
| 第 4 轮 | 修订后规范 + 共享契约 + 审计/计划/文档降级 | 发现剩余 4 个 P0：项目/用户 profile `runtime` 字段措辞冲突；`CLI-RUN-006` 的 `destructive_when` 字面不符 DNF；`CONFIG.md §5.3`/`SDK_PARADIGM.md §10.2/10.3` 优先级摘要与共享契约不一致；`CLI-GATE-004` 第①组把未实现的权限/写入断言要求 Python 对齐。其余 P0-A..E 项通过 | 已修复四项（`CLI-RES-005`、`CLI-RUN-004/006`、`CONFIG/SDK_PARADIGM` 引用摘要、`CLI-GATE-004` 拆分共享 vs CLI 专用断言），复跑 `sync_sdk_profile.py --check` 与契约测试 8/8 通过；追加只读冻结确认结论：**可冻结为 Baseline v1.0**（无剩余 P0） |

---

## 4. 需求追溯矩阵（现状 → 规范条款）

| 审查要求/缺口 | 现状证据（见 §2） | 规范条款 | 迁移阶段（见 Plan） |
|---|---|---|---|
| 唯一权威/冲突优先级 | §2.4、P0-6 | `CLI-GOV-001..008` | Phase 0/5 |
| 秘密边界/help 泄露/弱默认 | P0-1, P0-2, P0-6 | `CLI-SEC-001..010`, `CLI-ARG-011` | Phase 3（P0 修复先行） |
| 共享 profile 解析与格式 | P0-3, P0-4, P0-5, P2-5 | `CLI-RES-001..015`, `CLI-GOV-002/003` | Phase 0/3 |
| CLI token 来源/绑定 | P0-3, P1-10 | `CLI-RES-020..029` | Phase 3 |
| 命令表面与归属 | P1-1, P1-2, §2.3 | `CLI-CMD-001..017` | Phase 2 |
| 分发/参数/help 规则 | P1-3, P1-4 | `CLI-ARG-001..015`, `CLI-CMD-009..013` | Phase 1/2 |
| 确认/破坏性/dry-run | P1-5 | `CLI-RUN-004..006`, `CLI-SEC-008` | Phase 2/3 |
| 输出/JSON/错误 envelope | P1-6, P1-8 | `CLI-OUT-001..010`, `CLI-EXIT-002` | Phase 1/2 |
| 退出码总表/长驻服务 | P1-6, P2-4 | `CLI-EXIT-001..014` | Phase 1/4 |
| 共享内核/分层 | §2 摘要 1、P1-9 | `CLI-LAY-001..008` | Phase 1 |
| 独立入口/包装器 | P2-1, P2-2, P2-3 | `CLI-WRAP-001..004/009/010` | Phase 4 |
| Python CLI | P2-4 | `CLI-WRAP-005..008`, `CLI-LAY-008` | Phase 4 |
| 注册表/门禁/追溯 | §2.4、测试缺口 | `CLI-CMD-009..013`, `CLI-GATE-001..012`, `CLI-COMP-010` | Phase 0/5 |
| 文档降级/派生 | §2.4 | `CLI-GOV-007`, `CLI-COMP-007` | Phase 5（基线已降级） |

---

## 5. 风险与未决事项（交给计划跟踪）

1. **共享 profile 契约变更后 Go 实现尚未对齐**：`cmd/levier/profile.go/credentials.go` 仍写 `runtime`、缺环境变量、格式不一致；Phase 3 必须落地并走 `contracts/cli/profile-fixtures`，不得回退共享契约。
2. **弱默认清理影响现有 E2E/dev 脚本**：`tests/e2e/fault_matrix.py` 等仍使用 `admin-change-me`/`change-me` 作为显式 env 默认（测试侧显式，不属于产品默认，但需在迁移中统一为显式 fixture/env）。
3. **破坏性语义变化**（409→5、JSON `ok`、`waiting` JSON、`maintenance prune` 默认 plan、顶层别名弃用警告等）属于已发布 1.0.x 行为变化风险；按 `CLI-COMP-002/004` 需在发布计划中明确按 major 轨道处理。
4. **平台差异**：Windows 0600 权限/信号语义、PowerShell wrapper、路径引号/转义需跨 OS CI；`profile_resolution.py` 平台分支需可注入 probe 或在 OS 矩阵运行。
5. **离线门禁依赖**：核心门禁必须用本地 stub HTTP/fake docker/fake DB/伪 TTY 实现，不得把 Docker/PostgreSQL 作为唯一验收；现有 E2E 与 Makefile 接线需在 Phase 5 调整。
6. **文档降级范围**：除本次已更新的 `CLI_REFERENCE.md`/`OPERATIONS_SURFACE.md` 顶部外，`docs/guides/*` 中仍有旧 token/默认/命令示例，Phase 5 需逐项清理或标派生；不得让指南反override规范。
7. **兼容窗口**：基线 1.0 registry 中 `remove_in:"3.0"` 均为计划最低移除版本；实际发布号由 release 流程决定，不以规范正文代替排期。

---

## 6. 参考

- 规范正文：[`docs/specs/CLI_PARADIGM.md`](../../specs/CLI_PARADIGM.md)
- 迁移计划：[`docs/logs/plans/CLI_CONVERGENCE.md`](../plans/CLI_CONVERGENCE.md)
- 共享 profile 契约：[`contracts/sdk/profile.md`](../../../contracts/sdk/profile.md)
- 共享 profile 参考实现：[`contracts/sdk/profile_resolution.py`](../../../contracts/sdk/profile_resolution.py)
- SDK 收敛历史参考：[`docs/logs/audits/SDK_CONVERGENCE_AUDIT.md`](SDK_CONVERGENCE_AUDIT.md)、[`docs/specs/SDK_PARADIGM.md`](../../specs/SDK_PARADIGM.md)
- `docs/logs/audits/CLI_CONVERGENCE_AUDIT.md`：CLI 现状证据与审查记录（非规范）。
- `docs/logs/plans/CLI_CONVERGENCE.md`：CLI 收敛迁移计划与 DoD（非规范）。
- 历史 CLI 设计/路线（非规范，本地产物可忽略）：`docs/logs/plans/CLI_ACTIONS.md`、`docs/logs/plans/CLI_DISTRIBUTION_PLAN.md`。
