---
title: Console 总览
status: published
description: 启动 Web 控制台，理解工作台、编排、能力目录与可观测四个模块。
updated: 2026-12-20
---

Web 控制台是控制面的独立监听器。它托管 SPA，代理 `/admin`、`/api`、`/status`、`/metrics` 和 `/meta`，并在服务端注入 admin 凭据。浏览器永远不会拿到 admin token。

## 1. 启动控制台

```sh
LEVIER_ADMIN_TOKEN=... levier console \
  --listen 127.0.0.1:3521 \
  --upstream http://127.0.0.1:3520
```

控制面就绪后打开 `http://127.0.0.1:3521`。

| 本地服务 | 默认端口 |
|---|---|
| 控制面 HTTP / Admin API | `3520` |
| Web 控制台 | `3521` |
| Runtime Gateway（gRPC） | `3522` |
| MCP Runtime（TCP） | `3523` |

> [!NOTE]
> 只有用 Vite 开发 SPA 时才需要加 `--allow-origin http://localhost:5173`。

## 2. 四层导航

| 层级 | 页面 | 用途 |
|---|---|---|
| 工作台 | Overview | 健康、需要关注、Run 管道、容量与最近执行 |
| 编排与执行 | Apps、Runtimes、Pairs、Runners | 把 App 接到 Runtime，并管理宿主 Agent |
| 能力目录 | Models、Tools、MCP | 模型 Provider、工具目录与 MCP Server |
| 可观测 | Runs、Traces、Metrics、Logs、Audit | 从 Run 追到事件、Trace、指标、日志和审计 |

每个页面顶部栏下方都有模块导航条。导航条、侧栏和页面强调色共享同一个模块颜色，切换相关页面时不会丢失上下文。

## 3. 页面地图

| 页面 | 重点 | 详细指南 |
|---|---|---|
| Apps | App 注册表、接入路径、凭据、默认 Runtime 绑定、连接检查与生命周期 | [Apps 页面](console-apps.md) |
| Runtimes | 三种初始化方式、容量、健康、容器状态与克隆操作 | [Runtimes 页面](console-runtimes.md) |
| Runtime Workspace | 文件编辑、不可变 revision、diff、测试、应用与回滚 | [Runtime Workspace](console-workspace.md) |
| Pairs | 默认绑定与候选路由图、权重、Inspector 与测试 Run | [Pairs 路由](console-routing.md) |
| Runs 与观测 | Run 详情、Trace、Metrics、Logs、Audit 与 Runners | [运行与观测](console-observability.md) |

## 4. 全局控件

- **命令面板**：搜索页面标题、描述和路由。
- **导航角标**：显示活跃 Run 和已连接的 Runtime 数。
- **控制面状态**：显示 readiness 与数据库健康。
- **模块 Tab**：页面滚动时保持可见。
- **界面语言**：首次访问跟随浏览器语言（中文或英文）；点击顶栏 `EN` / `中文` 立即切换并记住选择。

```text
Ctrl/Cmd + K   搜索或跳转
Esc            关闭命令面板
```

## 5. 第一次使用

1. 打开 **Apps**，用 CLI 交接或 Runner 初始化任务接入一个 App。
2. 打开 **Runtimes**，选择托管容器、宿主目录导入或宿主本地 Runner Runtime。
3. 打开 **Pairs**，选择一个 App，再点击目标 Runtime 创建候选路由（默认权重 1）；在 Inspector 或路由表中调整权重和启用状态。
4. 从路由 Inspector 提交测试 Run，并在 **Runs** 中跟进。
5. 需要继续排查时，使用 **Traces**、**Metrics**、**Logs** 和 **Audit**。

```sh
levier up
levier status
```

## 6. 安全边界

> [!WARNING]
> 请保持控制台监听器私有。代理可以写 Admin API；`--console-token` 只增加写请求的 actor 信任，不能替代网络隔离。

## 7. 下一步

- [Apps 页面](console-apps.md)
- [Runtimes 页面](console-runtimes.md)
- [Runtime Workspace](console-workspace.md)
- [Pairs 路由](console-routing.md)
- [运行与观测](console-observability.md)
- [安装、连接与启动](levier-install.md)
