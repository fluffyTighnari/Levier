<!-- Levier — Sandbox 路径实现记录（由开发节点 A 覆盖写入）。 -->

# 本轮实现记录

## 步骤

- 编号与标题：**1.1 SandboxProvider 接口** — `Launch(spec) / Stop(id) / Inspect(id)`。
- 状态：**已完成**。文档标注依赖为「—」，无前置阻塞，未跳步。

## 做了什么

按文档 1.1 的「做什么 / 依赖 / 证明」实现一个与 Docker 无关的生命周期抽象：

1. **接口**：在 `internal/runtime/ports/sandbox.go` 新增 `SandboxProvider`：
   - `Launch(ctx, sandbox.Spec) (id string, error)` —— 由一个纯数据规格创建容器，返回新容器 id；
   - `Stop(ctx, id) error` —— 拆掉容器，对「已经不存在」保持幂等（不报错），清理才能重试；
   - `Inspect(ctx, id) (sandbox.Instance, error)` —— 读当前状态，容器不存在时返回 `sandbox.ErrNotFound`。
   具体宿主差异（unix socket / 代理 socket / 其他调度）全部留在接口后，控制面只看到这三个操作。
2. **观测状态**：在 `internal/runtime/sandbox/instance.go` 新增 `Instance{ID, Status}`、`Status`
   （`running` / `stopped`）与 `ErrNotFound`。用「值 + ErrNotFound」区分「存在但已停」和「已不存在」，
   避免零值 `Instance` 把两者混为一谈。`Instance.Running()` 提供判定辅助。
3. **证明「一个假实现可被派发调用」**：新增 `internal/controlplane/control/sandbox_provider_test.go`
   的 `TestDispatchLaunchesSandboxProviderOnAMiss`。用 `fakeSandboxProvider`（编译期断言
   `var _ ports.SandboxProvider = (*fakeSandboxProvider)(nil)`）接到 0.3 已有的
   `Config.EnsureDispatch` 缝上：选点全 miss 时派发经闭包构造 `sandbox.SessionSpec` 并调用
   `provider.Launch`，run 以可重试 deferral 返回；假容器对应 daemon 连上后第二次派发成功、launch 仍只一次；
   `Inspect` 报 running，`Stop` 后 `Inspect` 返回 `ErrNotFound`。

本步只落抽象与证明，**未**在生产路径接线 launch-on-miss（属 1.3），未引入 Docker 客户端（属 2.1）。

## 改动文件

- `internal/runtime/ports/sandbox.go`（新增）— `SandboxProvider` 接口。
- `internal/runtime/sandbox/instance.go`（新增）— `Instance` / `Status` / `ErrNotFound` / `Running()`。
- `internal/controlplane/control/sandbox_provider_test.go`（新增）— 假 provider + 派发调用用例。
- `docs/loop/progress.md` — 勾选 1.1 并写摘要。

未引入新依赖（仅用标准库 `context`/`errors`/`fmt`），未改协议/存储层/生产接线。

## 关键设计取舍

- **接口放 `ports` 而非 `sandbox`**：本仓把角色间边界集中在 `internal/runtime/ports`
  （`RuntimePlacement`/`RuntimeTransport` 同处）；`ports` 已可 import 同级 runtime 包
  （如 `runtime/connection`），故 `ports → sandbox` 不破坏分层，控制面依赖窄接口而非具体实现。
- **`Inspect` 返回结构化 `Instance` + `ErrNotFound`**：后续 2.3 的终态回收需要区分「已退出待清理」
  与「已被清掉」，用哨兵错误比裸 status 字符串更能表达「不存在」。
- **`Stop` 幂等**：孤儿清理与重复 Stop 必须可重试，不把「已经没了」当失败。
- **证明放在派发用例而非纯单元**：文档要求「可被派发调用」，因此经由真实 `Control.Handle`
  的 miss→ensure→重试路径验证，而不是只对接口做静态断言。

## 验证命令与结果

环境：Go `go1.27.4`（系统 `/usr/local/bin/go`），无需额外安装。本环境**无 `make`**，
故直接执行 Makefile 等价命令。

- `go build ./...` → EXIT 0。
- `go build -trimpath -o bin/levier ./cmd/levier` → EXIT 0。
- `go test ./internal/controlplane/control/ ./internal/runtime/sandbox/ ./internal/runtime/ports/` → 全部 `ok`。
- `go test ./internal/controlplane/control/ -run TestDispatchLaunchesSandboxProviderOnAMiss -v` → PASS。
- `go vet ./internal/controlplane/control/ ./internal/runtime/sandbox/ ./internal/runtime/ports/` → EXIT 0。
- `gofmt -l`（除 `gen/`）→ 无输出。
- `bash tests/checks/check_structure.sh` → `structure check: OK (16 units, 7 rules)`。
- `bash tests/checks/check_deps.sh` → `dependency check: OK (9 packages with rules, 35 packages scanned)`。
- `go test ./...` → 仅 `cmd/levier` 两例失败：`TestStackUpDryRunFromOutsideRepository`、
  `TestUpDryRunStartsCoreServices`，stderr 均为 `docker compose is not installed or not on PATH`；
  本沙箱无 docker compose，属环境限制，与本步无关，其余包全 `ok`。

## 遗留风险

- **接口尚无生产调用点**：`ports.SandboxProvider` 目前只被测试引用；生产接线（按能力仅对
  `sandbox` 触发、每次提交只 launch 一次、幂等去重）属于 1.3。
- **无真实实现**：`Launch/Stop/Inspect` 的真实 Docker 客户端在 2.1 落地；本步只证明抽象可被派发调用。
- **`Instance` 字段刻意保持最小**（仅 ID/Status）：2.3 若需按标签+超时清理孤儿，可能需扩展
  Inspect 的返回（如 labels/createdAt），届时在 2.x 内演进，不影响本接口形状。
