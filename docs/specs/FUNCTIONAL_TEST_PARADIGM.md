<!-- Levier — 功能验证规范（baseline v1.0, normative） -->

# Levier 功能验证规范（Baseline v1.0）

本规范定义 Levier CLI 与相关进程入口的**黑盒功能验证**要求。单元测试和契约校验仍然保留，但不能替代本规范要求的功能测试。

## 1. 目标与范围

| 项目 | 约定 |
|---|---|
| 目标 | 用真实二进制/入口、隔离环境和可控依赖验证用户可见行为：参数、输出、退出码、状态变化、秘密边界、确认、dry-run、信号与子进程 |
| 主对象 | `bin/levier`、`cmd/migrate`、`cmd/mw-daemon-check`、`start.sh`/`start.ps1`、Python Runtime/App CLI |
| 规范关系 | 行为语义以 `docs/specs/CLI_PARADIGM.md`、`contracts/sdk/profile.md`、`docs/specs/CONFIG.md` 为准；本规范只约束验证方式与覆盖率 |
| 默认执行 | 离线、无 Docker/PostgreSQL/外网、可并行、结果可重复 |
| 可选执行 | 真实 PostgreSQL、Docker、真实 Runtime/Agent E2E 作为显式 opt-in 套件，不作为默认唯一验收 |
| 唯一枚举 | 命令、flag、别名、兼容入口、JSON schema 必须从 `contracts/cli/commands.yaml` 与 `contracts/cli/schemas/` 读取，禁止在测试中复制未校验的命令表 |

- `FT-OBJ-001`：功能测试必须启动真实构建产物或真实入口进程，通过 argv、环境变量、工作目录、stdin 与文件系统观察结果；不得直接调用 Go/Python 内部业务函数代替黑盒入口。`验证：FT-GATE-001`。
- `FT-OBJ-002`：默认功能测试必须离线、确定性、可重复运行，不依赖真实 Docker、PostgreSQL、外网、真实模型 key 或人工交互。`验证：FT-GATE-002`。
- `FT-OBJ-003`：功能测试失败信息必须包含可复现命令、关键隔离环境（路径可归一化）、stdout、stderr、退出码；诊断输出前必须把秘密 flag 值、敏感环境变量、测试哨兵与请求认证头替换为固定占位符，不得因失败报告二次泄露秘密。`验证：FT-GATE-001`。
- `FT-OBJ-004`：测试辅助代码不得成为第二套业务实现；fake 只模拟外部边界（HTTP、Compose、Python、DB/文件系统故障），不得绕过被测 CLI 的解析、确认、输出或退出码路径。`验证：FT-GATE-001`。

## 2. 隔离与夹具

- `FT-ISO-001`：每个用例必须使用独立临时目录作为工作目录与用户数据目录；必须设置隔离 `LEVIER_HOME`，清理会影响解析的环境变量（`LEVIER_SERVER`、`LEVIER_ADMIN_TOKEN`、`LEVIER_CREDENTIALS`、`LEVIER_APP_CREDENTIALS`、`LEVIER_CONFIG`、`LEVIER_RUNTIME_TOKEN`、`LEVIER_RUNNER_TOKEN` 等）。`验证：FT-GATE-001`。
- `FT-ISO-002`：测试夹具必须统一提供 `ready` profile、凭据文件、token 文件、控制面配置、runtime 文件与 fake 工具，且正确设置 POSIX 0600/0700 权限。`验证：FT-GATE-001`。
- `FT-ISO-003`：构建产物只构建一次并缓存到测试临时目录或 `bin/`；功能测试必须能通过 `LEVIER_BIN` 指定被测二进制。`验证：FT-GATE-001`。
- `FT-ISO-004`：本地假控制面必须绑定随机 loopback 端口并支持按用例设置路由、状态码、响应头、响应体、延迟、超大响应与请求记录；测试结束后关闭。`验证：FT-GATE-002`。
- `FT-ISO-005`：子进程与信号测试必须使用真实 OS 子进程；fake Python/Compose 可执行文件必须验证收到的 argv、env、stdin/stdout/stderr 和退出行为。`验证：FT-GATE-003`。

## 3. 功能覆盖矩阵

### 3.1 命令表面与解析

- `FT-CLI-001`：必须遍历注册表全部命令路径（含 group/dual/alias/compatibility），验证 `--help` 退出 0、stdout 含 `usage: levier <canonical>`、stderr 为空（允许 alias/compat 的已知说明）。`验证：FT-GATE-001`。
- `FT-CLI-002`：必须遍历全部叶子/dual/alias 路径，验证未知 flag、缺少 flag 值、非法 bool/枚举/整数/时长/URL、多余位置参数、互斥 flag 组合和缺失依赖 flag 均退出 2；声明 supports_json 的命令在 JSON 预检/解析错误时 stdout 必须是唯一合法错误 envelope。`验证：FT-GATE-001`。
- `FT-CLI-003`：必须验证 `--` 后参数作为位置参数、`--help`/`-h` 在 `--` 前优先且 `--help=false` 不是 help、bool 不接受分离值、`--flag=value` 形式可解析。`验证：FT-GATE-001`。
- `FT-CLI-004`：别名/兼容命令必须与 canonical 具有相同语义输出/退出码或显式声明的 legacy 映射；命令执行期的弃用警告只能出现在 stderr，不能污染 JSON stdout；`help <alias/compat>` 的映射说明按 `CLI-ARG-009` 允许输出到 stdout。`验证：FT-GATE-001`。
- `FT-CLI-005`：未注册命令、已移除/禁止命令（如 `provider`）、未知分组子命令必须退出 2，usage 或错误写到 stderr。`验证：FT-GATE-001`。

### 3.2 Profile、凭据与秘密

- `FT-STATE-001`：必须验证 setup/profile 的 canonical 字段、优先级、原子写、无残留临时文件、`runtime_name` 写入和旧字段读取兼容；POSIX 平台必须断言 0600/0700 权限，Windows 只断言私有目录/文件位置而不做 POSIX mode 断言。`验证：FT-GATE-002`。
- `FT-STATE-002`：必须验证 token 解析顺序与绑定：显式 flag/token-file、环境变量、profile token 绑定、runtime/daemon/runner/model token 来源、目标变化清理旧 profile token。`验证：FT-GATE-002`。
- `FT-STATE-003`：必须覆盖 token-file 缺失/空退出 2、凭据文件格式错误退出 3、token-file/凭据权限错误退出 2/3（仅 POSIX 断言）、服务端 401/403 退出 3、网络/5xx 退出 4。`验证：FT-GATE-002`。
- `FT-SEC-001`：必须使用运行时生成的唯一秘密哨兵注入所有秘密来源与 token/secret 文件，运行所有入口的 help、无参、错误、dry-run、verbose、JSON、认证失败和配置失败路径，扫描 stdout/stderr 与非秘密生成物；出现哨兵或完整秘密即失败。允许按契约保存秘密的文件（profile、credentials、`.env`、`.bak`、显式 token-file）只校验路径、权限与归属，不把其中保存的合法秘密当作泄露；失败报告必须对哨兵与认证头脱敏。`验证：FT-GATE-002`。
- `FT-SEC-002`：必须验证 `--verbose`、弃用警告、错误 envelope、doctor/config print/check、status/describe 等输出不泄露完整 token/key/DSN 密码。`验证：FT-GATE-002`。

### 3.3 HTTP、错误与输出

- `FT-API-001`：必须用 loopback 假控制面覆盖 HTTP 400/401/403/404/409/412/422/429/5xx、非 JSON 响应、超大响应、连接失败、超时与 `Retry-After`，断言错误 code、退出码、JSON envelope 与 fix/details 脱敏。`验证：FT-GATE-003`。
- `FT-API-002`：必须验证 HTTP 请求的认证头、`Accept`/`Content-Type`、`X-Request-ID`、`Idempotency-Key`、请求体、重试次数与只读/幂等重试边界。`验证：FT-GATE-003`。
- `FT-OUT-001`：对声明 `supports_json: true` 的成功/失败/等待路径，必须校验 stdout 只有一个合法 JSON 文档、`ok` 与 schema 匹配，且退出码与 envelope/结果一致。`验证：FT-GATE-003`。
- `FT-OUT-002`：人类输出与 JSON 输出必须测试同一关键业务路径，错误/确认/警告写 stderr，stdout 不混入诊断。`验证：FT-GATE-003`。

### 3.4 确认、dry-run、生命周期与子进程

- `FT-PROC-001`：必须覆盖破坏性命令的非 TTY 缺 `--yes` 退出 5、JSON 模式缺 `--yes` 退出 5、`--yes` 确认、TTY 确认/拒绝、`--dry-run` 零副作用与 `--dry-run + --yes` 退出 2。TTY 路径必须使用真实伪终端（POSIX `pty`；Windows 可用 ConPTY 或明确平台条件 skip 并记录原因），Linux 离线门禁必须真正执行 pty 确认与拒绝用例。`验证：FT-GATE-003`。
- `FT-PROC-002`：必须用 fake `docker compose` 验证 `up/down/logs/ps` 的命令映射、环境变量、stdout/stderr 转发、Compose 失败退出 6、缺失 Docker 退出 1、`logs --follow` 信号优雅退出 0。`验证：FT-GATE-003`。
- `FT-PROC-003`：必须用 fake Python 验证 `dev`、`runtime start`、`run --with-app` 的工作目录、入口文件、环境变量注入、stdin/stdout/stderr、子进程非零退出/信号映射 6、缺失解释器退出 1、入口缺失退出 2。`验证：FT-GATE-003`。
- `FT-PROC-004`：必须覆盖 `start.sh`/`start.ps1` 的翻译表、`--` 位置参数、`reset`、`--verbose` 脱敏、退出码转发、缺失 `levier` 退出 1 和 dry-run 不写构建产物。`验证：FT-GATE-004`。
- `FT-PROC-005`：必须覆盖 `logs --follow`/`dev`/`runtime start` 等长驻入口收到兼容信号后的退出语义，以及 `--json` 传入长驻入口退出 2。`验证：FT-GATE-003`。

### 3.5 真实依赖 opt-in

- `FT-E2E-001`：真实 PostgreSQL 测试只能通过显式环境开关启用（如 `LEVIER_TEST_POSTGRES=1`），未启用时确定性跳过并报告 skip 原因。`验证：FT-GATE-005`。
- `FT-E2E-002`：真实 Docker/Compose/Runtime/模型相关 E2E 只能作为显式 opt-in 或 nightly/release 套件；默认 `make test`、`make functional-test` 不得依赖它们。`验证：FT-GATE-005`。

## 4. 执行与报告

- `FT-CI-001`：必须提供离线统一入口 `make functional-test`，运行全部默认功能测试；CI 的 Linux job 必须运行该入口，Windows/macOS 至少运行 wrapper 与兼容入口矩阵。`验证：FT-GATE-004`。
- `FT-CI-002`：功能测试必须输出机器可读汇总（至少总数、通过、失败、跳过、耗时）并在失败时给出具体 case 名称与可复现信息。`验证：FT-GATE-005`。
- `FT-CI-003`：功能测试必须与注册表和 CLI 条款建立可追踪映射；至少为每个注册命令路径和核心 CLI 条款域提供可识别的测试标识/报告。`验证：FT-GATE-005`。
- `FT-CI-004`：功能测试不得通过静默 skip 掩盖默认环境下的缺口；只有明确声明为真实依赖/平台条件的用例允许 skip，并在汇总中列出原因。`验证：FT-GATE-005`。

## 5. 验证门禁与验收

- `FT-GATE-001`：**命令表面与解析门禁**：全注册表 help/参数矩阵、未注册/禁止命令、别名/兼容入口、位置参数/双横线/help 优先、退出码 2 与 JSON 预检 envelope 全部通过。对应 `FT-OBJ-001/003/004`、`FT-ISO-001/002/003`、`FT-CLI-001..005`。
- `FT-GATE-002`：**状态与秘密门禁**：隔离 profile/凭据/token 流程、目标绑定、token 优先级与错误分类、全入口秘密哨兵扫描、脱敏断言全部通过。对应 `FT-OBJ-002`、`FT-ISO-004`、`FT-STATE-001..003`、`FT-SEC-001/002`。
- `FT-GATE-003`：**API/输出/过程门禁**：loopback HTTP 故障与重试、JSON schema/envelope/退出码、确认/dry-run、fake Compose/Python、信号与子进程退出码全部通过。对应 `FT-ISO-005`、`FT-API-001/002`、`FT-OUT-001/002`、`FT-PROC-001..003/005`。
- `FT-GATE-004`：**入口与接线门禁**：wrapper 与兼容入口、`make functional-test`、CI 接线与跨平台矩阵通过。对应 `FT-PROC-004`、`FT-CI-001`。
- `FT-GATE-005`：**真实依赖与报告门禁**：opt-in 真实依赖测试按开关执行/跳过，机器可读报告、条款/命令追踪及 skip 原因输出完整。对应 `FT-E2E-001/002`、`FT-CI-002/003/004`。

| 阶段 | 必须满足的门禁 |
|---|---|
| 阶段 1：规范与骨架 | `FT-GATE-001` 基础子集、`FT-CI-002` 报告骨架 |
| 阶段 2：命令面与秘密 | `FT-GATE-001/002` |
| 阶段 3：API/输出/过程 | `FT-GATE-003` |
| 阶段 4：入口/真实依赖/CI | `FT-GATE-004/005` |

## 6. 非目标

- 不把真实 Docker、PostgreSQL、模型调用作为默认功能测试的前置条件。
- 不要求功能测试复制控制面内部调度、数据库实现或浏览器 Console E2E；这些由各自测试层覆盖。
- 不要求测试通过分析源码代替黑盒行为断言；架构/静态门禁继续由 `make cli-check`、`make lint` 负责。
