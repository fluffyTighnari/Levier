<!-- Levier — CLI 规范（baseline v1.0, normative） -->

# Levier CLI 控制面规范（Baseline v1.0）

| 项目 | 内容 |
|---|---|
| 规范版本 | `1.0` |
| 适用对象 | 全部产品 CLI：`levier` 主命令、独立兼容入口、`start.sh`/`start.ps1` 包装脚本、产品 Python 进程 CLI |
| 规范性引用 | `contracts/sdk/profile.md`（profile/凭据解析唯一契约）、`docs/specs/CONFIG.md`（控制面/Runner 配置）、`docs/specs/SDK_PARADIGM.md`（SDK 行为）、`docs/api/openapi.yaml`、`contracts/app-ws.schema.json`、`proto/middleware/runtime/v1/runtime.proto` |
| 机器契约 | `contracts/cli/commands.yaml`（命令注册表）、`contracts/cli/commands.schema.json`、`contracts/cli/traceability.yaml`、`contracts/cli/profile-fixtures/`（Go/Python 共享 fixture）、`contracts/cli/schemas/`、`contracts/cli/architecture-exceptions.yaml` |
| 参考实现 | `internal/cli/`（Go 共享 CLI 内核）、`cmd/levier/`（薄入口）、`cmd/migrate/` 与 `cmd/mw-daemon-check/`（薄兼容入口）、`start.sh`/`start.ps1`（薄包装）、Python CLI 共享外壳（`levier_runtime.cli`、`levier_app.cli`、MCP CLI） |
| 冲突优先级 | 线格式以 `proto/`、`contracts/app-ws.schema.json`、`docs/api/openapi.yaml` 为准；profile/凭据/server 规则以 `contracts/sdk/profile.md` 为准；控制面与 Runner 配置以 `docs/specs/CONFIG.md` 为准；**CLI 命令表面、参数、输出、退出码、确认、包装器与 Python 进程 CLI 契约以本文件为准**。实现或派生文档冲突时必须修正实现/派生文档，或按 §11 修订本文件 |
| 非规范材料 | `docs/logs/audits/`、`docs/logs/plans/`、`docs/reference/`、`docs/guides/`、`docs/adr/`、`docs/MAP.md` 仅用于证据、计划或使用说明，不覆盖本文件 |
| 变更顺序 | 先改本文件与注册表 schema，再改实现、派生文档与测试；验收门禁见 §12 |

## 如何阅读本规范

- **必须**（MUST）是硬性要求，违反即失败；**应该**（SHOULD）是默认要求，偏离必须登记在 §11.4；**可以**（MAY）是允许选项；**禁止**（MUST NOT）是硬性禁止。
- 每条规则有稳定 ID：`CLI-<领域>-<三位序号>`。编号按领域连续，永不复用；退役条款保留 ID 并标 `(R)`。
- 每条规则末尾的 `` `验证：CLI-GATE-xxx` `` 指明验收门禁。门禁失败时先判断是规范、注册表、实现还是测试漂移，不要只改测试掩盖问题。
- 需要快速查阅时看附录 B；需要实现细节时看对应章节与 `contracts/cli/commands.yaml`。

---

## 1. 范围与非目标

### 1.1 适用入口

| 类别 | 入口 | 说明 |
|---|---|---|
| 主 CLI | `levier` | 唯一业务实现与共享 CLI 内核所在 |
| 独立兼容入口 | `migrate`（`cmd/migrate`）、`mw-daemon-check`（`cmd/mw-daemon-check`） | 仍随 release 发布时为薄包装；基线 1.0 保留并标记 deprecated |
| 源码包装 | `start.sh`、`start.ps1` | 只定位/构建并转发 `levier`，不实现第二套控制面 |
| Runtime 进程 CLI | `levier-echo-runtime`、`levier-react-runtime`、`levier-mcp-runtime`、`python -m levier_langgraph_runtime` | 随 wheel/镜像发布 |
| App 标准 CLI | `levier_app.run_cli` | 用户 `app.py` 使用的标准进程外壳 |

- `CLI-SCOPE-001`：任何随 Levier 产品或通过 Levier 控制面交互的 CLI 入口都必须遵守本规范；差异只能在 §1.2 或 §10 明确说明。`验证：CLI-GATE-001, CLI-GATE-006`。

### 1.2 非目标

- `CLI-SCOPE-002`：不规定控制面内部调度/存储、Console SPA、HTTP/WS/gRPC 线格式（由各自规范负责）。`验证：CLI-GATE-001`。
- `CLI-SCOPE-003`：用户自己编写的 `app.py`/`runtime.py` 任意参数不属于产品 CLI；仅当通过标准 App CLI 运行，或由 `levier dev`/`levier run --with-app`/`levier runtime start` 启动时，其环境注入与退出映射受本规范约束。`验证：CLI-GATE-006`。
- `CLI-SCOPE-004`：不规定 SDK 全部语言 API 与安装器下载/校验流程；但安装器不得注入本规范禁止的弱默认凭据。`验证：CLI-GATE-001`。
- `CLI-SCOPE-005`：不规定 Compose 文件内部服务拓扑；只约束 CLI 如何发现、校验、启动、停止、确认和报告本地栈。`验证：CLI-GATE-005`。

---

## 2. 术语

| 术语 | 含义 |
|---|---|
| 命令路径 | 根到叶子的稳定名称序列，如 `admin migrate up`、`run watch` |
| canonical 命令 | 注册表中的唯一实现路径；别名与兼容命令必须最终转调它 |
| 别名（alias） | 与 canonical 完全同义：同 handler、同 flags、同输出与退出码 |
| 兼容命令（compatibility） | 有历史参数或入口形态，但只做薄映射并复用共享内核 |
| 分类（category） | `golden`、`advanced`、`admin`、`compatibility`，决定帮助与参考文档展示级别 |
| 长驻入口 | 阻塞运行并响应信号：`serve`、`console`、`runner`、`dev`、`runtime start`、`logs -f`、Python 进程入口 |
| 共享 CLI 内核 | 非 `main` 的公共模块：注册/分发、参数解析、解析与凭据、渲染/错误/退出、确认/dry-run、领域适配器 |
| 解析上下文 | 一次调用得到的只读结果：server、profile、项目路径、token 值与来源、配置路径、默认名称等 |
| 秘密 | admin/daemon/runtime/runner/console token、App `api_key`、provider key、数据库 DSN 密码、MCP/secret 文件与 token 文件内容 |
| 破坏性操作 | 不可逆、覆盖、删除或改变服务/运行/数据状态的动作；由注册表 `destructive` 与 `destructive_when` 精确标记 |
| `--dry-run` | 只输出计划，不写本地/远端状态，不启动进程或浏览器 |
| 命令注册表 | `contracts/cli/commands.yaml`，命令表面与元数据的机器唯一枚举 |
| 条款 ID | `CLI-<领域>-<NNN>`，稳定且不复用；`CLI-RES` 预留区为 `007-009`、`016-019` |

---

## 3. 权威来源与文档治理

| 主题 | 唯一语义来源 | 派生材料 |
|---|---|---|
| CLI 命令表面、参数、输出、退出码、确认、包装器、Python CLI | **本文件** | `docs/reference/CLI_REFERENCE.md`、`docs/reference/OPERATIONS_SURFACE.md`、`docs/guides/*` |
| 命令枚举、分类、别名、handler、条款引用 | **本文件** + `commands.yaml` | 由注册表生成的 help 与参考表 |
| profile/凭据/server/MCP refs/runtime name/profile token 绑定 | **`contracts/sdk/profile.md`** | `SDK_PARADIGM.md §10`、`CONFIG.md §5`、本文件 §7 只引用 |
| 控制面/Runner 配置字段与通用优先级 | **`docs/specs/CONFIG.md`** + 示例配置 | 派生参考文档 |
| HTTP/WS/gRPC 线格式 | `docs/api/openapi.yaml`、`contracts/app-ws.schema.json`、`proto/` | 适配器说明 |

- `CLI-GOV-001`：本文件是 CLI 行为验收的唯一规范来源；参考文档与指南不得定义第二套命令、优先级或退出码语义。`验证：CLI-GATE-001, CLI-GATE-008`。
- `CLI-GOV-002`：共享 profile/凭据解析只写在 `contracts/sdk/profile.md` 与其参考实现；其他文档和代码只引用，不复制的优先级表。`验证：CLI-GATE-001, CLI-GATE-004`。
- `CLI-GOV-003`：`CONFIG.md`、`SDK_PARADIGM.md` 与 `contracts/sdk/profile.md` 冲突时以 `profile.md` 为准，并同步修正引用文档。`验证：CLI-GATE-004, CLI-GATE-008`。
- `CLI-GOV-004`：审计、计划、日期、迁移阶段、兼容窗口与审批记录只放在非规范材料中，不写入规范正文。`验证：CLI-GATE-008`。
- `CLI-GOV-005`：每条 MUST/SHOULD 必须有稳定条款 ID 和至少一个已命名验证门禁。`验证：CLI-GATE-008`。
- `CLI-GOV-006`：命令路径、分类、别名、兼容映射、flags、输出 schema 与条款引用必须与 `commands.yaml` 一致；注册表、帮助或派生文档漂移必须被门禁拦截。`验证：CLI-GATE-001, CLI-GATE-008`。
- `CLI-GOV-007`：`CLI_REFERENCE.md` 与 `OPERATIONS_SURFACE.md` 顶部必须声明为非规范派生参考并指向本文件；命令/参数/退出码章节必须由注册表生成或校验。`验证：CLI-GATE-001`。
- `CLI-GOV-008`：规范、注册表 schema、profile 契约与公开 JSON schema 的版本按 §11 管理；规范先于或同批于实现合入。`验证：CLI-GATE-008`。

---

## 4. 分层与共享内核

```text
L0 进程入口       cmd/*、start.sh/start.ps1、Python 入口：argv/stdio/信号/最终退出
L1 CLI 内核       注册/分发、参数解析、help/version、输出/错误/退出、确认/dry-run
L2 解析与凭据     server/profile/project/env/credentials/token 解析、权限、原子写、脱敏
L3 领域适配       HTTP/Admin/App 客户端、DB、gRPC、Compose、Runner、Python 子进程
L4 命令处理器     每个命令的业务前置校验与编排，调用 L2/L3 并返回结果或结构化错误
```

| 层 | 必须负责 | 禁止 |
|---|---|---|
| L0 进程入口 | `main` 调用共享入口；建立信号 context；统一 `os.Exit(code)`；包装器只做定位/构建/翻译/转发 | 手写命令 switch、业务逻辑、第二套解析或退出码、读取 token/profile、包装器独立确认或默认值 |
| L1 CLI 内核 | 由注册表分发；统一参数、help/version、输出、错误、退出码、确认与 dry-run；调用 L2 | 把秘密放入默认值/usage；把输出格式留给处理器；处理器自行 `os.Exit` 或定义退出码 |
| L2 解析与凭据 | 按 `profile.md` 与本规范 §7 产出解析上下文；权限/原子写；来源类别；递归脱敏 | 处理器直接 `os.Getenv`/`os.ReadFile` 读取配置或凭据；硬编码弱 token；把 profile token 发给非绑定目标 |
| L3 领域适配 | 统一 HTTP 认证头/request id/超时/错误 envelope 解码/重试；DB/gRPC/Compose/Runner/Python 适配；dry-run 计划 | 处理器直接构造 `http.Client`/`http.NewRequest`；重复实现 API 错误分类或退出码；绕过解析器 |
| L4 命令处理器 | 校验前置条件；使用解析上下文与适配器；返回结果或结构化 `CLIError`（code/message/retryable/fix/details） | 拼 help/usage；自行决定 JSON 或退出码；直接读写 profile/token/env；复制别名 flags |

- `CLI-LAY-001`：`levier` 命令域的分发、参数解析、help、输出/错误/退出码、解析与凭据、确认/dry-run 必须由共享 CLI 内核实现，处理器不得自建第二套。`验证：CLI-GATE-007`。
- `CLI-LAY-002`：`cmd/*` 必须是 `package main` 薄入口；核心实现位于非 `main` 内部包（目标 `internal/cli/...`），可被主命令与兼容入口共享。`验证：CLI-GATE-007`。
- `CLI-LAY-003`：依赖只能单向：L0→L1→L2/L3→L4；处理器不依赖展示层，L2/L3 不依赖处理器或 `cmd/*`。Python CLI 同样分离解析/凭据/输出与入口脚本。`验证：CLI-GATE-006, CLI-GATE-007`。
- `CLI-LAY-004`：允许注入领域适配器（Compose、DB、gRPC、Runner、Console 代理、Python 子进程），但适配器仍必须经过 L1 输出/退出/确认与 L2 解析上下文。`验证：CLI-GATE-007`。
- `CLI-LAY-005`：架构门禁必须静态检查 Go 命令处理器禁止 `flag.NewFlagSet`/手写 usage、直接 `os.Getenv`/`os.ReadFile`、直接构造 HTTP 请求、直接 `json.NewEncoder`、直接 `os.Exit`；Python 入口禁止绕过共享 CLI helper 自建 argparse/凭据/退出逻辑。过渡例外必须登记在 `architecture-exceptions.yaml`（含条款、责任人、到期版本）并有测试覆盖。`验证：CLI-GATE-007`。
- `CLI-LAY-006`：`cmd/levier` 的退出码只能来自 L1 统一映射；除 L0 `main` 外禁止 `os.Exit`/`log.Fatal`；长驻命令必须把错误返回 L1 映射。`验证：CLI-GATE-005, CLI-GATE-007`。
- `CLI-LAY-007`：`internal/cli` 必须按 L1/L2/L3/L4 边界组织（至少静态区分 registry/flags、resolve/secrets、adapters、commands、render/exit），并提供单一入口 `Run(argv, stdio, env) int`。禁止在 `cmd/levier` 保留业务副本。`验证：CLI-GATE-007`。
- `CLI-LAY-008`：Python 产品 CLI 必须使用共享 Python CLI 辅助层处理标准 flags/version/help、错误到退出码映射、日志流与秘密脱敏；不得各自发明不兼容规则。`验证：CLI-GATE-006`。

目标布局（等价包名也可，只要能静态验证边界）：

```text
internal/cli/
  run.go            # Run(argv, stdio, env) int
  registry/         # 从 commands.yaml 快照加载、校验、解析、分发
  flags/            # 统一参数解析/位置参数/--/help/version
  clierr/           # 错误码、HTTP 分类、退出码映射
  render/           # human/JSON/waiting/error envelope、确认与 dry-run 校验
  commands/         # L4 处理器与领域适配（过渡期允许登记例外）
  legacy/           # 独立兼容入口薄映射
cmd/levier/main.go                 # 仅调用 internal/cli.Run 并 os.Exit
cmd/migrate|mw-daemon-check/main.go # 仅薄映射并调用共享内核/levier
```

---

## 5. 命令表面、可见性与兼容路径

### 5.1 分类与帮助展示

| 分类 | 根帮助 | 分组帮助 | 参考文档 | `--help` 行为 | 别名/兼容规则 |
|---|---|---|---|---|---|
| `golden` | 展示 | 展示 | 展示 | stdout，退出 0 | 别名与 canonical 完全等价 |
| `advanced` | 仅提示存在 | 展示 | 展示 | stdout，退出 0 | 同上 |
| `admin` | 仅展示 `admin` | `admin` 下展示 | 展示 | stdout，退出 0 | 顶层旧路径为兼容别名 |
| `compatibility` | 不展示 | 不展示 | 仅兼容表 | stdout，退出 0 | 隐藏但可调用；映射由注册表声明 |

- `CLI-CMD-001`：每个可分发命令路径必须在 `commands.yaml` 注册；未注册路径退出 2 并把 usage 写到 stderr；帮助和参考文档不得列出不可达命令。`验证：CLI-GATE-001, CLI-GATE-003`。
- `CLI-CMD-002`：`compatibility` 命令必须支持 `--help`；`alias` 必须与 canonical 完全同语义；`compatibility` 只做薄转调，禁止复制业务逻辑、秘密默认值或独立退出码；弃用警告只能写 stderr，不得污染 JSON stdout 或改变退出码。`验证：CLI-GATE-003, CLI-GATE-006`。
- `CLI-CMD-003`：别名不得拥有独立 flags、默认值、usage 正文或处理器；调用别名等价于 canonical（允许 stderr 弃用警告）。`验证：CLI-GATE-003`。
- `CLI-CMD-004`：`provider` 命令禁止分发（历史不可达，且与 `model` 术语冲突）；任何帮助或参考文档不得列出 `levier provider ...`。`验证：CLI-GATE-001, CLI-GATE-003`。
- `CLI-CMD-005`：`model connect|list|check|remove` 是模型 provider 管理的唯一 canonical 命令组；`model delete` 是 `model remove` 的兼容别名。`验证：CLI-GATE-003`。
- `CLI-CMD-006`：运维命令唯一 canonical 前缀为 `admin`：`admin ops`、`admin migrate`、`admin maintenance`、`admin config`、`admin daemon`、`admin describe`、`admin selfcheck`。顶层 `ops|migrate|maintenance|config|daemon|describe|selfcheck` 只作为兼容别名，注册表标记 `deprecated: true, remove_in: "3.0"`。`验证：CLI-GATE-001, CLI-GATE-003`。
- `CLI-CMD-007`：`stack up|down|ps|logs` 只作为原始 Compose 透传的兼容入口保留（`deprecated: true, remove_in: "3.0"`），不得新增能力；高层生命周期唯一入口是 `up/down/logs/ps`。`stack` 仍受统一解析、确认、秘密、流与退出码规则约束。`验证：CLI-GATE-003, CLI-GATE-005`。
- `CLI-CMD-008`：`run` 既是快捷提交动作（默认 watch），也是 `run submit|watch|show|cancel|resume` 命令组；`run submit` 是兼容低层入口（`deprecated: true, remove_in: "3.0"`），与根 `run` 复用同一提交/观察实现。`验证：CLI-GATE-003, CLI-GATE-005`。
- `CLI-CMD-009`：命令注册表必须声明 `schema_version`，每条命令必须包含公共字段：`path`、`parent`、`role`、`category`、`summary`、`long_running`、`flags`、`positionals`、`supports_json`、`supports_dry_run`、`supports_yes`、`destructive`、`destructive_when`、`json_schemas`、`streams`、`deprecated`、`replaced_by`、`remove_in`、`clause_ids`、`verification_gates`。按角色补充：`leaf` 必须有 `handler` 与完整 flags/positionals；`dual` 还要有默认叶子动作的 handler/flags/positionals；`group` 不需要 handler；`alias` 必须有 `target` 且禁止独立 handler/flags/positionals；`compatibility` 必须有 `target` 或 `handler` 之一，并提供 `legacy_mapping`。`destructive_when` 使用 DNF：数组元素 `{"all":[{"flag":"--name","equals":true|false|"value"}]}`，任一元素全部条件成立即为破坏性动作。schema 必须校验这些规则。`验证：CLI-GATE-001, CLI-GATE-008`。
- `CLI-CMD-010`：每个 flag 元数据必须包含 `name`、`description`、可选 `short`、`type`（`bool|string|int|duration|enum|url|path`）、`repeatable`、`static_default`（只能为空或静态安全值）、`required`、可选 `enum_values`、`secret`（默认 false）、`aliases`、`mutually_exclusive_with`、`depends_on`、`timeout_scope`（`request|hop|readiness|overall`，仅 timeout flag）与 `unit`。help/usage 只能从这些元数据渲染。`验证：CLI-GATE-001, CLI-GATE-003`。
- `CLI-CMD-011`：positionals 必须声明 `name`、`min`、`max`、`variadic`、`join`。`run` 的 prompt 允许 1..N 个 token 并以空格连接；`logs` 允许 0..N 个 service 名；其他命令最多 1 个位置参数。`验证：CLI-GATE-003`。
- `CLI-CMD-012`：未注册命令、未知分组子命令、退役名称必须退出 2 并把 usage 写到 stderr，禁止落入长驻服务或默认动作。`验证：CLI-GATE-003`。
- `CLI-CMD-013`：命令注册表是文档、帮助与分发测试的唯一枚举源；`make cli-check` 必须校验实际分发与注册表一致。`验证：CLI-GATE-001, CLI-GATE-003`。

### 5.2 基线规范命令面

- `CLI-CMD-014`：下表为基线规范命令路径；实现、注册表与帮助必须一致。`验证：CLI-GATE-001, CLI-GATE-003`。

| 命令路径 | 分类 | 长驻 | 用途 |
|---|---|---|---|
| `version`、`help [command]` | golden | 否 | 版本与帮助；`--version` 等价根 `version` |
| `up` | golden | 否 | 本地栈唯一生命周期入口（容器/宿主机、环境/密钥、构建、就绪、profile 同步、可选打开 Console） |
| `down`、`logs`、`ps` | golden | 否 | 本地栈停止/日志/状态 |
| `status` | golden | 否 | 控制面状态概览（支持旧服务只读回退） |
| `console` | golden | 是 | 独立 Web Console 代理/静态服务 |
| `runner` | golden | 是 | 宿主机 Runner 监督进程 |
| `runner approve`、`runner revoke` | advanced | 否 | 本地修订批准/撤销 |
| `runner service install|uninstall|status` | advanced | 否 | OS 服务管理 |
| `setup` | advanced | 否 | 写用户 profile（locators 与 §7 允许的本地/显式 token） |
| `doctor` | advanced | 否 | 本地/远程健康与迁移诊断 |
| `serve` | advanced | 是 | 控制面长驻进程 |
| `init` | golden | 否 | 连接当前项目 App，写凭据/profile/.levier.json |
| `dev` | golden | 是 | 前台启动当前项目 App |
| `model connect|list|check|remove` | golden | 否 | 模型 provider 管理 |
| `run` | golden | 否 | `run "prompt"` 提交并默认观察 Run |
| `run watch|show|cancel|resume` | advanced | 否 | Run 观察/详情/取消/恢复 |
| `runtime init`、`runtime start` | golden | 否 / 是 | 创建/启动自定义 Runtime |
| `runtime list` | advanced | 否 | 列出已连接 Runtime |
| `mcp list|add|remove` | advanced | 否 | MCP Server 管理 |
| `app init|show|check|list|rotate-key` | advanced | 否 | 低层 App 凭据/身份操作 |
| `admin ops runs list|show|cancel` | admin | 否 | 运营 Run 视图/取消 |
| `admin ops daemons`、`admin ops tasks` | admin | 否 | daemon / workflow task 视图 |
| `admin migrate status|up` | admin | 否 | 显式数据库迁移（`serve` 不自动执行 DDL） |
| `admin maintenance status|prune` | admin | 否 | retention 状态/清理（默认计划，`--yes` 执行） |
| `admin config check|print` | admin | 否 | 控制面配置校验/脱敏输出 |
| `admin daemon check` | admin | 否 | RuntimeChannel 协议一致性检查 |
| `admin describe` | admin | 否 | 读取 `/meta` 自描述 |
| `admin selfcheck` | admin | 否 | 逐跳自检（`--deep` 主动检查） |

### 5.3 别名与兼容命令

- `CLI-CMD-015`：以下为完全同义的 `alias`（标记 `deprecated: true, remove_in: "3.0"`）：`model delete`→`model remove`；`mcp update`→`mcp add`；`mcp delete`→`mcp remove`；顶层 `ops`→`admin ops`、`migrate`→`admin migrate`、`maintenance`→`admin maintenance`、`config`→`admin config`、`daemon`→`admin daemon`、`describe`→`admin describe`、`selfcheck`→`admin selfcheck`。`验证：CLI-GATE-001, CLI-GATE-003`。
- `CLI-CMD-016`：`compatibility` 命令包括：`stack up|down|ps|logs`（原始 Compose 透传，legacy flags 映射到共享 Compose 适配器，Compose 失败退出 6）、`run submit`（低层提交，与根 `run` 共用实现）、`cmd/migrate`、`cmd/mw-daemon-check`、`start.sh`/`start.ps1`、`levier [-config PATH]`（等价 `serve --config PATH`）。兼容命令不得新增独立语义；映射表必须登记且在这里与 §10 写明。`验证：CLI-GATE-003, CLI-GATE-006`。
- `CLI-CMD-017`：历史 `levier [-config PATH]`/`[--config PATH]` 只作为 `serve --config PATH` 的兼容形式；其他根前置 flag 必须退出 2，禁止被当作 serve 参数启动服务。`验证：CLI-GATE-003`。

---

## 6. 参数语法、解析与 help/version

- `CLI-ARG-001`：解析器由注册表元数据驱动，支持 `--flag value` 与 `--flag=value`。布尔 flag 只接受 `--flag` 或 `--flag=true|false`（ASCII 大小写不敏感）；`--flag 1`、`--flag 0`、`--flag yes`、`--flag false`（分离值）都是用法错误，退出 2。`验证：CLI-GATE-003`。
- `CLI-ARG-002`：位置参数按注册表 `min/max/variadic/join` 校验；多余位置参数退出 2；`run` prompt 以空格连接多个 token；`logs` 接受任意 service 名。`验证：CLI-GATE-003`。
- `CLI-ARG-003`：带位置参数的命令允许 flag 出现在位置参数前或后（`--` 之后除外）。`--` 前以 `-` 开头的 token 一律按 flag 解析，除非它是前一个取值 flag 的值；需要以 `-` 开头的位置值必须使用 `--`。`验证：CLI-GATE-003`。
- `CLI-ARG-004`：`--` 之后的全部 token 都是位置参数；`--` 后为空等价无位置参数；未声明位置参数的命令在 `--` 后出现任意 token 退出 2。`验证：CLI-GATE-003`。
- `CLI-ARG-005`：未知 flag、缺少值、非法枚举/整数/时长/URL、互斥组合、缺失依赖 flag 必须退出 2，并把错误与 usage 写到 stderr。`验证：CLI-GATE-003, CLI-GATE-005`。
- `CLI-ARG-006`：重复标量 flag 与重复布尔 flag 以最后一次出现为准；注册表声明为互斥的组合同时出现必须退出 2。`验证：CLI-GATE-003`。
- `CLI-ARG-007`：`-h`/`--help` 在 `--` 之前出现（精确匹配，`--help=false` 不算）时优先于所有参数校验：把目标命令 help 写到 stdout 并退出 0；不得执行命令、读取秘密或解析配置。`验证：CLI-GATE-002, CLI-GATE-003`。
- `CLI-ARG-008`：根命令无参数或纯分组命令（`admin`、`ops`、`app`、`model`、`mcp`、`runtime`、`stack`、`runner service`）无操作数/子命令时，把分组 usage 写到 stdout 并退出 0；叶子命令缺少必需操作数/子命令时，usage 写 stderr 并退出 2。`run` 无参数时按缺少必需 prompt 处理退出 2。`验证：CLI-GATE-003`。
- `CLI-ARG-009`：`help [command path...]` 等价于目标 canonical 命令的 `--help`，支持多词路径；别名/兼容路径显示 canonical 目标 help，并在 stdout 注明映射/弃用信息；未知路径退出 2。根 `version` 与 `--version` 等价（stdout，退出 0）。`验证：CLI-GATE-003`。
- `CLI-ARG-010`：除 `CLI-CMD-017` 的兼容形式外，根命令之前出现前置 flag 必须退出 2，禁止触发 `serve`。`验证：CLI-GATE-003`。
- `CLI-ARG-011`：help/usage 只来自静态注册表元数据；`static_default` 只能是静态安全默认值；禁止把环境变量、profile、凭据文件或运行时解析结果作为 flag 默认值或 help 输入。`验证：CLI-GATE-002, CLI-GATE-003`。
- `CLI-ARG-012`：help 必须显示命令路径、单行用途、位置参数、flags 的类型/必填性/静态默认/互斥关系、timeout 作用域、破坏性/确认/dry-run 提示；不得暗示 `--json` stdout 会混入非 JSON 文本。`验证：CLI-GATE-003, CLI-GATE-005`。
- `CLI-ARG-013`：非法参数/缺失操作数的错误必须包含错误消息、可执行 `fix` 和退出码 2，不得包含任何秘密或文件内容。`验证：CLI-GATE-002, CLI-GATE-005`。
- `CLI-ARG-014`：人类可读 help 应提供至少一个可复制示例；没有示例时必须有清晰 usage 行。`验证：CLI-GATE-003`。
- `CLI-ARG-015`：解析器必须正确切分 `--flag value`、`--flag=value` 以及值内包含 `=`/空格的情况；flag 名称大小写敏感；禁止缩写或前缀自动补全。`验证：CLI-GATE-003`。

---

## 7. 解析上下文、Profile 与秘密边界

### 7.1 Profile/凭据/名称解析

- `CLI-RES-001`：profile 路径、`.levier.json`、App 凭据路径/字段/权限、App server、MCP refs 与 App/Runtime 名称解析必须遵循 `contracts/sdk/profile.md` 与参考实现 `contracts/sdk/profile_resolution.py`；CLI 不得定义第二套优先级。显式 `--credentials` 始终是最高优先级 override。`验证：CLI-GATE-004`。
- `CLI-RES-002`：凭据文件必须保留 `credential_version`，原子写入，POSIX 权限 0600；默认拒绝覆盖，`--force` 覆盖前备份 `.bak`（0600），禁止打印 `api_key`。凭据文件权限不合规（group/world 位非零）必须拒绝读取并退出 3（`CREDENTIALS_ERROR`），区别于显式 token-file 配置错误。`验证：CLI-GATE-002, CLI-GATE-004, CLI-GATE-005`。
- `CLI-RES-003`：未知凭据版本、缺字段、非法 JSON 必须拒绝并返回配置/凭据错误与 fix，不得静默回退为空 key。`验证：CLI-GATE-004`。
- `CLI-RES-004`：项目 `.levier.json` 的 `credentials` 相对 cwd 解析；profile/凭据/token 文件/`--config`/`--credentials-out` 等路径开头的 `~` 必须展开。`--config` 指向文件内的相对 `admin_token_file`/`database.url_file`/`token_file` 相对该配置文件目录解析；显式 token-file/credentials/credentials-out 相对 cwd。`验证：CLI-GATE-004`。
- `CLI-RES-005`：Runtime 名称顺序：显式 flag/参数 → `LEVIER_RUNTIME_NAME` → 项目 `.levier.json.runtime` → profile `runtime_name` → 旧 profile `runtime`；`runtime init/start` 可在显式 flag 之后、环境变量之前应用项目 `.levier-runtime.json.runtime_name`。`run`/`init --runtime` 的空值表示未指定，不得合成静态默认；`runtime init/start` 为空时才使用 cwd basename 安全化值或 `local`。profile 写入只用 `runtime_name`，旧 `runtime` 只读兼容；项目 `.levier.json` 继续使用 `runtime`。`验证：CLI-GATE-004`。
- `CLI-RES-006`：App 名称顺序：显式 flag/参数 → `LEVIER_APP_NAME` → 项目 `.levier.json.app_name` → profile `app_name` → 空。非 `app init` 命令空值时回退 cwd basename 经 `safeAppName`，再回退 `my-app`；`app init` 必须显式提供 `--name` 或 `LEVIER_APP_NAME`，缺失退出 2，不得用 cwd/my-app 兜底。`验证：CLI-GATE-004`。

### 7.2 Profile 格式与写入

- `CLI-RES-010`：profile 格式/字段/写入以 `contracts/sdk/profile.md §2` 为准：UTF-8 无 BOM、LF 换行、扁平 YAML 子集（无嵌套/列表）、key 匹配 `[a-z_][a-z0-9_]*`、每行 `key: value`。读取容忍 BOM/CRLF/空行/`#` 注释/无冒号行（忽略）和重复 key（后者覆盖前者）；未知 key 读取忽略。`验证：CLI-GATE-004`。
- `CLI-RES-011`：标量编码/解码按 `profile.md §2`：双引号按 JSON 字符串规则解码，单引号支持 `''`，非法引号行忽略；写入时值包含首尾空白、`#`、引号、控制字符或可能被 YAML 误解析时使用双引号 JSON 转义。Go 与 Python 对共享 fixture 的解析结果必须逐字段一致。`验证：CLI-GATE-004`。
- `CLI-RES-012`：canonical profile 字段固定为：`server`、`admin_token`、`credentials`、`app_name`、`mcp_refs`、`runtime_name`、`runtime_token`、`middleware_address`、`runtime_config`、`mcp_socket`、`control_config`、`stack_file`。新增字段必须先修订 `profile.md` 与本规范。`验证：CLI-GATE-004`。
- `CLI-RES-013`：`runtime_name` 是唯一 canonical 字段；读取同时接受旧 `runtime` 与 `runtime_name`，两者冲突时 `runtime_name` 胜出；写入只能写 `runtime_name`，不得再写旧 `runtime`。`验证：CLI-GATE-004`。
- `CLI-RES-014`：profile 写入必须原子（同目录临时文件 + rename/替换）、父目录 0700、文件 0600（POSIX）；写失败不得破坏旧文件；只允许保存 §7.3/CLI-SEC-005 允许的 token 字段；`api_key`、provider key、daemon/runner/console token 禁止写入 profile。`验证：CLI-GATE-002, CLI-GATE-004`。
- `CLI-RES-015`：profile 文件名为 `config.yaml`，位于 `contracts/sdk/profile.md §1` 规定路径（`LEVIER_HOME` 优先）；CLI 不得发明第二路径或写入旧字段。`验证：CLI-GATE-004`。

### 7.3 CLI token 来源、绑定与错误分类

- `CLI-RES-020`：token flag 与对应 token-file flag 互斥（同时显式传入退出 2）。token-file 读取后 trim 首尾空白/换行；文件不存在、不可读、为空或仅空白退出 2 并给 fix（指明 flag/路径）；POSIX token-file 必须 0600（存在 group/world 位退出 2）；错误/日志不得回显文件内容。`验证：CLI-GATE-002, CLI-GATE-004, CLI-GATE-005`。
- `CLI-RES-021`：Admin token 顺序统一为：显式 `--admin-token` 或 `--admin-token-file`（互斥）→ `LEVIER_ADMIN_TOKEN` → `LEVIER_HTTP_ADMIN_TOKEN` → `LEVIER_HTTP_ADMIN_TOKEN_FILE` → profile `admin_token`（仅绑定匹配时）→ 已加载控制面 YAML 的 `http.admin_token`/`http.admin_token_file`。全部缺失/为空退出 3 并给 fix；禁止硬编码默认值。`验证：CLI-GATE-004, CLI-GATE-005`。
- `CLI-RES-022`：`console` 的 Admin token 遵循 `CLI-RES-021`；Console token 顺序为：`--console-token-file` 或 `--console-token`（互斥）→ `LEVIER_CONSOLE_TOKEN` → `LEVIER_HTTP_CONSOLE_TOKEN`。不写入 profile；缺失时按命令是否必需处理，显式文件缺失退出 2。`验证：CLI-GATE-004, CLI-GATE-005`。
- `CLI-RES-023`：Daemon id 顺序：显式 `--daemon-id` → `LEVIER_DAEMON_ID` → `daemon-local-1`。Daemon token 顺序：显式 `--daemon-token`/`--daemon-token-file`（`admin daemon check` 接受 `--token` 兼容别名，文件 flag 互斥）→ `LEVIER_DAEMON_TOKEN` → 加载 `--config` 时的 `grpc.daemon_tokens[daemon_id]` → `grpc.daemon_tokens["*"]` → 否则退出 3；禁止 `change-me` 等隐式默认。`验证：CLI-GATE-004, CLI-GATE-005`。
- `CLI-RES-024`：Runtime token（仅 `levier runtime start`）：显式 `--token`/`--runtime-token` 或 token-file（互斥）→ `LEVIER_RUNTIME_TOKEN` → `LEVIER_RUNTIME_TOKEN_FILE` → 显式 `--config` 中 `middleware.auth_token`/`auth_token_file` → profile `runtime_token`（仅 gRPC 目标绑定匹配时）→ 否则退出 3 并给 fix。禁止 CLI 注入/合成 `change-me`；Python Runtime SDK 的本地缺省 `change-me` 例外只适用于 SDK 自身配置加载，不适用于本条。`验证：CLI-GATE-004, CLI-GATE-005`。
- `CLI-RES-025`：Runner token（`levier runner` 与 `up --mode host`）：显式 `--token` 或 `--token-file`（互斥）→ `LEVIER_RUNNER_TOKEN`/`LEVIER_RUNNER_TOKEN_FILE` → `runner.yaml` 的 `token`（优先）或 `token_file`（相对配置目录）→ 配置目录 `.env` 的 `LEVIER_RUNNER_TOKEN` → 配置目录 `runner.token`（0600）。缺失退出 3；参数/文件格式错误退出 2；禁止弱默认值。`验证：CLI-GATE-004, CLI-GATE-006`。
- `CLI-RES-026`：模型 provider key 顺序：`--key` > `LEVIER_MODEL_API_KEY` > `LEVIER_API_KEY`；只通过受控 secret 通道提交，不写入 profile/凭据/日志/JSON；缺失退出 3 并给 fix；`model check` 的响应/错误不得包含 key；`--key` 的 help 只显示 flag 名。`验证：CLI-GATE-002, CLI-GATE-004`。
- `CLI-RES-027`：解析上下文必须记录来源类别：`flag`、`file_flag`、`env`、`env_file`、`profile`、`project`、`config`、`credentials`、`legacy_profile`、`default`。错误 fix/doctor 可显示来源类别，未脱敏的非秘密值除外，禁止显示秘密值。`验证：CLI-GATE-004, CLI-GATE-005`。
- `CLI-RES-028`：profile token 必须绑定目标：`admin_token` 只绑定 profile `server` 的归一化 origin（scheme + 小写 host + port；同端口 loopback `127.0.0.1`/`localhost`/`::1` 等价）；`runtime_token` 只绑定 profile `middleware_address` 的归一化 `host:port`（空则从 profile server 推导 `host:3522`；loopback 同端口等价）。目标不匹配必须忽略 profile token，禁止把本地 profile token 发送给其他主机/端口。`验证：CLI-GATE-004`。
- `CLI-RES-029`：token 缺失/错误分类统一：① 显式 token-file 不存在/不可读/为空/格式或权限错 → 2；② 所有来源都无有效 token → 3；③ token 被服务端 401/403 拒绝 → 3；④ 网络/上游错误 → 4。命令处理器不得各自覆盖。`验证：CLI-GATE-004, CLI-GATE-005`。

### 7.4 秘密边界与弱默认值

- `CLI-SEC-001`：禁止任何秘密值进入 flag 默认值、help/usage、错误消息、日志、进度、`--verbose`、`--dry-run`、确认提示、JSON 输出、环境回显或 shell 命令行；任意秘密环境注入下 `--help` 都不得输出哨兵值。`验证：CLI-GATE-002`。
- `CLI-SEC-002`：允许展示的敏感元数据仅限于规范列出的不可逆指纹/状态（如 `key_fingerprint`、`secret_configured`、token 来源类别）；指纹不得足以还原或重放秘密，且不得出现在 `--help`；`api_key`/provider key/token 完整值禁止打印到任何输出或日志，即使首次创建/轮换也只写入 0600 文件或受控 secret 通道。`验证：CLI-GATE-002, CLI-GATE-005`。
- `CLI-SEC-003`：控制面 CLI（`levier`、包装脚本、独立兼容入口）禁止合成或推断弱默认 token（如 `admin-change-me`、`change-me`、`runner-change-me`），禁止依据 hostname 或 loopback 自动填充凭据；弱值只能来自显式 flag/env/0600 文件，或 `levier up --allow-weak-secrets` 显式允许的兼容环境。**显式例外**：Python Runtime SDK `load_runtime_config` 在无显式配置且目标为本地地址时可按 `profile.md §7` 使用本地默认 `change-me`；该例外只适用于该 SDK 本地缺省路径，不扩展到 Go CLI、管理 token 或 `levier runtime start`。`验证：CLI-GATE-004, CLI-GATE-005, CLI-GATE-006`。
- `CLI-SEC-004`：`levier up` 必须默认生成/校验强随机本地 token（至少 256 bit 熵，例如 64 位十六进制或等价编码），写入 0600 `.env` 与 0700 `data/` 所需目录，保留已有值；默认拒绝已知弱占位值；仅显式 `--allow-weak-secrets` 允许开发占位值，且不得打印 token。`验证：CLI-GATE-002, CLI-GATE-005`。
- `CLI-SEC-005`：profile 只能保存本地或显式 token：`levier up` 仅在解析出的 server 为 loopback 时，把本地 `.env`/显式环境来源的 `admin_token`、`runtime_token` 同步到 0600 profile；目标变化时旧绑定 token 必须清除。`setup --admin-token`/`--runtime-token` 显式传入时可以保存（绑定当前 server/middleware）；目标变化且未显式传入时清除旧 token。其他自动流程（`init`、`setup` 默认、`runtime init`）禁止自动写入 token 或 `change-me`。`setup --show`、`config print`、`doctor` 不得输出 token 值。`验证：CLI-GATE-002, CLI-GATE-004, CLI-GATE-005`。
- `CLI-SEC-006`：`--dry-run`、确认拒绝、认证失败与配置缺失路径不得打印待写入秘密；`fix` 只能给出变量名、flag 名、文件路径或命令名，禁止回显值或动态解析默认值。`验证：CLI-GATE-002, CLI-GATE-005`。
- `CLI-SEC-007`：错误 envelope 的 `details` 与日志必须递归脱敏：禁止写入 `Authorization`、token、`api_key`、provider key、数据库 DSN 密码、secret 文件内容与完整请求/响应体；数据库 URL 只能以 `Redacted()` 形式出现；服务端响应 body 不得原样透传。`验证：CLI-GATE-002, CLI-GATE-005`。
- `CLI-SEC-008`：`--force` 覆盖凭据前必须备份 `.bak`（0600，原子替换）；`--rotate` 轮换同样备份；输出不得显示 key。`--force` 允许覆盖现有凭据文件，`--rotate` 允许恢复丢失 key 并轮换；两者同时出现时按注册表定义处理（默认先按 `--force` 备份，再按 `--rotate` 语义处理）。该组合行为必须在 help/注册表固定并被 golden 覆盖。`验证：CLI-GATE-002, CLI-GATE-005`。
- `CLI-SEC-009`：POSIX 下 token-file、凭据文件、profile 与备份必须为 0600（目录 0700）；Windows 不做 POSIX 模式断言，但必须存放在用户私有目录，不得在可共享目录中 world-readable。测试按平台分支断言。`验证：CLI-GATE-004, CLI-GATE-005`。
- `CLI-SEC-010`：`--verbose`/`-v`、弃用警告与诊断日志不得打印秘密或完整 argv；含 token/key flag 时必须脱敏；包装器 `--verbose` 只能打印脱敏后的 canonical 命令与安全参数。`验证：CLI-GATE-002, CLI-GATE-006`。

---

## 8. 执行语义：HTTP、重试、超时、确认、dry-run 与子进程

- `CLI-RUN-001`：所有控制面 HTTP 访问必须经过共享客户端适配器：统一设置 `Authorization`（App key 或 Admin token，按命令/解析上下文选择）、`Accept`、`Content-Type`、`X-Request-ID`（未提供则生成；`--request-id` 存在则透传）；统一解析 API 错误 envelope；统一按 §9.2 分类退出码。禁止处理器直接构造 `http.Client`/`http.NewRequest`。响应体读取默认上限 4MiB，超过视为上游错误 4；错误/日志不得记录请求/响应体原文或认证头。`验证：CLI-GATE-005, CLI-GATE-007`。
- `CLI-RUN-002`：自动重试只允许用于安全只读请求（GET/HEAD）或显式带 `Idempotency-Key` 的幂等变更；默认最多 3 次尝试（首次 + 最多 2 次重试），指数退避 base 200ms、cap 5s（带抖动），遵守 `Retry-After`（超过剩余整体 timeout 则失败 4）。400/401/403/404/409/412/422 不重试；非幂等创建/删除/取消/轮换/提交默认不重试。超时/取消必须终止等待并按 §9.2 退出。`验证：CLI-GATE-003, CLI-GATE-005`。
- `CLI-RUN-003`：`--timeout` 的作用域与命名必须由注册表声明并在 help 显示；同一命令同时支持单请求与整体等待时必须使用不同 flag 名；时长单位为 Go duration（`500ms`/`5s`/`2m`），wrapper 秒数按 §10 映射。`验证：CLI-GATE-001, CLI-GATE-003, CLI-GATE-005`。

| 命令 | 单请求/单步 | 整体/就绪等待 | 说明 |
|---|---|---|---|
| `run`、`run submit` | `--timeout`（request，默认 10s） | `--watch-timeout`（overall，默认 30m） | `run` 默认 watch；`submit` 默认不 watch |
| `run watch` | `--request-timeout`（request，默认 10s） | `--timeout`（overall，默认 30m） | 兼容历史命名，help 标注作用域 |
| `up` | n/a | `--timeout`（readiness，默认 3m） | 等待控制面与 Console `/readyz` |
| `doctor`/`status`/`describe`/admin HTTP 查询 | `--timeout`（request，默认 5s/10s 按注册表） | n/a | 每请求超时 |
| `admin migrate`/`admin maintenance` | n/a | `--timeout`（overall，默认 30s/2m/15s/60s 按子命令） | 整个 DB 操作 |
| `admin selfcheck` | `--timeout`（hop，默认 5s） | n/a | 每跳超时 |
| `admin daemon check` | `--timeout`（overall step budget，默认 30s） | n/a | 按注册表声明 |
| `runner --interval` | n/a | 独立 `--interval` | 非 timeout flag |

- `CLI-RUN-004`：所有变更命令必须在注册表以 `destructive: never|always|conditional` 与 `destructive_when` 精确标记。破坏性操作遵循统一确认规则：`--yes` 表示非交互确认；非 TTY 且未传 `--yes` 必须拒绝并退出 5（JSON 输出 `CONFIRMATION_REQUIRED` 错误 envelope，不得阻塞读 stdin）；TTY 下通过共享确认内核在 stderr 提示 `[y/N]` 并读 stdin；`--json` 模式永不交互，缺 `--yes` 直接退出 5。`--yes` 不绕过业务前置校验，也不等价于 `--force`。基线破坏性动作包括：`app rotate-key`、`app init --force`、`app init --rotate`、`init --force`、`init --rotate`、`runtime init --force`、`setup --reset`、`model remove`、`mcp remove`、`run cancel`、`admin ops runs cancel`、`runner service uninstall`、`down --volumes`、`stack down --volumes`；`admin maintenance prune` 按 `CLI-RUN-006`。`down` 的条件为 `[{"all":[{"flag":"--volumes","equals":true}]}]`，`init`/`app init` 为 `--force` 或 `--rotate`，`runtime init` 为 `--force`，`setup` 为 `--reset`，`admin maintenance prune` 为 `--yes`。`验证：CLI-GATE-003, CLI-GATE-005`。
- `CLI-RUN-005`：`--dry-run` 必须零副作用：不写/改本地文件、profile、凭据、data，不启动子进程/浏览器/服务，不调用变更端点，不修改服务端状态；允许只读发现/规划请求；输出计划并退出 0。显式 `--dry-run` 与 `--yes` 同时出现退出 2；`--dry-run` 不要求交互确认；计划/失败输出不得包含秘密。`验证：CLI-GATE-002, CLI-GATE-005`。
- `CLI-RUN-006`：`admin maintenance prune` 是默认计划命令：无 `--dry-run`/`--yes` → 计划模式退出 0（不删除）；仅 `--dry-run` → 计划模式退出 0；仅 `--yes` → 执行删除；显式 `--dry-run` + `--yes` → 退出 2；`retention.enabled=false` 时显式 `--yes` 拒绝并退出 5；执行期数据库/删除失败退出 1；连接失败退出 4。注册表标记 `destructive: conditional` 且 `destructive_when` 为 `[{"all":[{"flag":"--yes","equals":true}]}]`。其他命令必须显式 `--yes` 才执行破坏性动作。`验证：CLI-GATE-003, CLI-GATE-005`。
- `CLI-RUN-007`：本地栈生命周期以 `up` 为唯一高层入口：`up` 准备/校验环境与密钥（CLI-SEC-004）、按需构建镜像、启动 Compose、等待控制面与 Console `/readyz`、按 CLI-SEC-005 同步 profile，并仅在 loopback 时写入本地 token；`--build` 与 `--no-build` 互斥；`--mode` 只接受注册枚举；`--mode host` 启动 Runner 并复用 CLI-RES-025。`up --dry-run` 不写 `.env`/`data`/profile，不接触 Docker，不打开浏览器。`down` 停止 Compose 与 host runner；`down --volumes` 按 CLI-RUN-004 确认；`logs`/`ps` 透传 Compose 输出，`logs -f` 收到信号优雅退出 0。`stack` 只做原始 Compose 透传（保留 `--dry-run`/`--yes` 确认规则，Compose 失败退出 6）。`验证：CLI-GATE-005, CLI-GATE-006`。
- `CLI-RUN-008`：配置/数据库命令（`admin migrate`、`admin maintenance`、`admin config`、`doctor`）共享控制面配置路径：`--config` → `LEVIER_CONFIG` → profile `control_config` → `levier.example.yaml`。配置缺失/解析/校验错误退出 2；配置内相对 token/secret/url 文件路径相对配置文件目录解析。数据库连接/网络失败退出 4，迁移/剪枝执行期 SQL 失败退出 1；`migrate up` 先显示脱敏目标库与 pending 再执行；`serve` 只检查 pending，存在时退出 1 并提示 `levier admin migrate up`，不自动执行 DDL。`验证：CLI-GATE-005`。
- `CLI-RUN-009`：子进程启动（`dev`、`runtime start`、`run --with-app`、`up --mode host`、`runner` 服务/进程管理）必须解析工作目录/文件/解释器；通过环境变量传递凭据而不是 argv（命令本身显式接受 token flag 的输入除外）；转发/清理信号；子进程非零退出或被信号终止映射退出码 6，原始退出码/信号只写入安全 `details`；找不到解释器/入口或外部前置可执行文件退出 1（入口文件缺失等本地用法错误按命令注册表退出 2）并给 fix；子进程 stdout 不得混入 `--json` stdout；非 JSON 模式可转发流式输出。`验证：CLI-GATE-005, CLI-GATE-006`。
- `CLI-RUN-010`：`run`/`run watch` 的 flag 与退出语义遵循下表：根 `run` 默认 watch，`run submit` 默认不 watch；两者支持 `--watch`/`--no-watch`（互斥）且 `--watch=false` 等价 `--no-watch`；根 `run` 必须支持并转发 `--idempotency-key`、`--request-id`、`--watch-timeout`、`--timeout`、`--provider`、`--model`、`--session`、`--new-session` 等 `run submit` flags。根 `run` 的 prompt 来自位置 token（1..N，空格连接）或 `--prompt`，两者互斥；`run submit` 的 prompt 只能来自 `--prompt`。不 watch 的提交成功退出 0（即使响应状态是 waiting，也按 success schema 输出 `status`）；watch 模式遇到 `waiting`：TTY 交互询问并 `resume`，非 TTY 或 `--json` 不阻塞，输出 waiting 对象并以退出码 8 结束。终态 `completed`→0、`failed`→1、`cancelled`/`timeout`→5；watch 整体超时→5，单请求超时→4。`验证：CLI-GATE-003, CLI-GATE-005`。

| flag | `run`（快捷） | `run submit` | `run watch` |
|---|---|---|---|
| `--watch` / `--no-watch` | 默认 true；互斥 | 默认 false；互斥 | n/a（始终 watch） |
| `--prompt` / 位置 prompt | 二者互斥 | 必须 `--prompt` | n/a |
| `--idempotency-key` / `--request-id` | 支持 | 支持 | n/a |
| `--timeout` | request timeout | request timeout | overall timeout |
| `--watch-timeout` | overall timeout | overall timeout | n/a |
| `--request-timeout` | n/a | n/a | request timeout |

- `CLI-RUN-011`：`run cancel`/`admin ops runs cancel` 必须先读取当前状态：已终态或状态不允许退出 5；需要 `--yes` 或 TTY 确认（CLI-RUN-004）；API 409/412 退出 5；取消成功输出结果并退出 0。`run resume` 需要已声明的值/approve/deny 规则（approve 与 deny 互斥），状态不允许退出 5，认证 3，网络 4，成功 0。`验证：CLI-GATE-005`。
- `CLI-RUN-012`：`init`/`app init`/`setup`/`model`/`mcp`/`app` 的 API 调用错误必须走统一分类（§9.2），不得把一个命令的 409/404/认证错误映射成另一套；`--force`/`--rotate` 按 CLI-RUN-004/CLI-SEC-008 处理；`setup` 写 profile 遵循 §7 的格式、权限与原子写规则。`验证：CLI-GATE-005`。
- `CLI-RUN-013`：`admin config check`/`print` 遵循配置路径/解析/脱敏规则：`print` 的输出中 token、secret、DSN 密码必须脱敏为 `***` 或 `Redacted()`；`config check` 退出码固定为：配置加载/文件不存在 2，配置内容校验/生产校验失败 1，通过 0；human/JSON 都不得泄露 secret。`验证：CLI-GATE-002, CLI-GATE-005`。
- `CLI-RUN-014`：`doctor`/`selfcheck`/`app check`/`status`/`describe`/`admin daemon check` 的检查结果统一映射退出码：全部通过 0；检查完成但有失败项 1；用法/配置/本地校验 2；认证/凭据 3；网络/上游 4；状态冲突 5（如 daemon check id 冲突）；每项状态只能是 `ok/fail/skip`，JSON 结构稳定且不含 secret 值（只允许来源类别）。`验证：CLI-GATE-005`。
- `CLI-RUN-015`：`admin` 管理命令与顶层兼容别名必须共享同一 handler、解析上下文、输出与退出映射；别名不得绕过 admin 解析或默认值。`验证：CLI-GATE-003, CLI-GATE-007`。

---

## 9. 输出、错误、退出码与长驻入口

### 9.1 流与输出格式

- `CLI-OUT-001`：`--json` 模式 stdout 必须且只能包含一个合法 JSON 文档；进度、弃用警告、诊断、确认提示与日志全部写 stderr；禁止 ANSI 颜色或日志混入 stdout。无 `--json` 时人类/流式结果写 stdout，诊断/警告/确认提示写 stderr；只有 `supports_json: true` 的命令接受 `--json`，否则退出 2。`验证：CLI-GATE-003, CLI-GATE-005`。
- `CLI-OUT-002`：`--json` 成功输出必须是 JSON object，包含 `"ok": true` 与注册的稳定字段；新增可选字段保持向后兼容，删除或改义字段按 §11 升 major。每个命令的 success schema 在 `json_schemas.success` 声明并由 golden 校验；`--json` 下确认提示仍写 stderr 且不等待。`验证：CLI-GATE-001, CLI-GATE-005`。
- `CLI-OUT-003`：`--json` 失败输出必须是唯一 stdout 文档，格式为 `{"ok": false, "error": {"code": "...", "message": "...", "retryable": false, "fix": "...", "request_id": "...", "details": {}}}`。`code`、`message`、`retryable` 必填；配置/认证/凭据缺失/用法/参数错误必须提供 `fix`；`request_id` 与 `details` 可选，`details` 必须递归脱敏且不含秘密或完整请求/响应体。`验证：CLI-GATE-002, CLI-GATE-005`。
- `CLI-OUT-004`：`waiting` 是第三类 JSON 形态：`{"ok": true, "status": "waiting", "run_id": "...", "pending": {...}, "message": "optional"}`，只用于 `run`/`run watch` 无法交互恢复的 waiting 状态（退出 8）。其他状态只能按 success schema 或错误 envelope 输出。`验证：CLI-GATE-005`。
- `CLI-OUT-005`：人类错误输出到 stderr，格式包含错误消息、错误 code（`error: message (CODE)`）与 `fix: ...`（如有），退出码必须与 JSON 模式一致；不得输出完整栈trace、请求/响应体或凭据。`验证：CLI-GATE-005`。
- `CLI-OUT-006`：`--json` 字段稳定性：ID/时间/动态数值按注册 schema 输出；测试必须声明动态字段归一化规则；禁止输出内部结构或未声明字段；`code`/`fix` 语义发布后不得改义。`验证：CLI-GATE-005, CLI-GATE-008`。
- `CLI-OUT-007`：`--help`、`version`、`--version` 永不输出秘密；help 默认值只允许静态安全值，不得来自环境/profile/文件解析。`version --json` 必须是合法 success JSON，包含 `ok:true`、`version`、`commit`、`built`、`go`、`platform`、`spec_version`。`验证：CLI-GATE-002, CLI-GATE-005`。
- `CLI-OUT-008`：人类可读成功输出在存在明确下一步时应给出不含秘密的 `next:` 提示。`验证：CLI-GATE-005`。
- `CLI-OUT-009`：任何 `--json` 模式的错误/等待/确认路径都必须在 stdout 产出唯一合法 JSON；stderr 可有诊断但不影响 stdout 可解析性。`验证：CLI-GATE-005`。
- `CLI-OUT-010`：长驻/流式命令（`logs` 含 `logs -f`、`serve`、`console`、`runner`、`dev`、`runtime start`、Python Runtime/MCP）不在普通 `--json` 契约下（注册表 `supports_json: false`）；stdout 用于人类/协议流，诊断写 stderr；传入 `--json` 必须退出 2。`验证：CLI-GATE-003, CLI-GATE-006`。

### 9.2 错误码与退出码总表

- `CLI-EXIT-001`：进程退出码必须来自下表与统一映射函数；禁止处理器自行选择或透传第三方退出码。`验证：CLI-GATE-005`。

| 退出码 | 含义 | 典型来源 |
|---|---|---|
| `0` | 成功 | 正常完成、help/version、`--dry-run` 成功、`maintenance prune` 默认计划、优雅信号关闭服务 |
| `1` | 操作/检查失败 | Run `failed`、检查存在失败项、迁移/剪枝执行失败、配置内容校验失败、服务运行失败、内部错误、缺失外部前置可执行文件 |
| `2` | 用法或配置错误 | 未知命令/flag、缺失/非法参数、位置参数错误、配置 YAML 解析/缺失、互斥 flag、显式 token-file 缺失/空/权限错、注册表或 profile 格式错误 |
| `3` | 认证/授权/凭据缺失 | 无 token/凭据配置、凭据/token 被 401/403 拒绝、凭据文件权限不合规、凭据版本/字段无效 |
| `4` | 网络或上游失败 | 连接/DNS 失败、单次请求超时、HTTP 429、HTTP 5xx、上游非法响应/过大、DB 连接失败 |
| `5` | 拒绝/状态冲突/操作级超时 | 非交互缺 `--yes`/确认拒绝、JSON 破坏性缺 `--yes`、Run/资源已终态、HTTP 409/412、watch/readiness 整体超时、取消/超时终态、策略拒绝（如 retention disabled） |
| `6` | 子进程/外部工具失败 | `docker compose`、Python App/Runtime 子进程、Runner 服务命令非零退出或被信号终止（原始码/信号只入安全 details） |
| `8` | Run 等待外部输入 | `run`/`run watch` 非交互或 JSON 遇到 waiting；stdout 为 CLI-OUT-004 waiting 对象 |

- `CLI-EXIT-002`：标准 `error.code` 与退出码映射如下；未知业务 code 统一映射为 `error.code=UPSTREAM_ERROR` 并把原始 code 放入 `details.upstream_code`；禁止新增未知退出码。`验证：CLI-GATE-005`。

| error.code | 退出码 | 含义 |
|---|---|---|
| `INVALID_ARGUMENT`、`CONFIG_ERROR`、`NOT_FOUND`（本地目标/路径不存在） | 2 | 用法/参数/配置/显式文件缺失 |
| `AUTH_REQUIRED`、`CREDENTIALS_ERROR`、`UNAUTHORIZED`、`FORBIDDEN` | 3 | 凭据缺失/无效/被拒/权限或格式错误 |
| `NETWORK_ERROR`、`UPSTREAM_ERROR`、`RATE_LIMITED`、`REQUEST_TIMEOUT`、`RESPONSE_TOO_LARGE` | 4 | 单次请求/连接/上游失败 |
| `CONFIRMATION_REQUIRED`、`CONFLICT`、`PRECONDITION_FAILED`、`CANCELLED`、`OPERATION_TIMEOUT` | 5 | 策略/确认/状态/整体等待超时 |
| `CHILD_PROCESS_FAILED` | 6 | 子进程失败（含被信号终止） |
| `CONFIG_VALIDATION_FAILED`、`EXECUTION_FAILED`、`CHECK_FAILED`、`INTERNAL` | 1 | 配置内容校验/操作/检查/内部错误 |
| `WAITING` | 8 | 仅作为 waiting 对象 `status: "waiting"`，不是 error code |

说明：显式 token-file 路径不存在/不可读/为空/权限错使用 `CONFIG_ERROR`/`INVALID_ARGUMENT` → 2；App 凭据内容/版本/格式/权限错误使用 `CREDENTIALS_ERROR` → 3；被服务端 401/403 拒绝使用 `UNAUTHORIZED`/`FORBIDDEN` → 3。

- `CLI-EXIT-003`：HTTP 状态到错误分类的统一映射：400/404/422 → 2（按上下文选 `INVALID_ARGUMENT`/`NOT_FOUND`/`CONFIG_ERROR`）；401/403 → 3；409/412 → 5；429 与 5xx → 4；其他 4xx 按错误 envelope 的 `code` 映射，无 envelope 或响应非 JSON/不可解析时 → `UPSTREAM_ERROR` 退出 4。`验证：CLI-GATE-005`。
- `CLI-EXIT-004`：多个错误同时成立时按执行阶段决定优先级：本地参数/配置校验 2 → 凭据/认证解析 3 → 本地策略/确认/状态 5 → 网络/上游 4 → 子进程 6 → 操作结果/检查 1 → 成功 0；`waiting` 8 只在成功到达非终态等待时返回。`验证：CLI-GATE-005`。
- `CLI-EXIT-005`：`run`/`run watch` 终态映射：`completed`→0、`failed`→1、`cancelled`/`timeout`→5；`waiting`→8；watch 整体超时→5；单次轮询请求超时（可重试）→4；非 watch 提交成功→0；`run cancel` 终态或状态冲突→5。`验证：CLI-GATE-005`。
- `CLI-EXIT-006`：长驻服务与子进程：服务入口收到可处理的 SIGINT/SIGTERM 时优雅关闭并退出 0；启动/运行失败退出 1；配置/用法退出 2；认证/凭据缺失退出 3；无法连接必要上游在启动阶段退出 4（若允许启动后按请求返回错误则启动退出 0、单请求错误 4）；SIGKILL 等不可捕获终止不得伪装为 0；前台子进程由 CLI-RUN-009 映射为 6。`验证：CLI-GATE-005, CLI-GATE-006`。
- `CLI-EXIT-007`：HTTP 409 不得映射为 2；所有命令必须使用 CLI-EXIT-002/CLI-EXIT-003 的映射。`验证：CLI-GATE-005`。
- `CLI-EXIT-008`：`maintenance prune` 退出码遵循 CLI-RUN-006：默认计划 0、`--dry-run` 0、`--yes` 且 retention disabled 5、显式 `--dry-run` + `--yes` 2、执行失败 1、连接失败 4。`验证：CLI-GATE-005`。
- `CLI-EXIT-009`：`status`/`doctor`/`selfcheck`/`app check`/`describe`/`admin daemon check` 必须区分检查失败 1、认证 3、网络 4、配置 2，禁止把认证/网络错误压成 1。`验证：CLI-GATE-005`。
- `CLI-EXIT-010`：所有 `--json` 输出与退出码一一对应：退出 0 只对应 success 对象；退出 8 只对应 waiting 对象；其他退出码只对应 error envelope（适用于 `supports_json: true` 的命令）。`验证：CLI-GATE-005`。

### 9.3 长驻入口与服务语义

- `CLI-EXIT-011`：长驻入口包括 Go `serve`、`console`、`runner`、`dev`、`runtime start`、`logs -f` 与 Python 产品 Runtime CLI（echo/react/mcp/langgraph）；stdout 用于人类输出/协议流，诊断、日志与信号信息写 stderr；这些入口 `supports_json: false`，传入 `--json` 必须退出 2。`console`/`serve` 启动后单请求错误按请求返回并记录 stderr，不导致进程退出；`runner` 托管子进程失败记录日志/状态并继续服务，只有自身启动/配置/令牌/致命运行错误按 1/2/3/4 退出。`验证：CLI-GATE-005, CLI-GATE-006`。
- `CLI-EXIT-012`：Python Runtime 进程 CLI 的非长驻模式：`--check` 成功退出 0 并输出 runtime name/instance；`--print-config` 成功退出 0 且所有 token/secret 脱敏；配置/用法错误退出 2；缺少必需凭据/token 退出 3（受 CLI-SEC-003 SDK 本地默认例外约束）；`--version` 退出 0；启动/运行期连接或上游失败退出 4，运行失败/未捕获错误退出 1，优雅信号退出 0。`验证：CLI-GATE-005, CLI-GATE-006`。
- `CLI-EXIT-013`：Python `levier_app.run_cli`：`--help`/`--version` 退出 0；凭据缺失/权限/格式/认证失败退出 3；参数/配置/用法错误退出 2；连接/上游失败退出 4；运行失败退出 1；优雅信号退出 0；日志只写 stderr，stdout 不混入日志。`验证：CLI-GATE-005, CLI-GATE-006`。
- `CLI-EXIT-014`：`levier dev`/`runtime start` 前台子进程：子进程非零退出或被信号终止映射 6；找不到解释器/入口按注册表声明映射 1 或 2；正常退出 0；Ctrl-C 优雅转发并等待子进程结束，按子进程结果映射。`验证：CLI-GATE-005, CLI-GATE-006`。

---

## 10. 独立入口、包装器与 Python 进程 CLI

- `CLI-WRAP-001`：`cmd/migrate` 在 1.x 作为兼容入口发布（`deprecated: true, remove_in: "3.0"`），必须是薄包装：只解析历史 `-config`/`--config`（不补默认值）并转调共享内核的 `admin migrate up`，输出/退出码/帮助由共享内核提供；禁止直接调用 `config.Load`/`db.Open`/`db.Migrate`；无法定位 `levier` 时退出 1 并给 fix。`验证：CLI-GATE-006`。
- `CLI-WRAP-002`：`cmd/mw-daemon-check` 在 1.x 作为兼容入口发布（`deprecated: true, remove_in: "3.0"`），薄映射 `--http`→`--server`、`--grpc`、`--daemon-id`、`--token`→`--daemon-token`（兼容别名）、`--admin-token`、`--runtime`、`--timeout`、`--json` 后转调 `admin daemon check`；输出、错误 envelope、退出码、帮助、秘密规则与 canonical 一致；禁止自建 flag/固定弱 token/固定退出 1。`验证：CLI-GATE-006`。
- `CLI-WRAP-003`：`start.sh`/`start.ps1` 只允许三类动作：定位或构建本地 `levier` 二进制；按 §10 翻译表转换 legacy 参数/命令；原样转发 stdin/stdout/stderr 与退出码。禁止独立默认值、参数语义校验、提示输入、确认、业务分支、秘密读取/打印或隐藏默认（如 `--tail 200`、`--yes`）；`--dry-run` 为计划模式，不得在 checkout 中写入 `bin/levier` 构建产物（没有现成二进制时可用 `go run`）。`验证：CLI-GATE-006`。
- `CLI-WRAP-004`：wrapper 翻译表在 POSIX 与 PowerShell 必须一致；未知选项/非法值退出 2，错误写 stderr：
  - 命令映射：空/`up`→`levier up`；`down`→`levier down`；`status`→`levier status`；`ps`→`levier ps`；`logs`→`levier logs`；`reset`→`levier down --volumes`（确认由 CLI 处理，`--yes` 原样转发）；`help`/`-h`/`--help`→wrapper usage 到 stdout 退出 0。
  - 选项映射（只转发，不补默认）：`--dry-run`→`--dry-run`；`--no-open`→`--no-open`；`--build`→`--build`；`--no-build`→`--no-build`；`--mode M`→`--mode M`；`--runner-config P`→`--runner-config P`；`--demo`→`--demo`；`--all`→`--all`；`--profile P`（可重复/逗号）累积为逗号分隔 `--profile`；`--env-file P`→`--env-file P`；`--timeout D`（仅 `up`：纯整数秒转 `<N>s`，其他原样传递；用于非 up 退出 2）→`--timeout`；`--allow-weak-secrets`→`--allow-weak-secrets`；`--volumes`（down/reset）→`--volumes`；`--yes`/`-y`（down/reset）→`--yes`；`--follow`/`-f`（logs）→`--follow`；`--verbose`/`-v`→向 stderr 打印脱敏后的 canonical 命令（不得打印秘密/env）后仍执行；`--file P`→`--file P`。
  - legacy 选项同时接受 `--flag=value` 形式；`--` 之后的 token 原样作为 `logs` service 位置参数，或在非 `logs` 命令下退出 2；其余位置 token 同样按此规则。`--allow-weak-secrets` 永不被视为需要脱敏的 secret flag，默认路径或服务名中的 token/key/secret 字样不得被错误隐藏。`验证：CLI-GATE-006`。
- `CLI-WRAP-005`：Python Runtime 进程 CLI 必须使用共享 `run_cli` 或等价 helper，支持 `--config`、`--check`、`--print-config`、`--version`、`--log-level`、`--help`；`levier-echo-runtime`/`levier-react-runtime` 使用 `levier_runtime.cli.run_cli`；`python -m levier_langgraph_runtime` 必须提供同等 CLI，禁止只支持 `--config`。所有 Runtime CLI 遵守 CLI-EXIT-011/012、CLI-SEC-001、CLI-SEC-003，并复用 `contracts/sdk/profile.md` 的 config/profile/runtime_name/runtime_token 规则；CLI-RES-024 仅约束 `levier runtime start`，不适用于 Python Runtime CLI。`验证：CLI-GATE-006`。
- `CLI-WRAP-006`：`levier-mcp-runtime`（`python -m levier_mcp_runtime` 等价）拥有独立 CLI 契约：支持 `--socket PATH`、`--addr HOST:PORT`、`--stdio`、`--secrets-file PATH`、`--log-level LEVEL`、`--version`、`--help`；`--stdio` 与 `--socket`/`--addr` 互斥（`--socket` 与 `--addr` 可同时指定）。endpoint 顺序：显式 `--socket`/`--addr` → `LEVIER_MCP_SOCKET`/`LEVIER_MCP_ADDR` → `LEVIER_MCP_RUNTIME_SOCKET`/`LEVIER_MCP_RUNTIME_ADDR` → 历史 `MCP_RUNTIME_SOCKET`/`MCP_RUNTIME_ADDR` → profile `mcp_socket`（`LEVIER_MCP_RUNTIME_SOCKET` 与 profile 规则遵循 `profile.md §7`）→ 平台默认（非 Windows `/tmp/levier-mcp.sock`；Windows `127.0.0.1:3523`）。secrets-file 顺序：`--secrets-file` → `LEVIER_MCP_SECRETS_FILE` → `MCP_RUNTIME_SECRETS_FILE`；log-level 顺序：`--log-level` → `LEVIER_MCP_LOG_LEVEL` → `MCP_RUNTIME_LOG_LEVEL` → `info`。不使用 runtime YAML/`LEVIER_RUNTIME_CONFIG`。`--stdio` 模式 stdout 只用于 JSON-RPC，日志写 stderr；Socket/TCP 模式日志也写 stderr；退出码遵循 CLI-EXIT-011/012（配置/用法 2、secret 文件缺失/不可读 3、运行失败 1、上游/绑定失败 4、优雅信号 0）。`验证：CLI-GATE-006`。
- `CLI-WRAP-007`：`levier_app.run_cli` 保留 flags `--credentials`、`--server`、`--mcp-ref`、`--max-calls`、`--idle-timeout`、`--ping-interval`、`--reconnect-initial`、`--reconnect-max`、`--log-level`、`--version`、`--help`；使用共享 profile 解析规则（CLI-RES-001..006、CLI-SEC-001），遵守 CLI-EXIT-013 与 CLI-OUT-001 流规则；凭据错误退出 3（不是 2），日志写 stderr，stdout 不混入日志；不提供 `--json`。`验证：CLI-GATE-006`。
- `CLI-WRAP-008`：Python 产品入口与 Go CLI 的 profile 解析必须由同一共享 fixture 驱动（`contracts/cli/profile-fixtures/` 同时驱动 `contracts/sdk/profile_resolution.py` 与 Go 解析器），覆盖 profile/project/env/显式 override 优先级、`runtime`/`runtime_name`、引号/转义/BOM/CRLF、缺失/不可读文件、runtime/app 名称解析；Python 与 Go 输出必须一致（平台分支按 OS 矩阵或注入 platform probe 执行）。CLI 专用 token 来源/目标绑定/归一化规则由 CLI-GATE-004 的 Go CLI 集成断言验证，不要求 Python 实现。`验证：CLI-GATE-004, CLI-GATE-006`。
- `CLI-WRAP-009`：包装器与独立入口禁止拥有独立业务实现或测试替身绕过主实现；测试必须实际构建/调用入口验证转发结果（help、stdout/stderr、退出码、目标 URL/配置、dry-run、确认拒绝、秘密脱敏、`--verbose`）。找不到主二进制时退出 1 并给 fix。`验证：CLI-GATE-006`。
- `CLI-WRAP-010`：`start.sh`/`start.ps1` 必须在 Windows（PowerShell/pwsh）与 POSIX 可执行/可调用；构建缺失二进制失败时只向 stderr 输出构建错误并退出 1；`--help` 仅显示 wrapper 用法，指向 `levier help`/`levier up --help`。`验证：CLI-GATE-006`。

---

## 11. 兼容性、版本与追溯

### 11.1 版本模型

- `CLI-COMP-001`：版本由四个独立标识组成：规范版本（本文件 `1.0`）、注册表 `schema_version`、`levier` 二进制版本（`version --json.version`/`VERSION`）、各命令 JSON schema 版本；`version --json` 必须输出 `spec_version` 与 `command_schema_version`。`验证：CLI-GATE-001, CLI-GATE-005`。
- `CLI-COMP-002`：语义版本规则：删除/重命名命令、别名、flag、JSON 必需字段，改变退出码/错误 code 语义、默认行为、确认/dry-run 语义，或删除/收紧兼容输入（旧 profile 字段/环境变量）→ major；新增向后兼容命令/flag/可选 JSON 字段/新别名/兼容读取 → minor；文档/测试/help 文案与不改变语义的人类输出调整 → patch。`验证：CLI-GATE-008`。
- `CLI-COMP-003`：条款 ID 稳定且不复用；退役条款保留行并标 `(R)`，由 `traceability.yaml` 记录去向；空缺编号不得解释为已删除条款。`验证：CLI-GATE-008`。
- `CLI-COMP-004`：基线 1.0 是 CLI 行为首次规范化版本；已发布 1.0.x 与本规范冲突的默认/退出码/输出必须明确归入 1.0 规范化修正并记录，或按 §11.2 升 major；禁止静默漂移。`验证：CLI-GATE-008`。

### 11.2 兼容、弃用与别名

- `CLI-COMP-005`：兼容别名/兼容命令/旧字段必须经过至少一个 minor 版本弃用期（注册表记录 `deprecated: true`、`replaced_by`、`remove_in`；基线 1.0 的 deprecated 条目 `remove_in` 固定为 `"3.0"`）；弃用警告只写 stderr，不影响 JSON stdout 或退出码；移除只能在 major 版本并同步删除文档/测试/别名。`验证：CLI-GATE-001, CLI-GATE-003`。
- `CLI-COMP-006`：别名/兼容路径不得拥有独立 flags 或独立 handler；别名请求必须命中 canonical handler，兼容命令只允许注册表声明的 legacy 映射并复用 canonical/共享内核行为。`验证：CLI-GATE-003, CLI-GATE-007`。
- `CLI-COMP-007`：派生文档（如 `CLI_REFERENCE.md`、`OPERATIONS_SURFACE.md`）必须删除第二套优先级/退出码/命令表，或改为引用本规范与注册表。`验证：CLI-GATE-001`。
- `CLI-COMP-008`：当前行为未被本规范覆盖时视为规范缺口：先修订规范（必要时升版）再实现；禁止以实现现状反推规范或把临时行为写入派生参考。`验证：CLI-GATE-008`。
- `CLI-COMP-009`：`commands.yaml` 与 schema 受版本控制；修改命令表面/别名/可见性/破坏性/flag 元数据必须同批更新规范引用、schema 校验与派生文档；schema 不兼容变更提升 `schema_version`。`验证：CLI-GATE-001, CLI-GATE-008`。

### 11.3 追溯规则

- `CLI-COMP-010`：测试、注册表与派生文档通过条款 ID 关联本规范；条款 ID 必须存在、无悬空引用、无未覆盖 MUST/SHOULD。`contracts/cli/traceability.yaml` 记录每条非 `(R)` 条款到验证门禁的映射，CLI-GATE-008 必须校验。`验证：CLI-GATE-008`。

### 11.4 SHOULD 偏离登记

- `CLI-COMP-011`：偏离仅适用于 SHOULD 条款；MUST/MUST NOT 禁止偏离。偏离必须由 ADR 批准，在注册表/追溯中引用真实 SHOULD ID 并登记下表；CLI-GATE-008 校验引用存在且未过期。`验证：CLI-GATE-008`。

| 条款 ID | 状态/理由 | 批准依据 | 截止版本 |
|---|---|---|---|
| （基线无偏离） | — | — | — |

---

## 12. 验收门禁与追溯

### 12.1 核心门禁（必须离线可运行）

- `CLI-GATE-001`：**注册表/文档门禁**：校验 `commands.schema.json` 与 `commands.yaml` 的 schema_version、path/parent/role/summary/category/legacy_mapping/flag/positional/timeout/destructive/destructive_when/JSON schema/clause/gate 字段与角色约束；校验实际分发器集合 == 注册表集合；校验生成的 help/参考表与 `CLI_REFERENCE` 一致；校验文档命令与条款引用有效。`验证：CLI-GATE-001`。
- `CLI-GATE-002`：**全入口秘密扫描**：构造隔离环境（临时 HOME/XDG/APPDATA、profile、credentials、token files），向所有秘密来源注入哨兵（admin/daemon/runtime/runner/console token 及文件、`LEVIER_MODEL_API_KEY`、`LEVIER_API_KEY`、`LEVIER_SECRETS_*`、`LEVIER_DATABASE_URL/_FILE`、MCP secret 环境变量、token 文件内容），遍历注册表全部 canonical/别名/隐藏/分组、Python 与独立入口，执行 `--help`/`-h`/无参/未知 flag/互斥 flag/`--json` 错误/`--dry-run`/`--verbose`/配置错误/认证失败，扫描 stdout+stderr+日志+生成文件；出现任意哨兵或完整秘密即失败。`验证：CLI-GATE-002`。
- `CLI-GATE-003`：**分发/语法矩阵测试**：枚举注册表每个命令/别名/兼容/隐藏路径，断言命中 handler 与 flag/positional/`--`/重复/互斥/help/version/无参/多余参数/前置 flag/未知命令行为，以及 stdout/stderr/退出码；别名与 canonical 等价（允许 stderr 弃用警告）；help 优先；输出覆盖报告。离线使用本地 stub HTTP/fake DB。`验证：CLI-GATE-003`。
- `CLI-GATE-004`：**Go/Python profile 一致性**：① 共享 profile 契约对比（`profile_resolution.py` 与 Go 解析器）覆盖路径平台分支、BOM/CRLF、引号/转义/非法引号、注释/重复 key/未知 key、缺失/不可读/非 UTF-8、`runtime`/`runtime_name`、override/env/project/profile 优先级、`~` 展开；逐字段一致。② CLI 专用 resolution 与写入断言：token 来源优先级（admin/daemon/runtime/runner/model，含 token-file/权限/缺失）、profile token 绑定/归一化、profile 原子写/0600/备份/round-trip、命令级集成证明使用共享解析上下文与错误分类。`验证：CLI-GATE-004`。
- `CLI-GATE-005`：**输出/退出码 golden**：建立成功 human/JSON（`ok:true`）、waiting（退出 8）、各错误 envelope + `fix`/`details` 脱敏、确认拒绝/`--yes`/`--json`、`--dry-run` 零副作用、条件破坏性（down --volumes、init/app init force/rotate、maintenance prune 默认/--yes/retention disabled）、认证 3、网络/上游 4、状态冲突 5、请求/整体超时 4/5、子进程 6、DB 连接 vs 迁移失败 4/1、服务启动失败/优雅信号/强杀语义、敏感字段（DSN/token/key）脱敏 golden；固定 locale/TZ/环境，使用本地 loopback stub HTTP、fake docker/compose、fake/不可达 DB、伪 TTY/管道 stdin；human 与 JSON 退出码一致。`验证：CLI-GATE-005`。
- `CLI-GATE-006`：**独立入口/包装器/Python CLI 契约测试**：构建 `bin/levier` 与独立入口后测试 `cmd/migrate`、`cmd/mw-daemon-check`、`start.sh`、`start.ps1`、echo/react/mcp/langgraph Runtime 与 `levier_app.run_cli`；断言仅做允许的翻译/转发、help/version/exit/stdio/目标/配置/dry-run/确认拒绝/秘密脱敏/verbose 脱敏/缺失二进制行为符合 §10；静态扫描 wrapper 无业务分支/默认值/确认/秘密回显；POSIX/Windows 共用 fixture。`验证：CLI-GATE-006`。
- `CLI-GATE-007`：**架构边界静态检查**：按 CLI-LAY-001 至 CLI-LAY-008 检查 Go 处理器/适配器边界、禁止清单、`cmd/*` 薄 main、`internal/cli` 入口；检查 Python 入口是否使用共享 helper、是否禁止自建解析/凭据/退出逻辑；检查 `architecture-exceptions.yaml` 例外未过期且有测试；失败即阻断。`验证：CLI-GATE-007`。
- `CLI-GATE-008`：**追溯/规范门禁**：解析并校验条款 ID 按域连续、唯一、无悬空引用；`CLI-RES` 预留区 `007-009`、`016-019` 必须登记在 `traceability.yaml` 的 `reserved_ids`；每条 MUST/SHOULD 在 traceability 有验证登记且门禁/测试存在；校验注册表/派生文档/测试引用有效、无未覆盖条款、无未标 `(R)` 的退役 ID；校验 SHOULD 偏离表引用真实 SHOULD ID 且未过期；输出覆盖率报告。`验证：CLI-GATE-008`。
- `CLI-GATE-009`：**升级/回归门禁**：每个 PR 必须证明受影响条款的验证通过、无新增秘密出口、无第二套解析/输出/退出实现、无未登记架构例外；修改规范/注册表/schema 必须同批修改测试与派生文档；CI 必须运行全部核心门禁。`验证：CLI-GATE-009`。
- `CLI-GATE-010`：**接线与 CI**：`make cli-check` 聚合 CLI-GATE-001 至 CLI-GATE-008；`make lint` 至少运行 CLI-GATE-001/CLI-GATE-007 与秘密静态检查；`make test` 运行 Go/Python 单元与分发/语法/golden 测试；`make contract-check` 运行注册表 schema 与 Go/Python profile 一致性（或被 `cli-check` 统一调用并由 CI 必跑）；CI 覆盖 Linux/Windows/macOS 相关矩阵（至少 POSIX+PowerShell wrapper、平台 path fixture）；核心门禁必须离线可运行，E2E/Docker/PostgreSQL 不得作为唯一验收。`验证：CLI-GATE-010`。
- `CLI-GATE-011`：**可执行资产清单**：以下资产必须存在并同步：`contracts/cli/commands.schema.json`、`commands.yaml`、`traceability.yaml`、`profile-fixtures/`、`schemas/`、`architecture-exceptions.yaml`、`tests/contract/cli/`、`scripts/cli_*` 与 Makefile `cli-check`；缺失任一资产时 CLI-GATE-001/CLI-GATE-008 失败。`验证：CLI-GATE-001, CLI-GATE-008`。
- `CLI-GATE-012`：**门禁自身验证**：每个门禁必须有负例自测（故意制造秘密泄露/文档漂移/未注册命令/解析差异/错误退出码/包装器业务分支/悬空条款引用时门禁必须失败）；输出机器可读报告（通过/失败/覆盖率/例外）作为 PR 证据；禁止静默跳过或只报告 warning。`验证：CLI-GATE-001, CLI-GATE-002, CLI-GATE-003, CLI-GATE-004, CLI-GATE-005, CLI-GATE-006, CLI-GATE-007, CLI-GATE-008, CLI-GATE-009, CLI-GATE-010, CLI-GATE-011, CLI-GATE-012`。

### 12.2 条款验证映射

每条规范性条款末尾的 `验证：` 是权威映射；`contracts/cli/traceability.yaml` 必须逐条登记，不得按前缀推断。

| 门禁 | 覆盖主题 | 主要条款域 |
|---|---|---|
| `CLI-GATE-001` | 注册表/schema/文档/分支可达性 | GOV、CMD、COMP、ARG |
| `CLI-GATE-002` | 全入口秘密哨兵扫描/脱敏 | SEC、OUT、ARG、RES |
| `CLI-GATE-003` | 分发/语法/help/version/别名矩阵 | CMD、ARG、RUN、OUT |
| `CLI-GATE-004` | Go/Python profile 解析一致性与绑定 | RES、SCOPE、WRAP、SEC |
| `CLI-GATE-005` | 输出/退出码/确认/dry-run/子进程/服务 golden | RUN、OUT、EXIT、CMD |
| `CLI-GATE-006` | 独立入口/包装器/Python CLI 契约 | WRAP、SCOPE、LAY、RUN、EXIT |
| `CLI-GATE-007` | 架构边界/薄入口/静态禁止清单 | LAY、RUN、WRAP、COMP |
| `CLI-GATE-008` | 追溯/版本/文档治理/例外 | GOV、COMP、CMD |
| `CLI-GATE-009` | PR 回归证明与无第二实现 | 全部条款（流程聚合） |
| `CLI-GATE-010` | Makefile/CI 接线与离线矩阵 | 全部条款（构建聚合） |
| `CLI-GATE-011` | 基线机器资产落地 | GOV、GATE |
| `CLI-GATE-012` | 门禁负例自测与报告 | GATE |

---

## 附录 A：命令归属决定（基线 1.0）

| 对象 | 决定 |
|---|---|
| `model` / `provider` | `model connect|list|check|remove` 为唯一 canonical；`model delete` 为别名；禁止分发 `provider` |
| 顶层 `ops/migrate/maintenance/config/daemon/describe/selfcheck` | compatibility 别名 → `admin ...`；无独立 flags/处理器；`deprecated: true, remove_in: "3.0"` |
| `stack` | compatibility 原始 Compose 透传；受统一解析/确认/流/退出约束；`deprecated: true, remove_in: "3.0"`；高层生命周期归 `up/down/logs/ps` |
| `run submit` | compatibility 低层入口，与根 `run` 共用实现；`deprecated: true, remove_in: "3.0"` |
| `mcp update` / `mcp delete` | 别名 → `mcp add` / `mcp remove`；`deprecated: true, remove_in: "3.0"` |
| `cmd/migrate` | deprecated 薄包装（`remove_in: "3.0"`）：`-config`/`--config` → `admin migrate up` |
| `cmd/mw-daemon-check` | deprecated 薄包装（`remove_in: "3.0"`）：完整 legacy flag 映射 → `admin daemon check` |
| `start.sh` / `start.ps1` | 薄包装：定位/构建 + §10 翻译表 + 转发；`reset` → `down --volumes`；确认由 CLI 统一处理 |
| `levier [-config PATH]` | compatibility：等价 `serve --config PATH`；`deprecated: true, remove_in: "3.0"` |
| Python 进程 CLI | 产品发布入口纳入统一 help/version/secret/exit/config 契约；`levier_app.run_cli` 使用共享 profile 解析；用户自定义 `app.py`/`runtime.py` 参数不属于产品 CLI |

## 附录 B：速查卡

- **profile**：格式/字段/优先级唯一来源为 `contracts/sdk/profile.md`；canonical 写入 `runtime_name`，旧 `runtime` 只读兼容；目标变化时清除旧 profile token。
- **退出码**：`0` 成功；`1` 操作/检查失败；`2` 用法/配置；`3` 认证/凭据；`4` 网络/上游；`5` 拒绝/状态/操作超时；`6` 子进程；`8` Run waiting。
- **JSON 三形态**：`ok:true` success；`ok:true,status:"waiting"`（退出 8）；`ok:false,error{...}`（其他非 0 退出）。
- **确认**：破坏性操作非 TTY/JSON 缺 `--yes` 退出 5；TTY 提示写 stderr；`--yes` 不等于 `--force`；`maintenance prune` 默认计划、`--yes` 才执行。
- **秘密**：无弱默认、无 secret flag 默认值、无 help/日志/JSON/错误泄露；`--dry-run` 零副作用（wrapper 也不生成构建产物）。
- **门禁**：`make cli-check` 聚合 CLI-GATE-001 至 CLI-GATE-008；CLI-GATE-009 至 CLI-GATE-012 覆盖回归、接线、资产与负例自测。

## 附录 C：与现有文档的关系

- `docs/reference/CLI_REFERENCE.md`、`docs/reference/OPERATIONS_SURFACE.md`：非规范派生参考，顶部指向本文件，命令表/退出码由注册表生成或校验。
- `docs/specs/CONFIG.md §5`、`docs/specs/SDK_PARADIGM.md §10`、`contracts/sdk/profile.md`：共享 profile 解析唯一来源为 `contracts/sdk/profile.md`，前两者只引用。
- `docs/logs/audits/CLI_CONVERGENCE_AUDIT.md`、`docs/logs/plans/CLI_CONVERGENCE.md`：非规范性证据与迁移计划，不覆盖本文件。
