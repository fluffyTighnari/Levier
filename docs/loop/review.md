VERDICT: PASS

# 审查报告 — P0-4 会话卷不可写

审查对象：`P0-4 会话卷不可写`（修复清单 `docs/SANDBOX_FIXES.md`）
审查提交：`186d11c fix(sandbox): make the session volume writable for the non-root runtime`（工作区仅剩 `docs/loop/*` 交接文档改动，产品代码 clean，未 push，符合预期）
独立审查员：B（只审查本条目，不修改产品代码；仅覆盖本文件）

## 结论摘要

P0-4 的「修复」「验收」「涉及」逐项达成：`Launch` 在创建运行容器前调用 `ensureSessionVolumeWritable`，用同一镜像、同一会话卷创建一次性 `0:0` init 容器执行 `chown -R -- <runtime user> /sessions`，以 `/wait` 读取退出码，非 0 即以 `sandbox: initialize session volume: ...` 中止且不创建运行容器；运行容器仍为 `65534:65534` 且 `Validate` 继续拒绝 root。init 容器只读 rootfs、`network=none`，带 `levier.managed=sandbox` 与 run/session 标签，正常路径 wait+delete 回收。假引擎测试确定性覆盖 init 以 root 运行、chown 目标、同卷挂载、只读/无网、可回收标签、失败中止、运行容器非 root；另有 opt-in 真实 Docker 跨容器读写用例，本沙箱无 Docker 已 SKIP。构建、vet、定向与全量 Go 测试通过（仅剩两个与 docker compose 缺失相关的既有环境失败）。无越界改动，判 PASS。

## 逐条核对表

| 文档要求 | 是否满足 | 证据 |
| --- | --- | --- |
| 修复方案 1（首选）：启动 runtime 前跑一次性 root init，对 session 目录 `chown` 到运行用户 | 满足 | `docker.go:179-192` `Launch` 在 `createAndStart` 前调用 `ensureSessionVolumeWritable`；`docker.go:232-276` 用 `User: InitUser("0:0")` 的 init 容器执行 `chown -R -- "$0" "$1"`（用户/路径以 `sh -c` 位置参数传入，避免拼接）；`spec.go:55` `InitUser="0:0"` |
| 只处理会话卷（`/sessions`），不误伤其它挂载 | 满足 | `spec.go:119-127` `Spec.SessionMount()` 仅返回 `Target==SessionPath` 的挂载；`docker.go:233-239` 无会话挂载即直接返回、不跑 init |
| init 用同一镜像、同一会话卷，rootfs 只读、无网络 | 满足 | `docker.go:241-260`：`Image: spec.Image`、`Mounts` 复用 `mount` 的 Type/Source/Target、`ReadonlyRootfs: true`、`NetworkMode: NetworkNone`；测试断言见 `docker_test.go:291-338` |
| init 结束后等待退出码，失败即中止且不启动 runtime | 满足 | `docker.go:262-276` `createAndStart`→`waitContainer`（POST `/containers/{id}/wait`，`docker.go:291-309`）读取 `StatusCode`，非 0 返回错误；测试 `TestDockerProviderAbortsLaunchWhenSessionInitFails`（`docker_test.go:340-364`）断言失败时不创建运行容器 |
| init 容器可被 reaper 回收（崩溃兜底） | 满足 | `docker.go:280-289` `sessionInitLabels` 写入 `levier.managed=sandbox` 及 run/session 标签；`docker.go:265` `defer p.removeBestEffort(id)` 正常路径回收；测试断言标签 `docker_test.go:321-325` |
| 容器内仍为非 root，不允许为权限退回 root | 满足 | 运行容器 `User` 取 `spec.Isolation.User`（默认 `DefaultUser=65534:65534`，`spec.go`、`withIsolationDefaults`），init 的 root 仅在独立一次性容器；测试断言 `mainCreated.User == DefaultUser`（`docker_test.go:327-329`）；`Validate` 继续拒绝 root 运行时 |
| 验收场景 2/3：容器 A 写 `/sessions/<session>/state`，销毁后容器 B 同卷同路径读回 | 部分满足（opt-in 真实引擎，待 CI） | 新增 `session_live_test.go:23-69` `TestDockerProviderLiveSessionVolumeSurvivesContainerSwap`：Launch 触发 init→Stop，再以 `DefaultUser` 探针 A 写、探针 B 读回；本沙箱无 Docker，`SKIP`（仅需 `LEVIER_DOCKER_TEST_IMAGE`） |
| 真实 Docker 测试覆盖验收场景 | 存在，opt-in 跳过，真实引擎待 CI 验证 | `session_live_test.go:23`；`go test ... -run TestDockerProviderLiveSessionVolumeSurvivesContainerSwap` 输出 SKIP |
| 涉及 `spec.go` / `docker.go` | 满足 | `spec.go` 新增 `InitUser`、`SessionMount`；`docker.go` 新增 init/createAndStart/waitContainer/labels 与 `Entrypoint` 字段 |
| 涉及 `internal/controlplane/control/sandbox_launch.go` | 无需改动（合理） | 会话卷挂载与 `DefaultUser` 已由 `SessionSpec`/`Launch` 统一提供，`sandbox_launch.go` 经 `SessionSpec` 自动继承，无需改动；功能核对无缺口 |
| 涉及「真实 Docker 测试」 | 满足 | 新增 `session_live_test.go` 并纳入 opt-in 用例 |

## 越界与规范检查

- 未改动 `docs/SANDBOX_FIXES.md`、`docs/SANDBOX_PATH.md`、`docs/CODE_STYLE.md`、`docs/adr`（`git diff d51f0b8 186d11c --stat --` 上述路径为空）。
- `docs/loop/progress.md` 仅把 P0-4 由 `[ ]` 勾为 `[x]`，其余条目保持未完成；`docs/loop/implementation.md` 改写为 P0-4，描述与实际代码基本一致。
- 未顺带实现 P0-5/P1 等其它条目；未新增依赖（`go.mod`/`go.sum` 未变，仅复用既有标准库）。
- init 命令以 `sh -c` 位置参数传递用户与路径，未拼接 shell 字符串；`gofmt -l internal/runtime/sandbox` 无输出，`go vet` 通过。

## 执行命令与结果

```sh
gofmt -l internal/runtime/sandbox                         # 无输出，PASS
go build ./...                                            # 退出 0，PASS
go vet ./internal/runtime/sandbox ./internal/controlplane/control ./cmd/levier  # 退出 0，PASS
go test ./internal/runtime/sandbox ./internal/controlplane/control -count=1     # 两包 ok，PASS
go test ./internal/runtime/sandbox -count=1 -v \
  -run 'ChownsSessionVolumeBeforeLaunch|AbortsLaunchWhenSessionInitFails|LaunchStartsAndStopRemoves|LaunchCleansUpWhenStartFails|LiveSessionVolumeSurvivesContainerSwap'
# TestDockerProviderLiveSessionVolumeSurvivesContainerSwap SKIP（未设 LEVIER_DOCKER_TEST_IMAGE，本沙箱无 docker）
# 其余全部 PASS
go test ./... -count=1                                    # FAIL 仅 cmd/levier 两个 dry-run 用例
#   TestStackUpDryRunFromOutsideRepository / TestUpDryRunStartsCoreServices
#   原因：stack/up: docker compose is not installed or not on PATH（环境缺 docker compose，既有失败，与 P0-4 无关）
```

环境说明：当前沙箱无 `make`、无 `docker`。P0-4 的锁定顺序/所有权参数/失败中止/非 root 由假引擎确定性覆盖；真实 Docker 的 `/wait`、`chown -R` 与跨容器卷读写**真实引擎待 CI 验证**（`TestDockerProviderLiveSessionVolumeSurvivesContainerSwap`，需 `LEVIER_DOCKER_TEST_IMAGE`）。

## 必须修复项

无。

## 可选建议（不阻塞）

- `docs/loop/implementation.md` 称 `dockerCreateRequest` 增加 `Entrypoint`/`Cmd`，实际仅新增 `Entrypoint`（`Cmd` 只出现在测试解码结构里）。当前 init 未清空镜像 Cmd，`sh -c` 会把镜像 Cmd 当作多余位置参数而忽略，功能无影响；建议后续把该句改为只提 `Entrypoint`，或显式清空 init 的 `Cmd` 以避免对镜像 CMD 的隐含依赖。
- init 每次 Launch 对整个 `/sessions` 递归 `chown -R`；会话较多时开销随卷增长，可后续收敛为仅初始化 `<SessionPath>/<session_id>` 子目录（文档方案 1 的另一种写法），非功能问题。
