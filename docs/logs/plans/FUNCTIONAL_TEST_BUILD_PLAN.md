<!-- Levier - functional test build plan (non-normative). -->

# Levier 功能测试建设计划

> 规范依据：`docs/specs/FUNCTIONAL_TEST_PARADIGM.md`。
> 本计划描述实施顺序、产物、验证方式和阶段验收；行为语义仍以 `docs/specs/CLI_PARADIGM.md` 与注册表为准。

## 0. 总原则

- 默认套件离线、可重复、无 Docker/PostgreSQL/外网依赖。
- 所有测试通过真实构建的 `levier`、兼容入口或真实 Python 进程入口执行。
- 命令、flag、别名、role、`supports_json`、`destructive`、`long_running` 与 `entrypoints` 枚举只从 `contracts/cli/commands.yaml` 读取；JSON schema 只从 `contracts/cli/schemas/` 读取。不得在测试里维护手写的命令/破坏性/JSON 命令表。
- 外部依赖只替换边界：loopback HTTP 假控制面、fake Compose、fake Python/脚本。
- 每个阶段完成后必须由子 agent 审查产物并给出通过/不通过结论，修复后再进入下一阶段。
- 测试 runner 使用仓库的 `CLI_PYTHON`（需 `PyYAML` + `jsonschema`），不再声称仅依赖 Python stdlib。

## 1. 阶段与任务

### 阶段 1：验证规范、测试骨架、最小假控制面与报告

**产物**
- `docs/specs/FUNCTIONAL_TEST_PARADIGM.md`
- `docs/logs/plans/FUNCTIONAL_TEST_BUILD_PLAN.md`（在 `.gitignore` 中对本计划显式放行）
- `tests/functional/__init__.py`
- `tests/functional/harness.py`
  - `levier_binary()`：支持 `LEVIER_BIN`；默认只构建一次 `go build -o <temp>/levier ./cmd/levier`。
  - `FunctionalTestCase`：隔离 `HOME`/`APPDATA`/`XDG_CONFIG_HOME`/`LEVIER_HOME`/cwd；清理 `LEVIER_*`/`MCP_*`/`RUNNER_*`/`MIDDLEWARE_*`/`MW_*`/代理/外部 API key，但保留 harness 自用的 `LEVIER_BIN`/`LEVIER_FUNCTIONAL_*`/opt-in 开关。
  - `run_cli`/`run_command`：捕获 stdout/stderr/exit/duration，统一 UTF-8 与 CRLF 归一化；`CliResult` 提供退出码、JSON envelope、schema、stderr/stdout、秘密脱敏断言。
  - 夹具：profile、凭据、token 文件、控制面 YAML、runtime YAML、compose 文件、fake 可执行文件；POSIX 0600/0700 仅 POSIX 断言。
  - 失败诊断：命令、退出码、cwd、stdout/stderr；调用方可传入敏感值掩码替换后再输出。
- `tests/functional/fake_control_plane.py`
  - 最小可复用的 loopback `127.0.0.1:0` HTTP 服务：路由 method/path 或 regex、状态/headers/body/delay/sequence、请求记录与请求头查询、context manager 关闭；用于阶段 2 认证/token 测试，阶段 3 继续扩展。
  - 请求记录包含 `Authorization`，但失败诊断渲染时不得泄露认证值。
- `tests/functional/run.py`
  - `python -m tests.functional.run` 统一入口；输出 `FUNCTIONAL_TEST_REPORT <json>`，字段至少包含 `schema_version`、`suite`、`ok`、`binary`、`tests_run`、`passed`、`failures`、`errors`、`skipped`、`duration_seconds`、`failed_cases`、`skipped_cases`（含 skip 原因）。
  - `LEVIER_FUNCTIONAL_REPORT` 可写 JSON 文件；`LEVIER_FUNCTIONAL_PATTERN` 可过滤文件名。
- `tests/functional/test_harness_smoke.py`
- `tests/functional/README.md`：运行方式、环境变量、隔离约定、opt-in 开关。
- `Makefile`：`functional-test` 使用 `$(CLI_PYTHON) -m tests.functional.run -v`。

**验收**
- 可在干净环境运行 `make functional-test`，最小测试通过。
- 报告包含 counts、duration、case 标识、skip 原因。
- 不依赖真实网络/Docker/PostgreSQL。

### 阶段 2：命令表面、参数解析、Profile、Token 与秘密

**产物**
- `tests/functional/test_cli_matrix.py`
  - 从注册表遍历全部路径的 `--help`（含 group/dual/alias/compatibility/隐藏兼容入口）；每条期望从注册表/实际注册解析，不写死 81 等数字。
  - 对 leaf/dual 及可解析的 alias 路径覆盖未知 flag、非法 bool/枚举/整数/时长/URL、缺少 flag 值、多余位置参数、`--` 规则、bool 分离值、`--flag=value`、`--help` 优先、`--help=false`、互斥组合与 depends_on（若元数据存在）、未注册/`provider`/未知子命令。
  - alias/canonical 映射与弃用规则：命令执行期弃用警告写 stderr；`help <alias/compat>` 的映射说明按 CLI-ARG-009 允许写 stdout；JSON stdout 不被说明污染。
  - 位置参数过多等解析错误不得进入凭据/网络/子进程路径。
- `tests/functional/test_profile_tokens.py`
  - `setup` 写 profile 字段/0600（POSIX）/原子替换/无残留临时文件/`runtime_name` 写入与旧 `runtime` 读取。
  - 凭据/ token-file 缺失/空/格式错误分类；POSIX 权限错误分类，Windows 跳过权限位断言。
  - admin/runtime/daemon/runner/model token 解析优先级与来源：fake 控制面捕获 `Authorization`；runtime/config/runner token 通过子进程捕获环境变量。
  - profile token 绑定与目标变化清理；显式/环境/config 来源覆盖；token-file 与 flag 互斥；缺失凭据退出 3。
  - 模型 key 通过受控请求体验证（不写 profile/输出），显式/env 来源与缺失 3。
- `tests/functional/test_secrets.py`
  - 运行时生成高熵唯一哨兵；避免命中 `tests/checks/check_secrets.py` 的固定规则样式。
  - 注入所有秘密来源与 token/secret 文件；遍历所有命令路径（help、未知 flag、JSON 错误、分组无参、允许的 dry-run）与主要入口。
  - 扫描 stdout/stderr 与非秘密生成物；允许按契约保存秘密的 profile/credentials/`.env`/`.bak`/token 文件只校验位置/权限/归属。
  - 失败报告把哨兵替换为 `<REDACTED>`，不二次泄露；认证头同理。
  - `--verbose`/弃用/错误 envelope/config print+check/DSN 脱敏。

**验收**
- 覆盖注册表全部命令路径；`FT-GATE-001/002` 通过。
- 失败输出可复现且不含秘密值。

### 阶段 3：Fake 控制面扩展、HTTP、输出、确认与过程行为

**产物**
- `tests/functional/fake_control_plane.py` 扩展
  - 按 method/path/regex 路由；状态/headers/body/delay/sequence；支持 chunk/超大响应；记录请求 method/path/headers/body/attempt；context manager 关闭线程/端口。绑定 `127.0.0.1:0`。
- `tests/functional/test_http_errors.py`
  - 400/401/403/404/409/412/422/429/5xx、未知业务 code、非 JSON、超大响应、连接失败、超时、`Retry-After` 超过剩余 timeout。
  - 断言错误 code/退出码/envelope/fix/details 脱敏。
  - 请求头 `Authorization`/`Accept`/`Content-Type`/`X-Request-ID`/`Idempotency-Key`；请求体。
  - GET/HEAD 重试 3 次、幂等变更重试、非幂等变更不重试、不可重试状态 1 次；重试顺序/请求日志断言，不依赖真实抖动 sleep。
- `tests/functional/test_output_exit_codes.py`
  - 从注册表枚举所有 `supports_json` 命令/别名：成功/错误/waiting 形态、stdout 唯一合法 JSON、退出码与 envelope/结果一致、schema 校验（有 schema 时）。
  - `version --json`、`setup --show --json`、`describe --json`、`status --json`、`run` waiting、human 与 JSON 同路径退出码一致；stderr 诊断不污染 JSON stdout。
  - `--json` 成功 `ok:true`、错误 `ok:false`、退出 8 waiting 对象一一对应。
- `tests/functional/test_confirm_dryrun.py`
  - 非 TTY 缺 `--yes` 退出 5；JSON 缺 `--yes` 退出 5 且不阻塞；`--yes` 执行/策略检查；确认拒绝；`--dry-run` 零副作用；`--dry-run --yes` 退出 2。
  - 破坏性矩阵从注册表 `destructive`/`destructive_when` 派生（alias 解析到 target），至少覆盖 `down --volumes`、`app init --rotate/--force`、`app rotate-key`、`init --rotate/--force`、`runtime init --force`、`setup --reset`、`model remove`/`model delete`、`mcp remove`/`mcp delete`、`run cancel`、`admin ops runs cancel`、`runner service uninstall`、`stack down --volumes`、`admin maintenance prune`（含默认计划 carve-out）。
  - POSIX 使用真实 `pty` 执行 TTY 确认与拒绝（Linux 离线门禁必须跑）；Windows 无 ConPTY 实现时明确平台条件 skip 并记录原因，不把管道 stdin 当作 TTY。
- `tests/functional/test_processes.py`
  - fake Compose（Windows 编译 `.exe` 或等价 PATH/PATHEXT 方案）：`up/down/logs/ps` 映射、env、stdout/stderr、退出码、缺失工具 1、Compose 失败 6、`logs --follow` 信号退出 0。
  - fake Python：`dev`、`runtime start`、`run --with-app` 的 argv/env/cwd/stdin/stdio；子进程失败 6、信号、缺解释器 1、入口缺失 2；`--json` stdout 不被子进程污染。
  - `start.sh`（Linux/macOS 必跑）与 `start.ps1`（Windows 必跑）翻译表、`--` 位置参数、`reset`、`--verbose` 脱敏、exit 转发、缺失 `levier` 退出 1、dry-run 不写构建产物；测试副本将 `bin/levier[.exe]` 放入隔离目录，或通过受控 PATH/fake `go` 验证回退分支。

**验收**
- `FT-GATE-003` 通过，测试完全使用本地 loopback/fake 工具；平台 skip 均有明确原因。

### 阶段 4：入口矩阵、真实依赖 opt-in、CI 接线、报告与规范追踪

**产物**
- `tests/functional/test_entrypoints.py`
  - 从 `commands.yaml` 的 `entrypoints` 派生入口矩阵；测试资产缺失/未登记时失败。
  - 构建 `cmd/migrate`、`cmd/mw-daemon-check` 薄包装：`--help` canonical 映射、legacy flags 翻译、输出/退出码转发、`LEVIER_BINARY`/缺失二进制退出 1 与 fix；跨平台必跑。
  - Python 产品 CLI 黑盒进程：echo/react Runtime、`python -m levier_langgraph_runtime`、`python -m levier_mcp_runtime`、`levier_app.run_cli`（通过临时 App 脚本调用）；覆盖 `--help`/`--version`/配置与用法错误 2/缺凭据 3/正常 `--check` 或 `--print-config` 及秘密脱敏。测试在 Linux/Python CI job 中必跑，其他平台按可用 Python 运行，不得整平台静默跳过。
  - wrapper 与入口 secrets 脱敏、无第二实现。
- `tests/functional/test_real_integration.py`
  - `LEVIER_TEST_POSTGRES=1` 门控的真实 DB/迁移/maintenance 测试；未启用时 `skipTest` 带原因；测试不得悄悄使用宿主机真实库。
  - `LEVIER_DOCKER_E2E=1` 等真实 E2E 的 opt-in 入口/说明；不在默认 `functional-test` 中执行。
- `tests/functional/test_traceability.py`
  - 校验测试驱动源为 `commands.yaml` 与 `contracts/cli/schemas`，生成命令/入口覆盖报告（命令路径、别名、schema、条款 ID/gate 引用）；缺命令/缺 schema/缺入口时失败。
  - 报告可写 `LEVIER_FUNCTIONAL_REPORT`；机器可读字段含 `case_id`/覆盖摘要。
- `Makefile`/`.github/workflows/ci.yml`
  - `functional-test` 作为独立 target，不改 `make test` 语义；Linux `go`/CI job 在 build 后运行 `make functional-test`；`cli-wrappers` 矩阵安装 PyYAML/jsonschema 并运行 wrapper/兼容入口相关功能与契约测试；Windows/macOS 必跑各自 wrapper 矩阵，不静默跳过。
  - 真实依赖 job 独立/opt-in；CI 不把 `functional-test` 塞进 `make test`。
- 更新 `tests/README.md`、`.gitignore` 放行本计划、必要参考文档。
- 子 agent 最终审查：规范符合度、隔离、稳定性、覆盖缺口、是否引入第二套实现。

**验收**
- `FT-GATE-004/005` 通过；`make functional-test`、`make cli-check`、`make test`（含 Python suites）一致通过。

## 2. 文件布局

```text
tests/functional/
  README.md
  __init__.py
  run.py
  harness.py
  fake_control_plane.py
  fake_tools.py
  test_harness_smoke.py
  test_cli_matrix.py
  test_profile_tokens.py
  test_secrets.py
  test_http_errors.py
  test_output_exit_codes.py
  test_confirm_dryrun.py
  test_processes.py
  test_entrypoints.py
  test_real_integration.py
  test_traceability.py
```

## 3. 运行矩阵

| 套件 | 默认运行 | 依赖 | 入口 |
|---|---|---|---|
| 离线功能测试 | 是 | `CLI_PYTHON`（PyYAML + jsonschema）+ Go 构建的 `levier`/兼容入口 + Python 产品包 | `make functional-test` |
| CLI 静态/契约门禁 | 是 | `CLI_PYTHON`（PyYAML + jsonschema） | `make cli-check` |
| 真实 PostgreSQL | 否（opt-in） | PostgreSQL + `LEVIER_TEST_POSTGRES=1` | 对应 target / unittest 过滤 |
| 真实 Docker/E2E | 否（opt-in/nightly） | Docker/真实栈/模型 key | 现有 e2e targets |

## 4. 风险与控制

- **测试脆弱**：优先断言结构/schema/关键字段与退出码，golden 限制动态字段并归一化。
- **环境泄漏**：`harness.py` 清理外部 `LEVIER_*`/`MCP_*`/`RUNNER_*`/`MIDDLEWARE_*`/`MW_*` 与外部 key，但保留 harness 自用 `LEVIER_BIN`/`LEVIER_FUNCTIONAL_*` 与 opt-in 开关；显式隔离 `HOME`/`APPDATA`/`XDG_CONFIG_HOME`。
- **假服务漂移**：fake 控制面只路由被测命令需要的 API，响应 envelope 从契约/schema 构造，不复制业务规则。
- **Windows/PATH**：fake 工具用 `.exe`（Go 编译）或受控 `.cmd`/PATH 方案；权限/信号/PTY 按平台条件执行并给出 skip 原因；清理子进程树与临时目录句柄。
- **真实依赖不可用**：opt-in 开关 + skip 原因 + 汇总输出；默认离线套件不受 `LEVIER_TEST_POSTGRES` 等宿主环境影响。
- **秘密诊断**：失败报告渲染前替换哨兵、敏感 env、认证头为占位符。
- **规范追踪**：覆盖报告从注册表/schema 生成，手写测试列表只能作为补充断言，不能成为唯一覆盖依据。

## 5. 阶段检查清单

- [x] 阶段 1：规范/骨架/报告/最小假控制面可运行
- [x] 阶段 1 子 agent 审查并修复问题（审查结论已合入规范与计划）
- [x] 阶段 2：命令矩阵/profile/token/secret 套件
- [x] 阶段 2 子 agent 审查并修复问题（终审 PASS）
- [x] 阶段 3：fake 控制面/HTTP/输出/确认/过程套件
- [x] 阶段 3 子 agent 审查并修复问题（终审 PASS）
- [x] 阶段 4：入口矩阵/opt-in 真实依赖/追踪/CI/文档
- [x] 阶段 4 子 agent 审查并修复问题（终审 PASS）
- [x] 全量门禁：`make functional-test`、`make cli-check`、`make test`（含 Python suites）
