## P0-1 生产接线缺失

`levier serve` 现按配置装配 sandbox 运行时（Docker provider/launcher/reaper），新增 `sandbox` 配置段与 `LEVIER_SANDBOX_*` 环境变量。
启用后派发 miss 会拉起容器并回收孤儿/超龄容器；未启用时 sandbox run 首次 miss 即明确失败（`sandbox is not configured`）。
验证：`go test ./cmd/levier -run TestControlWiresEnsureDispatch` 等确定性测试；真实 Docker 端到端待 P1-3 在 CI 验证。
注意：默认 `network: none` 无法回连网关，P0-2/P0-5 未修前真实回连链路尚不完整。

## P0-2 容器环境变量与能力契约不匹配

sandbox 容器改用 Runtime SDK 实际读取的 `LEVIER_RUNTIME_*` 契约（实例 ID=`sandbox-<run_id>`、临时 token、网关地址、runtime name、`LEVIER_RUNTIME_SANDBOX=true`），旧 `LEVIER_DAEMON_*`/`LEVIER_GRPC` 不再下发，`LEVIER_SESSION_STORE/PATH` 保留。
新增 `runtime.sandbox.enabled`（默认 false，可用 `LEVIER_RUNTIME_SANDBOX` 覆盖），开启后容器 Hello 的 `capabilities` 叠加 `sandbox`，不覆盖 checkpoint/waiting/session；`runtime.sandbox` 非映射时报 `runtime.sandbox must be a mapping`。
验证：`go test ./internal/controlplane/control -run 'TestSandboxContainerEnvContract|TestDispatchLaunchesSandboxProviderOnAMiss'` 等确定性测试；真实 Docker Hello 契约待 P1-3 在 CI 验证，需使用含本版本 Runtime SDK 的镜像。
注意：默认 `network: none` 仍无法回连网关（P0-5）；依赖旧 `LEVIER_DAEMON_*` 键的自定义容器入口需改用新键。

## P0-3 Docker API 版本过旧

`NewDockerProvider` 启动时先 `GET /version` 协商并缓存引擎 API 版本，默认不再用会被 Docker 29 拒绝的 `v1.43`，通常无需手动设置 `APIVersion`。
协商规则：显式 `DockerConfig.APIVersion`/`LEVIER_SANDBOX_DOCKER_API_VERSION` 优先（跳过探测），否则取引擎上报版本、高于上限封顶到 `v1.44`、非法/失败回退 `v1.44`；探测仅一次不增加每请求开销。
验证：`go test ./internal/runtime/sandbox -run TestDockerProviderNegotiatesAPIVersion` 等确定性测试；真实 Docker 29 端到端需 `LEVIER_DOCKER_TEST_IMAGE` 在 CI 验证。
注意：客户端上限为 `v1.44`，未来引擎最低 API 更高时需上调并回归；探测失败不阻断构造，真实连接问题会在首次调用时暴露。

## P0-4 会话卷不可写

启动 runtime 前先跑一次性 root init 容器，把命名卷 `levier_sessions:/sessions` 递归 chown 给运行用户 `65534:65534`，sandbox 本身仍以非 root 运行，会话写入不再 `Permission denied`，换容器后可读回上一轮状态。
无需配置变更，直接升级即可；init 失败时 Launch 报 `sandbox: initialize session volume` 并中止，不会带坏卷启动 runtime。
验证：`go test ./internal/runtime/sandbox ./internal/controlplane/control -count=1`（确定性，无需 Docker）；真实跨容器读写用 `LEVIER_DOCKER_TEST_IMAGE=<含 /bin/sh 的镜像> go test ./internal/runtime/sandbox -run TestDockerProviderLiveSessionVolumeSurvivesContainerSwap -v`，需 Docker 环境，待 CI 验证。
注意：init 依赖镜像内 `/bin/sh`；每次冷启动多一个短命容器；完整换容器场景还需 P0-5 网络回连在真实栈跑通。
