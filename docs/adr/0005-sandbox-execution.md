# ADR-0005：Sandbox 执行与 K8s 部署形态

| 项目 | 内容 |
|---|---|
| 状态 | 部分被取代：部署结论见 ADR-0006（只用 docker compose，不引入 K8s）；sandbox 本身仍推迟 |
| 日期 | 2026-11-28 |
| 决策者 | middleware 项目 |
| 关联 | `docs/logs/plans/INDUSTRIAL_ROADMAP.md`（I4）、`docs/specs/DAEMON_CONTRACT.md`、`docs/specs/ARCHITECTURE.md` |

---

## 1. 背景

I4 要求 "Sandbox Runtime 可以在独立 Job 中执行"。在讨论过程中明确了两件事：

1. **Job ≈ Run，不等价于 Runtime。** 今天一个 Runtime 是常驻进程、可并发多个 Run；sandbox 要的是"每个 Run 一份干净环境"。
2. 我们的部署目前是 docker compose，**没有 K8s**。sandbox 需要一个能按需创建执行环境的东西。

本轮决定：**sandbox 推迟**，先解决更前置的问题。

## 2. 本轮结论

**先把整个服务搬进 K8s，再回来看 sandbox。**

> 这一条已被 ADR-0006 推翻：迁移实际做过并验证过，但代价换不来当前需要的能力，因此 K8s 相关清单已移除。sandbox 的形态不再依赖 K8s——`docker run --rm` 与 Job 等价，同样只出不进。

理由是通信层次已经混乱：服务器 IP / docker 容器 IP / K8s pod IP 三套地址叠在一起，讨论 sandbox 时每一句"它连谁"都要先问"它在哪一层"。把 compose 栈整体搬进集群后：

- 所有组件在同一张 pod 网络里，地址只有一层；
- 名字解析从 compose 的服务名 DNS 换成 K8s Service，语义一致；
- sandbox 需要的"网关 pod ↔ worker pod"通信，和今天"levier ↔ react-runtime"是同一套东西，不需要新概念。

**sandbox 的设计不因此改变**，只是它依赖的前提（全部在集群内）先被满足。

## 3. 设计（已讨论，未实现）

### 3.1 三层模型

| 层 | 是什么 | 今天 | sandbox |
|---|---|---|---|
| daemon | 一个常驻进程 = 一个容器 = 一个 Pod | `react-runtime` | 沙盒网关 |
| async run | 进程内的一个异步任务 | 每个 run 一个 task | 每个 run 一个 task（不变） |
| worker | 真正执行用户代码的地方 | 就是这个进程 | 另一个 Pod |

```
今天                                   sandbox
[levier]                               [levier]
   ↑                                      ↑
[react-runtime]                        [react1-sandbox]  ← 网关，常驻
  ├ async run A → 本进程算                ├ async run A → [worker pod A]
  ├ async run B → 本进程算                └ async run B → [worker pod B]
  └ async run C
```

"runtime + async run" 的结构不变，变的只有每个 async run 里做的事：从"执行逻辑"变成"建 worker + 转发 + 清理"。

worker 里跑的是**同一份用户 `run()` 代码**，它也是一个正常的 Levier daemon（容量 1），连的是网关而不是控制面。形状是递归的，没有引入第二种执行模型。

### 3.2 谁创建 worker：网关自己，用 K8s API

- 网关是一个 daemon，声明 `sandbox` 能力；
- 它用自己 Pod 的 service account 调 K8s API 建 Job；
- **Levier 控制面零 K8s 代码，零集群权限**。

这与"能力属于声明它的 runtime"一致：只有声明了 `sandbox` 的部署才需要集群权限。

### 3.3 父子交互：零协议改动

| 问题 | 做法 |
|---|---|
| worker 连谁 | 主动连网关（方向和今天一致：runtime 出站连，worker 不暴露端口） |
| 网关地址怎么给 worker | 建 Job 时把自己 Pod 的 IP 写进环境变量 |
| 身份怎么绑 | 每次交接生成随机 token，走已有的 `Hello.auth_token`；网关用 token → run 查表 |
| TaskAssign 怎么到 worker | 网关把收到的 TaskAssign 原样转给 worker |
| 事件 / 工具调用 / 取消 | 原样透传，`invocation_id` 不变（保证工具幂等） |
| 事件序号 | 归 worker；网关在交接之后**不再发 run 事件**（自己的观测信息写日志/指标） |

因为身份走已有的 `auth_token`，**不需要 `Hello.assigned_run_id` 之类的新字段**。

### 3.4 与普通 daemon 的唯一区别

| 步骤 | 普通 daemon | 网关 | 是否不同 |
|---|---|---|---|
| 收 TaskAssign → 校验 | 一样 | 一样 | 否 |
| ack accepted（在干活之前） | `manager.py:108` | 一样 | 否 |
| 满了拒绝 | `capacity` | 一样 | 否 |
| **执行** | 本进程跑逻辑 | 建 worker + 转发 | **是，唯一一处** |
| 事件 / 工具 / 取消 | 发给控制面 | 透传 | 否 |
| 终态 / waiting → 释放容量 | 一样 | 一样 | 否 |

### 3.5 失败处理

| 事件 | 处理 |
|---|---|
| 建 Job 失败 | 在 run 上报失败，让控制面按现有重试 |
| worker 没连上 | run 的 timeout 兜底 → `timeout` |
| worker 中途崩溃 | 网关断开 → 控制面按 daemon 掉线处理 → run 重新排队，新 attempt → 新 Job |
| worker 返回 `waiting` | **拆掉 Job**，恢复时从 checkpoint 重建（已有不变式：waiting 必须有 checkpoint） |
| 网关自己重启 | 控制面重排队；网关启动时删掉 attempt 对不上的残留 Job |
| 控制面永久丢失 | K8s 侧 `activeDeadlineSeconds` + `ttlSecondsAfterFinished` 自清 |

### 3.6 镜像与配置

镜像写在网关的 YAML 里（注册时固定）：

```yaml
runtime:
  name: react1
  capabilities: [sandbox, checkpoint, session]
sandbox:
  image: "levier-react:1.4.2"
```

- 换镜像 = 改配置 + 重启网关 Pod；已创建的 Job 保留旧镜像，新 run 用新镜像。
- 网关与 worker 的版本错配可以用 `Hello.version` 拒绝。

### 3.7 能力叠加

`sandbox` 与其它六项正交：一个 run 可以同时要求 `sandbox + session + waiting`。
网关负责把它送进带 session 卷的 Pod，worker 负责在 Pod 里暂停与恢复。

七项里六项描述"这段代码能调什么"，只有 `sandbox` 描述"这段代码在哪跑"。这个不对称是本质的，但**对写代码的人不可见**：没有新 API，没有新的 `run()` 形状，`sandbox` 只影响部署与路由（同一个 `runtime_name` 的普通部署与网关部署，由能力选点区分）。

## 4. 尚未决策

| 问题 | 选项 | 倾向 |
|---|---|---|
| 一个 `runtime_name` 两个部署（普通 + 网关） | 接受 / 让一个部署兼两职 | 接受；否则 `run()` 要自己判断要不要沙箱 |
| 网关的容量语义 | 上报"最多几个 Pod" | 是；这样控制面选点逻辑不用改 |
| Workspace | 每个 run 一个临时卷（跑完删） / 跨 run 复用（session 域） | 第一版临时卷 |
| 对象存储 | 何时引入 | checkpoint 超 1 MiB 或 artifact 需长期保存时 |

## 5. 前置条件

1. **整个服务搬进 K8s**（本轮决定）。搬完之后 compose 与 K8s 两套地址层次只剩一套。
2. `Launcher` 抽象成接口，K8s 是实现之一；本地开发和测试用 `local` 实现（起本机进程、临时目录当 workspace）。

## 6. 为什么不走另外两条路

| 方案 | 为什么否 |
|---|---|
| 控制面直接调 K8s 建 Job | 控制面从"只路由"变成"也供给"，需要集群权限，与"总控不引入集群"冲突 |
| docker compose 里按需 `docker run` | 需要把宿主 docker socket 挂给网关，等于给宿主机 root 权限；K8s 的 service account 边界清楚得多 |
| worker 直接连控制面，网关把 run 让出去 | 要改协议，引入"run 转交"语义和转交期的 fencing，风险最高 |

## 7. 不在本 ADR 范围

- 具体 Job 的 manifest 字段（resources、nodeSelector、tolerations）；
- 对象存储选型；
- 多集群、预热池（属于 I5）。
