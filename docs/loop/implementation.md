<!-- Levier — Sandbox 路径实现记录（由开发节点 A 覆盖写入）。 -->

# 本轮实现记录

## 步骤

- 编号与标题：**2.2 容器规格（卷 / env / 限制 / 标签）**。
- 状态：**已完成**。依赖 2.1（Docker API 客户端）与 0.2（会话存储外部化）均已完成，无阻塞、未跳步。

## 做了什么

本步的容器规格骨架在更早的 `621d68c`（`internal/runtime/sandbox/spec.go`）已落地，
本轮把它作为一个完整步骤核对文档要求，并补上文档承诺但实现漏掉的一处契约：

1. **会话卷与 env（既有，核对通过）**：`SessionSpec` 始终挂载宿主命名卷
   `levier_sessions` 到容器 `/sessions`，并强制写入
   `LEVIER_SESSION_STORE=file`、`LEVIER_SESSION_PATH=/sessions`。这两个值从挂载派生，
   调用方传入同名 env 也不能覆盖，避免"告诉容器用一块它没挂的盘"。调用方 env
   （地址、凭据、能力实现参数）原样并入；1.3 的 `SandboxLauncher` 注入
   `LEVIER_DAEMON_ID/TOKEN/GRPC` 后交给 `SessionSpec`。
2. **标签（既有，核对通过）**：`levier.managed=sandbox`、`levier.run=<run>`、
   `levier.session=<session>`，供 2.3 按标签回收。`RunArgs` 同时渲染出文档里的
   `-v levier_sessions:/sessions`、`-e ...`、`--memory/--cpus/--pids-limit`、`--label`。
3. **资源限制默认值（本轮补齐）**：`Resources` 的注释承诺"零值表示用默认"，但此前
   `SessionSpec` 会 `withDefaults`，直接构造 `Spec` 的调用方却能把零值透传给 Docker，
   `omitempty` 后等于**无限制**。本轮新增 `Spec.withResourceDefaults()`：
   - `DockerProvider.Launch` 在 `Validate` 通过后先补默认值再构造 create 请求，
     保证任何入口（不只 `SessionSpec`）都不会创建无限制容器；
   - `RunArgs` 同样按默认值渲染，避免 `docker run` 与 HTTP 客户端两条路径语义分叉。
   负数仍由 `Validate` 先拒绝，默认值只填 `<=0` 的空位。
4. **验证链路**：假 Docker Engine 用例断言 `SessionSpec` 产出的镜像、会话 env、
   会话卷、run/session 标签与默认内存/CPU/PID 限制完整进入 `POST /containers/create`；
   新增用例断言**直接构造的 `Spec`** 在 `Launch` 与 `RunArgs` 下也拿到同样的默认限制。

本步只做容器规格，未做终态回收/孤儿清理（2.3）、未做只读 rootfs/非 root/网络白名单（3.1）。

## 改动文件

- `internal/runtime/sandbox/spec.go` — 新增 `withResourceDefaults()`；`RunArgs` 使用默认资源值渲染限制标志。
- `internal/runtime/sandbox/docker.go` — `Launch` 在 `Validate` 后补资源默认值，杜绝直接 `Spec` 绕过限制。
- `internal/runtime/sandbox/spec_test.go` — 新增 `TestRunArgsAppliesDefaultsForDirectSpec`。
- `internal/runtime/sandbox/docker_test.go` — 新增 `TestDockerProviderAppliesDefaultResourcesToDirectSpec`。
- `docs/loop/progress.md` — 勾选 2.2 并写摘要。

未改 `docs/SANDBOX_PATH.md`、`docs/CODE_STYLE.md`、`go.mod`/`go.sum`；未新增依赖。

## 关键设计取舍

- **默认值下沉到客户端边界，而不是只留在 `SessionSpec`**：`Resources` 的零值语义是
  "用默认"，该契约不应依赖调用方恰好走了 `SessionSpec`。在 `Launch`/`RunArgs` 统一补齐，
  让"安全默认"成为规格本身的性质，而不是某个构造函数的副作用。
- **只填零值，不改负值语义**：`Validate` 继续拒绝负数，`withDefaults` 只处理 `<=0`，
  保持"非法输入直接拒绝、缺省输入安全兜底"的清晰分工。
- **规格与客户端解耦保持原样**：`Spec` 仍是纯数据，`SessionSpec` 负责派生会话接线，
  `DockerProvider` 负责传输与兜底；不把会话逻辑塞进 Docker 客户端。

## 验证命令与结果

环境：`go version go1.27.4 linux/amd64`；本环境**无 `make`、无 `docker`/`docker compose`**，
按 Makefile 等价目标直接执行。

- `gofmt -l $(git ls-files '*.go' | grep -v '^gen/')` → 无输出。
- `go build ./...` → EXIT 0。
- `go vet ./...` → EXIT 0。
- `go test ./internal/runtime/sandbox/ -count=1 -v` → 全部 PASS；新增
  `TestRunArgsAppliesDefaultsForDirectSpec`、`TestDockerProviderAppliesDefaultResourcesToDirectSpec`
  通过；`TestDockerProviderLiveLaunchAndStop` 因未设置 `LEVIER_DOCKER_TEST_IMAGE` 而 SKIP。
- `go test ./... -count=1` → 仅 `cmd/levier` 两例失败：
  `TestStackUpDryRunFromOutsideRepository`、`TestUpDryRunStartsCoreServices`，stderr 均为
  `docker compose is not installed or not on PATH`；属本沙箱无 docker compose 的环境限制，
  与本步无关，其余包全 `ok`。
- `bash tests/checks/check_structure.sh` → `structure check: OK (16 units, 7 rules)`。
- `bash tests/checks/check_deps.sh` → `dependency check: OK (9 packages with rules, 35 packages scanned)`。

## 遗留风险

- **真实容器内 `/sessions` 未在本环境实测**："卷挂在 `/sessions`"由 `SessionSpec` 单测与
  假引擎记录的 create 请求（`Mounts[0] = volume levier_sessions -> /sessions`）证明；
  真实容器内写入需在有 Docker 的机器上跑 2.1 的 live 用例 / 3.2 验收矩阵。
- **命名卷需预先存在或由引擎创建**：`containers/create` 引用 `levier_sessions`，Docker 会在
  首次使用时自动创建命名卷；跨主机共享卷的编排不在本步范围。
- **2.3 依赖的回收标签已就位但回收逻辑未实现**：这是 2.3 的工作，不在本步。
- **`Spec.Validate` 仍要求会话 env**：非会话用途若复用 `Spec` 需自行填这两个字段；当前路径
  只有会话 sandbox，属已知约束。
