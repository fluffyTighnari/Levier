# P1-3 真实 Docker E2E 矩阵

## 改动文件

- `internal/runtime/sandbox/e2e_live_test.go`（新增）
  - `TestSandboxE2EMatrix`：真实 Docker 的矩阵入口，`LEVIER_DOCKER_E2E=1` 才启用，
    镜像取 `LEVIER_DOCKER_E2E_IMAGE`（兼容旧的 `LEVIER_DOCKER_TEST_IMAGE`）。
    - `scenario1_container_lifecycle_and_reap`：`SessionSpec` → `Launch` → `Inspect`
      running → 按 run 终态 `Reap` → `Inspect` 返回 `ErrNotFound`。
    - `scenario2_session_survives_container_swap`：复用
      `TestDockerProviderLiveSessionVolumeSurvivesContainerSwap`，非 root 容器写入
      会话卷、换容器读回。
    - `scenario6_restart_reaps_orphans`：创建无 run 标签的受管容器，模拟控制面重启后
      run 行丢失，`OrphanAge` 到点的 reaper 删除它。
    - `scenario7_cold_start_latency`：测量真实 `create+start` 到 running 的耗时。
  - `dumpContainerLogs`：失败时拉取引擎 `/containers/{id}/logs`，满足“失败输出容器日志”。
- `internal/controlplane/control/sandbox_e2e_live_test.go`（新增）
  - `TestSandboxLiveHelloAndTerminal`：对着运行中的 `levier serve` 管理面轮询
    `/admin/daemons` 确认 `sandbox-<run_id>` 完成 Hello 且 `capabilities` 含
    `sandbox`，再轮询 `/admin/runs/<run_id>` 到终态并核对 `assigned_daemon_id`。
    需要 `LEVIER_DOCKER_E2E=1`、`LEVIER_DOCKER_E2E_ADMIN_URL`；run id 可显式给
    `LEVIER_DOCKER_E2E_RUN_ID` 或自动发现最新的 sandbox run。
- `Makefile`
  - 新增 `.PHONY` 项与 `sandbox-e2e` 目标：
    `LEVIER_DOCKER_E2E=1 go test ./internal/runtime/sandbox -run TestSandboxE2EMatrix`，
    再跑控制面 `TestSandboxAcceptance|TestSandboxLiveHelloAndTerminal`。
- `docs/logs/checklists/SANDBOX_ACCEPTANCE.md`
  - 增加 `make sandbox-e2e` 运行说明与所需环境变量；矩阵表补充真实引擎用例、
    场景 3–5 仍为确定性、场景 7 首个事件由运行栈用例覆盖。

## 关键取舍

- 场景 1/2/6/7 是容器/引擎本身的行为，新增真实 Docker 用例；场景 3（waiting→resume）、
  4（App local 工具）、5（session 租约）是控制面逻辑，与容器引擎无关，沿用既有
  `TestSandboxAcceptance*` 确定性用例，避免为了“真实引擎”重复造难以稳定复现的栈。
- 场景 1 的 Hello → TaskAssign → 终态需要镜像内 runtime daemon 与网关，故用管理面
  可观测证据（daemon 注册 + run 终态）断言，而不是在测试里内嵌 gRPC 服务端；这也是
  运维实际能验证的闭环。
- 所有真实用例默认 SKIP，不改变 `go test ./...` 在无 Docker 环境的结果；`make
  sandbox-e2e` 只在有 Docker + 镜像时执行真实验收。

## 验证命令与结果

当前沙箱无 `make`/`docker`，使用等价 `go` 命令：

```sh
gofmt -l internal/runtime/sandbox/e2e_live_test.go internal/controlplane/control/sandbox_e2e_live_test.go  # 无输出
go vet ./internal/runtime/sandbox ./internal/controlplane/control   # 退出 0
go build ./...                                                      # 退出 0
go test ./internal/runtime/sandbox ./internal/controlplane/control -count=1  # 全 ok
go test ./internal/runtime/sandbox -run TestSandboxE2EMatrix -count=1 -v     # SKIP（未设 LEVIER_DOCKER_E2E=1）
LEVIER_DOCKER_E2E=1 go test ./internal/runtime/sandbox -run TestSandboxE2EMatrix -count=1 -v  # SKIP（未设镜像）
go test ./internal/controlplane/control -run TestSandboxLiveHelloAndTerminal -count=1 -v      # SKIP（未设 LEVIER_DOCKER_E2E=1）
go test ./... -count=1
# 仅 cmd/levier 两个既有环境用例失败：TestStackUpDryRunFromOutsideRepository /
# TestUpDryRunStartsCoreServices，原因 docker compose 不在 PATH，与本条无关。
```

真实引擎执行入口（待 CI/本机有 Docker 时）：

```sh
LEVIER_DOCKER_E2E_IMAGE=<长驻且含 /bin/sh 的镜像> make sandbox-e2e
# Hello → TaskAssign → 终态另需运行中的栈：
LEVIER_DOCKER_E2E_ADMIN_URL=http://127.0.0.1:8080 \
LEVIER_DOCKER_E2E_ADMIN_TOKEN=... \
LEVIER_DOCKER_E2E_RUN_ID=<sandbox run id> \
  go test ./internal/controlplane/control -run TestSandboxLiveHelloAndTerminal -count=1 -v
```

## 遗留风险

- 当前沙箱无 Docker，真实 `TestSandboxE2EMatrix` / `TestSandboxLiveHelloAndTerminal`
  未实际执行，仅验证了 SKIP 分支与编译；**真实引擎结果待 CI 验证**。
- `TestSandboxE2EMatrix` 假定 `LEVIER_DOCKER_E2E_IMAGE` 是长驻镜像；若镜像进程立刻
  退出，场景 1/7 的 running 断言会失败（文档已注明需长驻镜像）。
- 场景 7 的「首个事件」耗时依赖运行栈，矩阵只记录 sandbox 侧的 `create+start`；
  首个事件到终态由 `TestSandboxLiveHelloAndTerminal` 证明功能、不单独计时。

## P1-4 控制面重启后的 launcher 去重

## 改动文件

- `internal/controlplane/control/sandbox_launch.go`
  - `SandboxLauncher` 增加可选 `sandbox.ContainerLister`：构造时若 provider 实现
    `ListManaged` 自动接入，无需额外装配。
  - `EnsureDispatch` 在 claim/launch 前调用 `adoptExisting`：按
    `levier.managed=sandbox` 列表，找 `levier.run=<run_id>` 的运行中容器并记入
    `launched` / `containers`，重启后的新进程因此不会重复 launch。
  - 找到的同 run 容器若已停止，先 `Stop` 再启动唯一替代容器（死实例不复用）。
  - 列表失败时返回错误、延后重试，不冒险重复创建容器。
- `internal/controlplane/control/sandbox_restart_test.go`（新增）
  - `TestSandboxLauncherAdoptsContainerAcrossRestart`：旧 launcher 启动容器后，
    新 launcher 收养同 run 容器，launch 次数保持 1；随后 reaper 在 run 终态时回收。
  - `TestSandboxLauncherReplacesStoppedContainerAfterRestart`：停机遗留容器被移除并
    恰好补一个替代容器。
  - `TestSandboxLauncherReportsListFailureAfterRestart`：列表失败时报错且不 launch。
- `docs/logs/fixes/loop/progress.md`、`docs/logs/fixes/loop/implementation.md`、`docs/logs/fixes/loop/step-notes/P1-4.md`。

## 关键取舍

- 采用文档给出的第二种方案：`EnsureDispatch` 在 claim 前按标签发现已有容器，而不是
  启动时一次性重建全部索引；这样重建是惰性的、按 run 触发，且复用引擎标签作为唯一
  事实来源，不引入额外的启动顺序依赖。
- 收养只记录容器与 run 的对应关系，不伪造旧 token：控制面重启后旧 token 随进程丢失，
  被收养容器无法重新 Hello 属预期，run 仍由 reaper 最终兜底；本轮不扩大范围去持久化
  短期凭据。
- 列表失败选择保守延后（返回错误）而非盲目 launch，避免在无法证明“不存在”时制造重复
  容器；reaper 仍是最终兜底。

## 验证命令与结果

```sh
go build ./...                                                          # 退出 0
go vet ./internal/controlplane/control ./internal/runtime/sandbox ./cmd/levier  # 退出 0
gofmt -l internal/controlplane/control/sandbox_launch.go internal/controlplane/control/sandbox_restart_test.go  # 无输出
go test ./internal/controlplane/control -run 'TestSandboxLauncherAdoptsContainerAcrossRestart|TestSandboxLauncherReplacesStoppedContainerAfterRestart|TestSandboxLauncherReportsListFailureAfterRestart|TestSandboxAcceptance|TestDispatchLaunchesSandboxProviderOnAMiss' -count=1  # PASS
go test ./internal/controlplane/control ./internal/runtime/sandbox -count=1   # 全 ok
go test -race ./internal/controlplane/control ./internal/runtime/sandbox -count=1  # 全 ok
go test ./cmd/levier -count=1
# 仅两个既有环境用例失败：TestStackUpDryRunFromOutsideRepository /
# TestUpDryRunStartsCoreServices（docker compose 不在 PATH），与本条无关。
```

## 遗留风险

- 收养容器沿用旧 token 已随进程丢失，被收养容器无法重新完成 Hello；按验收要求本轮
  只保证“不产生第二个容器”，旧容器交由 reaper 最终清理。若需要重启后无缝续连，需
  另行持久化短期凭据（不在 P1-4 范围）。
- 列表失败时选择延后而不是重建，极端情况下会推迟容器就绪；这是避免重复容器的保守
  取舍。
