# P1-1 Windows 命名管道

## 改动文件

- `internal/runtime/sandbox/docker.go`
  - `DockerConfig.Host` 文档补充 `npipe://`；`dockerEndpoint` 识别（大小写不敏感的）`npipe://` 并交给平台实现。
  - 空 Host 的默认值从硬编码 unix socket 改为 `defaultDockerHost()`，由平台文件决定。
- `internal/runtime/sandbox/docker_npipe.go`（新增）
  - `namedPipePath` 把 Docker 的 `npipe:////./pipe/dockerDesktopLinuxEngine`（以及反斜杠/短写形式）规范化为 winio 需要的 `\\.\pipe\...`；拒绝空路径和 `pipe\` 命名空间之外的路径。
- `internal/runtime/sandbox/docker_npipe_windows.go`（新增，`//go:build windows`）
  - 用 `github.com/Microsoft/go-winio` 的 `DialPipeContext` 构造 `http.Transport`，超时 30s；Windows 默认 endpoint 为 Docker Desktop 的 `npipe:////./pipe/dockerDesktopLinuxEngine`（Windows-containers 引擎可用显式 Host 覆盖）。
- `internal/runtime/sandbox/docker_npipe_other.go`（新增，`//go:build !windows`）
  - 非 Windows 上 `npipe://` 返回可诊断错误，给出 `socat` TCP 代理示例并指向 `LEVIER_SANDBOX_DOCKER_HOST`；默认 endpoint 仍是 `unix:///var/run/docker.sock`。
- 测试：
  - `docker_npipe_test.go`：URL/短写/反斜杠/大小写与非法路径的 `namedPipePath` 表驱动用例。
  - `docker_npipe_other_test.go`：非 Windows 下 `NewDockerProvider(npipe)` 返回含 “Windows host / TCP / LEVIER_SANDBOX_DOCKER_HOST” 的错误；默认 endpoint 为 unix socket。
  - `docker_default_windows_test.go`：Windows 下默认 endpoint 为 Docker Desktop 管道且能生成 npipe transport。
- `go.mod` / `go.sum`：新增直接依赖 `github.com/Microsoft/go-winio v0.6.2`（仅在 Windows build 中导入）。
- `internal/platform/config/config.go`、`levier.example.yaml`、`docs/OPERATIONS_SURFACE.md`
  - 说明 `docker_host` 支持 `npipe://`、Windows 默认管道、非 Windows 需 TCP 代理。

## 关键取舍

- 采用文档首选方案：真实支持 `npipe://`（Windows build tag + go-winio），而不是只在文档里要求 Windows 用户另起 TCP 代理。
- 非 Windows 构建不引入 winio 代码，只保留同一函数签名的可诊断错误，避免 Linux/macOS 二进制体积与依赖行为变化。
- Windows 默认直接使用 Docker Desktop 的 Linux-engine 管道，因此现有 live 用例只设 `LEVIER_DOCKER_TEST_IMAGE`、不设 `LEVIER_DOCKER_TEST_HOST` 也能找到引擎；Windows-containers 或其他 pipe 名通过 `docker_host`/`DOCKER_HOST` 覆盖。

## 验证命令与结果

```sh
gofmt -l internal/runtime/sandbox internal/platform/config cmd/levier   # 无输出，PASS
go build ./...                                                          # 退出 0，PASS
go vet ./internal/runtime/sandbox ./internal/platform/config ./cmd/levier # 退出 0，PASS
go test ./internal/runtime/sandbox ./internal/platform/config -count=1   # ok，PASS
GOOS=windows GOARCH=amd64 go build ./internal/runtime/sandbox ./cmd/levier # 退出 0，PASS
GOOS=windows GOARCH=amd64 go test -c ./internal/runtime/sandbox -o /tmp/sandbox_test.exe # 退出 0，PASS（仅交叉编译）
go test ./... -count=1  # 仅 TestStackUpDryRunFromOutsideRepository / TestUpDryRunStartsCoreServices 失败：本沙箱无 docker compose，既有环境问题，与 P1-1 无关；其余包 ok
```

定向用例：`TestNamedPipePath`、`TestDockerProviderRejectsNamedPipeOffWindows`、`TestDefaultDockerHostOffWindowsIsUnixSocket`、`TestDockerProviderEndpointForms` 全部 PASS。

## 遗留风险

- 当前沙箱是 Linux 且无 Docker/Windows，真实 Windows + Docker Desktop 的 pipe 连接与 live 测试未在本轮实际执行；已用 Windows 交叉编译和 Windows-tagged 单测保证可构建，真实引擎结果待 Windows CI 验证。
- Windows 默认管道名按 Docker Desktop Linux 引擎；使用 Windows-containers 引擎或自定义 pipe 的用户需显式设置 `sandbox.docker_host`（文档已说明）。
