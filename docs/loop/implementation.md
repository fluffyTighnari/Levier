<!-- Levier — Sandbox 路径实现记录（由开发节点 A 覆盖写入）。 -->

# 本轮实现记录

## 步骤

- 编号与标题：**2.3 终态回收 + 孤儿清理（按标签 + 超时）**。
- 状态：**已完成**。依赖 2.1（Docker API 客户端）已完成，无阻塞、未跳步。

## 做了什么

文档要求：按**标签**找到 sandbox 容器，在 run 进入终态时回收；对失去归属的
**孤儿**容器按**超时**清理，证明「kill 控制面后不留野容器」。

1. **按标签发现容器（`DockerProvider.ListManaged`，`internal/runtime/sandbox/list.go`）**：
   调 Docker `GET /containers/json?all=true&filters={"label":["levier.managed=sandbox"]}`，
   把引擎返回的 `Id / Labels / State / Created` 映射成 `ManagedContainer`
   （`RunID` 取 `levier.run` 标签，`Created` 秒级时间戳转 UTC）。
   `all=true` 确保已退出的容器也能被回收，而不是只看到 running。发现的来源是引擎标签，
   不是进程内存，所以控制面重启后仍能枚举到此前创建的容器。
2. **终态回收 + 孤儿清理（`sandbox.Reaper`，`internal/runtime/sandbox/reaper.go`）**：
   `NewReaper` 校验 `ContainerLister` 与 `ContainerStopper`，`OrphanAge` 缺省
   `DefaultOrphanAge = 30m`，并支持注入时钟。`Reap(ctx)` 一次扫描，逐容器判定：
   - run 存在且 `Terminal`（完成/失败/取消/超时）→ **立即 Stop**；
   - run 已不存在（`Found=false`）且容器年龄 ≥ `OrphanAge` → 清理；
   - 没有 `levier.run` 标签的容器，年龄 ≥ `OrphanAge` → 清理；
   - run 仍活跃但容器已 `stopped` 且超龄 → 清理（run 已无法再用这口容器）；
   - `MaxAge`（可选）作为硬上限：即使 run 状态仍显示活跃，超过该年龄也清理，
     这是控制面在重启后丢了内存态临时凭据、run 被重新排队时清掉旧容器的最后兜底。
   - 只处理 `levier.managed=sandbox` 的容器；list 结果里混入别的容器不会被误杀。
   - 单个 run 查询/删除失败只计入 `ReapResult.Errors` 并继续扫描，不因一个坏容器中断整轮；
     只有 list 失败才返回错误。`ReapResult` 分开统计 `Terminal` 与 `Orphans`，便于观测。
3. **run 状态适配（`control.SandboxRunLookup`，`internal/controlplane/control/sandbox_reap.go`）**：
   把 `runstore.GetRun` 适配为 `sandbox.RunLookup`——`ErrRunNotFound` 视为
   `Found=false`（孤儿），其余错误原样上抛（瞬时数据库错误时不要误杀），
   命中则以 `runstore.TerminalStatus` 判定是否终态。sandbox 包因此不反向依赖 runstore。

本步只做回收/清理：未做只读 rootfs/非 root/网络白名单（3.1），未做 3.2 验收矩阵。
`Reaper` 是可直接接线到控制面启动/周期循环的组件（与 workflow reaper 的 `Reap`/循环模式一致）；
当前仓库尚无 sandbox 的运行期装配（1.3 launcher 也未被 `cmd/levier` 设置），故本步以
可复用组件 + 假引擎/假 lister 用例交付，装配留给后续验收步骤。

## 改动文件

- `internal/runtime/sandbox/reaper.go` — 新增 `ManagedContainer`、`ContainerLister`、
  `ContainerStopper`、`RunState`/`RunLookup`、`Reaper`/`ReaperConfig`/`ReapResult` 与 `Reap`。
- `internal/runtime/sandbox/list.go` — 新增 `DockerProvider.ListManaged`（label 过滤）。
- `internal/runtime/sandbox/reaper_test.go` — 终态回收、标签/超时孤儿清理、MaxAge 兜底、
  查询错误继续、删除失败计数、忽略非托管容器、list 失败等用例。
- `internal/runtime/sandbox/list_test.go` — 断言 `all=true`、label filter、字段映射与引擎错误。
- `internal/controlplane/control/sandbox_reap.go` — 新增 `RunGetter` 与 `SandboxRunLookup`。
- `internal/controlplane/control/sandbox_reap_test.go` — 终态/waiting/缺失/存储错误映射用例。
- `docs/loop/progress.md` — 勾选 2.3 并写摘要。

未改 `docs/SANDBOX_PATH.md`、`docs/CODE_STYLE.md`、`go.mod`/`go.sum`；未新增依赖。

## 关键设计取舍

- **以引擎标签为真相，而非内存表**：控制面进程被杀后内存映射必然丢失；只有
  `levier.managed/run/session` 标签还在容器上。因此回收从 `ListManaged` 开始，
  这正是「kill 控制面后不留野容器」能成立的前提。
- **终态与孤儿分开判定**：run 终态是确定的回收信号，立即删；run 缺失/无标签/已退出
  则需要 `OrphanAge` 宽限，避免误删刚刚 launch、run 记录尚在写入的容器。
- **`MaxAge` 是兜底而非主路径**：正常靠终态回收；只在 run 状态不可信（重启后丢凭据、
  run 被重排队）时用绝对年龄兜底，不会被当成常规超时误杀长任务。
- **查询失败不杀容器**：数据库瞬时错误返回给 reaper 计数并跳过，宁可晚删也不误删。
- **sandbox 不依赖 runstore**：用 `RunLookup` 回调 + `RunState` 值类型保持运行时分层，
  由 control 侧适配真实 store，依赖方向不反转。

## 验证命令与结果

环境：`go version go1.27.4 linux/amd64`；本环境**无 `make`、无 `docker`/`docker compose`**，
按 Makefile 等价目标直接执行（`GOPROXY=https://goproxy.cn,direct GOSUMDB=off`）。

- `gofmt -l internal/runtime/sandbox internal/controlplane/control` → 无输出。
- `go build ./...` → EXIT 0。
- `go vet ./...` → EXIT 0。
- `go test ./internal/runtime/sandbox ./internal/controlplane/control -count=1` → 两包均 `ok`；
  新增 `TestReaperReclaimsTerminalRunContainers`、`TestReaperSweepsOrphansByLabelAndAge`、
  `TestReaperHardCapReclaimsActiveContainer`、`TestDockerProviderListManagedFiltersByLabel`、
  `TestSandboxRunLookupMapsTerminalState` 等全部 PASS；
  `TestDockerProviderLiveLaunchAndStop` 因未设置 `LEVIER_DOCKER_TEST_IMAGE` 而 SKIP。
- `go test ./... -count=1` → 仅 `cmd/levier` 两例失败：
  `TestStackUpDryRunFromOutsideRepository`、`TestUpDryRunStartsCoreServices`，stderr 均为
  `docker compose is not installed or not on PATH`；属本沙箱无 docker compose 的环境限制，
  与本步无关，其余包全 `ok`。
- `bash tests/checks/check_structure.sh` → `structure check: OK (16 units, 7 rules)`。
- `bash tests/checks/check_deps.sh` → `dependency check: OK (9 packages with rules, 35 packages scanned)`。

## 遗留风险

- **未在真实 Docker 上跑回收**：`ListManaged` 的查询形状与字段映射由假引擎用例证明；
  真实引擎的 label filter / `Created` 解析需在有 Docker 的机器上跑 3.2 验收矩阵（场景 6）。
- **周期循环尚未装配**：仓库当前没有 sandbox 运行期装配，`Reaper.Reap` 已可直接由
  `time.Ticker` 调用，但「kill 控制面 → 重启 → 扫描」的端到端接线属于验收/装配阶段。
- **`MaxAge` 需要按 run 最长执行时间配置**：设得过小会误杀合法长任务；缺省 0 表示不启用，
  由装配方显式选择。
- **跨主机共享引擎假设**：回收假设控制面与容器在同一个可访问的 Docker 引擎上；多引擎
  场景需要逐引擎扫描，不在本步范围。
