---
title: Runtime Workspace
status: published
description: 托管 Runtime 的文件编辑、不可变 revision、diff、测试、应用与回滚、容器与终端。
updated: 2026-12-20
---

**Runtime Workspace** 是托管 Runtime 的编辑面：控制面保存文件草稿与不可变 revision，容器和 Runner 只执行被明确应用的版本。

## 1. 打开与布局

从 **Runtimes** 的托管 Runtime 卡片点击 `打开工作区` 进入。页面包含：

- 顶部工具栏：返回、Runtime 身份与类型、未保存标记、AI 助手、保存、新建文件、创建版本、初始化环境（仅容器）和刷新；
- 左侧 workspace 文件树，中间代码编辑器；
- 可切换的右侧 AI 助手面板；
- 固定在底部的 Dock，包含 `终端`（仅容器）、`版本` 和 `容器`（仅容器）标签，支持拖拽调整高度。

## 2. 文件与编辑

- 编辑器以内容哈希做乐观锁：保存时如果文件已被其他改动覆盖，会提示冲突而不是静默覆盖。
- 路径相对于 workspace 根目录，拒绝 `..`、绝对路径和隐藏目录；文本内容按 UTF-8 处理。
- 首次写入会创建托管 Runtime 在 `data/workspaces/` 下的目录。
- 容器 Runtime 的 workspace 与运行中容器隔离：容器只读挂载 active revision 的快照，workspace 当前改动不会自动进入运行容器。

## 3. Revision 与乐观锁

每次 `创建版本` 都会生成不可变快照，包含文件清单、内容哈希和创建时间。版本状态包括 draft、active 和 superseded；底部 `版本` 标签展示数量与列表。未保存的草稿不会自动进入任何 revision。

## 4. Diff、测试与发布

- 版本行可以`对比当前`或`对比父版本`，查看文件级差异。
- `测试` 为选中的 revision 创建一次性任务：由宿主 Runner 执行静态 Python 检查或离线 Docker sandbox，不执行任意宿主路径。
- draft 版本提供`应用`与`应用并重启`；superseded 版本提供`回滚`与`回滚并重启`。
- 不带重启的`应用`/`回滚`只切换 active revision 标记，不复制文件也不重启 Runtime。
- 带重启的变体会启动/重启托管 Runtime 容器（容器执行），或把快照写入 current 工作区并让 Runner 重启对应进程（Runner 执行）；Runner 版本必须先在本机批准：

```sh
levier runner approve <revision> --config runner.yaml
```

> [!NOTE]
> 容器执行可以应用并重启托管容器；Runner 执行的`应用并重启`依赖宿主机本地批准。未保存的 workspace 改动不会自动应用到运行中的容器。

## 5. 容器、终端与运行环境

- 底部 `容器` 面板展示容器状态并提供启停/重启与日志入口；`终端` 标签提供交互终端。
- `初始化环境` 按 `requirements.txt` 初始化或重建 workspace `.venv`；配置在容器重启后生效。
- Runtime AI 助手根据 Runtime SDK 最佳实践提出改动建议，但不会自动保存或执行，必须由操作者确认。
- 观察到的宿主 Runtime 没有托管 workspace，只能查看状态和检查连通性；需要编辑时从 Runtimes 页面克隆成托管 Runtime。

## 6. 下一步

- [Runtimes 页面](console-runtimes.md)
- [Pairs 路由](console-routing.md)
- [Runtime 核心流程](runtime-core.md)
- [配置与启动 Runtime](runtime-start.md)
