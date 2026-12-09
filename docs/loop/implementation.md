# P0-1 生产接线缺失

## 改动

- `internal/platform/config/config.go`
  - 新增 `sandbox` 配置段（`enabled`、`image`、`gateway_addr`、`docker_host`、`docker_api_version`、`network`、`memory_bytes`、`nano_cpus`、`pids_limit`、`orphan_age`、`max_age`、`reap_interval`），默认关闭、网络 `none`、孤儿年龄 30m、回收周期 10s。
  - 增加 `LEVIER_SANDBOX_*` 环境变量覆盖与 `int64Override`。
  - 校验：启用时 `image` / `gateway_addr` 必填，资源非负，回收周期为正。
- `cmd/levier/sandbox.go`（新增）
  - `buildSandboxRuntime`：启用时构造 `sandbox.NewDockerProvider`、`control.NewSandboxLauncher`（Hub 作为 `DaemonTokenRegistrar`）、`sandbox.NewReaper`（`control.SandboxRunLookup(runs)`），并把网络与资源限制传入容器规格。
  - 未启用时仍接线一个拒绝钩子：sandbox run 首次 dispatch miss 返回 `control.ErrSandboxNotConfigured`。
  - `startSandboxReaper`：按配置周期执行回收。
  - 测试可注入 provider，避免真实 Docker。
- `cmd/levier/main.go`
  - `levier serve` 构造 sandbox runtime，`control.Config.EnsureDispatch` 接入 launcher；启动 sandbox reaper。
  - 启用 sandbox 但没有本地 daemon hub（拆分角色）时启动即报错。
- `internal/controlplane/control/schedule.go`
  - 新增 `ErrSandboxNotConfigured`；`deferDispatch` 收到该错误时把 run 置为 failed、写 `ERROR` 事件（`NO_DAEMON_AVAILABLE` + `sandbox is not configured`）、取消任务并释放会话租约，而不是无限重试。
- `internal/controlplane/control/sandbox_launch.go`
  - `SandboxLaunchOptions` 增加 `Isolation`，把部署网络模式下发给 `SessionSpec`。
- `levier.example.yaml` / `docs/OPERATIONS_SURFACE.md`
  - 增加 `sandbox` 配置示例、环境变量和启停说明。
- 测试
  - `cmd/levier/sandbox_test.go`：`TestControlWiresEnsureDispatch` 覆盖关闭（拒绝钩子）与启用（launcher + reaper，触发一次 launch、注册 `sandbox-<run_id>` token）。
  - `internal/controlplane/control/sandbox_not_configured_test.go`：未配置时 run 立即 failed。
  - `internal/platform/config/config_test.go`：sandbox 默认值、env 覆盖、启用必填校验。

## 验证

```sh
go build ./...                      # PASS
go vet ./...                        # PASS
go test ./internal/platform/config ./internal/controlplane/control -count=1   # PASS
go test ./cmd/levier -run TestControlWiresEnsureDispatch -count=1 -v           # PASS
go test ./... -count=1              # 仅 cmd/levier 两个既有用例失败：
                                    #   TestStackUpDryRunFromOutsideRepository
                                    #   TestUpDryRunStartsCoreServices
                                    # 原因：当前沙箱无 docker compose（"docker compose is not installed or not on PATH"），与本次改动无关。
```

- `make` 不在镜像内，改用等价 `go build` / `go test` / `go vet`。

## 遗留风险

- 真实 Docker 验收（容器启动后 `/admin/daemons` 出现 `sandbox-<run_id>`）需 Linux + Docker 环境；当前沙箱无 Docker，留给 P1-3 的真实 E2E 在 CI 验证。确定性测试已覆盖 provider 被调用、token 注册与拒绝路径。
- 本次只接 P0-1；`containerEnv` 仍是旧的 `LEVIER_DAEMON_*` 键（P0-2 修复），默认 `network: none` 时容器还无法回连（P0-5 修复）。
