# P0-2 容器环境变量与能力契约不匹配

## 改动

- `internal/controlplane/control/sandbox_launch.go`
  - 容器环境从旧的 `LEVIER_DAEMON_ID` / `LEVIER_DAEMON_TOKEN` / `LEVIER_GRPC` 改为 Runtime SDK 实际读取的契约：
    - `LEVIER_RUNTIME_INSTANCE_ID` = `sandbox-<run_id>`
    - `LEVIER_RUNTIME_TOKEN` = 本次 run 的临时 token
    - `LEVIER_MIDDLEWARE_ADDRESS` = 网关地址
    - `LEVIER_RUNTIME_NAME` = `run.RuntimeName`（缺失时回退 `PlacementRequest.RuntimeName`）
    - `LEVIER_RUNTIME_SANDBOX=true`
  - `LEVIER_SESSION_STORE` / `LEVIER_SESSION_PATH` 仍由 `sandbox.SessionSpec` 设置，保持不变。
  - 新增 `TestSandboxContainerEnvContract`：断言新键值正确、会话变量保留、旧键不再下发。
  - 既有 `TestDispatchLaunchesSandboxProviderOnAMiss` 同步改用新契约断言。
- `execution/runtime_sdk/src/levier_runtime/config.py`
  - `RuntimeConfig` 增加 `sandbox_enabled`；读取 `runtime.sandbox.enabled`，并支持 `LEVIER_RUNTIME_SANDBOX` 覆盖（不触碰 `runtime.capabilities`，不破坏 checkpoint/waiting/session 的代码派生规则）。
- `execution/runtime_sdk/src/levier_runtime/react/agent.py`
  - `ReactAgent` 增加 `sandbox` 开关，`capabilities()` 在原有 checkpoint/waiting/session 之上追加 `sandbox`，能力始终由接线派生。
- `execution/react_runtime/src/levier_react_runtime/__main__.py`
  - 用 `config.sandbox_enabled` 构造 `ReactAgent`，使容器 Hello 的 `capabilities` 含 `sandbox`。
- `execution/react_runtime/react.example.yaml` 与打包副本
  - 记录 `runtime.sandbox.enabled`（默认 false）及 `LEVIER_RUNTIME_SANDBOX` 的用途。
- 测试
  - Go：`TestSandboxContainerEnvContract`。
  - Python：`test_config.py` 覆盖 sandbox 默认值/YAML/env 覆盖/非法 mapping；`test_react.py` 覆盖 sandbox 能力叠加与默认关闭。

## 关键取舍

- 没有采用 `LEVIER_RUNTIME_CAPABILITIES=sandbox` 的最小修补：SDK 明确禁止从配置/环境声明能力，且该入口会覆盖代码派生能力。改为显式的“是否运行在 sandbox 容器中”实现设置，再由 `ReactAgent.capabilities()` 叠加 `sandbox`，checkpoint/waiting/session 不受影响。
- 未新增控制面 `sandbox.runtime_name` 配置：优先使用 run 自身的 `RuntimeName`，与调度请求保持一致；仅当 run 为空时回退请求名。

## 验证

```sh
go build ./...                                                   # PASS
go vet ./...                                                     # PASS
go test ./internal/controlplane/control -run 'TestDispatchLaunchesSandboxProviderOnAMiss|TestSandboxContainerEnvContract|TestSandboxLauncher|TestSandboxAcceptance' -count=1  # PASS
go test ./internal/controlplane/control ./internal/runtime/sandbox ./internal/platform/config -count=1  # PASS
go test ./cmd/levier -count=1                                    # 仅两个既有环境失败：docker compose 不在 PATH
go test ./... -count=1                                           # 同上，仅 cmd/levier 两个 compose 用例失败
```

Python 运行时测试在当前镜像缺 `google.protobuf` / `PyYAML` / `pytest` 且无 pip，无法直接跑 `unittest`。已用隔离 import harness 验证 `runtime.sandbox.enabled` 的默认值、YAML/env 覆盖、非法 mapping 报错，以及 `RuntimeCapabilities(sandbox=True)` 的标签输出；完整 `make test-python` 应在带依赖的 CI 跑。

## 遗留风险

- 真实 Docker Hello 契约（容器启动后控制面收到 `instance_id=sandbox-<run_id>`、`runtime_name=run.RuntimeName`、`capabilities` 含 `sandbox`）仍需真实引擎；当前沙箱无 Docker，留给 P1-3 真实 E2E 在 CI 验证。
- 镜像必须包含本次 Runtime SDK 改动才会读取 `LEVIER_RUNTIME_SANDBOX`；旧镜像会忽略它并继续缺少 `sandbox` 能力。
- 默认 `network: none` 仍无法回连网关，属 P0-5 范围。
