<!-- Levier — CLI 控制面收敛迁移计划（非规范性执行计划）. -->

# Levier CLI 控制面收敛迁移计划（非规范性）

> 本文件是执行与验收计划，**不构成实现规范**；规范正文见
> [`docs/specs/CLI_PARADIGM.md`](../../specs/CLI_PARADIGM.md)。
> 本计划中的阶段/版本/文件状态可以随实施更新，不得反向覆盖规范；规范冲突时以规范为准，
> 需要改变规范时按 `CLI-COMP-001..004` 先修订规范。
> 本计划已实现为仓库跟踪文件（非 `*_PLAN.md` 命名，不受 `.gitignore` 忽略）。

| 项目 | 内容 |
|---|---|
| 计划基线 | `2026-12-19`，对应规范 Baseline v1.0；审查证据见 [`CLI_CONVERGENCE_AUDIT.md`](../audits/CLI_CONVERGENCE_AUDIT.md) |
| 目标 | 将 `levier` 主命令、独立兼容入口、源码包装脚本与 Python 产品 CLI 收敛到 `CLI_PARADIGM.md` 定义的单一共享内核与统一语义 |
| 规范性前置 | `contracts/sdk/profile.md` 已同步（canonical `runtime_name`、扁平格式、token 绑定）；`CONFIG.md §5`、`SDK_PARADIGM.md §10` 已改为引用共享契约。Phase 0 必须补齐机器资产后再启用门禁 |
| 版本策略 | 规范 `1.0` 为首次 CLI 规范化基线；按 `CLI-COMP-002/004`，对已发布 1.0.x 有行为变化的项（409→5、`--json` 加 `ok`/error envelope、waiting JSON、maintenance prune 默认 plan、别名弃用警告、wrapper 行为等）统一按 **major 发布轨道**交付，不混入 patch；具体发布号由 `RELEASE.md` 流程确定 |
| 非目标 | 不改变控制面 HTTP/WS/gRPC 线格式、Run 状态机、调度/存储实现；不把用户自写 `app.py`/`runtime.py` 的参数纳入兼容承诺；不重写 Console 前端 |

## 0. 实施进度（2026-12-19 首轮实现）

- [x] Phase 0 首批：`contracts/cli/{commands.schema.json,commands.yaml,traceability.yaml,profile-fixtures/profile_cases.json,schemas/*,architecture-exceptions.yaml}`、`scripts/cli_check.py`、`tests/contract/cli/test_cli_baseline.py`、`make cli-check`（含 35 个 placeholder success schemas、9 个 entrypoints、收紧 schema 与假阴性检查）。
- [x] Phase 3 首批（部分）：`selfcheck --help` 泄露修复、CLI 隐式弱默认清理、Go profile canonical JSON 编解码/非 UTF-8/`runtime_name` 兼容、`resolveRuntimeName`/`resolveAppName`、`LEVIER_APP_CREDENTIALS`/`~`/server 优先级、`adminTokenForServer` 目标绑定、`~` 凭据/config/profile 路径展开、profile 原子写入、`provider` 死代码/帮助残留清理、`cmd/mw-daemon-check` 弱默认清理；Go/Python profile fixture 双向对等与 8+5 测试。
- [x] Phase 2 局部：删除 dead `runProvider*`、`model` help/usage/错误统一、model list/connect/remove/check 多余参数拒绝、`runner help`/`runner help extra` 修正。
- [x] Phase 1 首批（入口与内核骨架）：`cmd/levier` 收敛为薄 `main`（调用 `internal/cli.Run`），全部命令实现迁入 `internal/cli/commands`；`serve` 改为返回退出码且移除 `os.Exit`；新增 `internal/cli/clierr`（统一错误码/退出码/HTTP 分类）、`internal/cli/render`（`ok:true` success、waiting、统一 error envelope、递归脱敏、共享确认/dry-run 冲突）、`internal/cli/legacy` 薄包装助手；`version --json` 增加 `spec_version`/`command_schema_version`。
- [x] Phase 2/3 本轮追加：全部成功 JSON 输出统一补齐 `ok:true`；API 调用统一 `X-Request-ID`、4MiB 响应上限、409/412→5、401/403→3、429/5xx→4、未知业务码安全落 `details.upstream_code`、不回传原始响应体；JSON 模式 API/确认错误写 stdout envelope；`--dry-run`+`--yes` 互斥；`down/stack down --volumes`、`app init/init --force/--rotate`、`runtime init --force`、`setup --reset`、`model/mcp remove`、`run cancel`、`ops runs cancel`、`runner service uninstall` 统一确认；`maintenance prune` retention disabled→5、DB 连接失败→4；`runtime start` 按 `CLI-RES-024` 完整 token 优先级/profile 绑定与子进程退出 6；`runner` token 优先级/文件互斥/缺失退出 3；`daemon check`/`selfcheck` 支持 token-file 与控制面 YAML 的 daemon/admin token fallback。
- [x] Phase 1 内核第二批：新增 `scripts/gen_cli_registry.py` 从 `contracts/cli/commands.yaml` 生成并校验 `internal/cli/registry/registry_gen.json`（`make cli-check` 接入）；新增 `internal/cli/registry`（默认快照、路径/别名 canonical 解析、最长前缀 ResolveArgs、子命令、flag 元数据）与 `internal/cli/flags`（声明式解析：`--flag value`/`--flag=value`、bool 严格语法、`--`、help 优先、类型校验、必填/互斥/依赖、positionals min/max/variadic、DNF destructive 求值）及测试。
- [x] Phase 2 JSON preflight 化：`parseFlagSet` 与 ops 解析错误在 `--json` 下输出 error envelope；`app/init/run/model/mcp/ops/runtime/describe/config/setup/maintenance/migrate/daemon/selfcheck/status` 等预检、凭据缺失、参数校验、配置加载/DB 连接错误统一走 `failWith`/`render.Failure`（退出码 2/3/4 与 envelope 一致）；`doctor/app check/selfcheck/daemon check` 检查报告保留自身 `ok` 语义；`admin config check` 文件缺失→2、校验失败→1；`admin migrate/maintenance` DB 连接→4；`status/describe` 网络/上游/认证分类修正。
- [x] Phase 2 help/别名/弃用：`help [command path...]` 走注册表解析多词 canonical 路径、别名/兼容映射说明与未知路径退出 2；`--help`/`-h` 在 `--` 前优先于未知 flag/缺失值；已弃用 alias/compat（顶层 `ops/migrate/...`、`model delete`、`mcp update/delete`、`run submit`、`stack*`）统一向 stderr 输出 `remove_in: 3.0` 警告且不影响 stdout/退出码。
- [x] Phase 4 Python CLI：LangGraph runtime 入口迁移到共享 `levier_runtime.cli.run_cli`（新增 `validate` 配置校验 hook，支持 `--config/--check/--print-config/--version/--log-level/--help`，缺 `runtime.graph`/非法 spec/缺 token 退出 2/3，`--print-config` 脱敏并显示 graph/final）；新增 `execution/langgraph_runtime/tests/test_cli.py`。
- [x] 首轮双路审查修复与下一轮：修复 `app init --rotate` 未持久化新 key/重复确认/预检副作用与 `init` credentials server 优先级；`run` 根命令补齐 `--prompt`/`--idempotency-key`/`--request-id`/`--watch=false`/`--no-watch` 互斥、`run watch` 失败 JSON error envelope 与 `run resume` 参数校验；help 隐藏所有动态默认值（新增 profile/env 哨兵扫描测试）并把 canonical 路径/弃用警告统一；check 命令（doctor/selfcheck/app check/daemon check）按 2/3/4/1 分类并统一 error envelope；token-file 错误不再静默、selfcheck `--deep` 缺 token→3、confirmation 顺序按 2→3→5 修正；`ops runs cancel` 先读状态；`--wait` 移除、`up` readiness 超时→5、compose 失败→6/缺 docker→1、serve 启动错误分类与 gateway 返回值；API 客户端实现 GET/HEAD/Idempotency-Key 重试（3 次、指数退避+jitter、Retry-After、不重试 4xx 冲突）、`httpGet` 4MiB 上限与 request id、递归脱敏 typed map/URL userinfo；Python/契约侧修复 `start.ps1` 双横线参数与 reset 选项转发、两 wrapper 空值/服务名/`--`/脱敏 `--verbose` 与 wrapper 契约测试，runtime profile token 目标绑定、`~`/config 相对 `auth_token_file`、Python Runtime run_cli 退码与 validate 测试、MCP profile 共享 resolver 与启动/stdio 退码测试、App CLI 认证/初始连接退码、LangGraph `--check` 导入校验、三份 vendored profile 副本字节同步与 `sync_sdk_profile.py --check`、契约负例测试、wrapper 接入 `cli-check`、`version.schema` 与派生文档修正。
- [x] 第二轮双路审查修复：Go 侧补齐 `commands.yaml` 全部 365 个 handler flags（含 `--json`、静态默认、互斥/超时作用域与 `run` prompt min=1）、`cli_check.py` 增加 handler flag 静态漂移校验与架构静态检查（`internal/cli/commands` 过渡例外登记在 `architecture-exceptions.yaml`）；`setup --reset` 只应用显式 flags；控制面配置相对 token/secret/url 文件路径相对配置文件目录解析；API 重试加整体 timeout 上限与 `Retry-After` 超时失败 4；`selfcheck`/`doctor` 凭据与配置错误传播、`init` 凭据读取错误/`--force` 确认修正；`app/init` JSON 失败统一 error envelope；credentials fallback `<profile_dir>/<app>.json` 与 `LEVIER_APP_CREDENTIALS` 优先级；`--help=false` 作为用法错误、`run --watch false` 等分离 bool 拒绝；`run --with-app` 子进程非零退出映射 6；`up --mode host` token 预检/配置目录 `.env`/错误传播；docker/compose 缺失退出 1 与 `up --dry-run` 不依赖 Docker；`console`/`mcp`/`stack`/`run watch/show/cancel/resume` 多余位置参数拒绝；MCP socket 客户端优先级与 runtime env 不被 profile 覆盖；`runner.yaml token_file` 0600 校验；help 改由注册表元数据渲染（路径/摘要/位置参数/类型/必填/静态默认/互斥/timeout 作用域/破坏性提示）；`Makefile cli-check` 覆盖完整 Go/Python CLI 测试、`cli_check.py` 接入 `lint`；新增 help 矩阵/负例、架构/flag 漂移门禁负例测试。
- [x] 两路审查后追加修复（第三轮）：补齐 `admin daemon check` 的 `*Var` flag 提取与注册表 7 个 flags（含 `--token`/`--grpc`/`--server`/`--daemon-id`/`--admin-token`/`--runtime`/`--timeout` 及 `timeout_scope: overall`）；`daemon check` 迁到共享 `parseFlagSet`（`--help=false` 与 JSON error envelope）、`version` 迁到共享 parser（help 优先、`--`、`--json` envelope、`--version --json`）、`parseFlagSet` 统一拒绝零位置参数命令的多余参数、`runHelp` 解析 group alias 子路径；修复 `setup --show` 清空 server、`app rotate-key` 确认前预检、`doctor` profile/project 配置凭据缺失不再跳过、config/runner/stack/host-runner 相对路径 `~` 展开、`selfcheck` client MCP socket 去掉 `LEVIER_MCP_SOCKET` 回退、移除未注册 `runner service remove`、未知业务错误码统一 `UPSTREAM_ERROR`(4) 并置 `details.upstream_code`、API retry 在调用方有整体 deadline 时不再被单请求 timeout 截断；`commands.yaml` 补齐 console/runner/selfcheck/app init/down/stack down 互斥与 CLI-RUN-003 timeout scope；架构例外改为逐文件登记、校验过期版本与模式命中，`cli_check.py` 扩展 forbidden patterns/Python shared helper 检查/文档命令与 flag 校验并更新文档；Python MCP Windows 显式 `--socket` 保留、App 凭据非法 UTF-8/bool version 归 `CredentialsError`、Python CLI 测试清除环境变量隔离；CI `python` job 接入 `make cli-check` 并新增 macOS/Windows wrapper matrix，wrapper 保留调用方 cwd、拒绝非法 option 形态并补 exit/cwd/verbose 测试。
- [x] 验证轮追加：MCP Windows endpoint 测试改为仅替换模块 `os` 引用（POSIX CI 安全）；`start.sh --verbose` 修复 `--token=value` 形式泄露并补 `=` 脱敏测试；`start.ps1` 恢复“先本地构建再 PATH 全局 levier”顺序；App 凭据非法 UTF-8 测试 POSIX chmod 0600 以真正覆盖 decode 错误；docs/flag 门禁支持 `[--flag]`/`|` 形式并补全 flag+未知 flag 负例、过期例外版本负例；新增 `cli-lint`（registry/cli_check/profile sync）并接入 `make lint`，CI `go` job 安装 Python 校验依赖。`make cli-lint` 通过。
- [x] 最终验证修复：`admin selfcheck --deep` MCP hop 支持 `tcp://host:port`/Unix socket 拨号并补 TCP 测试（修复 `levier up` 默认 TCP endpoint 无法检查）；`config.Load` 对配置文件路径及 env 注入的 token/secret 文件路径统一 `~` 展开并补测试；bool `--flag=1/0/t/f` 等非法内联值在共享参数校验阶段退出 2（仅接受 true/false 大小写不敏感）；Python 入口静态检查扩展到 argparse/os.environ/sys.exit 并为 MCP Runtime/App CLI 登记逐文件例外；`CLI-LAY-005` 例外要求精确文件路径（禁止通配符/大括号）且 clause_ids 非空；修正 OPERATIONS_SURFACE 的 setup/selfcheck/daemon check flags 与 CLI_REFERENCE 的 `LEVIER_MCP_RUNTIME_SOCKET` 文档。
- [ ] 其余 Phase 0/1/2/3/4/5 工作：dispatcher/handlers 完全迁到 `internal/cli/flags` 与注册表驱动（当前逐文件架构例外仍覆盖 handlers 的 `flag.NewFlagSet` 等）；完整 CLI-GATE-002/003/005/006/007 golden 与 CI `lint/test/contract-check` 全接线、`cli_check` 机器可读报告；`--admin-token-file`/profile/config token fallback 全覆盖；`start.ps1` PowerShell 顶层参数块受 Windows PowerShell 5.1 字面 `--` 参数绑定冲突限制（已登记例外并保留手写 `-Verbose`/`-Help` 同义开关与 POSIX 行为测试）；剩余 e2e/弱默认 fixture 清理。
- 最近验证：`make cli-check` 与 `make cli-lint`（均退出码 0；覆盖注册表/架构/文档/例外静态门禁、profile 同步、baseline+wrapper 契约测试、完整 Go CLI/config/runner 测试与 vet、runtime SDK/LangGraph/MCP CLI、SDK App CLI 测试）；`go test ./internal/ops/selfcheck`、`python scripts/gen_cli_registry.py --check`、`python scripts/sync_sdk_profile.py --check`、`tests.contract.test_contract` 通过。

---

## 1. 前置条件与基线

开始实现前必须满足：

1. 规范正文 `CLI_PARADIGM.md` 冻结为 Baseline v1.0；任何实现发现规范缺口先按 `CLI-COMP-008` 修订规范。
2. `contracts/sdk/profile.md` 与 `contracts/sdk/profile_resolution.py`、两份 vendored 副本、`scripts/sync_sdk_profile.py`、`tests/contract/test_contract.py` 保持同批变更；`CONFIG.md §5`/`SDK_PARADIGM.md §10` 不得再复制优先级表。
3. 本计划 §2 的归属/版本决定经维护者确认（记录在 §2 决策登记表，不再等待实施期临时决定）。
4. 现有测试基线（`go test ./cmd/...` 等）记录为起点；新门禁按 Phase 0 落地，禁止以“迁移中”为由长期豁免核心门禁。

---

## 2. 决策登记表（必须在 Phase 0 前确认）

| 决策项 | 结论（与规范一致） | 规范条款 | 影响文件 |
|---|---|---|---|
| `model` / `provider` | `model connect|list|check|remove` 唯一 canonical；`provider` 禁分发并移除死代码/文档/测试入口 | `CLI-CMD-004/005`, 附录 A | `cmd/levier/cli.go`、`provider.go`、`provider_test.go`、`docs/reference/*` |
| 顶层 admin 别名 | 保留为 deprecated 别名 → `admin ...`；`remove_in:"3.0"`；无独立 flags/handler | `CLI-CMD-006/015`, `CLI-COMP-005` | `cli.go`、`admin.go`、`commands.yaml` |
| `stack` | compatibility 原始 Compose 透传；受统一解析/确认/流/退出约束；`deprecated:true, remove_in:"3.0"`；不新增能力 | `CLI-CMD-007/016`, `CLI-RUN-007` | `stack.go`、`commands.yaml` |
| `run submit` | compatibility 低层入口；与根 `run` 共用实现/flag 映射；`deprecated:true, remove_in:"3.0"` | `CLI-CMD-008/015`, `CLI-RUN-010` | `run.go`、`commands.yaml` |
| `mcp update` / `mcp delete` | 别名 → `mcp add` / `mcp remove`；不再作为 canonical；`deprecated:true, remove_in:"3.0"` | `CLI-CMD-014/015` | `mcp.go`、`commands.yaml` |
| `cmd/migrate` | 保留为 deprecated 薄包装（`remove_in:"3.0"`）：`-config`/`--config` → `admin migrate up`；共享内核/输出/退出 | `CLI-WRAP-001` | `cmd/migrate/main.go`、`internal/cli/...` |
| `cmd/mw-daemon-check` | 保留为 deprecated 薄包装（`remove_in:"3.0"`）：完整 legacy flags 映射 → `admin daemon check`；无弱默认/固定退出 1 | `CLI-WRAP-002` | `cmd/mw-daemon-check/main.go`、`internal/cli/...` |
| `start.sh`/`start.ps1` | 薄包装：定位/构建 + 规范 §10 翻译表 + 转发；`reset`→`down --volumes`；确认由 CLI 统一处理；无 `--tail 200`/默认值/校验/确认 | `CLI-WRAP-003/004/010` | `start.sh`、`start.ps1` |
| `levier [-config PATH]` | compatibility → `serve --config PATH`；`deprecated:true, remove_in:"3.0"` | `CLI-CMD-017`, 附录 A | `cli.go`、`commands.yaml` |
| Python 产品 CLI | 统一纳入规范：echo/react 用 `levier_runtime.cli.run_cli`；langgraph 迁到标准 flags/共享 CLI；MCP 自有明确 flags/config/exit；App CLI 凭据错误退出 3、共享 profile 解析 | `CLI-WRAP-005..008`, `CLI-EXIT-011..013`, `CLI-LAY-008` | `execution/*/__main__.py`、`sdk/python/src/levier_app/cli.py` |
| 弱默认与 `change-me` | Go CLI/包装器一律禁止隐式弱默认；仅保留 SDK Runtime 本地缺省配置例外（`CLI-SEC-003`）；`levier up` 默认生成强随机 token；E2E fixture 必须显式传 token | `CLI-SEC-003/004/005`, `CLI-RES-023..025` | `profile.go`、`daemon.go`、`dev.go`、`up.go`、`setup.go`、`init.go`、e2e fixtures |
| Profile canonical 字段 | `runtime_name` 写入；旧 `runtime` 只读兼容；Go 实施共享格式（§ profile.md §2）与 `LEVIER_APP_CREDENTIALS`/`LEVIER_APP_URL`/`LEVIER_URL`/token-file env | `CLI-RES-001..015/020..029` | `profile.go`、`credentials.go`、`resolve/`、`CONFIG.md`/`SDK_PARADIGM.md` 保持引用 |

---

## 3. 分阶段执行与 DoD

> 每个阶段必须产出可验证门禁报告；未通过该阶段门禁不得进入下一阶段。阶段之间允许并行准备，但门禁顺序不可跳过。

### Phase 0：契约与机器资产冻结（必须先于代码重构）

**交付物**

- `contracts/cli/commands.schema.json`：覆盖 `CLI-CMD-009..011` 全部字段（flags/positionals/json_schemas/destructive/destructive_when/timeout_scope/aliases/deprecated/remove_in/clause_ids/verification_gates/streams）。
- `contracts/cli/commands.yaml`：完整枚举基线命令/别名/兼容/隐藏路径与 legacy 映射（含 §10 wrapper 映射、Python CLI 独立表）。
- `contracts/cli/traceability.yaml`：逐条款 ID → 验证门禁/测试路径；初始全量覆盖 `CLI_PARADIGM.md` 非 `(R)` 条款。
- `contracts/cli/schemas/`：各命令 success/waiting/error JSON schema 引用（initial 可用通用 envelope + 每命令字段定义）；共享动态字段归一化规则。
- `contracts/cli/profile-fixtures/`：覆盖 `CLI-GATE-004` 的 profile/project/env/credentials/token/格式/平台 fixture；Go/Python runner 约定。
- `contracts/cli/architecture-exceptions.yaml`：迁移期例外（含条款 ID、文件、责任人、截止版本），初始包含存量 `cmd/levier` legacy 文件清单并设退出条件。
- `tests/contract/cli/` 目录与 `make cli-check`（先允许 Phase 0 验证 schema/fixture/负例骨架；所有门禁必须可运行且不能误报通过）。
- 更新 `CONFIG.md §5`/`SDK_PARADIGM.md §10`/`contracts/sdk/profile.md` 的引用一致性检查；`docs/reference` 当前基线降级声明已存在，Phase 0 补齐由注册表生成/校验的脚本入口（可用过渡表，但必须指向 `commands.yaml`）。

**DoD**

- [ ] `commands.schema.json` 可通过 schema 校验；`commands.yaml` 覆盖 `CLI-CMD-014/015` 全部基线路径且无未知引用。
- [ ] `traceability.yaml` 覆盖全部非 `(R)` 条款 ID；`CLI-GATE-008` 可解析并报告未覆盖项（当前允许列出 Phase 1-5 待实现测试但必须登记）。
- [ ] `profile-fixtures` 在 Go/Python（当前 Python 参考实现已更新）上运行，记录基线差异失败项（作为 Phase 3 修复依据，而非跳过）。
- [ ] `docs/logs/audits/CLI_CONVERGENCE_AUDIT.md` 与本计划索引被 `docs/README.md`/`docs/MAP.md` 引用。

### Phase 1：共享 Go CLI 内核与薄入口

**交付物**

- 新建 `internal/cli/`（建议布局见规范 §4）：`Run(argv, stdio, env) int`、`registry`、`flags`、`resolve`、`render`、`adapters`、`commands`。
- `cmd/levier/main.go` 改为薄入口调用 `internal/cli.Run`；现有 `runServer` 中 `os.Exit` 收口为 `serve` 命令返回错误/退出码（业务函数不得直接退出）。
- 统一解析上下文（`resolve`）：接入共享 profile 规则（Go 实现 § `profile.md`：扁平格式/转义/BOM/CRLF/`runtime_name` 兼容/`LEVIER_APP_*`/token 全部来源/target 绑定/0600/原子写）。
- 统一 `render`：human/JSON success `ok:true`/waiting 对象/error envelope/`error.code`→退出码总表/确认内容流 stderr/dry-run 计划；统一 `http` adapter（auth、X-Request-ID、4MiB 上限、重试策略、错误 envelope 解码、脱敏）。
- 静态边界检查 `CLI-GATE-007` 与临时例外清单；已有命令按域逐步迁移到 handlers，但不得再新增在 `cmd/levier` 的业务逻辑。

**DoD**

- [ ] `internal/cli.Run` 可驱动至少全部只读命令（`version/status/doctor/describe/selfcheck/admin config check/admin ops ...`）通过分发/语法/输出 golden 门禁。
- [ ] `CLI-LAY-006` 通过：`cmd/levier` 中除 `main` 外无 `os.Exit`/`log.Fatal`；新代码无第二套 flag/http/env 解析。
- [ ] `CLI-GATE-007` 通过或存量例外全部登记且不新增；`CLI-GATE-001/003/005` 在新内核上通过（旧内置 `cmd/levier` 兼容路径逐步接入注册表）。
- [ ] `profile-fixtures` 中 Go 解析器与 `profile_resolution.py` 的共享 profile 规则（格式/字段/优先级/名称解析）比较断言全部通过；Go 旧 `yaml.Marshal`/`runtime` 字段等冲突实现必须在 Phase 1 内替换；CLI 专用 token/目标绑定/命令级集成断言可在 Phase 3 验收完成。

### Phase 2：命令表面与交互语义收敛

**交付物**

- 按注册表迁移全部命令到 `internal/cli/commands/*`：规范化路径、别名/兼容路径映射；删除 `provider` 分发/死代码及关联测试写法（改为经 `Run` 的测试）。
- 修复已知分发缺陷：`runner help`/NArg、`run`/`up`/`console`/`migrate` 等多余位置参数、根无参/分组无参/`run` 无参语义、`help <command path>`、前置 flag 仅 `-config`/`--config` 兼容。
- 统一 flags/help/timeout scope/positionals：`run` 根与 `run submit` flag 矩阵、`--watch`/`--no-watch`、`--idempotency-key`/`--request-id`、`--dry-run`/`--yes` 互斥；`maintenance prune` 默认 plan/`--yes`/retention disabled 5；条件破坏性（`down --volumes`、`init/app init --force/--rotate`、`runtime init --force`、`setup --reset`、`stack down --volumes`、`model/mcp remove`、`run cancel`、`runner service uninstall`）。
- 统一输出/退出：所有支持 `--json` 的命令加 success `ok:true`、error envelope、`fix`、waiting 对象；修复 409→5、检查类命令认证/网络映射、`exitWaiting=8` 文档/注册表；`version --json` 加 `spec_version`/`command_schema_version`。
- 清理 `docs/reference/CLI_REFERENCE.md` 与 `OPERATIONS_SURFACE.md` 的冲突条目（`provider` 引用、`--admin-token-file preferred`、`admin-change-me` 默认、退出码 0–5、profile token 矛盾），改为引用规范/注册表（或生成）。

**DoD**

- [ ] `CLI-GATE-001/003/005/007/008` 全绿；`commands.yaml` 与实现 100% 一致，无不可达/未注册命令。
- [ ] 所有破坏性操作矩阵 golden 覆盖；默认 plan/maintenance carve-out 与 `--yes`/`--dry-run` 冲突退出 2。
- [ ] 所有 `--json` 命令有 schema、`ok:true`/waiting/error envelope golden；HTTP 409/412→5、401/403→3、429/5xx→4、400/404/422→2；所有命令退出码来自统一映射。
- [ ] 无 `provider` 死代码/文档提及；`run` 快捷/`run submit` 共用提交观察实现并通过 flag 等价测试。

### Phase 3：安全修复与 profile/token 收敛

**交付物**

- 立即（Phase 3 首批优先级最高，不等待其他 Phase）：修复 `selfcheck --help` 泄露（去掉 env 作为 flag 默认）与所有 secret flag 默认；删除全部隐式弱默认（`profile.go`、`daemon.go`、`dev.go`、`init.go`、`setup.go`、`up.go`、`mw-daemon-check`）；`levier up` 强随机（≥256 bit）生成 `.env` 0600/`data` 0700/保留已有值/拒绝弱值；profile token 仅按 §CLI-SEC-005 同步。
- Go 实现共享 profile 契约：canonical `runtime_name` 写入/旧 `runtime` 读取；扁平格式与转义；`LEVIER_APP_CREDENTIALS`/`LEVIER_APP_URL`/`LEVIER_URL`/所有 token-file env；`~` 展开/相对路径规则；0600/原子写；token 来源唯一表（admin/daemon/runtime/runner/model）；目标绑定归一化。
- 解析上下文来源类别与 `doctor`/错误 fix 使用；`--dry-run`/错误/日志/`--verbose` 递归脱敏与哨兵扫描全覆盖。
- 更新 `tests/e2e` 等测试 fixture 使用显式 token，不依赖产品弱默认。

**DoD**

- [ ] `CLI-GATE-002` 全入口秘密哨兵扫描 0 泄露（含 `selfcheck --help` 旧 bug 负例）。
- [ ] `CLI-GATE-004` Go/Python profile 一致性全 fixture 通过；Go CLI 命令级集成断言证明使用共享解析器；无硬编码 `change-me`/`admin-change-me` 作为 CLI 默认（SDK 本地缺省例外仅在 `CLI-SEC-003` 范围）。
- [ ] `levier up --dry-run` 不写 `.env`/`data`/不接触 Docker；`levier up` 生成强随机/0600/保留已有值；profile token 目标绑定测试通过。
- [ ] `CLI-GATE-006` 对 `levier_app.run_cli` 凭据错误退出 3、runtime CLI config 错误退出 2/凭据 3 等完成；`profile_resolution.py` 与 vendored 同步检查保持绿。

### Phase 4：独立入口、包装器与 Python CLI

**交付物**

- `cmd/migrate`/`cmd/mw-daemon-check` 改为薄包装（调用共享内核或定位 `levier` 二进制；映射表见规范 §10；标识 deprecated/`remove_in`；输出/退出/help/秘密一致）；补 `CLI-GATE-006` 测试。
- `start.sh`/`start.ps1` 重写为规范翻译表：仅定位/构建/翻译/转发；删除默认 compose/env/runner/180s、`--tail 200`、校验、交互确认、`--verbose` 回显；`--yes` 原样转发；POSIX/Windows 帮助/语法/退出码一致（未知参数/store 错误退出 2；构建失败退出 1）。
- Python 产品 CLI：`levier_runtime.cli.run_cli` 统一 `--config/--check/--print-config/--version/--log-level/--help`、配置/凭据/启动/运行退出码、脱敏、profile/本地例外；`levier_langgraph_runtime` 迁移到标准 flags/共享 CLI；`levier-mcp-runtime` 明确 flags/env/profile/stdio stdout/stderr/退出码（endpoint/secrets/log 优先级按 `CLI-WRAP-006`，与共享 profile `mcp_socket` 一致）；`levier_app.cli` 共享 profile 解析与退出码 3。
- `CLI-WRAP-003/004/005/006/007/008/009/010` 全映射与结构测试；跨平台 CI（Linux/Windows/macOS 适用项）。

**DoD**

- [ ] `CLI-GATE-006` 全绿：包装器仅允许翻译/转发；无隐藏默认/独立确认/秘密回显；PowerShell/POSIX 相同 fixture 结果；所有 Python 入口 help/version/exit/streams/secret 符合规范。
- [ ] `cmd/migrate`/`cmd/mw-daemon-check` 与 canonical help/JSON/退出码/目标行为一致（或按版本规则完成退役记录；基线 1.x 要求保留薄包装）。
- [ ] `start.sh`/`start.ps1` 不再出现独立默认值/`--tail 200`/确认逻辑（静态检查）；`reset` 确认由 CLI 统一处理且 `--yes` 转发生效。

### Phase 5：门禁收口、文档降级与最终验收

**交付物**

- `make cli-check` 聚合 `CLI-GATE-001..008`；接入 `make lint`/`make test`/`make contract-check` 与 CI 作业矩阵；门禁负例自测 `CLI-GATE-012`；追溯报告/覆盖率产物。
- `tests/contract/cli/` 完整 fixture/golden/stub 工具（本地 loopback HTTP stub、fake docker/compose、fake/unreachable DB、伪 TTY/管道 stdin、平台 probe、动态字段归一化）。
- 文档收口：`docs/README.md`、`docs/MAP.md`、`docs/reference/CLI_REFERENCE.md`、`docs/reference/OPERATIONS_SURFACE.md`、`docs/guides/*` 中 CLI 规范表述改为引用/派生；`CONFIG.md §5`/`SDK_PARADIGM.md §10` 保持共享 profile 引用；`contracts/cli/*` 资产清单齐备。
- 发布说明记录：按 `CLI-COMP-002/004` 处理 major 轨道行为变化与别名/兼容入口弃用（`remove_in:"3.0"`），更新 `docs/development/RELEASE.md` 校验项。

**DoD（最终完成定义）**

- [ ] 规范条款 100% 映射到 `traceability.yaml` 与门禁；无悬空条款/测试引用，所有 MUST/SHOULD 有验证；SHOULD 偏离表为空或经 ADR 批准。
- [ ] `commands.yaml` 覆盖 100% 可达命令，文档与 help 零漂移；无 `provider` 文档/死代码；无未登记架构例外/过期例外。
- [ ] 核心门禁无网络/无 Docker/无 PostgreSQL 全部通过，并在 Linux/Windows/macOS 适用矩阵 CI 运行；E2E 仅作补充。
- [ ] P0 安全项（help 泄露、弱默认、token 边界、profile 契约漂移、`--dry-run` 副作用、秘密输出）全部关闭并有负例测试。
- [ ] 最终审计/计划文档更新状态；`docs/logs/audits/CLI_CONVERGENCE_AUDIT.md` 第 3.2 节最终轮记录完成，保留历史溯源。

---

## 4. 兼容性与迁移矩阵（实施跟踪）

| 对象 | 基线 1.0 行为 | `deprecated` | `remove_in` | 迁移提示/验证 |
|---|---|---|---|---|
| 顶层 `ops/migrate/maintenance/config/daemon/describe/selfcheck` | 等价 `admin ...` | 是 | 3.0 | stderr 弃用警告；canonical 帮助；`CLI-GATE-003` |
| `stack up/down/ps/logs` | 原始 Compose 透传（统一确认/退出/流） | 是 | 3.0 | 迁移 `up/down/logs/ps`；`CLI-GATE-005/006` |
| `run submit` | 低层提交（与根 run 共用） | 是 | 3.0 | 迁移根 `run`；`CLI-GATE-003/005` |
| `model delete` / `mcp update` / `mcp delete` | 别名 → canonical | 是 | 3.0 | 使用 canonical 名称；`CLI-GATE-003` |
| `levier -config/--config PATH` | 等价 `serve --config PATH` | 是 | 3.0 | 迁移 `levier serve`；`CLI-GATE-003` |
| `cmd/migrate` | 薄包装 `admin migrate up` | 是 | 3.0 | 迁移 `levier admin migrate up`；`CLI-GATE-006` |
| `cmd/mw-daemon-check` | 薄包装 `admin daemon check` | 是 | 3.0 | 迁移 `levier admin daemon check`；`CLI-GATE-006` |
| profile 旧字段 `runtime` | 只读兼容（canonical `runtime_name`） | 是 | major（见 §11.1 规则） | 写入 `runtime_name`；fixture 冲突用例；`CLI-GATE-004` |
| `LEVIER_*_TOKEN` 弱默认 | 禁止（SDK Runtime 本地缺省例外除外） | — | — | 显式 env/flag/file；`CLI-GATE-002/004` |

---

## 5. 门禁实现规格（与规范 §12 对应）

| 门禁 | 脚本/Make 目标 | 离线测试替身/环境 | 失败条件（必须失败） |
|---|---|---|---|
| `CLI-GATE-001` | `scripts/cli_check_registry.*` + `make cli-check` | 无外部依赖 | schema 错误、别名/路径冲突、未注册/不可达命令、文档/注册表漂移、引用不存在条款/命令 |
| `CLI-GATE-002` | `scripts/cli_check_secrets.*` | 隔离 HOME/APPDATA/XDG、临时 profile/credentials/token 文件、注入哨兵 env、fake HTTP/Python 入口 | 任意入口任意路径 stdout/stderr/日志/生成文件出现哨兵/秘密 |
| `CLI-GATE-003` | Go/Python 分发矩阵测试 + `tests/contract/cli/dispatch/*` | 本地 loopback stub HTTP、fake DB、无网络 | 命中路径错误、退出码/流不符、多余参数未拒绝、别名不等价、help 规则失败 |
| `CLI-GATE-004` | `tests/contract/cli/profile_parity.*`（Go runner + Python runner）+ `make contract-check` | `contracts/cli/profile-fixtures/`；平台 probe/OS matrix；临时目录/权限 fixture | Go/Python 输出/错误分类不一致、优先级/字段/转义/权限失败、token 绑定/来源错误 |
| `CLI-GATE-005` | `tests/contract/cli/golden/*` + `make test` | loopback stub HTTP、fake docker/compose、fake/unreachable PostgreSQL、伪 TTY/管道 stdin、固定 locale/TZ | human/JSON/等待/错误 envelope/退出码/确认/dry-run/服务信号/脱敏任一不符 golden |
| `CLI-GATE-006` | `tests/contract/cli/wrappers/*` + `make cli-check`（平台 CI） | 构建 `bin/levier`/独立入口；POSIX sh + PowerShell/pwsh；fake binary/PATH | 包装器独立默认/确认/校验/秘密回显、退出码/流/映射不符、Python 入口 flags/退出/配置不符 |
| `CLI-GATE-007` | `scripts/cli_check_arch.*` | 静态扫描 Go/Python 源码 + `architecture-exceptions.yaml` | 处理器/入口违反禁止清单、新 `os.Exit`/`flag.NewFlagSet`/HTTP/secret 读取、未登记或过期例外 |
| `CLI-GATE-008` | `scripts/cli_check_traceability.*` | 解析 Markdown 条款 ID + YAML | ID 重复/缺失/悬空、未覆盖 MUST/SHOULD、无效 SHOULD 偏离、退役标记/引用错误 |
| `CLI-GATE-009` | CI PR 检查 + 门禁报告合并 | CI | 缺失受影响条款验证/负例证据、出现秘密泄露/第二实现/未登记例外 |
| `CLI-GATE-010` | Makefile/CI 配置检查 | 无 | `make cli-check` 未聚合 001..008、lint/test/contract-check 未接线、核心门禁依赖网络/Docker/Postgres、无 OS 矩阵 |
| `CLI-GATE-011` | 资产存在性检查 | 无 | 规范 §12.1 列出的 `contracts/cli/*`/`tests/contract/cli` 缺失 |
| `CLI-GATE-012` | `tests/checks/cli_gate_negative/*` | 故意破坏 fixture（哨兵、漂移、未注册、解析差异、错误码、wrapper 分支、悬空 ID） | 对应门禁未失败或只 warning |

CI 接线顺序建议：`make lint` → `make test`（单元 + 分发/语法/golden）→ `make contract-check`（profile/注册表契约）→ `make cli-check`（聚合与负例）；具体目标名可在 Phase 0 固定，但必须满足 `CLI-GATE-010`。

---

## 6. 文档同步与降级清单

| 文件 | 本次基线状态 | 后续动作 |
|---|---|---|
| `docs/specs/CLI_PARADIGM.md` | 新增规范正文 | 保持唯一权威；变更按版本规则 |
| `contracts/sdk/profile.md` | 已同步 canonical 格式/`runtime_name`/token 绑定 | 后续变更同步参考实现、vendored、fixtures |
| `contracts/sdk/profile_resolution.py` + 两份 vendored | 已更新并同步（`sync_sdk_profile.py --check` 通过） | 保持与共享契约同步；新增 profile fixture 测试 |
| `docs/specs/CONFIG.md §5`、`docs/specs/SDK_PARADIGM.md §10` | 已改为引用共享 profile 契约并修 `runtime_name`/格式/例外说明 | 不再复制优先级表；引用校验门禁覆盖 |
| `docs/reference/CLI_REFERENCE.md`、`docs/reference/OPERATIONS_SURFACE.md` | 已加非规范性派生声明并修正已识别冲突条目 | Phase 2/5 由注册表生成/校验命令/退出码/环境变量章节 |
| `docs/README.md`、`docs/MAP.md` | 本次更新加入规范/审计/计划与合同资产索引 | Phase 5 校验链接与结构 |
| `docs/logs/audits/CLI_CONVERGENCE_AUDIT.md` | 本次新增现状证据与审查记录 | 最终轮/各阶段更新状态，保留历史 |
| `docs/logs/plans/CLI_CONVERGENCE.md` | 本次新增执行计划 | 阶段推进更新 DoD 勾选/风险 |

---

## 7. 风险与回滚

- **共享 profile 契约变更风险**：`profile_resolution.py` 已改，必须尽快同步 Go 实现并补 fixture；若发现契约缺陷，按 `contracts/sdk/profile.md §8` 先改契约/参考实现/同步 vendored，再改 CLI/Go，不可反转。
- **弱默认清理风险**：部分 E2E/文档示例仍依赖 `admin-change-me`/`change-me`；迁移时改为显式 fixture/env/0600 文件并补负例测试。
- **major 轨道行为变化风险**：退出码/JSON/wrapper/deprecation 变化对脚本有影响；按 `CLI-COMP-002/004` 在下一 major 发布说明、兼容窗口与 `remove_in` 中公告，不在 1.x patch 混入。
- **门禁误报/阻塞风险**：Phase 0 需设 `architecture-exceptions.yaml` 与可执行的离线 stub/fake 策略；核心门禁必须可独立运行，禁止通过跳过/只 warning 降级。
- **回滚策略**：规范/契约/注册表/门禁同批提交；任何阶段失败回退该批变更，不删除历史审计/计划记录；不得以恢复弱默认或绕过共享解析作为回滚手段。

---

## 8. 参考

- 规范：[`docs/specs/CLI_PARADIGM.md`](../../specs/CLI_PARADIGM.md)
- 审查记录：[`docs/logs/audits/CLI_CONVERGENCE_AUDIT.md`](../audits/CLI_CONVERGENCE_AUDIT.md)
- 共享 profile 契约：[`contracts/sdk/profile.md`](../../../contracts/sdk/profile.md)
- 参考实现：[`contracts/sdk/profile_resolution.py`](../../../contracts/sdk/profile_resolution.py)
- SDK 收敛范例：[`docs/specs/SDK_PARADIGM.md`](../../specs/SDK_PARADIGM.md)
