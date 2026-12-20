---
title: Apps 页面
status: published
description: App 注册表、接入路径、凭据、默认 Runtime 绑定、连接检查与生命周期。
updated: 2026-12-20
---

**Apps** 页面管理宿主上的工具服务：左侧是注册表，右侧是选中 App 的接入详情、默认 Runtime 与生命周期。

## 1. 页面布局

- **顶部操作**：`接入 App` 打开接入对话框；`刷新` 重新读取 Apps、绑定、daemons 和 runners。
- **左侧注册表**：按名称、App ID 或租户搜索，显示状态、默认 Runtime 绑定和在线连接数。
- **右侧详情**：展示身份、连接来源、默认 Runtime、凭据和生命周期。

## 2. 接入 App

### CLI 交接

控制台给出完整的 `levier init` 命令。在 App 项目根目录执行后，控制面登记 App 身份并等待 App 建立 WebSocket 连接。

```sh
levier init --name counter-agent
```

### Runner 初始化

选择已注册的 Runner 和一个已存在的宿主目录，Runner 会在该目录写入：

- `.levier.json`
- `.levier/credentials.json`
- `.levier/.gitignore`

Runner 不会写 `app.py`、requirements 或虚拟环境。Runner 任务完成后，App 进程仍需启动并连接控制面，页面才会进入在线状态。

> [!TIP]
> API key 只在创建或轮换时返回一次，控制面只保存哈希。凭据文件不要提交到 Git；旧 key 在轮换后立即失效。

## 3. App 详情

### 身份与连接

详情卡显示 App 名称、状态、App ID、租户、创建时间和 WebSocket 连接数。连接数大于 1 时会提示重复连接；有 Runner 来源时会显示 `runner_id/spec_name`，否则显示手工启动。

### 默认 Runtime 绑定

默认绑定是未显式指定 `runtime_name` 时的 fallback，不是候选路由。候选路由在 Pairs 页面管理。下拉框可以选择已有 Runtime 或清除绑定。

### 凭据与生命周期

- 凭据卡标注 `write-only`，展示 App ID 和凭据引用说明；`轮换 key` 会弹出一次性的新 key，并支持显示、复制和下载凭据。
- 凭据丢失时可用 `levier app init --name <name> --rotate --yes` 重新签发。
- 本地工具和全局工具目录在 **Tools** 页面查看，不在 Apps 页面维护。

## 4. 连接检查与生命周期

- `检查连接` 执行一次连通性检查并返回 App↔Runtime 结果，不会创建 Run。
- `禁用` 后 App 不能再认证；`启用` 恢复连接资格。
- `删除 App` 只允许没有 Run 历史的 App；已有运行记录的 App 保留审计轨迹。

## 5. 下一步

- [Console 总览](console.md)
- [Runtimes 页面](console-runtimes.md)
- [Pairs 路由](console-routing.md)
- [通过 CLI 或 SDK 提交 Run](app-runs.md)
