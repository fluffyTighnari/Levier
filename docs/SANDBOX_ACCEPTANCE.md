<!-- Levier — sandbox acceptance matrix. -->

# Sandbox 验收矩阵

本文件落实 `docs/SANDBOX_PATH.md` 阶段 3.2：用可执行的用例逐条证明 sandbox 路径
「可用且支持全部能力」。矩阵的七条场景取自该文档末节，编号与之一致。

## 运行方式

无需 Docker 的确定性用例（场景 1–6）：

```sh
go test ./internal/controlplane/control -run TestSandboxAcceptance -count=1 -v
```

真实 Docker 的冷启动测量（场景 7，可选）：

```sh
LEVIER_DOCKER_TEST_IMAGE=<长驻镜像> \
  go test ./internal/runtime/sandbox -run TestSandboxAcceptanceLiveColdStart -count=1 -v
```

场景 2 的「记得上一轮」还依赖会话存储的跨进程续接，证明在
`execution/runtime_sdk/tests/test_session.py`（0.2，换进程后从同一外部路径读回）。

容器加固（P1-2）的真实引擎核验（可选）：

```sh
LEVIER_DOCKER_TEST_IMAGE=<长驻镜像> \
  go test ./internal/runtime/sandbox -run TestDockerProviderLiveHardening -count=1 -v
```

## 矩阵

| # | 场景 | 实现用例 | 证明 | 状态 |
|---|---|---|---|---|
| 1 | 提交 sandbox run → 容器起来 → 完成 → 容器消失 | `TestSandboxAcceptanceScenario1ContainerLifecycle` | launch-on-miss 起一个容器、派发成功、run 终态后按标签回收，`Inspect` 返回 `ErrNotFound` | 通过（确定性） |
| 2 | 两轮对话，中间换容器，第二轮记得第一轮 | `TestSandboxAcceptanceScenario2SessionSurvivesContainerSwap` + 0.2 跨进程用例 | 两轮各自是新容器，但都挂同名卷 `levier_sessions:/sessions`、同一 `LEVIER_SESSION_PATH`；会话字节在卷上跨进程可读回 | 通过（确定性 + 0.2） |
| 3 | waiting → 容器销毁 → resume → 新容器继续 | `TestSandboxAcceptanceScenario3WaitingResumesInNewContainer` | 容器被销毁后 resume 重排，launcher 检测到旧容器不在并重新 launch，派发成功 | 通过（确定性；含 launcher 修补） |
| 4 | 容器内调用 App 的 local 工具，结果正确返回 | `TestSandboxAcceptanceScenario4LocalToolRoundTrip` | sandbox 身份的 daemon 发起的 `ToolCallRequest` 经控制面路由到 App 工具，结果回到同一连接 | 通过（确定性） |
| 5 | 同一 session 并发两个 run → 第二个排队 | `TestSandboxAcceptanceScenario5ConcurrentSessionRunQueues` | 租约被持有时第二个 run 保持 `queued`，且不触发第二次 launch；释放后正常派发 | 通过（确定性） |
| 6 | kill 控制面 → 无野容器残留 | `TestSandboxAcceptanceScenario6RestartLeavesNoOrphans` | 全新 reaper 只凭持久化标签发现容器，run 行丢失且超龄的孤儿被清理 | 通过（确定性） |
| 7 | 冷启动延迟（`docker run` → 首个事件） | `TestSandboxAcceptanceLiveColdStart`（opt-in） | 记录 `create+start` 到 running 的耗时；「首个事件」另需真实 daemon | 需真实 Docker，默认跳过 |

## 说明

- 场景 1–6 使用内存引擎，证明的是控制面接线、容器规格、租约与回收逻辑；它们不替代
  真实引擎执行。
- 场景 1 与 6 的真实引擎版本由 `TestDockerProviderLiveLaunchAndStop` 覆盖（opt-in）。
- 场景 3 暴露并修复了一个 launch-on-miss 缺口：`SandboxLauncher` 原先按 run 永久去重，
  容器销毁后同一 run（resume 复用 runID）不会再起容器。现在每次 miss 会 `Inspect`
  已记录的容器，不存在或已停止就重新 launch。
- 场景 7 的「首个事件」需要镜像内 runtime daemon 连回网关，属于真实栈部署验证；
  沙箱环境无 Docker/daemon，只提供可复跑的测量入口。
- 回连网络：容器默认加入专用用户定义网络 `levier_sandbox`（compose 声明为
  `internal: true`，控制面/网关也在其中），因此能到 `gateway_addr` 但没有公网
  egress；`network: "none"` 仅用于隔离测试。真实边界由
  `TestDockerProviderLiveNetworkNoneCannotReachGateway`（opt-in，需
  `LEVIER_DOCKER_TEST_IMAGE`、`LEVIER_DOCKER_TEST_GATEWAY`、
  `LEVIER_DOCKER_TEST_NETWORK`）验证，正向 Hello → TaskAssign 闭环归 P1-3 的
  `TestSandboxLiveHelloAndTerminal`。
