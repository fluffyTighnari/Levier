# P0-4 会话卷不可写

## 改动文件

- `internal/runtime/sandbox/spec.go`
  - 新增 `InitUser = "0:0"`：仅用于一次性会话卷初始化容器，运行容器仍使用 `DefaultUser`，`Validate` 继续拒绝 root 运行时。
  - 新增 `Spec.SessionMount()`：定位挂载到 `/sessions` 的会话卷，初始化器据此只处理会话卷。
- `internal/runtime/sandbox/docker.go`
  - `Launch` 在创建运行容器前调用 `ensureSessionVolumeWritable`：用同一镜像、同一会话卷创建一次性 root init 容器，执行 `chown -R -- <runtime user> /sessions`，等待退出码为 0 后再启动 runtime。
  - 抽出 `createAndStart` 复用 create+start 错误清理；新增 `waitContainer` 调用 Docker `/wait` 读取 init 退出码；init 失败会以 `sandbox: initialize session volume: ...` 中止 Launch，绝不启动 root 运行时。
  - init 容器只读 rootfs、`network=none`、携带 `levier.managed=sandbox` 与 run/session 标签，控制面崩溃时仍可被 reaper 发现回收；正常路径结束后立即删除。
  - `dockerCreateRequest` 增加 `Entrypoint`/`Cmd`，仅 init 容器覆盖 entrypoint；运维容器不覆盖镜像入口。
- `internal/runtime/sandbox/docker_test.go`
  - 假引擎支持 init 容器的 create/start/wait/delete，并更新调用序列断言。
  - 新增 `TestDockerProviderChownsSessionVolumeBeforeLaunch`：断言 init 以 root 运行、命令 chown 到运行用户、挂载同一会话卷、只读 rootfs/无网络、带可回收标签，且运行时容器仍非 root 且不覆盖 entrypoint。
  - 新增 `TestDockerProviderAbortsLaunchWhenSessionInitFails`：init 退出码非 0 时不创建运行容器。
- `internal/runtime/sandbox/session_live_test.go`
  - 新增 opt-in `TestDockerProviderLiveSessionVolumeSurvivesContainerSwap`：真实 Docker 下先 Launch（触发 init），再以非 root 容器 A 写入 `/sessions/<session>/state`，销毁后由新容器 B 读回，覆盖验收场景 2/3。

## 关键取舍

- 采用文档首选方案 1（一次性 init chown），没有改宿主路径或退回 root：命名卷由引擎 root 创建，先以 root 修正所有权，runtime 仍以 `65534:65534` 运行。
- init 与 runtime 使用同一镜像，依赖镜像自带 `/bin/sh`（Python runtime 镜像均满足）；用户和路径以 `sh -c` 位置参数传递，不拼接 shell 字符串，避免注入。
- 每次 Launch 都执行 init，未做跨进程缓存：命令幂等，体积小，避免卷被外部重建后跳过修正；代价是每次冷启动多一个短命容器。
- 不使用 AutoRemove，改用显式 wait+delete，避免极短命 init 在 `wait` 前被自动删除的竞态；崩溃残留由 managed 标签交给 reaper 兜底。

## 验证命令与结果

```sh
gofmt -l internal/runtime/sandbox   # 无输出，PASS
go build ./...                      # 退出 0，PASS
go vet ./internal/runtime/sandbox ./internal/controlplane/control ./cmd/levier  # 退出 0，PASS
go test ./internal/runtime/sandbox -count=1                     # ok，PASS
go test ./internal/controlplane/control -count=1                # ok，PASS
go test ./... -count=1              # 仅 cmd/levier 两个 dry-run 用例失败（环境缺 docker compose，既有问题，与 P0-4 无关）
```

当前沙箱无 Docker，无法执行 `TestDockerProviderLiveSessionVolumeSurvivesContainerSwap`（需 `LEVIER_DOCKER_TEST_IMAGE`）。确定性假引擎已覆盖 init 顺序、所有权参数、失败中止和运行时非 root；真实 Docker 的跨容器会话读写待 CI 用真实引擎验证。

## 遗留风险

- 真实 Docker 的 `/wait`、`chown -R` 与卷跨容器读写仅在 CI 真实引擎可用时验证；本沙箱用假引擎覆盖协议与错误路径。
- init 依赖镜像内 `/bin/sh`；若使用无 shell 的最小镜像作为 sandbox runtime，需要改用带 shell 的镜像或提供独立 init 镜像。
- 跨容器会话读写仍依赖同一命名卷 `levier_sessions` 与稳定 `LEVIER_SESSION_PATH=/sessions`（P0-5 网络回连后才能在真实栈跑通完整场景）。
