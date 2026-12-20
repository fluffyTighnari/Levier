---
title: Pairs 路由
status: published
description: 在连接图中绘制 App 到 Runtime 的默认绑定与候选路由，并检查连通性或提交测试 Run。
updated: 2026-12-20
---

**Pairs** 页面用连接图表达 App 与 Runtime 的调度关系：Apps 持有业务工具和状态，Runtimes 执行 `run(ctx)`，Pairs 决定未显式指定 `runtime_name` 的 Run 如何选择目标。

## 1. 图例

- **深蓝实线**：所选 App 的默认绑定（fallback）。
- **锈色虚线**：候选路由，标签显示权重和状态。
- **线宽**：表示路由权重，权重越高越优先。
- **灰色虚线**：已停用的路由。

App 与 Runtime 的接入和初始化分别见 [Apps 页面](console-apps.md) 与 [Runtimes 页面](console-runtimes.md)。

## 2. 创建与编辑路由

先选中 App，再点击右侧目标 Runtime，或从 App 右侧连接点拖到目标 Runtime，即可创建权重为 1 的候选路由；点击已有连线会选中它并打开 Inspector，不会直接修改。权重、启用/停用和删除在 Inspector 或下方路由表中编辑。

## 3. Inspector 与测试 Run

点击连线打开 Inspector，可以：

- 执行连通性检查，不创建 Run；
- 启动目标 Runtime 容器并等待健康 daemon；
- 提交测试 Run。

测试可以指定当前 Runtime，也可以不传 `runtime_name`，完全按 Pair 路由选择目标。

> [!NOTE]
> 启用路由的 Pair 测试可能落到另一个健康 Runtime。Run 被分配后，控制台会显示实际 `runtime_name`。

## 4. 路由优先级

未显式指定 `runtime_name` 的 Run 以 App 默认绑定作为 fallback，以 eligible Pair 作为候选路由。调度会综合考虑健康实例、可用容量和路由权重；Run 上显式指定的 `runtime_name` 会绕过连接图。

## 5. 下一步

- [Console 总览](console.md)
- [Apps 页面](console-apps.md)
- [Runtimes 页面](console-runtimes.md)
- [通过 CLI 或 SDK 提交 Run](app-runs.md)
