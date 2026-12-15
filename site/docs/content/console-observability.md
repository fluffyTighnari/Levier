---
title: 运行与观测
status: published
description: Runs、Traces、Metrics、Logs、Audit 与宿主 Runner。
updated: 2026-12-14
---

可观测模块把一次执行从控制面快照一路追到单条事件和工具调用。

## 1. Overview

**Overview** 是运维驾驶舱：

- 控制面 readiness、数据库健康与 uptime。
- Active runs、队列深度、可用容量、在线 App 和死信。
- 死信 workflow、队列等待时间和不健康实例的“需要关注”条。
- 按状态拆分的 Run pipeline、Runtime 容量和最近执行。

每个面板都链接到更深的页面，而不是重复同一份信息。

## 2. Runs 与 Run 详情

**Runs** 按状态和 App 过滤，并用 cursor 加载更早的记录。点击一行进入 Run 详情。

Run 详情包含状态与归属字段、输入与 model 元数据、workflow tasks、事件时间线和工具调用。活跃 Run 可以取消；等待中的 Run 可以恢复。失败或超时的 Run 在控制面配置了默认模型 Provider 时可以请求 AI 解释。

```sh
levier run "Add 2 and 3." --no-watch
levier logs --follow
```

## 3. Traces

**Traces** 接收 `trace_id` 并聚合匹配的 Run。选择一个 Run 可以在 Trace 列表旁读取日志，再打开 Run 详情查看完整事件和工具时间线。

## 4. Metrics

**Metrics** 每 10 秒读取 Prometheus endpoint，展示 KPI 总量、指标族的 sample 数与 sum，以及带 labels 的原始样本。指标族很长时可用搜索框过滤。

## 5. Logs 与 Audit

**Logs** 读取有界结构化日志环，按级别和 `run_id` 过滤，并展示 Run 属性。**Audit** 记录管理员操作的动作、目标、来源 IP、request ID 和详情。

> [!NOTE]
> Logs 和 Audit 都是有界视图。如果记录已经轮转出去，请查看控制面日志或持久化审计存储，不要据此判断操作没有发生。

## 6. Runners

**Runners** 展示宿主 Agent、心跳与 lease、已批准 specs、进程状态和本机日志。启动和停止修改的是期望状态；离线 Runner 会在重连后收到变更。沙箱测试和本机批准仍在宿主侧完成。

## 7. 下一步

- [Console 总览](console.md)
- [连接与 Runtime](console-routing.md)
- [Runtime 列表与容量](levier-runtime-list.md)
- [错误与排查](errors.md)
