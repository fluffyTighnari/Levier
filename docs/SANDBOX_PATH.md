# Sandbox 开发路径

目标：让 sandbox 容器能使用**全部能力**（session、checkpoint、waiting、工具调用），
且不破坏"容器只出不进"的部署性质。

排序原则：**先做与 sandbox 无关的通用机制，再做 sandbox 的专用实现。**
因为 sandbox 是三个通用机制的消费者；如果先做 sandbox，就等于在专用代码里临时发明
它们，之后再拆出来。

---

## 依赖分层

```
阶段 0  通用内核（不碰 sandbox）
  0.1 会话租约 ─────────────┐
  0.2 会话存储外部化契约 ────┤
  0.3 派发"资源未就绪"通用重试 ┘
                    │
阶段 1  外部生命周期抽象      ▼
  1.1 SandboxProvider 接口
  1.2 临时 daemon 凭据
  1.3 launch-on-miss 接线
                    │
阶段 2  Docker 专有实现       ▼
  2.1 Docker API 客户端
  2.2 容器规格（卷 / env / 限制 / 标签）
  2.3 终态回收与孤儿清理
                    │
阶段 3  加固与验收            ▼
  3.1 隔离加固
  3.2 验收矩阵
```

---

## 阶段 0：通用内核

这些改动**在 sandbox 不存在时也成立**，各自修的是当前的缺口。

| 步 | 做什么 | 依赖 | 证明 | 类型 |
|---|---|---|---|---|
| 0.1 | **会话租约**：同一 session 同一时刻只允许一个 running run | `sessions` 表 + CAS | 并发两个 run 同 session → 第二个排队，不覆盖 | 通用 |
| 0.2 | **会话存储外部化契约**：store 路径由外部提供，换进程可续 | `FileSessionStore` 已支持 | 杀进程 → 换新进程 → 第二轮仍接上 | 通用（零代码） |
| 0.3 | **派发重试抽象**：把"daemon 还没连上"泛化成可重试原因 + 一个 ensure 钩子 | 现有 `errSessionDaemonPending` | 会话用例不回退；新增一个假 daemon 用例 | 通用 |

### 为什么 0.1 必须先做

今天的 `FileSessionStore` 用临时文件 + rename，只保证"不写坏"，**不保证并发安全**：

```python
temp.write_bytes(state)
temp.replace(path)      # 后写赢
```

同一 session 的两个 run 今天就可以并发（`max_concurrent_runs` 只限制单进程数量），
只是实际使用中很少有人这么干。sandbox 会让两个**不同容器**同时写同一个文件，
把它从"罕见"变成"结构性风险"。

而且这不只是并发问题：**两个人的消息插进同一段对话，得到的不是一段对话，是两个分支。**

---

## 阶段 1：外部生命周期抽象

| 步 | 做什么 | 依赖 | 证明 | 类型 |
|---|---|---|---|---|
| 1.1 | `SandboxProvider` 接口：`Launch(spec) / Stop(id) / Inspect(id)` | — | 一个假实现可被派发调用 | 通用抽象 |
| 1.2 | **临时凭据**：hub 支持运行期注册一次性 daemon token | 1.1 | 非文件来源的 token 通过 Hello；撤销后立刻被拒 | 通用 |
| 1.3 | **launch-on-miss**：选点失败且 run 需要 sandbox → 调 `Launch` → 返回可重试 | 0.3、1.1、1.2 | 一次提交只触发一次 launch，容器连上后派发成功 | sandbox 专用接线 |

### 为什么凭据是通用机制

今天 daemon token 只来自 `daemon_tokens_file`，是静态的。任何"临时创建的 runtime"
（sandbox、按需扩容、CI 里的临时 daemon）都需要动态凭据。所以它是通用缺口，
不是 sandbox 的私有需求。

---

## 阶段 2：Docker 专有实现

| 步 | 做什么 | 依赖 | 证明 | 类型 |
|---|---|---|---|---|
| 2.1 | Docker API 客户端（unix socket，或代理 socket） | 1.1 | 能起一个容器、能停掉 | 专有 |
| 2.2 | 容器规格：**会话卷**、env（地址/凭据/能力实现参数）、资源限制、标签 | 2.1、0.2 | 容器内 `/sessions` 指向宿主卷 | 专有 |
| 2.3 | 终态回收 + 孤儿清理（按标签 + 超时） | 2.1 | kill 控制面后不留野容器 | 专有 |

### 2.2 的关键点

容器必须拿到一块**活得比它长**的卷：

```yaml
-v levier_sessions:/sessions
-e LEVIER_SESSION_STORE=file
-e LEVIER_SESSION_PATH=/sessions
```

能力声明不需要手写：sandbox 入口构造 `ReactAgent(store=FileSessionStore("/sessions"))`，
`capabilities()` 自动包含 session。声明跟着接线走，这条规则在 sandbox 里同样成立。

如果忘了给 store，SDK 会在启动时抛错（声明 session 但无 store → `RuntimeError`），
不会产出一个"能回答但失忆"的机器人。

---

## 阶段 3：加固与验收

| 步 | 做什么 | 依赖 | 证明 | 类型 |
|---|---|---|---|---|
| 3.1 | 只读 rootfs、tmpfs 工作区、非 root、内存/CPU/PID 限制、网络白名单 | 2.2 | 容器内 `touch /x` 失败；访问非白名单地址被拒 | 专有，可延后 |
| 3.2 | 验收矩阵（见下） | 全部 | 全部通过 | — |

---

## 能力对照表：sandbox 下每个能力靠什么

这张表直接回答"怎么保证 sandbox 能用所有能力"。

| 能力 | sandbox 下依赖什么 | 依赖哪一步 | 状态 |
|---|---|---|---|
| checkpoint | 控制面 `runs.checkpoint_blob`，**无本地状态** | 无 | 已有 |
| waiting | 同上 + 容器可销毁 | 0.3 | 已有 + 0.3 |
| session | **宿主会话卷** + 会话租约 | 0.1、0.2、2.2 | 需补 |
| custom_events | 事件流 | 无 | 已有 |
| runtime_tools | 进程内注册 | 无 | 已有 |
| providers | 平台下发凭据 | 1.2 | 需补 |
| sandbox | 容器本身 | 1.1–2.3 | 需补 |

**七个能力里，五个不需要任何 sandbox 专属工作**。这是因为 checkpoint 从一开始就
放在控制面、会话内容从一开始就不由控制面解析。

---

## 最小可用路径

要能说"sandbox 可用且支持全部能力"，必须完成：

```
0.1 → 0.3 → 1.1 → 1.2 → 1.3 → 2.1 → 2.2 → 3.2
```

0.2 是验证（零代码），建议在 2.2 之前跑一遍，用来确认"换进程能续"这个假设成立。

3.1（加固）和 2.3 的孤儿回收可以在"能用"之后补。

---

## 验收矩阵

| # | 场景 | 证明什么 |
|---|---|---|
| 1 | 提交 sandbox run → 容器起来 → 完成 → 容器消失 | 基本闭环 |
| 2 | 两轮对话，**中间换容器**，第二轮记得第一轮 | 会话跨容器 |
| 3 | run 进入 waiting → 容器销毁 → resume → 新容器继续 | waiting 与 disposable 兼容 |
| 4 | 容器内调用 App 的 local 工具，结果正确返回 | 出站流反向复用成立 |
| 5 | 同一 session 并发两个 run → 第二个排队 | 租约生效 |
| 6 | kill 控制面 → 无野容器残留 | 孤儿清理 |
| 7 | 冷启动延迟（`docker run` → 首个事件） | 真实的性能代价 |

第 7 条要单独记录：它会成为 sandbox 的主要性能代价，而不是实现复杂度。
