<!-- Levier — Sandbox 路径实现记录（由开发节点 A 覆盖写入）。 -->

# 本轮实现记录

## 步骤

- 编号与标题：**2.1 Docker API 客户端**（unix socket，或代理 socket）。
- 状态：**已完成**。依赖 1.1（`SandboxProvider` 接口）已完成，无阻塞、未跳步。

## 做了什么

新增一个直接讲 Docker Engine HTTP API 的 `SandboxProvider` 实现，覆盖
「创建并启动一个容器、停掉它、读取它的状态」三件事：

1. **`sandbox.DockerProvider`**（`internal/runtime/sandbox/docker.go`）：
   - `NewDockerProvider(DockerConfig)` 解析 endpoint。支持 `unix:///path/to.sock`、
     裸 socket 路径、`tcp://host:port`、`http(s)://host:port`；`Host` 为空时回落
     `DOCKER_HOST`，再回落 `/var/run/docker.sock`。unix socket 通过自定义
     `http.Transport.DialContext` 走 `unix` 网络，因此 docker-socket-proxy 这类
     "在 unix socket 上讲 HTTP" 的代理 socket 也能直接用。
   - `Launch(ctx, spec)`：`POST /containers/create`（Image / Env / Labels / Mounts /
     HostConfig 的 Memory、NanoCpus、PidsLimit，全部来自既有 `sandbox.Spec`）→
     `POST /containers/{id}/start`。create 返回 201、start 返回 204/304 视为成功。
     若 start 失败，用短超时后台 `Stop` 强制删除半创建的容器，避免泄漏。
   - `Stop(ctx, id)`：`DELETE /containers/{id}?force=true`。404 视为成功，重复回收幂等。
   - `Inspect(ctx, id)`：`GET /containers/{id}/json`。404 → `sandbox.ErrNotFound`；
     `State.Running`（或 `State.Status == "running"`）→ `StatusRunning`，否则
     `StatusStopped`。
   - 所有调用先 `Spec.Validate()`；失败不触网。Docker 错误体里的 `message` 提取为
     错误文本，响应体读取上限 1 MiB。
2. **接口归属不引入循环依赖**：`ports` 包 import `sandbox` 取类型，所以 Docker 实现放在
   `sandbox` 包内，靠 Go 的结构化接口满足 `ports.SandboxProvider`；没有让 `sandbox`
   反向 import `ports`。测试里用 `var _ ports.SandboxProvider = (*sandbox.DockerProvider)(nil)`
   做编译期断言。
3. **不新增依赖**：只用标准库 `net/http`、`net`、`encoding/json`、`net/url` 等，
   `go.mod`/`go.sum` 未改。
4. **测试**（`internal/runtime/sandbox/docker_test.go`，外部测试包）：
   - 用一个假 Docker Engine（`httptest`）验证 create 请求体：镜像、会话 env
     （`LEVIER_SESSION_STORE=file`、`LEVIER_SESSION_PATH=/sessions`）、daemon env、
     会话卷 `/sessions`、run/session 标签、默认内存/CPU/PID 限制；
   - 验证 create → start → inspect(running) → delete(force=true) → inspect(ErrNotFound)
     的完整调用序列；
   - Stop 对 404 幂等；start 失败时强制删除；非法 spec 不触网；exited 映射为 stopped；
     endpoint 解析的合法/非法形式。
   - 另有一个真实引擎用例 `TestDockerProviderLiveLaunchAndStop`，仅在设置
     `LEVIER_DOCKER_TEST_IMAGE` 时执行；本环境无 docker，默认 SKIP。

本步只做 Docker API 客户端本身；未把 Provider 接进 `cmd/levier` 的 Control 构造
（那是 2.2/2.3 接线与配置的范畴），未实现容器规格新字段（2.2）、未做终态回收/孤儿清理（2.3）。

## 改动文件

- `internal/runtime/sandbox/docker.go`（新增）— `DockerProvider`：endpoint 解析、
  create/start、force remove、inspect、错误映射。
- `internal/runtime/sandbox/docker_test.go`（新增）— 假 Docker Engine 单测 + 可选真实引擎用例
  + `ports.SandboxProvider` 编译期断言。
- `internal/runtime/sandbox/doc.go` — 包注释补充 Docker client 职责。
- `internal/runtime/ports/sandbox.go` — 仅更新注释，指向 `sandbox.DockerProvider`。
- `docs/loop/progress.md` — 勾选 2.1 并写摘要。

未改 `docs/SANDBOX_PATH.md`、`docs/CODE_STYLE.md`、`go.mod`/`go.sum`。

## 关键设计取舍

- **标准库 HTTP，而不是 Docker SDK**：Docker Engine API 就是 HTTP；用标准库避免引入
  新的 Go 依赖，也天然支持 unix / 代理 socket（自定义 dialer）与 tcp/http。请求体只覆盖
  规格需要的字段。
- **实现放在 `sandbox` 包、靠结构化接口满足 ports**：`ports` 已经 import `sandbox`；
  把实现放回 `ports` 会反向依赖或造成循环，因此让 `DockerProvider` 的签名直接使用
  `sandbox.Spec`/`sandbox.Instance`，不需要 import `ports`。
- **create 与 start 合成一次 Launch**：`SandboxProvider` 的边界是"起一个可用容器"，
  调用方不应自己再发 start；失败时立即清理，保持"launch 失败不留半成品"。
- **Stop 强制删除且 404 幂等**：容器是 disposable 的，回收必须可重复调用；2.3 的
  终态回收会依赖这个性质。
- **固定的默认 API 版本 `v1.43`，可覆盖**：不额外实现版本协商；需要旧/新引擎时用
  `DockerConfig.APIVersion` 指定。

## 验证命令与结果

环境：`go version go1.27.4 linux/amd64`；本环境**无 `make`、无 `docker`/`docker compose`**，
按 Makefile 等价目标直接执行。

- `gofmt -l $(git ls-files '*.go' | grep -v '^gen/')` → 无输出。
- `go build ./...` → EXIT 0。
- `go vet ./...` → EXIT 0。
- `go test ./internal/runtime/sandbox/ -count=1 -v` → 既有 spec 用例 + 新增 Docker 用例全部 PASS；
  `TestDockerProviderLiveLaunchAndStop` 因未设置 `LEVIER_DOCKER_TEST_IMAGE` 而 SKIP。
- `go test ./... -count=1` → 仅 `cmd/levier` 两例失败：
  `TestStackUpDryRunFromOutsideRepository`、`TestUpDryRunStartsCoreServices`，stderr 均为
  `docker compose is not installed or not on PATH`；属本沙箱无 docker compose 的环境限制，
  与本步无关，其余包全 `ok`。
- `bash tests/checks/check_structure.sh` → `structure check: OK (16 units, 7 rules)`。
- `bash tests/checks/check_deps.sh` → `dependency check: OK (9 packages with rules, 35 packages scanned)`。

## 遗留风险

- **真实引擎未在本环境验证**："能起一个容器、能停掉"在协议层由假引擎用例完整覆盖；
  真实容器用例已写好但需在有 Docker 的机器上设置 `LEVIER_DOCKER_TEST_IMAGE` 才运行。
- **不拉取镜像**：`containers/create` 要求镜像已在宿主上；缺失时返回引擎错误。镜像拉取
  不在 2.1 的「做什么」内。
- **未接入 `cmd/levier`**：本步只提供 Provider；实际构造 `SandboxLauncher` + Provider 需要
  沙箱镜像/网关地址/凭据等配置，属后续接线。
- **API 版本固定默认 `v1.43`**：较旧引擎需显式设置 `DockerConfig.APIVersion`；未做自动协商。
- **未设置容器名**：依赖镜像、标签与运行参数；命名与按标签回收留给 2.3。
- **`Spec` 暂无 Command 字段**：live 用例要求所选镜像自身能保持运行；否则容器会立即退出，
  但 Launch/Stop 仍成功。
- **`docs/loop/progress.md` 中 2.2 一行仍为未勾选**：2.2 的 `SessionSpec` 代码来自更早的
  提交（`621d68c`）并被 1.3 复用，但本步按"只推进一个步骤"不修改其状态。
