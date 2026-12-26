<!-- Levier — repository map. -->

# 仓库地图

> 只做导航，不重复设计。文档目录结构见 [`README.md`](README.md)。

## 1. 顶层结构

```text
cmd/ + internal/      Go 控制面、CLI、Console 代理、Runner
contracts/            App HTTP/WS 契约、SDK 语言无关基准（contracts/sdk/）、CLI 命令注册表与基准（contracts/cli/）
proto/ + gen/         RuntimeChannel gRPC 契约与生成物
sdk/                  Python App SDK（sdk/python、sdk/levier）与 TypeScript App/Runtime SDK（sdk/typescript）
execution/            执行侧：runtime_sdk、agent_core、react_runtime、echo_runtime、
                      langgraph_runtime、mcp_runtime
public/               对外可依赖的 schema 与示例
examples/             参考 App / Runtime / 客户端
deploy/               Dockerfile、Compose 与部署说明
scripts/              安装、发布、备份恢复与生成/校验脚本
tests/                契约、E2E、App 自检、结构/密钥护栏
docs/                 文档（见 README.md 目录说明）
```

## 2. 关键目录

| 目录 | 是什么 | 入口 | 测试 |
|---|---|---|---|
| `cmd/levier` | CLI 与进程入口（serve/console/runner/up/run/...）；迁移后为薄入口，业务/内核进入 `internal/cli/` | `internal/cli.Run` | `go test ./cmd/...`、`make cli-check` |
| `contracts/sdk` | 共享 profile/凭据/解析/一致性契约（`profile.md`、`profile_resolution.py`） | `contracts/sdk/README.md` | `tests/contract` |
| `contracts/cli` | CLI 命令注册表、schema、traceability、profile fixtures、架构例外（迁移首批资产） | `contracts/cli/commands.yaml`、`commands.schema.json` | `tests/contract/cli`、`make cli-check` |
| `internal/` | 控制面实现 | 由 `cmd/levier` 装配 | `go test ./...` |
| `contracts/` | App HTTP/WS 契约 + SDK 基准 | `contracts/sdk/README.md`、`contracts/app-ws.schema.json`、`docs/api/openapi.yaml` | `tests/contract/test_contract.py` |
| `public/` | 对外 schema/示例 | `public/app-adapter/v1/`、`public/service-*/v1/` | 结构检查 |
| `proto/` | RuntimeChannel gRPC 契约 | `proto/middleware/runtime/v1/runtime.proto` | `buf lint`、契约 golden |
| `gen/` | proto 生成的 Go 代码 | `gen/middleware/runtime/v1` | 不手改，`make proto` |
| `sdk/python/`、`sdk/levier/` | Python App SDK（低层适配器 + 门面） | `levier_app`、`levier` | `make sdk-test` |
| `sdk/typescript/` | TypeScript App SDK 与 Runtime SDK（App/Runtime G0+、L3/L4、human/tools/react/cli 子路径 + conformance） | `sdk/typescript/README.md`、`levier-app`、`levier-runtime` | `make ts-sdk-test`、`make ts-sdk-conformance` |
| `execution/runtime_sdk/` | Runtime SDK（核心 + 可选 helper） | `levier_runtime` | `make runtime-sdk-test` |
| `execution/agent_core/` | 语言无关 Agent Core 循环契约实现 | `levier_agent_core` | `make agent-core-test` |
| `execution/react_runtime/` | 内置 ReAct Runtime | `levier_react_runtime` | `make react-runtime-test` |
| `execution/echo_runtime/` | 最小一致性夹具 Runtime | `levier_echo_runtime` | 冒烟/一致性 |
| `execution/langgraph_runtime/` | LangGraph helper（非 daemon） | `levier_langgraph_runtime` | `make langgraph-runtime-test` |
| `execution/mcp_runtime/` | 共享 MCP 进程 | `levier_mcp_runtime` | `make mcp-runtime-test` |
| `examples/` | 参考实现 | `counter_agent`、`crewai_agent`、`node_counter_agent` | `make counter-agent-test`、`make crewai-agent-test` |
| `deploy/` | Docker/Compose/启动脚本 | `deploy/README.md`、`start.sh`、`start.ps1` | `docker compose config`、smoke |
| `scripts/` | 工具脚本 | `sync_sdk_profile.py`、`generate_runtime_sdk_reference.py`、发布/备份脚本 | 对应检查 |
| `tests/` | 跨单元测试/检查 | `tests/contract`、`tests/e2e`、`tests/app`、`tests/checks` | `make test`、`make lint` |
| `docs/` | 文档 | `docs/README.md`、`docs/MAP.md` | 链接/结构检查 |
| `data/`、`temp/` | 本地运行输出/草稿（gitignored） | — | — |

## 3. 我想改 X，去哪里

| 需求 | 位置 |
|---|---|
| HTTP 路由/请求校验 | `internal/app/httpapi/` + `docs/api/openapi.yaml` |
| Run 状态机/调度/租约/多副本角色 | `internal/controlplane/control/`、`internal/controlplane/controlservice/` |
| 工具路由/幂等/调用记录 | `internal/runtime/gateway/` |
| 持久化/查询/迁移 | `internal/state/runstore/`、`internal/platform/db/migrations/` |
| 事件/错误码/协议常量 | `internal/contract/`、`internal/platform/errs/` |
| App/Runtime 接入 | `sdk/python/`、`sdk/levier/`、`sdk/typescript/`、`execution/runtime_sdk/` + `docs/specs/` |
| SDK 规范/多语言基准 | `docs/specs/SDK_PARADIGM.md` + `contracts/sdk/` |
| App 接入协议 | `docs/specs/APP_ADAPTER_CONTRACT.md`、`docs/guides/APP_ONBOARDING.md` |
| Runtime 协议 | `docs/specs/DAEMON_CONTRACT.md`、`docs/specs/CONTRACT.md` |
| 配置/凭据/secret | `docs/specs/CONFIG.md`、`docs/specs/SDK_PARADIGM.md` §10、`levier.example.yaml`、`runner.example.yaml` |
| Runner 行为/边界 | `internal/runner/`、`docs/specs/RUNNER_BEHAVIOR_MATRIX.md` |
| Console / 工作区 / Runtime 管理 | `console/`、`internal/ops/workspace/`、`internal/controlplane/` |
| Sandbox/常驻容器 Runtime | `internal/runtime/sandbox/`、`internal/contract/roles/`、`levier.example.yaml` |
| MCP 连接/会话 | `execution/mcp_runtime/` + `docs/specs/MCP.md` |
| Agent Core 契约/循环 | `execution/agent_core/` + `docs/specs/AGENT_CORE_CONTRACT.md` |
| CLI 规范/命令表面/解析/输出/退出码/包装器 | `docs/specs/CLI_PARADIGM.md` + `contracts/cli/`；共享 profile 解析以 `contracts/sdk/profile.md` 为准 |
| CLI 使用参考（派生） | `docs/reference/CLI_REFERENCE.md`（不作为规范来源） |
| CLI 实现 | 迁移后 `internal/cli/`（共享内核）+ `cmd/levier`（薄入口）；迁移前见 `cmd/levier/` |
| 运维/发布/安装 | `docs/guides/LIFECYCLE.md`、`docs/guides/RUNTIME_OPS.md`、`docs/development/RELEASE.md`、`docs/guides/INSTALL.md` |
| 历史/计划/修复记录 | `docs/logs/`（非规范） |

## 4. 依赖方向

```text
app/httpapi            -> state/register / state/runstore / runtime/connection / state/workflow
controlplane/control   -> state/register / state/runstore / state/workflow / runtime/connection / contract/protocol
runtime/gateway        -> state/register / runtime/connection
state/register         -> state/runstore
state/runstore         -> platform
contract / platform    -> 无更高层依赖

agent_core → 不依赖 runtime_sdk / mcp_runtime / protobuf
react_runtime → runtime_sdk / agent_core / mcp client
langgraph_runtime → runtime_sdk（helper，不是 daemon）
mcp_runtime → 不直连控制面
sdk/python / sdk/levier → 仅标准库 HTTP/WS，不依赖 internal / runtime_sdk（levier 门面按需懒加载 runtime）
sdk/typescript/app → 零运行时依赖，不依赖 levier-runtime / internal；sdk/typescript/runtime → 核心惰性加载 gRPC/YAML/LLM/MCP/testing/human/tools/react/cli，不依赖 levier-app
execution/runtime_sdk → 核心不依赖 L3 helper（llm/react/tools/mcp）
```

护栏：`make deps-check`、`make structure-check`。

## 5. 文档维护规则

```text
规范/契约变更 → 先改 docs/specs/ 与对应 contracts/proto/docs/api，再改实现与测试
用户流程变化 → docs/guides/ 或 docs/reference/
过程/计划/修复 → docs/logs/（不得放入 specs/）
架构决策       → docs/adr/（新增 ADR，不覆盖历史）
http 契约       → docs/api/openapi.yaml（路径保持稳定，被 console 与 Go 测试引用）
CLI 规范/实现   → 先改 docs/specs/CLI_PARADIGM.md 与 contracts/cli/ schema，再改实现/派生文档/测试；
                  任何命令/flag/输出/退出码/确认/包装变更不得只改代码或 reference 文档
```

依赖与结构自动检查见 `tests/checks/` 与 Makefile。

CLI 规范/审计/计划：[`docs/specs/CLI_PARADIGM.md`](specs/CLI_PARADIGM.md)、
[`docs/logs/audits/CLI_CONVERGENCE_AUDIT.md`](logs/audits/CLI_CONVERGENCE_AUDIT.md)、
[`docs/logs/plans/CLI_CONVERGENCE.md`](logs/plans/CLI_CONVERGENCE.md)。
