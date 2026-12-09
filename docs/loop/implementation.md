# P1-2 容器加固补齐

## 改动文件

- `internal/runtime/sandbox/spec.go`
  - `Isolation` 新增 `CapDrop []string`、`SecurityOpt []string`、`IpcMode string`；新增默认常量 `DefaultCapDrop="ALL"`、`DefaultSecurityOpt="no-new-privileges"`、`DefaultIpcMode="none"`。
  - `isolationWithDefaults` 为直接构造的 `Spec` 补齐上述三项（切片做拷贝，避免调用方共享底层数组），保证无法靠留空绕过加固。
  - `Isolation.validate` 拒绝空 capability/security-opt/ipc，要求 capability 列表非空且每项非空。
  - `Spec.RunArgs` 下发 `--cap-drop`、`--security-opt`、`--ipc`。
- `internal/runtime/sandbox/docker.go`
  - `dockerHostConfig` 新增 `CapDrop`/`CapAdd`/`SecurityOpt`/`IpcMode`，`newCreateRequest` 从 `spec.Isolation` 同步下发。
  - 一次性会话卷初始化容器 `ensureSessionVolumeWritable`：`--cap-drop ALL` 并 `--cap-add CHOWN/DAC_OVERRIDE/FOWNER`（`chown -R` 所需最小集合），同时 `no-new-privileges`、`ipc none`；runtime 容器本身仍非 root 且零 capability。
- 测试：
  - `spec_test.go`：`TestSessionSpecHardensByDefault` / `TestRunArgsRenderIsolation` 增加加固断言；`TestValidateRejectsUnsafeIsolation` 增加空 capability、空 security-opt、空 ipc 用例。
  - `docker_test.go`：`createBody.HostConfig` 增加新字段；新增 `TestDockerProviderAppliesCapabilityHardening`，断言真实 create 请求的 `CapDrop`/`SecurityOpt`/`IpcMode`，以及 init 容器的 `CapDrop ALL` + `CapAdd CHOWN`。
  - `hardening_live_test.go`（新增，opt-in）：`TestDockerProviderLiveHardening` 对真实容器 `GET /containers/{id}/json`，核验引擎侧 `HostConfig.CapDrop`/`SecurityOpt`/`IpcMode`。
- 文档：`docs/OPERATIONS_SURFACE.md` 增加“容器加固”说明与 `docker inspect` 核对命令；`docs/SANDBOX_ACCEPTANCE.md` 增加真实引擎核验入口。

## 关键取舍

- 加固参数作为 `Isolation` 的一等字段而非硬编码，既能在 `RunArgs` 与 Docker API 两条路径一致下发，也便于测试和未来显式覆盖；默认仍强制补齐，直接构造 `Spec` 不能生成无加固容器。
- runtime 不需要任何 capability（已按文档确认）；init 容器是唯一 root 进程，只保留 `chown -R` 必需的 `CHOWN`（改属主）与 `DAC_OVERRIDE`/`FOWNER`（遍历/操作非自有文件），其余全部 drop，且一次性创建、删除。
- 网络、只读 rootfs、tmpfs、非 root、资源限制等既有加固未改动。

## 验证命令与结果

当前沙箱无 `make`/`docker`，使用等价 `go` 命令：

```sh
gofmt -l internal/runtime/sandbox internal/controlplane/control cmd/levier   # 无输出，PASS
go build ./...                                                               # 退出 0，PASS
go vet ./internal/runtime/sandbox ./internal/controlplane/control ./cmd/levier # 退出 0，PASS
go test ./internal/runtime/sandbox -count=1                                  # ok，PASS
go test ./internal/runtime/sandbox ./internal/controlplane/control ./internal/platform/config -count=1 # 全 ok，PASS
go test ./... -count=1   # 仅 TestStackUpDryRunFromOutsideRepository / TestUpDryRunStartsCoreServices 失败：本沙箱无 docker compose，既有环境问题，与本条无关
```

定向用例：`TestDockerProviderAppliesCapabilityHardening`、`TestSessionSpecHardensByDefault`、`TestRunArgsRenderIsolation`、`TestValidateRejectsUnsafeIsolation` 全部 PASS。

## 遗留风险

- 当前沙箱是 Linux 且无 Docker，真实容器 `docker inspect` 与“最小 run 仍能跑完”未在本轮实际执行；已提供 opt-in 的 `TestDockerProviderLiveHardening`，待有 Docker 的 CI 验证。
- init 容器保留 3 个 capability 是基于 `chown -R` 所需的最小假设；若未来初始化逻辑变化需同步复核。runtime 侧不需要额外 capability。
