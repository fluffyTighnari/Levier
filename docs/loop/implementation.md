# P0-5 `network=none` 无法回连网关

## 改动文件

- `internal/controlplane/control/sandbox_launch.go`
  - `SandboxLaunchOptions` 新增 `Network sandbox.NetworkPolicy`，部署层用一个字段声明容器的 egress 边界（模式 + 允许回连地址）。
  - `NewSandboxLauncher` 仅在 `Network` 非空时覆盖 `Isolation.Network`，零值仍保留安全的 `network=none`，隔离单测不受影响。
- `cmd/levier/sandbox.go`
  - 生产装配改为把 `config.SandboxConfig.Network` 作为 `Network.Mode` 传入 launcher（原先经由 `Isolation`），配置有唯一入口。
- `internal/platform/config/config.go`
  - 新增 `DefaultSandboxNetwork = "levier_sandbox"`，`SandboxConfig.Network` 默认改为该专用网络；注释说明 `none` 只用于隔离测试。
- `internal/runtime/sandbox/docker.go` / `spec.go`
  - 未改逻辑：既有 `NetworkPolicy` 已在 `spec.Isolation.Network` 校验并写入 `HostConfig.NetworkMode`；本轮只补测试证明专用网络确实下发到引擎。
- `docker-compose.yml`
  - 新增 `levier_sandbox` 网络，`name: levier_sandbox`、`internal: true`，并把控制面 `levier` 接入（同时保留 default 网络供其公网 egress）。沙箱容器加入同名网络即可回连 `levier:9090`，但没有公网出口。
- `levier.example.yaml`
  - 更新 `gateway_addr` 示例为 `levier:9090`（专用网络内地址），`network` 说明改为默认专用网络、`none` 仅隔离测试。
- `docs/OPERATIONS_SURFACE.md`、`docs/SANDBOX_ACCEPTANCE.md`
  - 写明网络前置条件：容器不能用回环地址、控制面/网关须加入同一专用网络、compose 以 `internal: true` 阻断公网；记录 opt-in 负向测试与 P1-3 正向闭环。
- 测试：
  - `internal/controlplane/control/sandbox_provider_test.go`：`TestSandboxLauncherAppliesNetworkPolicy`（专用网络 + allowlist 下发到 spec；零值保持 none）。
  - `internal/runtime/sandbox/docker_test.go`：`TestDockerProviderLaunchUsesSpecifiedNetwork`（专用网络写入 create 的 `HostConfig.NetworkMode`）。
  - `cmd/levier/sandbox_test.go`：装配测试断言默认网络透传到 spec 且会话变量保留。
  - `internal/runtime/sandbox/network_live_test.go`：opt-in `TestDockerProviderLiveNetworkNoneCannotReachGateway`，先在专用网络确认网关可达，再断言 `network=none` 探针连不上。
  - `internal/platform/config/config_test.go`：默认网络断言更新为 `DefaultSandboxNetwork`。

## 关键取舍

- 采用文档首选：新增专用用户定义网络，而不是放开公网。compose 用 `internal: true`，容器只能在同一网络内互访（够到网关），没有到公网的默认路由。
- `network=none` 仍是 launcher/spec 的零值安全默认；生产默认值放在配置层（`DefaultSandboxNetwork`）。这样隔离测试只需不配网络，部署侧默认就是可回连网络，避免遗漏配置导致 Hello 失败。
- 网关地址要求网络内可解析的服务名（compose 的 `levier:9090`），文档明确不能使用 `127.0.0.1`。

## 验证命令与结果

```sh
gofmt -l internal/runtime/sandbox internal/controlplane/control cmd/levier internal/platform/config  # 无输出，PASS
go build ./...                       # 退出 0，PASS
go vet ./internal/runtime/sandbox ./internal/controlplane/control ./cmd/levier ./internal/platform/config  # 退出 0，PASS
go test ./internal/runtime/sandbox ./internal/controlplane/control ./internal/platform/config -count=1      # ok，PASS
go test ./cmd/levier -count=1        # 仅 TestStackUpDryRunFromOutsideRepository / TestUpDryRunStartsCoreServices 失败（缺 docker compose，既有环境问题，与 P0-5 无关）
go test ./... -count=1               # 同上，仅这两个既有用例失败
```

真实 Docker 用例在本沙箱 SKIP（无 Docker）：`TestDockerProviderLiveNetworkNoneCannotReachGateway` 需 `LEVIER_DOCKER_TEST_IMAGE` + `LEVIER_DOCKER_TEST_GATEWAY` + `LEVIER_DOCKER_TEST_NETWORK`；完整 Hello → TaskAssign → 终态闭环归 P1-3 的 `TestSandboxLiveHelloAndTerminal`，真实引擎待 CI。

## 遗留风险

- 正向回连（真实容器 Hello → TaskAssign → 终态）仍待 P1-3 真实 E2E 在 CI 验证；本轮确定性覆盖网络模式下发与隔离负向探针。
- `internal: true` 会阻断所有公网 egress；若某个 runtime 需直连外部模型 API，应在网关侧代理，或为它单独配置受控网络。
- 宿主直跑（非 compose）时需自行创建同名 `levier_sandbox` 网络并让控制面/网关加入，否则容器启动成功但回连失败；已在文档说明。
