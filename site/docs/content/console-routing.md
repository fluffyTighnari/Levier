---
title: 连接与 Runtime
status: published
description: App 接入、Runtime 三种初始化方式与 Pair 连接图。
updated: 2026-12-14
---

执行拓扑由三个面组成：Apps 持有业务状态，Runtimes 执行 `run(ctx)`，Pairs 决定 Run 进入哪个 Runtime。

## 1. 接入 App

**Apps** 页面左侧是注册表，右侧是当前 App。接入有两条路径：

- **CLI 交接**：控制台给出完整的 `levier init` 命令，然后等待 App WebSocket 连接。
- **Runner 初始化**：宿主 Runner 在你选择的任意已存在目录下写入项目元数据。

```sh
levier init --name counter-agent
```

Runner 路径会写 `.levier.json`、`.levier/credentials.json` 和 `.levier/.gitignore`。它不会写 `app.py`、requirements 或虚拟环境；项目目录必须已存在。

> [!TIP]
> API key 只返回一次。保留生成的 credentials 文件；轮换后旧 key 会立即失效。

连接完成后，App 详情管理默认 Runtime 绑定、Probe、key 轮换与生命周期。默认绑定是 fallback，不是候选路由。

## 2. 初始化 Runtime

**Runtimes** 页面把三种初始化方式作为执行位置的三个入口。

### 托管容器

控制面持有 workspace、初始 `runtime.py` 和不可变 revision。容器执行会启动一个挂载 active revision 的托管容器。

### 从宿主目录导入

allowlist 宿主目录会一次性复制成托管 workspace。只导入 UTF-8 文本文件；跳过 `.venv`、`.git`、二进制和符号链接。这是快照，不是持续同步。

### 宿主本地 Runner

Runner 在你选择的任意已存在目录下写 `runtime.py` 和可选的宿主 `.venv`。控制台可以为该路径生成 `runner.yaml` spec；操作者在本机批准 spec 并启动进程后，它会作为 observed Runtime 出现。

## 3. 打开工作区

托管 Runtime 提供 workspace 编辑器，并以内容哈希做乐观锁。可以创建不可变 revision、与当前工作区或父版本对比、运行沙箱测试，再应用或回滚。容器 Runtime 还提供容器启停/重启、日志和终端。

## 4. 绘制 Pair

**Pairs** 页面以连接图为主：

- 深蓝实线是默认绑定。
- 锈色虚线是候选路由。
- 线宽表示路由权重。
- 灰色虚线是已停用路由。

点击 App 再点击 Runtime，或从 App 右侧连接点拖到 Runtime，即可创建路由。点击连线打开 Inspector；下方路由表仍用于批量管理。

## 5. 检查、启动与测试

路由 Inspector 和路由表可以检查连通性、启动 Runtime 容器并等待健康 daemon，或提交测试 Run。测试可以指定当前 Runtime，也可以不传 `runtime_name`，完全按 Pair 路由。

> [!NOTE]
> 启用路由的 Pair 测试可能落到另一个健康 Runtime。Run 被分配后，控制台会显示实际 `runtime_name`。

## 6. 路由优先级

未显式指定 `runtime_name` 的 Run 以 App 默认绑定作为 fallback，以 eligible Pair 作为候选。调度会考虑健康实例、可用容量和路由权重。Run 上显式的 `runtime_name` 会绕过连接图。

## 7. 下一步

- [Console 总览](console.md)
- [运行与观测](console-observability.md)
- [通过 CLI 或 SDK 提交 Run](app-runs.md)
