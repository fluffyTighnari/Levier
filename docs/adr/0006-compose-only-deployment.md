# ADR-0006：部署只保留 docker compose，不引入 K8s

| 项目 | 内容 |
|---|---|
| 状态 | 已决定 |
| 日期 | 2026-12-08 |
| 决策者 | middleware 项目 |
| 关联 | 取代 ADR-0005 的部署结论；`docs/specs/ARCHITECTURE.md`、`docs/logs/plans/INDUSTRIAL_ROADMAP.md` |

---

## 1. 背景

ADR-0005 的结论是"先把整个服务搬进 K8s，再回来看 sandbox"。基于这个结论，我们实际做了迁移：把控制面、PostgreSQL 和合成 runtime 跑在 kind 上，验证了 `/readyz`、26 个迁移、Secret/ConfigMap 注入和管理 API。

迁移过程中，也把代价逐条摸清了（不是推测，是实际撞到的）：

| 代价 | 具体表现 |
| --- | --- |
| 镜像分发 | `kind load docker-image` 在 Docker Desktop 上必然失败，要手工 `docker save` + `ctr import` |
| 有状态组件 | PostgreSQL 以非 root 运行 `initdb` 会因卷权限失败，要改用 `PGDATA` 子目录 |
| 外部入口 | NodePort 从宿主访问不通，验证只能靠 `port-forward` |
| **协议被迫改动** | MCP runtime 的 unix socket 跨 Pod 不通，必须改 TCP |
| 会话状态 | 会话在 runtime 本地，所以 runtime 必须是 StatefulSet + PVC |
| 长连接 | gRPC 流按连接负载均衡，多副本要先解决亲和 |

**六条代价里，没有一条换来当前需要的能力。** 其中"协议被迫改动"尤其说明问题：K8s 让我们改了一个本来不需要改的东西。

## 2. 决定

**部署只保留 docker compose。K8s 不作为支持路径，相关清单已移除。**

理由不是"K8s 不好"，而是**它解决的问题不是我们现在的问题**：

1. 目标是一个 100 人以内的组织，峰值并发远低于单进程能力。实测单控制面 1100 events/s、106 runs/s 派发，30 秒时长的多步 agent 可承载约 1650 并发；
2. 我们不需要多租户隔离、HPA、大团队并行发布；
3. 引入 K8s 会降低**单个组件的可用性**（DNS、CNI、kubelet、Ingress 各一层），而这是内部系统的核心诉求。

## 3. 为什么"容器只出不进"这件事我们本来就有

LoopForge 式部署的关键性质是"容器只向外连接，没有服务连进容器"。我们的连接表本来就是这样的：

| 连接 | 发起方 |
| --- | --- |
| App → 控制面 HTTP / WebSocket | App |
| Runtime ↔ 控制面 gRPC | Runtime |
| 控制面 → PostgreSQL | 控制面 |
| Runtime → mcp_runtime | Runtime |
| Runtime → 模型服务 | Runtime |

没有任何一条是"连进容器"的。所以：

- **waiting** 不需要找到旧容器：checkpoint + 重新派发，旧容器的事件被 `attempt`/`lease_epoch` 双围栏拒绝；
- **local 工具**不需要找到容器：工具调用复用 runtime 自己那条出站流的反向通道，控制面从不主动连 runtime。

唯一的前提是：**工具调用期间容器必须存活**（那条流就是返回路径）。这是不可消除的，也是我们本来就遵守的边界——run 内必须活，run 之间可以死。

## 4. 因此不做的事

- 不维护 K8s 清单、Helm chart、Operator；
- 不为了"能在 K8s 跑"而修改协议（MCP 保持 unix socket）；
- 不引入需要集群才能验证的测试路径。

## 5. 保留的东西

runtime 的 `/healthz`、`/readyz` 端点保留。它不是为 K8s 写的探针，而是**任何编排方式都需要的东西**：一个只向外连接的进程，外部没有任何办法判断它是否还能干活。compose 的 `healthcheck` 同样用它。

## 6. 什么时候重新考虑

触发条件必须具体，否则会变成拍脑袋：

1. 单机实测接近 1100 events/s 或 106 runs/s 的上限，且压测确认瓶颈在进程内而非数据库；
2. 或者需要多租户硬隔离（不同客户跑在不同节点）；
3. 或者需要零停机滚动发布成为硬需求。

在那之前，路径是：同一台机器加资源 → 多机 + 反向代理 → Docker Swarm（docker 自带，无新依赖）→ 最后才是 Nomad / K8s。

**注意：多副本控制面的前提不是编排器，而是"外部 runtime 的长连接如何落到正确的副本"。** 这件事换任何编排器都要单独解决，所以它不构成现在必须上 K8s 的理由。

## 7. sandbox 的后路

ADR-0005 里 sandbox 的形态是"每个 run 一个 Job"。Docker API 完全等价，且同样只出不进：

```
控制面/网关 ──docker run --rm──▶ 沙箱容器 ──出站──▶ 控制面 gRPC
```

生命周期 = run 的生命周期；gVisor、firecracker、bwrap 都能在这个形态下替换运行时。**单机调度用 Docker 就够了**，K8s 在这里的收益只有调度本身。
