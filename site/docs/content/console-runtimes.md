---
title: Runtimes 页面
status: published
description: 三种 Runtime 初始化方式、容量与健康、容器状态、克隆和删除操作。
updated: 2026-12-20
---

**Runtimes** 页面把执行位置统一成一份库存：托管 Runtime 有可编辑工作区，宿主/内置 Runtime 默认只读；容量、心跳和容器状态集中展示。

## 1. 页面布局

- **初始化入口**：页面顶部的三张卡分别对应新建托管 Runtime、从宿主目录导入、宿主本地 Runner Runtime。
- **汇总指标**：Managed、Registered、Live daemons 和 Capacity（含总容量使用条）。
- **Managed runtimes**：工作区可编辑的 Runtime 卡片，展示来源、执行方式、workspace、active revision、健康状态和更新时间。
- **Host runtimes / built-in services**：已注册的宿主实例和 Compose 内置 Runtime，只读展示。
- **Live daemons**：在线 daemon 实例的心跳、容量和负载，另有离线但仍被 App 绑定的提示。

## 2. 三种初始化方式

### 新建托管 Runtime

控制面创建托管 workspace、初始 `runtime.py` 模板和初始 revision。容器执行启用时会启动托管容器；Runner 执行模式还需要宿主机上已批准的 spec。

### 从宿主目录导入

将 allowlist 中的宿主目录一次性复制成托管 workspace。只导入 UTF-8 文本文件，跳过 `.venv`、`.git`、二进制文件和符号链接；这是快照，不会持续同步。

### 宿主本地 Runner Runtime

Runner 在你选择的已存在目录写入 `runtime.py`、`.levier-runtime.json` 和可选 `.venv`，**不会修改 `runner.yaml`**。控制台只展示一条可复制的 `runner.yaml` spec 建议；操作者在宿主机本地批准并启动进程后，它以 observed Runtime 出现在列表中。

```sh
levier runtime init --name my-runtime
levier runtime start --file runtime.py
```

## 3. 库存、容量与健康

- **Managed**：控制面持有 workspace 和 revision，展示 workspace、active revision、daemon 健康与更新时间；操作可打开工作区、克隆、编辑元数据或删除。
- **Registered**：宿主 daemon 或内置 Runtime，只读展示；离线时保留身份，启动或连接后恢复在线。
- **Live daemons**：显示 daemon 实例、心跳、健康、容量和正在运行的 Run；容量汇总来自在线 daemon，而不是 Managed 卡片。
- **Capacity**：汇总 running / available，并在 CapacityBar 中展示已用比例。
- **Offline bindings**：App 默认绑定仍有效但 Runtime 不在线时保留提示，对应 Run 会排队等待实例上线。

## 4. 运行时操作

- `打开工作区` 进入 Runtime Workspace，编辑文件、管理 revision，并在底部面板控制容器、日志和终端。
- `检查` 对所选 Runtime 执行连通性检查，不创建 Run。
- `克隆` 从托管或观察到的 Runtime 创建新的托管 Runtime；`编辑元数据` 修改显示名称和说明。
- `删除 Runtime` 只作用于托管 Runtime，会删除 workspace 与 revision 元数据；只读的宿主实例不会被自动接管。

> [!NOTE]
> 观察到的宿主 Runtime 默认只读，控制台不会拷贝或持续同步宿主源码；需要编辑时请导入 allowlist 目录或克隆成托管 Runtime。

## 5. 下一步

- [Console 总览](console.md)
- [Runtime Workspace](console-workspace.md)
- [Pairs 路由](console-routing.md)
- [配置与启动 Runtime](runtime-start.md)
