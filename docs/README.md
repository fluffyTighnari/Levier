<!-- Levier — documentation index. -->

# 文档入口

先看：

```text
QUICKSTART.md   五分钟接入（黄金路径）
SCOPE.md        产品边界与责任
MAP.md          仓库地图
```

## 设计与边界

| 文档 | 内容 |
|---|---|
| `SCOPE.md` | 产品范围、四个边界、责任矩阵、非目标 |
| `NAMING.md` | Levier 命名、标识符地图、改名记录 |
| `ARCHITECTURE.md` | 一页架构与依赖方向 |
| `DESIGN.md` | 控制面核心设计 |
| `CONTRACT.md` | 事件、错误码、契约索引 |
| `CONFIG.md` | 配置盘点、环境变量矩阵与外部化契约 |
| `CODE_STYLE.md` | 代码组织与评审约定 |

## 计划与执行

| 文档 | 内容 |
|---|---|
| `INDUSTRIAL_ROADMAP.md` | **权威版本路线**：I1–I5、R1 后置工作流、决策和退出条件 |
| `I1_CHECKLIST.md` | 单机稳定版执行清单 |
| `I2_CHECKLIST.md` | Runtime 扩展版执行清单 |
| `I3_CHECKLIST.md` | 多副本控制面执行清单；R1 执行项见第 11 节 |
| `INDUSTRIAL_ACCEPTANCE.md` | 早期版本 → 当前 main 的工业化与功能验收清单（历史记录） |

## 接入与运行

| 文档 | 内容 |
|---|---|
| `USER_GUIDE.md` | **按真实使用顺序编排：启动 → 配置 → App → Runtime → 排错 → 运维** |
| `QUICKSTART.md` | 五分钟黄金路径卡片 |
| `OPERATIONS_SURFACE.md` | 当前 CLI、SDK、HTTP/WS、环境变量逐项查询清单 |
| `ONBOARDING.md` | 从启动 Levier 到第一个 Run 的详细引导 |
| `APP_ONBOARDING.md` | App 接入流程与底层协议 |
| `RUNTIME_ONBOARDING.md` | Runtime 作者最小接入：runtime_name + run(ctx) + 可选能力 |
| `APP_ADAPTER_CONTRACT.md` | Python App adapter C0/C1 契约（handler、工具、重连、结果） |
| `DAEMON_CONTRACT.md` | React Runtime / Daemon 协议 |
| `AGENT_CORE_CONTRACT.md` | Agent Core v1 契约 |
| `MCP.md` | MCP 接入与运行 |
| `CLI_REFERENCE.md` | 当前 CLI 命令、参数、环境变量、JSON、退出码 |
| `INSTALL.md` | CLI 安装、升级、卸载、checksum、镜像/离线 |
| `SINGLE_NODE.md` | 单节点部署、验收与限制 |
| `LIFECYCLE.md` | 备份、恢复、Docker volume 与 secret 轮换 |
| `RUNTIME_OPS.md` | 运维运行列表、Run 取消、daemon 和任务视图 |
| `MIGRATION-1D.md` | Compose / 数据库 / 指标改名迁移（历史记录） |

## 发布与契约

| 文档 | 内容 |
|---|---|
| `RELEASE.md` | release 构建、checksums、tag 与发布流程 |
| `RELEASE_NOTES_v0.2.0.md` | 历史发布说明（v0.2.0）、升级步骤与已知限制 |
| `SERVER_TESTING.md` | 裸 Linux 服务器从零验收：环境、命令、结果与注意事项 |
| `adr/` | 历史架构决策记录 |
| `api/openapi.yaml` | HTTP API 契约 |

## 阅读顺序

```text
SCOPE → MAP → 你的任务对应文档
看版本路线    → INDUSTRIAL_ROADMAP.md + 对应阶段 CHECKLIST
第一次接入    → QUICKSTART.md
接 Python App → examples/counter_agent + sdk/python/README.md + APP_ADAPTER_CONTRACT.md
底层 App 协议 → APP_ONBOARDING.md
用 CLI        → CLI_REFERENCE.md
安装 CLI      → INSTALL.md
发布          → RELEASE.md
改控制面      → DESIGN.md + ARCHITECTURE.md
改配置        → CONFIG.md
改 React Runtime    → AGENT_CORE_CONTRACT.md + execution/react_runtime/README.md
改 MCP        → MCP.md
部署          → deploy/README.md
运行操作      → RUNTIME_OPS.md
备份 / 轮换   → LIFECYCLE.md
迁移          → MIGRATION-1D.md
```

- [`PLAN_EXECUTE.md`](PLAN_EXECUTE.md) - Counter App plan/execute walkthrough.
