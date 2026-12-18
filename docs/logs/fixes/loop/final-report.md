# Levier Sandbox 修复交付汇总（P0/P1）

## 条目进度

- [x] P0-1 生产接线缺失 — serve 装配 DockerProvider/launcher/reaper 与 sandbox 配置段，未启用时 sandbox run 明确失败
- [x] P0-2 容器环境变量与能力契约不匹配 — 容器改用 LEVIER_RUNTIME_* 契约并在运行时派生 sandbox 能力
- [x] P0-3 Docker API 版本过旧 — NewDockerProvider 先 GET /version 协商并缓存版本，显式覆盖优先、失败回退 v1.44
- [x] P0-4 会话卷不可写 — Launch 前用一次性 root init 容器把 /sessions chown 给运行用户，运行时仍非 root；真实卷读写由 opt-in Docker 用例覆盖
- [x] P0-5 network=none 无法回连网关 — launcher 暴露 Network 策略并由部署配置驱动，sandbox 默认加入专用 internal 网络 levier_sandbox（compose 让控制面同网），none 仅隔离测试
- [x] P1-1 Windows 命名管道 — 新增 npipe:// 端点（Windows build tag + go-winio，Windows 默认 Docker Desktop 管道），非 Windows 返回 TCP 代理提示
- [x] P1-2 容器加固补齐 — 容器下发 cap-drop ALL/no-new-privileges/ipc none，init 容器仅保留 chown 所需 capability
- [x] P1-3 真实 Docker E2E 矩阵 — 新增 LEVIER_DOCKER_E2E=1 make sandbox-e2e：容器生命周期/换容器会话/孤儿回收/冷启动走真实 Docker，Hello→TaskAssign→终态与 3–5 走运行栈/确定性用例
- [x] P1-4 控制面重启后的 launcher 去重 — EnsureDispatch 在 claim 前按 levier.run 标签发现并收养运行中容器，重启后不重复 launch，已停机遗留容器替换、列表失败保守延后，reaper 兜底回收

## 面向用户的修改说明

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

## P0-5 `network=none` 无法回连网关

sandbox 容器默认加入专用用户定义网络 `levier_sandbox`（compose `internal: true`、控制面同网），可回连 `levier:9090` 且无公网出口；`none` 仅用于隔离测试。
新增配置 `sandbox.network` / `LEVIER_SANDBOX_NETWORK`（默认 `levier_sandbox`），网关地址须用网络内服务名，不能用 `127.0.0.1`。
验证：`go test ./internal/runtime/sandbox ./internal/controlplane/control ./internal/platform/config -count=1` 覆盖网络下发；真实 Docker 负向探针 `TestDockerProviderLiveNetworkNoneCannotReachGateway` 需 Docker 环境（当前 SKIP）。
注意：正向 Hello→TaskAssign 闭环归 P1-3 待 CI；`internal: true` 阻断公网 egress，直连外部 API 需经网关代理。

## P1-1 Windows 命名管道

`DockerProvider` 新增 `npipe://` 端点（Windows build tag + go-winio），Windows 默认连接 Docker Desktop 的 Linux 引擎管道，无需再手动搭 TCP 代理；非 Windows 误配会报错并提示改用 `tcp://`。
配置项 `sandbox.docker_host` / `LEVIER_SANDBOX_DOCKER_HOST` 接受 `npipe://`，Linux/macOS 默认仍为 `unix:///var/run/docker.sock`，`unix`/`tcp`/`http` 行为不变。
验证：`go test ./internal/runtime/sandbox ./internal/platform/config -count=1`，以及 `GOOS=windows GOARCH=amd64 go build ./internal/runtime/sandbox ./cmd/levier`（交叉编译）。
注意：真实 Windows + Docker Desktop 管道连接与 Hello 闭环待 Windows CI / P1-3 验证；Windows-containers 引擎或自定义管道名需显式覆盖 `docker_host`。

## P1-2 容器加固补齐

sandbox 容器补齐默认加固：`--cap-drop ALL`、`--security-opt no-new-privileges`、`--ipc none`，runtime 仍非 root 且零 capability；一次性会话卷初始化容器仅保留 `chown -R` 所需的 `CHOWN`/`DAC_OVERRIDE`/`FOWNER`。
无需配置变更，升级后新建容器自动生效（旧容器需重建）；留空加固字段会被默认值补齐，无法绕过，显式自定义则要求非空，否则 `Spec` 校验报错。
验证：`go test ./internal/runtime/sandbox ./internal/controlplane/control -count=1` 及 `-run 'CapabilityHardening|HardensByDefault|RunArgsRenderIsolation|ValidateRejectsUnsafeIsolation'`；真实引擎用 `LEVIER_DOCKER_TEST_IMAGE=<镜像> go test ./internal/runtime/sandbox -run TestDockerProviderLiveHardening -v` 或 `docker inspect` 核对，需 Docker 环境。
注意：真实 Docker 加固核验与「加固下最小 run 跑完」未在本轮沙箱执行，待 CI / P1-3；init 的 3 个 capability 基于 `chown -R` 最小假设，初始化逻辑变更需复核。

## P1-3 真实 Docker E2E 矩阵

新增 opt-in 真实 Docker 验收入口 `make sandbox-e2e`（等价 `LEVIER_DOCKER_E2E=1 go test ...`），覆盖容器生命周期 + 终态回收、换容器后会话卷读回、控制面重启后孤儿回收、冷启动耗时，以及运行栈 Hello → TaskAssign → 终态（读 `/admin/daemons` 与 `/admin/runs/<id>`）；场景 3–5 仍由既有确定性用例覆盖。
无 Docker 时真实用例自动 SKIP，`go test ./...` 行为不变；用 `LEVIER_DOCKER_E2E_IMAGE=<长驻且含 /bin/sh 的镜像> make sandbox-e2e` 跑真实矩阵，运行栈用例另需 `LEVIER_DOCKER_E2E_ADMIN_URL`/`LEVIER_DOCKER_E2E_RUN_ID`。
真实用例失败会打印容器日志；本轮沙箱无 Docker，仅验证编译与 SKIP 分支，真实引擎结果待 CI 验证。

## P1-4 控制面重启后的 launcher 去重

控制面重启不再为同一 run 重复拉起容器：派发前按 `levier.managed=sandbox` + `levier.run=<run_id>` 标签查询引擎，收养运行中的同 run 容器；已停止遗留容器移除后补建唯一替代，列表失败延后重试，reaper 兜底。
无新增配置项，升级即生效；仅影响带上述标签的 launcher 自建容器。
验证：`go test ./internal/controlplane/control -run 'TestSandboxLauncherAdoptsContainerAcrossRestart|TestSandboxLauncherReplacesStoppedContainerAfterRestart|TestSandboxLauncherReportsListFailureAfterRestart' -count=1 -v`（确定性，无需 Docker）；真实 Docker 重启场景用 `make sandbox-e2e` 在 CI 验证。
注意：旧 token 随进程丢失，被收养容器无法重新 Hello 属预期，旧容器由 reaper 清理；需重启后无缝续连则要另行持久化短期凭据。

## 未完成或被跳过的条目

无

## 代码分支与提交

feature/fix-20261209-0312-1a3224
ce7c6b2 fix(sandbox): adopt existing containers after a launcher restart
d82c424 test(sandbox): add the real Docker e2e matrix
23040dc feat(sandbox): drop capabilities and isolate IPC for containers
c043eec feat(sandbox): support Windows named-pipe Docker endpoints
684f082 fix(sandbox): give containers a dedicated gateway network
186d11c fix(sandbox): make the session volume writable for the non-root runtime
d51f0b8 fix(sandbox): negotiate the docker engine API version
9f83e75 fix(sandbox): align container env and capabilities with runtime contract
cb2d524 feat(sandbox): wire the docker launcher and reaper into levier serve
e2e6045 merge: sandbox implementation and repair list
fcf5376 docs(sandbox): record the P0/P1 repair list
8e7d193 docs: add console development plan
95b1162 test(sandbox): add the acceptance matrix and relaunch dead containers
8f632a1 feat(sandbox): harden containers with isolation defaults
2b5ca6e feat(sandbox): reclaim terminal containers and sweep orphans
1a6a518 feat(sandbox): default resource limits for the container spec
bcce97a feat(sandbox): add a Docker Engine client for sandbox containers
9ba967b feat(control): launch a sandbox on a dispatch miss
48c623e feat(connection): accept runtime-registered daemon tokens
6608584 feat(sandbox): define the SandboxProvider lifecycle boundary
c5a9bd4 feat(control): abstract retryable dispatch misses behind an ensure hook
d4307ed test(runtime): prove a session survives a process swap via the external store path
3871eec feat(control): serialize runs of one session with a lease
484bd0d docs(loop): record sandbox step 2.2 verification
621d68c feat(sandbox): build the session-backed container spec
ee94e71 sandbox
d3ece48 revert(deploy): drop the Kubernetes path and keep compose as the only shape
d3e5607 test(e2e): retry the daemon connection and dump child logs on failure
5ed63a3 fix(workflow): do not resurrect a task whose run already finished
d35872e perf(runstore): append an event in one statement instead of four round trips
f383cab perf(control): process events on per-run shards instead of one loop
a03437b fix(control): give live-view events their own lane
557e068 feat(runtime): give runtimes a port so Kubernetes can probe them
00ab027 fix(deploy): stop the secret scan flagging an example command
4f416cb feat(deploy): bring the control plane and its database up on kind
db3ba6f refactor(runtime): derive capabilities from the wiring, not from a declaration
a17fbd3 fix(control): throttle a burst of events instead of dropping them
17c265f chore: stop tracking the personal interview checklist
cddccab fix(bridge): accept one hello per connection, and finish the sweep
e7dd9b1 test(acceptance): verify the protocol guards and find the flood loss
