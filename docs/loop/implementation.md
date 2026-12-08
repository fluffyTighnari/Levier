<!-- Levier — Sandbox 路径实现记录（由开发节点 A 覆盖写入）。 -->

# 本轮实现记录

## 步骤

- 编号与标题：**1.3 launch-on-miss 接线** — 选点失败且 run 需要 sandbox 时调用 `Launch`，返回可重试。
- 状态：**已完成**。依赖 0.3（派发重试抽象）、1.1（`SandboxProvider` 接口）、1.2（运行期 daemon 凭据）
  均已在前几轮完成，无阻塞、未跳步。

## 做了什么

按文档 1.3 的「做什么 / 依赖 / 证明」把「选点失败 → 起容器 → 重试」接成一条真实路径：

1. **生产侧钩子 `SandboxLauncher`**：新增 `internal/controlplane/control/sandbox_launch.go`。
   - `EnsureDispatch(ctx, run, request)` 的签名与 `Config.EnsureDispatch` 完全一致，直接作为
     0.3 的派发钩子使用；`Handle` 在选点落空且失败可重试时（`deferDispatch`）调用它。
   - 仅当 `request.RequiredCapabilities` 含 `capability.Sandbox` 时才动作；非 sandbox run 直接 `nil`，
     不会凭空起容器。
   - 用 `sandbox.SessionSpec` 构造规格（会话卷、session store env、资源限制、标签），
     容器规格不在这里手写，复用 1.1/2.2 已有抽象。
   - 调 `ports.SandboxProvider.Launch(ctx, spec)`，成功后返回 `nil`，让 `Handle` 仍返回可重试的
     `dispatchDeferred`，下次派发再选点。
2. **一次提交只触发一次 launch**：`SandboxLauncher` 用按 `run.RunID` 的互斥表做去重。
   首次 miss 用占位值认领该 run 再 launch；容器启动期间的后续重试看到已认领即直接返回 `nil`，
   不会重复 `Launch`。launch 失败时会释放认领，允许后续重试再试。
3. **接入 1.2 临时凭据**：
   - 启动前用 `DaemonTokenRegistrar.RegisterDaemonToken(daemonID, token)` 登记一次性凭据，
     daemon id 由 run 派生（`sandbox-<runID>`），因此可在 launch 之前确定并写进容器。
   - 容器 env 注入 `LEVIER_DAEMON_ID`、`LEVIER_DAEMON_TOKEN`、`LEVIER_GRPC`（地址），
     与 `levier daemon` 现有读取的 env 名保持一致，容器入口无需特判。
   - launch / 构造规格失败时 `RevokeDaemonToken` 撤销刚登记的凭据，不留下可用凭据。
4. **证明**：重写 `internal/controlplane/control/sandbox_provider_test.go`，不再用测试内联的
   `EnsureDispatch` 闭包，而是用**生产 `SandboxLauncher`** 经 `Config.EnsureDispatch` 接线：
   - `TestDispatchLaunchesSandboxProviderOnAMiss`：sandbox run 首次 miss → 调用 `Launch` 一次、
     凭据登记为 `token-1`、规格含会话卷/会话 env/run 与 session 标签/daemon env；
     容器仍启动中时再次 miss → `Launch` 次数仍为 1（去重）；容器 daemon 连上后第三次 `Handle`
     成功派发到 `sandbox-run-1`，`Launch` 次数仍为 1；`Stop` 幂等、`Inspect` 随后返回 `ErrNotFound`。
   - `TestSandboxLauncherIgnoresNonSandboxRun`：非 sandbox run 不触发 `Launch`、不登记凭据。
   - `TestSandboxLauncherRevokesTokenWhenLaunchFails`：launch 失败撤销凭据并释放认领，
     重试会再次尝试（`Launch` 次数 = 2）。

本步只做**接线 + 通用假实现证明**；未实现 Docker 客户端（2.1）、未做容器规格的新字段（2.2 的规格
已存在并被复用）、未做终态回收/孤儿清理（2.3）。

## 改动文件

- `internal/controlplane/control/sandbox_launch.go`（新增）— `SandboxLauncher` 生产钩子、
  `DaemonTokenRegistrar` 接口、容器 env 约定、按 run 去重、token 登记/撤销。
- `internal/controlplane/control/sandbox_provider_test.go`（重写）— 改为用生产 launcher 经
  `EnsureDispatch` 接线验证「一次提交一次 launch、容器连上后派发成功」，并补非 sandbox 与失败撤销用例。
- `docs/loop/progress.md` — 勾选 1.3 并写摘要。

未改协议、配置、`docs/SANDBOX_PATH.md`、`docs/CODE_STYLE.md`、`go.mod`/`go.sum`，未引入新依赖
（仅标准库 `crypto/rand`、`encoding/hex`、`errors`、`fmt`、`slices`、`strings`、`sync` 及仓内既有包）。

## 关键设计取舍

- **launcher 就是 `EnsureDispatch` 本身，而不是 Control 里的分支**：0.3 已把「资源未就绪」统一成
  可重试 + ensure 钩子。1.3 只需提供一个 sandbox 专用钩子实现，Control 不为 sandbox 增加特判，
  保持「通用机制 + 消费者」的分层。
- **按 run 去重、而非按 daemon/容器**：文档证明要求「一次提交只触发一次 launch」；一次提交对应一个
  run，用 `run.RunID` 做键最直接。容器短暂启动期间的多次派发重试因此不会造成容器风暴。
- **daemon id 由 run 派生，token 先登记后 launch**：容器必须在启动时就拿到可达的凭据，否则首个
  Hello 会被拒。派生 id 让凭据在 `Launch` 返回容器 id 之前就能确定并写入 env。
- **失败即撤销凭据**：只在内存里多一条 token 的成本很低，但泄漏一个仍可认证的临时凭据是安全缺口，
  所以任何 launch 失败路径都 `RevokeDaemonToken`。
- **本步不实例化到 `cmd/levier`**：1.3 依赖里没有 2.1，此时还没有真正的 `ports.SandboxProvider`
  实现可注入。生产进程由 2.1 的 Docker 客户端在构造 `Control` 时设置
  `controlCfg.EnsureDispatch = launcher.EnsureDispatch` 即可，本步已把该钩子做成可直接接线、
  并被真实 `Handle` 调用的形态。

## 验证命令与结果

环境：Go `go1.27.4 linux/amd64`；本环境**无 `make`、无 `docker`/`docker compose`**，按 Makefile 等价目标直接执行。

- `gofmt -l`（tracked `*.go`，排除 `gen/`）→ 无输出。
- `go build ./...` → EXIT 0。
- `go vet ./internal/controlplane/control/` → EXIT 0。
- `go test ./internal/controlplane/control/ -run 'TestDispatchLaunchesSandboxProviderOnAMiss|TestSandboxLauncherIgnoresNonSandboxRun|TestSandboxLauncherRevokesTokenWhenLaunchFails' -v` → 3/3 PASS。
- `go test ./internal/controlplane/control/ -count=1` → `ok`（含全部既有 Hub/调度/租约用例）。
- `bash tests/checks/check_structure.sh` → `structure check: OK (16 units, 7 rules)`。
- `bash tests/checks/check_deps.sh` → `dependency check: OK (9 packages with rules, 35 packages scanned)`。
- `go test ./...` → 仅 `cmd/levier` 两例失败：`TestStackUpDryRunFromOutsideRepository`、
  `TestUpDryRunStartsCoreServices`，stderr 均为 `docker compose is not installed or not on PATH`；
  属本沙箱无 docker compose 的环境限制，与本步无关，其余包全 `ok`。

## 遗留风险

- **尚无生产 Provider 实例**：`SandboxLauncher` 已可接线，但真正的容器创建要等 2.1 的 Docker
  客户端；在此之前 `cmd/levier` 不会设置该钩子，属预期（1.3 依赖不含 2.1）。
- **分离部署下的 token 送达**：本地 `*connection.Hub` 可直接当 `DaemonTokenRegistrar`；split
  runtime-gateway 路径没有本地 Hub（1.2 已记录的风险），需要由 2.1/后续把 token 经内部 API
  送达实际承载 Hub 的副本，本步不假设这一点。
- **容器消失后的重建不在本步**：去重表按 run 只记一次；若容器在派发前就退出，本步不会重新拉起，
  由 2.3（终态回收 + 孤儿清理）与超时策略兜底。
- **去重表仅内存态**：进程重启后丢失，重启后同一 run 的再次 miss 会重新 launch；控制面重启后
  已有 run 的容器由 2.3 的标签/超时清理对齐。
