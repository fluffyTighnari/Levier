<!-- Levier — sandbox P0/P1 repair list. -->
# Sandbox 修复清单

> 来源：2026-12-09 对私有分支 `feature/fix-20261208-1459-555e24`（`95b1162`）的验收。
>
> 目标：把“组件级 sandbox”修成“真实容器端到端可用”，再谈控制台 M6 的 runtime 草稿测试。
>
> 原则：每项必须有可执行验收；先保证 Linux + Docker 29 的真实路径，再补 Windows。

---

## 0. 已通过的基线（不要回退）

以下命令在验收时通过，修复过程中必须保持：

```sh
go test ./... -count=1
go test ./internal/controlplane/control -run TestSandboxAcceptance -count=1 -v
go test ./internal/runtime/sandbox -count=1
go test -race ./internal/state/runstore ./internal/controlplane/control -count=1
```

Postgres 集成测试（需 `LEVIER_TEST_POSTGRES=1` + `LEVIER_TEST_DATABASE_URL`）：

```text
internal/state/runstore      PASS
internal/controlplane/control PASS
internal/state/cluster       PASS
internal/state/register      PASS
internal/ops/maintenance     PASS
internal/platform/db         PASS
```

Python 会话跨进程：

```text
execution/runtime_sdk/tests/test_session.py  13 tests PASS
```

真实 Docker 在显式 `APIVersion: v1.44` 下 launch / inspect / stop PASS。
这些是“组件可用”的证明，不是“产品可用”的证明。

---

## 1. P0：阻断真实容器端到端，必须修

### P0-1 生产接线缺失

**现象**

`levier serve` 不会启动 sandbox 容器。`SandboxLauncher`、`DockerProvider`、`Reaper` 只存在于测试和控制面包中，可执行入口没有构造它们。

**证据**

```sh
rg -n "NewSandboxLauncher|NewDockerProvider|SandboxLauncher" cmd/levier
# 无输出
```

`Control.Config.EnsureDispatch` 在 `internal/controlplane/control/schedule.go` 被调用，但生产 `Control` 没有设置它。

**修复**

- 在 `cmd/levier` 增加 sandbox 装配（可放 `cmd/levier/sandbox.go`）：
  - 读取配置：是否启用、镜像、网关地址、Docker host / API version、网络、资源限制、孤儿年龄、最大年龄。
  - 创建 `sandbox.NewDockerProvider`。
  - 创建 `control.NewSandboxLauncher`，把 `hub` 作为 `DaemonTokenRegistrar`。
  - 创建 `control.New` 时设置 `EnsureDispatch: launcher.EnsureDispatch`。
  - 创建 `sandbox.NewReaper`，用 `control.SandboxRunLookup(runs)` 接 run 状态，并接入现有 reaper ticker。
- 未启用时不要静默：sandbox run 应快速失败并返回“sandbox is not configured”，而不是无限重试。
- `levier.example.yaml` 增加 `sandbox:` 配置段，默认 `enabled: false`。

**验收**

```sh
# 1) 未启用：sandbox run 在首次 dispatch miss 后进入明确失败/重试上限
# 2) 启用后：提交一个 sandbox run
# 3) 断言容器已创建、daemon 已注册、run 到达终态
```

- Go 测试：`TestControlWiresEnsureDispatch`（nil / 非 nil 两种）。
- 真实 Docker 测试：容器启动后 `/admin/daemons` 出现 `sandbox-<run_id>`。
- 文档：`docs/reference/OPERATIONS_SURFACE.md` 增加 sandbox 启停和配置说明。

**涉及**

`cmd/levier/main.go`、`cmd/levier/sandbox.go`、`internal/controlplane/control/sandbox_launch.go`、`internal/runtime/sandbox/reaper.go`、`internal/platform/config/config.go`、`levier.example.yaml`。

---

### P0-2 容器环境变量与能力契约不匹配

**现象**

launcher 给容器设置的变量，Python Runtime 不读；容器会退回镜像内 `react.example.yaml` 的默认身份和地址。

**证据**

launcher 设置：

```text
LEVIER_DAEMON_ID
LEVIER_DAEMON_TOKEN
LEVIER_GRPC
```

Runtime SDK 读取：

```text
LEVIER_RUNTIME_INSTANCE_ID
LEVIER_RUNTIME_TOKEN
LEVIER_MIDDLEWARE_ADDRESS
LEVIER_RUNTIME_NAME
LEVIER_RUNTIME_CAPABILITIES
```

镜像内 `execution/react_runtime/react.example.yaml` 的默认值是：

```text
middleware.address: 127.0.0.1:3522
auth_token: change-me
instance_id: daemon-local-1
runtime.name: react1
```

结果是容器用默认身份/默认 token 连接，或根本连不上；同一 run 的容器身份也可能与 launcher 注册的 `sandbox-<run_id>` 不一致。

**修复**

- `containerEnv` 改为：
  - `LEVIER_RUNTIME_INSTANCE_ID` = `sandbox-<run_id>`
  - `LEVIER_RUNTIME_TOKEN` = 本次 run 的临时 token
  - `LEVIER_MIDDLEWARE_ADDRESS` = 控制面网关地址
  - `LEVIER_RUNTIME_NAME` = `run.RuntimeName`（或显式配置的 sandbox runtime name，二者取一致）
  - `LEVIER_SESSION_STORE` / `LEVIER_SESSION_PATH` 保留 `sandbox.SessionSpec` 的设置
- `sandbox` 能力必须被 daemon 声明：
  - 首选：在 runtime 侧引入 sandbox driver / 配置，让 `capabilities()` 真实包含 `sandbox`；
  - 或最小修复：设置 `LEVIER_RUNTIME_CAPABILITIES=sandbox`，但要确认它不会覆盖 `checkpoint/waiting/session` 的派生能力。
- 增加一个“容器 Hello 契约测试”：用真实镜像启动，断言 Hello 的 `daemon_id`、`runtime_name`、`capabilities` 与 run 请求匹配。

**验收**

```sh
# 真实容器启动后，控制面收到 Hello：
#   instance_id = sandbox-<run_id>
#   runtime_name = run.RuntimeName
#   capabilities 包含 sandbox
# 并且 run 不再停留在 queued/assigned。
```

- 单测：`TestSandboxContainerEnvContract`。
- 真实 Docker：`TestSandboxLiveHelloAndTerminal`（见 P1-3）。

**涉及**

`internal/controlplane/control/sandbox_launch.go`、`execution/runtime_sdk/src/levier_runtime/config.py`、`execution/runtime_sdk/src/levier_runtime/react/agent.py`、`execution/react_runtime/react.example.yaml`。

---

### P0-3 Docker API 版本过旧

**现象**

默认客户端请求 `/v1.43`，Docker 29.1.3 返回：

```text
client version 1.43 is too old. Minimum supported API version is 1.44
```

显式使用 `APIVersion: "v1.44"` 时，真实 launch / inspect / stop 通过。

**修复**

- `NewDockerProvider` 先 `GET /version`（不带版本前缀）读取 `ApiVersion`；使用服务端版本，或在客户端支持范围内取兼容值。
- 协商失败时回退到 `v1.44`，并保留 `DockerConfig.APIVersion` 覆盖。
- 把协商结果缓存到 provider，避免每次请求都探测。

**验收**

```sh
LEVIER_DOCKER_TEST_IMAGE=<长驻镜像> \
  go test ./internal/runtime/sandbox -run TestDockerProviderLiveLaunchAndStop -count=1 -v
```

不再需要手动设置 `APIVersion`。

- 假引擎测试：`GET /version` 返回 1.44 / 1.43 / 非法值三种路径。
- 真实 Docker 29 测试进入可选 CI。

**涉及**

`internal/runtime/sandbox/docker.go`、`docker_test.go`、`acceptance_live_test.go`。

---

### P0-4 会话卷不可写

**现象**

容器以 `65534:65534` 运行，命名卷 `levier_sessions:/sessions` 由 root 拥有，写入失败：

```text
uid=65534(nobody) gid=65534(nobody)
touch: /sessions/x: Permission denied
```

确定性测试只检查挂载和环境变量，没有真实写入，因此没有暴露这个问题。真实场景 2（换容器记得上一轮）和场景 3（waiting/resume）会失败。

**修复选项（任选其一，优先 1）**

1. 启动 runtime 前跑一次性 init：以 root 对该 session 的子目录 `chown 65534:65534`，或 `mkdir -p /sessions/<session_id> && chown`。
2. 使用宿主机路径挂载，并在宿主侧准备正确的 ownership。
3. 使用 `--userns` / 镜像内 entrypoint 做权限修复。
4. 不使用命名卷，改为控制面管理的存储（不推荐，破坏“容器可丢弃”）。

**验收**

```sh
# 真实 Docker：
# 1) 启动容器 A，写入 /sessions/<session_id>/state
# 2) 销毁 A，启动容器 B（同一卷、同一路径）
# 3) B 能读回 A 写入的内容
```

- 真实 Docker 测试覆盖场景 2 / 3。
- 容器内 `id` 仍必须是非 root；不允许为了权限退回 root。

**涉及**

`internal/runtime/sandbox/spec.go`、`docker.go`、`internal/controlplane/control/sandbox_launch.go`、真实 Docker 测试。

---

### P0-5 `network=none` 无法回连网关

**现象**

`SessionSpec` 默认 `network=none`；`SandboxLaunchOptions` 没有网络配置。容器即使启动，也无法访问控制面网关，无法完成 Hello / Heartbeat。

`docs/logs/fixes/loop/implementation.md` 已把这条列为未覆盖项。

**修复**

- `SandboxLaunchOptions` 增加 `Network sandbox.NetworkPolicy` 或 `NetworkMode string`。
- 默认使用专用用户定义网络（例如 `levier_sandbox`），控制面/网关加入同一网络。
- 只放行回连网关所需的 egress；不要给容器开放公网。
- `network=none` 保留给不需要回连的单元/隔离测试。
- 在 `levier.example.yaml` 和 `docs` 中写清楚网络前置条件。

**验收**

```sh
# 真实容器：
#   LEVIER_MIDDLEWARE_ADDRESS 可达
#   Hello 成功
#   收到 TaskAssign 并开始执行
```

- 真实 Docker：`TestSandboxLiveHelloAndTerminal`。
- 负向测试：`network=none` 时 Hello 必须失败，且错误可诊断。

**涉及**

`internal/controlplane/control/sandbox_launch.go`、`internal/runtime/sandbox/spec.go`、`cmd/levier/sandbox.go`、`levier.example.yaml`、`docker-compose.yml`。

---

## 2. P1：合并前应修

### P1-1 Windows 命名管道

**现象**

Docker Desktop 默认 endpoint 是：

```text
npipe:////./pipe/dockerDesktopLinuxEngine
```

`DockerProvider` 只支持 unix / tcp / http；Windows 默认直接失败。验收时用 `alpine/socat` 转 TCP 才继续。

**修复**

- 增加 `npipe://` 支持（Windows build tag + `github.com/Microsoft/go-winio`），或
- 明确声明 sandbox 只支持 Linux 引擎，并在 Windows 文档给出 TCP 代理方案。

**验收**

- Windows 上不设置 `LEVIER_DOCKER_TEST_HOST` 也能跑 live 测试；或
- 文档和启动脚本明确提示“Windows 需要 TCP 代理”，且 `--help` 可发现。

---

### P1-2 容器加固补齐

**现状**

已有：read-only rootfs、非 root（65534）、`/workspace` + `/tmp` tmpfs、`network=none`、内存/CPU/PID 限制。

缺少：

```text
--cap-drop ALL
--security-opt no-new-privileges
--ipc none
```

**修复**

- 加入上述参数，并补充 `RunArgs` 和 `docker inspect` 测试。
- 确认 runtime 不需要额外 capability；如果确实需要，逐项列出并说明原因。

**验收**

```sh
docker inspect <container> \
  --format '{{.HostConfig.CapDrop}} {{.HostConfig.SecurityOpt}} {{.HostConfig.IpcMode}}'
```

输出符合预期；真实容器仍能跑完一个最小 run。

---

### P1-3 真实 Docker E2E 矩阵

**现状**

场景 1–6 是确定性内存引擎；场景 7 只测 `create+start`。真实路径缺少一个完整闭环。

**新增测试**

建议新增 `LEVIER_DOCKER_E2E=1 make sandbox-e2e`，至少覆盖：

1. 容器启动 → Hello → TaskAssign → run 终态 → reaper 删除容器。
2. 两轮 session，中间换容器，第二轮记得第一轮。
3. waiting → 容器销毁 → resume → 新容器继续。
4. 容器内调用 App local 工具，结果回到容器。
5. kill 控制面 → 新 reaper 清理孤儿容器。
6. 冷启动：`docker create+start` 到首个事件的耗时。

**验收**

- Linux + Docker 29 上全绿。
- 失败时输出容器日志、daemon 日志、run timeline。
- CI 可选（需要 Docker），本地可重复。

---

### P1-4 控制面重启后的 launcher 去重

**现象**

`SandboxLauncher.launched` / `containers` 是内存 map。控制面重启后，同一 run 的容器记录丢失，可能重复 launch；旧 token 也随进程丢失。

**修复**

- 启动时按 `levier.managed` + `levier.run` 标签重建容器索引；或
- `EnsureDispatch` 在 claim 前按标签 `Inspect`，发现已有容器则复用。
- 保留 reaper 作为最终兜底。

**验收**

- 控制面在容器启动后、Hello 前重启：不产生第二个容器。
- 旧容器最终被 reaper 清理。

---

## 3. P2：可后续

- **可观测性**：sandbox launch / stop / reap / error 计数，日志带 `run_id`、`container_id`。
- **配置校验**：`levier config check` 校验 sandbox 镜像、网络、资源、API version。
- **文档**：更新 `docs/logs/checklists/SANDBOX_ACCEPTANCE.md`、`docs/specs/ARCHITECTURE.md`、`docs/reference/OPERATIONS_SURFACE.md`、`levier.example.yaml`。
- **控制台联动**：`docs/guides/CONSOLE.md` 的 M6.2 在 P0 修完前只做静态检查降级。
- **清理**：`docker rmi` / volume 清理策略，避免测试镜像和卷堆积。

---

## 4. 建议修复顺序

```text
1. P0-1 生产接线
2. P0-2 env / 能力契约
3. P0-3 API 版本协商
4. P0-4 会话卷权限
5. P0-5 网络回连
6. P1-3 真实 E2E（把 1–5 串起来）
7. P1-1 Windows npipe
8. P1-2 加固
9. P1-4 重启去重
10. P2
```

P0-1 / P0-2 / P0-3 可以一个 PR；P0-4 / P0-5 一个 PR；P1-3 单独一个 PR，作为合并门槛。

---

## 5. 完成标准（重新验收）

全部满足才算“sandbox 可用”：

```text
[x] levier serve 配置 sandbox 后，能真实启动容器
[x] 容器 Hello 的 instance_id / runtime_name / sandbox 能力与 run 匹配
[x] Docker 29 默认可用，无需手动 APIVersion
[x] 非 root 容器能写 /sessions，换容器仍能读回
[x] 容器能回连网关，完成 Hello → TaskAssign → 终态
[x] 场景 1–7 在真实 Docker 上通过（或 7 有明确测量记录）
[x] 容器加固包含 cap-drop / no-new-privileges / ipc none
[x] 控制面重启不产生重复容器，孤儿可回收
[x] go test ./...、Postgres + race、Python session、make lint 全绿
    （Windows 通过含 race；Linux 服务器通过 lint/go test/Postgres/Python，并另跑 fault matrix 与 Docker E2E）
```

---

## 6. 不在本次范围

- 多租户/多集群 sandbox 调度。
- Kubernetes 路径（ADR-0006 已决定 compose 优先）。
- sandbox 镜像构建流水线。
- 控制台在线编辑与 sandbox 的完整联动（等 P0 完成后再做 M6.2）。

---

## 7. 验收证据附录

```text
分支: feature/fix-20261208-1459-555e24
提交: 95b1162
确定性场景 1–6: PASS
sandbox 包单测: PASS
go test ./...: PASS
Postgres 集成 + race: PASS
Python session: 13 PASS
真实 Docker + API v1.44: launch/inspect/stop PASS
真实 Docker 默认 v1.43: FAIL（client version too old）
Windows 默认 npipe: FAIL（dial unix /var/run/docker.sock）
/sessions 写入（uid 65534）: FAIL（Permission denied）
```

---

## 8. 验收后补修（2026-12-09）

真实 Docker E2E 发现并修复了一个验收清单外的 bug：

- **现象**：Docker 29 会静默忽略容器创建请求顶层的 `Mounts`，init 容器看不到 `/sessions`，`chown` 报 `No such file or directory` 并以 exit 1 退出；runtime 容器同样没有卷。
- **修复**：把 `Spec.Mounts` 和 session init 的挂载移到 `HostConfig.Mounts`，并更新单测断言。
- **复验**：
  - `TestSandboxE2EMatrix`（容器生命周期 / 会话卷跨容器 / 孤儿回收 / 冷启动）PASS
  - `TestDockerProviderLiveSessionVolumeSurvivesContainerSwap` PASS
  - `TestDockerProviderLiveHardening` PASS
  - `TestDockerProviderLiveLaunchAndStop` PASS
  - `TestDockerProviderLiveNetworkNoneCannotReachGateway` PASS（专用网络可达，`none` 不可达）
  - `go test ./...`、Postgres + race PASS
- **完整栈复验**：用 `levier serve` + 由当前分支重建的 `levier-runtime:fix` 镜像 + 临时 PostgreSQL，提交一个 `runtime: "sandbox"` 的 run；`TestSandboxLiveHelloAndTerminal` PASS（容器 Hello、`sandbox` 能力、TaskAssign、终态）。
- **镜像要求**：runtime 镜像必须由当前分支重建；旧镜像不包含 `sandbox_enabled`，不会 advertise `sandbox`。
- **测试注意事项**：该用例按 `sandbox-<run_id>` 找 daemon；如果已有其他 sandbox daemon 在线，scheduler 可能把 run 分给它，测试会因 daemon id 不是新 run 的而失败。完整栈复验应在没有其他 sandbox daemon 的干净状态跑，或把用例改为读取 `assigned_daemon_id`。
