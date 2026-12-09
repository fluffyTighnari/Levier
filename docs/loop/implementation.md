# P0-3 Docker API 版本过旧

## 改动文件

- `internal/runtime/sandbox/docker.go`
  - `DockerProvider` 增加 `apiVersion` 字段，`baseURL` 改为不带版本段的引擎根地址，所有请求在 `do()` 中拼接 `/<apiVersion>`。
  - `NewDockerProvider` 在未显式配置 `DockerConfig.APIVersion` 时，用 10s 超时的 `GET /version`（不带版本前缀）读取服务端 `ApiVersion`，协商一次并缓存到 provider；不再每个请求探测。
  - 协商规则：显式 `APIVersion` 优先（不探测）；服务端版本可解析且在客户端支持范围内则直接使用；高于客户端上限（`v1.44`）时封顶；非法/非 200/传输失败/超时统一回退到 `v1.44`。
  - `defaultDockerAPIVersion` 从旧的 `v1.43` 上调为 `v1.44`（Docker 29 最低支持版本），新增 `maxDockerAPIVersion = v1.44` 与 `dockerVersionProbeTimeout`。
- `internal/runtime/sandbox/docker_test.go`
  - fake engine 增加 `GET /version` 响应，路径断言更新到 `v1.44`，调用序列计入一次性版本探测。
  - 新增 `TestDockerProviderNegotiatesAPIVersion`：覆盖服务端 `1.44`、`1.43`、非法值回退、服务端 `1.47` 封顶、显式覆盖跳过探测五种路径。
  - 其余创建 provider 的用例补充 `/version` 处理，避免探测被误判为业务请求。
- `internal/runtime/sandbox/list_test.go`
  - 列表用例响应 `/version` 并更新到 `v1.44` 路径。

## 关键取舍

- 版本探测放在 `NewDockerProvider` 构造期一次性完成并缓存，满足“避免每次请求探测”，失败不阻断构造，让真实生命周期调用暴露可诊断错误。
- 服务端版本仅做上限封顶（不强行抬到 1.44），兼容旧引擎；Docker 29 会返回 1.44+，实际取到 `v1.44`，不再出现 “client version 1.43 is too old”。
- 保留 `DockerConfig.APIVersion` / `LEVIER_SANDBOX_DOCKER_API_VERSION` 覆盖能力，且覆盖时跳过探测，便于固定版本与排障。

## 验证命令与结果

```sh
gofmt -l internal/runtime/sandbox/docker.go internal/runtime/sandbox/docker_test.go internal/runtime/sandbox/list_test.go  # 无输出，PASS
go build ./...                                       # 退出 0，PASS
go vet ./internal/runtime/sandbox ./cmd/levier       # 退出 0，PASS
go test ./internal/runtime/sandbox -count=1          # ok，PASS
go test ./internal/runtime/sandbox ./internal/controlplane/control -count=1  # 两包 ok，PASS
```

当前沙箱无 Docker（`docker` 不可执行、无 `make`），无法运行 `TestDockerProviderLiveLaunchAndStop`（需 `LEVIER_DOCKER_TEST_IMAGE`）。假引擎已覆盖 `GET /version` 的 1.44 / 1.43 / 非法值 / 更高版本封顶 / 显式覆盖路径；真实 Docker 29 的无 `APIVersion` 启动/检视/停止待 CI 用真实引擎验证。

## 遗留风险

- 真实 Docker 29 的协商与 launch/inspect/stop 仅在 CI 真实引擎可用时验证；本沙箱用确定性假引擎覆盖解析与回退逻辑。
- 若未来引擎最低 API 高于 `v1.44`，封顶策略会再次触发 “too old”；届时需上调 `maxDockerAPIVersion` 并回归端到端。
