<!-- Levier — Sandbox 路径实现记录（由开发节点 A 覆盖写入）。 -->

# 本轮实现记录

## 步骤

- 编号与标题：**3.1 隔离加固（只读 rootfs、tmpfs 工作区、非 root、内存/CPU/PID 限制、网络白名单）**。
- 状态：**已完成**。依赖 2.2（容器规格）已完成，无阻塞、未跳步；2.3 与 3.1 相互独立，未回改。
- 上一轮反馈：节点因运行器 `exit status 2` 自动打回；工作区 clean、停在 2.3（`2b5ca6e`），本轮据此从 3.1 重新开始，未重复 2.3。

## 做了什么

文档要求：把容器加固到「容器内 `touch /x` 失败；访问非白名单地址被拒」，具体五项：只读 rootfs、tmpfs 工作区、非 root、内存/CPU/PID 限制、网络白名单。2.2 已落地资源限制，本步补齐其余四项并保持资源限制不被绕过。

1. **加固模型（`internal/runtime/sandbox/spec.go`）**：
   - 新增 `Isolation{User, Tmpfs, Network}`、`NetworkPolicy{Mode, Allowlist}`，挂到 `Spec` 与 `Options`。
   - 常量：`WorkspacePath=/workspace`、`TempPath=/tmp`、`DefaultUser=65534:65534`（nobody，非 root）、`NetworkNone=none`；默认 tmpfs 选项 `rw,noexec,nosuid,nodev,size=...`。
   - `isolationWithDefaults` 只补空缺，保留调用方显式覆盖（如更大的 workspace、专用网络）；`SessionSpec` 与 `Spec.withIsolationDefaults` 都走同一函数，因此**手工构造的 `Spec` 也会被补上加固**，不能靠留零值创建未加固容器。
   - 只读 rootfs 不提供关闭开关：`RunArgs` 与 Docker create 一律 `--read-only` / `ReadonlyRootfs=true`，从构造上就写不进去。
2. **校验不变量（`Isolation.validate`）**：非 root（拒绝 `0`/`0:0`/`root`/空）、必须存在 `/workspace` tmpfs、tmpfs 路径必须是非根绝对路径、网络模式必填；allowlist 条目必须是 `host[:port]`（拒绝带 scheme、路径、空白）；**非空 allowlist 只允许配在专用用户自定义网络上**（`none/host/bridge/default/nat` 一律拒绝），避免“写了白名单而网络其实全放开”的假安全感。
3. **Docker create 请求（`internal/runtime/sandbox/docker.go`）**：`Config` 增加 `User`、`WorkingDir=/workspace`；`HostConfig` 增加 `ReadonlyRootfs=true`、`Tmpfs`、`NetworkMode`；仍携带 2.2 的 `Memory/NanoCpus/PidsLimit`。`Launch` 在 `Validate` 前先补 `withIsolationDefaults`，校验后再补资源默认值，保持“负资源值仍报错”的原行为。
4. **`docker run` 等价参数（`Spec.RunArgs`）**：追加 `--read-only`、`--user`、`--workdir /workspace`、`--tmpfs <path>:<opts>`、`--network <mode>`，与 API 请求表达同一份加固，供非 API 调用方复用。

本步只补齐 3.1 的空缺：未做 3.2 验收矩阵，未改动 1.x/2.x 的既有语义。

## 改动文件

- `internal/runtime/sandbox/spec.go` — `NetworkPolicy`/`Isolation` 类型、加固常量、`isolationWithDefaults`、`Isolation.validate` 与非 root/allowlist 辅助校验；`RunArgs` 下发加固参数。
- `internal/runtime/sandbox/docker.go` — create 请求新增 `User`/`WorkingDir`/`ReadonlyRootfs`/`Tmpfs`/`NetworkMode`；`Launch` 先补隔离默认值再校验。
- `internal/runtime/sandbox/spec_test.go` — 默认加固、调用方覆盖、非法隔离（root/缺 workspace/相对或根 tmpfs/空网络/非法 allowlist）、`RunArgs` 加固参数、合法专用网络 allowlist 用例。
- `internal/runtime/sandbox/docker_test.go` — create 请求断言非 root、只读 rootfs、workspace tmpfs、network none；直接构造 `Spec` 也必须被加固。
- `docs/loop/progress.md` — 勾选 3.1 并写摘要。
- `docs/loop/implementation.md` — 本文件，覆盖写入。

未改 `docs/SANDBOX_PATH.md`、`docs/CODE_STYLE.md`、`docs/adr`；未改 `go.mod`/`go.sum`，未新增依赖。

## 关键设计取舍

- **加固是默认且不可关闭，而不是可选项**：只读 rootfs 在渲染层写死；user/tmpfs/network 只在零值时补默认，保留显式非 root 覆盖。这样“忘记配置”得到的是安全态，而不是裸容器。
- **网络白名单交由专用网络执行，容器规格只做契约与校验**：Docker Engine 本身不支持逐容器 egress 过滤，因此不假装在容器内拦截。缺省 `none` 直接拒绝所有出站（最安全）；需要回连网关时，调用方给 `NetworkPolicy{Mode: "<专用网络>", Allowlist: [...]}`，由该网络的 egress 规则执行白名单。`validate` 拒绝“有 allowlist 却挂在 `none/bridge/host` 上”的不一致配置，防止误以为已受控。
- **非 root 用 uid:gid 而非用户名**：`65534:65534` 不依赖镜像内的 `/etc/passwd`，任何镜像都能生效；`/workspace` 作为 `WorkingDir`，写入落在 tmpfs 而非只读层。
- **不引入 CapDrop/SecurityOpt 等额外手段**：严格对齐文档五项，避免超出本步范围或引入可能破坏运行时的策略；如需进一步加强应在后续明确立项。
- **复用 2.2 的资源默认值路径**：内存/CPU/PID 仍由 `withDefaults`/`withResourceDefaults` 保证，未改数值与语义。

## 验证命令与结果

环境：`go version go1.27.4 linux/amd64`；本沙箱**无 `make`、无 `docker`/`docker compose`**，按 Makefile 等价目标直接执行（`GOPROXY=https://goproxy.cn,direct`，`GOSUMDB=off`）。

- `gofmt -l internal/runtime/sandbox` → 无输出。
- `go build ./...` → EXIT 0。
- `go vet ./...` → EXIT 0。
- `go test ./internal/runtime/sandbox -count=1` → `ok`；新增 `TestSessionSpecHardensByDefault`、`TestSessionSpecKeepsCallerIsolationOverrides`、`TestValidateRejectsUnsafeIsolation`、`TestRunArgsRenderIsolation` 及扩充后的 Docker create 断言全部 PASS。
- `go test ./... -count=1` → 仅 `cmd/levier` 两例失败：
  `TestStackUpDryRunFromOutsideRepository`、`TestUpDryRunStartsCoreServices`，stderr 均为
  `docker compose is not installed or not on PATH`；属本沙箱无 docker compose 的环境限制，
  与本步无关，其余包全 `ok`（含 `internal/runtime/sandbox`、`internal/controlplane/control`）。
- `bash tests/checks/check_structure.sh` → `structure check: OK (16 units, 7 rules)`。
- `bash tests/checks/check_deps.sh` → `dependency check: OK (9 packages with rules, 35 packages scanned)`。

## 遗留风险

- **未在真实 Docker 上验证隔离效果**：`touch /x` 失败、非白名单地址被拒属于 3.2 验收矩阵的真机场景；本步只保证规格正确下发，假引擎用例断言的是请求形状而非引擎实际执行。
- **网络白名单依赖外部专用网络**：Docker 不提供容器级 egress ACL，白名单真正生效需要部署侧预建带过滤规则的用户自定义网络；缺省 `none` 会让容器完全无网络，接回网关前必须由装配方提供该网络（属 3.2/装配阶段）。
- **非 root + 会话卷权限**：`/sessions` 由 uid 65534 写入，若宿主卷属主不是该 uid 可能写失败；需镜像或卷初始化配合，未在本步处理。
- **只读 rootfs 对镜像的要求**：运行时若需写 `/var`、`~/.cache` 等只读层之外的路径会失败；已提供 `/tmp` 与 `/workspace` tmpfs，但 HOME/缓存路径需装配方设定。
- **tmpfs 尺寸为默认值**：256m workspace / 64m /tmp 可能不适合大产物 run，调用方可显式覆盖，装配时应按需配置。
