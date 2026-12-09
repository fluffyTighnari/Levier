<!-- Levier — Sandbox 路径实现记录（由开发节点 A 覆盖写入）。 -->

# 本轮实现记录

## 步骤

- 编号与标题：**3.2 验收矩阵**（`docs/SANDBOX_PATH.md` 阶段 3：客观验收矩阵，见文档末节）。
- 状态：**已完成**。依赖（0.1–3.1）均已完成，无阻塞、未跳步。
- 上一轮反馈：节点因运行器 `exit status 2` 自动打回；工作区 clean、停在 3.1（`8f632a1`），本轮据此从 3.2 继续，未重复 3.1。

## 做了什么

文档把 3.2 定义为「验收矩阵（见下）」「全部通过」，矩阵含 7 条场景。本轮把矩阵落成
可执行的用例与一份说明文档，并修复矩阵暴露的一个真实缺口：

1. **新增验收文档 `docs/SANDBOX_ACCEPTANCE.md`**：逐条列出 7 个场景、对应测试、
   证明内容与状态；给出确定性用例与真实 Docker 用例的运行命令。明确区分「内存引擎
   证明接线」与「真实引擎证明执行」，避免把请求形状当成引擎行为。
2. **确定性验收用例（场景 1–6）**：`internal/controlplane/control/sandbox_acceptance_test.go`
   用内存引擎 `acceptanceProvider`（实现 Launch/Stop/Inspect/ListManaged）组合真实的
   `SandboxLauncher`、`Control`、`Reaper`：
   - **场景 1 生命周期**：miss→launch 一个容器→daemon 连上后派发→run 终态→reaper 按标签回收→`Inspect` 返回 `ErrNotFound`。
   - **场景 2 会话跨容器**：两轮各起新容器并回收上一轮容器，断言两轮 spec 挂同一
     `levier_sessions:/sessions`、同一 `LEVIER_SESSION_PATH`；字节级「换进程仍读回」
     由 0.2 的 `test_session.py` 子进程用例证明，两者合起来即「第二轮记得第一轮」。
   - **场景 3 等待恢复**：run 进入 waiting、容器被销毁、`ResumeRun` 重排后，下一次 miss
     重新拉起新容器并派发成功。
   - **场景 4 工具回环**：sandbox 身份的 daemon 发 `ToolCallRequest`，控制面路由到 App
     工具并把结果回到同一连接。
   - **场景 5 会话并发**：租约被其他 run 持有时，第二个 run 保持 `queued` 且**不触发
     第二次 launch**；释放后正常派发。
   - **场景 6 重启清孤儿**：全新 reaper 无内存簿记，仅凭 `levier.managed` 标签与年龄，
     清理 run 行已丢失的孤儿容器。
3. **修补 launch-on-miss 缺口（场景 3 暴露）**：`SandboxLauncher` 原先按 run 永久去重，
   容器被销毁后同一 run（resume 复用 runID）不会再有容器。现在额外记录 run→容器 id，
   每次 miss 先 `Inspect`：不存在或已停止则清理记录并重新 launch；仍在运行或在途则保持
   去重，boot 窗口不会重复起容器。这是让「容器可销毁 + resume 继续」成立的最小修补。
4. **场景 7 冷启动**：`internal/runtime/sandbox/acceptance_live_test.go` 提供 opt-in
   `TestSandboxAcceptanceLiveColdStart`，在真实引擎下测量 `create+start` 到 running 的
   延迟并 `t.Logf`；无 `LEVIER_DOCKER_TEST_IMAGE` 时跳过。

本步只做 3.2：未改 `docs/SANDBOX_PATH.md` 的内容与顺序，未回改 1.x/2.x 语义（仅修补上述
launcher 生命周期缺口），未改 `docs/loop/review.md`、`docs/loop/user-summary.md`。

## 改动文件

- `internal/controlplane/control/sandbox_acceptance_test.go`（新增）— 场景 1–6 的内存引擎
  验收用例与 `acceptanceProvider`。
- `internal/controlplane/control/sandbox_launch.go` — 记录 run→containerID；miss 时
  `Inspect` 检测容器已消失/停止并重新 launch；`containerGone` 辅助函数。
- `internal/runtime/sandbox/acceptance_live_test.go`（新增）— 场景 7 opt-in 冷启动测量。
- `docs/SANDBOX_ACCEPTANCE.md`（新增）— 7 条验收矩阵与运行方式。
- `docs/loop/progress.md` — 勾选 3.2 并写摘要。
- `docs/loop/implementation.md` — 本文件，覆盖写入。

未改 `docs/CODE_STYLE.md`、`docs/adr`；未改 `go.mod`/`go.sum`，未新增依赖（仅用标准库）。

## 关键设计取舍

- **确定性用例用内存引擎组合真实组件，而不是为验收另写一套逻辑**：`acceptanceProvider`
  只实现引擎表面，launcher/control/reaper 都是生产代码，因此断言的是真实接线而非测试替身。
- **场景 2 拆成「挂载契约」+「跨进程持久化」两半**：容器卷由本用例断言两轮同卷同路径，
  字节可读回由 0.2 的子进程用例断言；合起来等价于「换容器后第二轮记得第一轮」，避免在
  Go 测试里重造 Python 的 `FileSessionStore`。
- **场景 3 的修补放在 launcher 而非 reaper**：reaper 负责回收，launcher 负责「run 需要
  容器时容器是否存在」。让 launcher 在 miss 时自检容器，既覆盖 resume，也覆盖容器崩溃，
  且不改变 boot 期间的去重语义（in-flight 标记仍生效）。
- **`Inspect` 的瞬时错误不触发重拉**：只有明确 `ErrNotFound` 或已停止才重拉，引擎暂时
  不可达时保持 defer，避免因一次抖动产生重复容器。
- **场景 7 只测 `create+start`**：「首个事件」还需镜像内 daemon 连回网关，属于真实栈
  部署；沙箱无 Docker，提供可复跑测量入口并诚实标注状态。

## 验证命令与结果

环境：`go version go1.27.4 linux/amd64`；本沙箱**无 `make`、无 `docker`/`docker compose`**，
按 Makefile 等价目标直接执行。命令均在 `/workspace/repo` 下运行。

- `gofmt -l internal/controlplane/control internal/runtime/sandbox` → 无输出。
- `go build ./...` → EXIT 0。
- `go vet ./...` → EXIT 0。
- `go test ./internal/controlplane/control -run TestSandboxAcceptance -count=1 -v` →
  场景 1–6 全部 `PASS`。
- `go test ./internal/runtime/sandbox ./internal/controlplane/control -count=1` → 两包均 `ok`。
- `go test ./... -count=1` → 仅 `cmd/levier` 两例失败：
  `TestStackUpDryRunFromOutsideRepository`、`TestUpDryRunStartsCoreServices`，stderr 均为
  `docker compose is not installed or not on PATH`；属沙箱无 docker compose 的环境限制，
  与本步无关；其余包全部 `ok`。
- 场景 7 与真实引擎用例因无 Docker 未执行，默认 `Skip`（需 `LEVIER_DOCKER_TEST_IMAGE`）。

## 遗留风险

- **场景 1/6 的引擎真实执行未在本环境跑**：隔离与生命周期在真实 Docker 上仍需
  `LEVIER_DOCKER_TEST_IMAGE` 跑 opt-in 用例；CI/部署机应纳入。
- **场景 7 未包含「首个事件」**：只测 `create+start`，镜像内 daemon 连回网关、模型首个
  事件的端到端延迟需真实栈测量并记录。
- **launcher 自检增加一次 Inspect**：每次 dispatch miss 会多一次引擎查询；命中已有容器时
  可接受，若 miss 频率很高需关注引擎调用成本。
- **容器规格默认 `network=none`**：真实部署需装配带 egress 规则的用户自定义网络，否则
  容器无法连回 `LEVIER_GRPC`；属装配阶段遗留（与 3.1 一致）。
- **会话卷权限**：非 root（65534）写 `/sessions` 依赖宿主卷属主；镜像/卷初始化需配合。
