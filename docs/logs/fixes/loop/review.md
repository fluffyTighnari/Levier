VERDICT: PASS

# 审查报告 — P1-4 控制面重启后的 launcher 去重

- 条目：`P1-4 控制面重启后的 launcher 去重`（`docs/logs/fixes/SANDBOX_FIXES.md` §2）
- 交付提交：`ce7c6b2 fix(sandbox): adopt existing containers after a launcher restart`
- 基线提交：`d82c424 test(sandbox): add the real Docker e2e matrix`
- 审查范围：仅本条目；未修改产品代码，仅覆盖本文件。
- 环境：本沙箱有 `go1.27.4`，无 `make`/`docker`，按任务书改用等价 `go` 命令；本条为控制面内存/假引擎逻辑，无需真实 Docker 即可确定性验证。

## 结论摘要

P1-4 的「修复」「验收」「涉及」逐项达成：采用文档给出的第二种方案，`SandboxLauncher` 在构造时把实现了 `ListManaged` 的 provider 接为可选 `sandbox.ContainerLister`；`EnsureDispatch` 在 `claim` 前调用 `adoptExisting`，按 `levier.managed=sandbox` 列表并按 `levier.run=<run_id>` 命中，运行中的同 run 容器被收养记入 `launched`/`containers`，因此重启后新进程不再重复 launch；命中的遗留容器若已停止则先 `Stop` 再由后续 `claim` 创建唯一替代；列表失败直接返回错误保守延后，不冒险重复创建；reaper 仍作为最终兜底。新增的三个确定性用例覆盖收养不重复、停机遗留替换、列表失败不 launch，并验证收养的容器最终被 reaper 回收。构建、vet、定向/包级/全量测试通过（全量仅剩 `cmd/levier` 两个与 docker compose 缺失相关的既有环境失败），race 通过。无越界改动，判 PASS。

## 逐条核对表

| 文档要求 | 是否满足 | 证据 |
| --- | --- | --- |
| 修复方案：`EnsureDispatch` 在 claim 前按标签发现已有容器则复用（或启动时按 managed+run 标签重建索引） | 满足 | `sandbox_launch.go:178-185`：`if !l.known(run.RunID) { adopted, err := l.adoptExisting(...) ... }` 位于 `l.claim(run.RunID)`（`:187`）之前；`adoptExisting` 用 `sandbox.LabelManaged`/`RunID` 过滤 |
| 按 `levier.managed=sandbox` 列表、按 `levier.run=<run_id>` 命中 | 满足 | `adoptExisting`（`sandbox_launch.go:281-320`）调用 `lister.ListManaged`，跳过 `Labels[LabelManaged] != ManagedSandbox`（`:290`）与 `container.RunID != runID`（`:293`）；`DockerProvider.ListManaged` 用 `levier.managed=sandbox` 引擎过滤（`list.go:23-33`），`RunID` 取 `Labels[LabelRun]`（`list.go:71`） |
| provider 自动接入，无需额外装配（可选接口） | 满足 | `sandbox_launch.go:135-139` 构造时 `opts.Provider.(sandbox.ContainerLister)` 类型断言；`DockerProvider` 实现 `ListManaged`（`list.go:23`），生产 provider 自动成为 lister |
| 收养运行中容器，重启后不重复 launch | 满足 | `sandbox_launch.go:300-309`：`Running()` 时写入 `launched[runID]=sandboxDaemonID(runID)`、`containers[runID]=container.ID` 并返回 `true`，`EnsureDispatch` 随即 `return nil` 不进入 launch |
| 已停止的遗留容器替换为唯一替代（死实例不复用） | 满足 | `sandbox_launch.go:295-299`：非 running 时 `provider.Stop` 后 `continue`，函数返回 `false`，`EnsureDispatch` 继续走到 `claim`→`Launch` 创建替代 |
| 列表失败保守延后，不盲目 launch | 满足 | `sandbox_launch.go:287-289`：`ListManaged` 出错包 `sandbox: list managed containers` 返回；`EnsureDispatch`（`:179-182`）直接返回该错误，未进入 `claim`/`Launch`；测试断言 `launches=0` |
| 保留 reaper 作为最终兜底 | 满足 | 收养只记 `launched`/`containers`，不改 reaper；测试 `TestSandboxLauncherAdoptsContainerAcrossRestart`（`sandbox_restart_test.go:56-72`）用终态 lookup 让 reaper `Stopped=1,Terminal=1` 并断言容器 `ErrNotFound` |
| 验收：容器启动后、Hello 前重启不产生第二个容器 | 满足（确定性假引擎） | `TestSandboxLauncherAdoptsContainerAcrossRestart`（`sandbox_restart_test.go:22-75`）：旧 launcher 先 launch（`launchCount=1`），新建 launcher 携带同一 provider（无内存记录）后 `EnsureDispatch`，`launchCount` 仍为 1，重复漏派也不增加 |
| 验收：旧容器最终被 reaper 清理 | 满足 | 同上用例末尾 reaper 回收断言 |
| 涉及 `internal/controlplane/control/sandbox_launch.go` | 满足 | 本提交新增 `lister`、`known`、`adoptExisting` 与 `EnsureDispatch` 收养分支 |
| 涉及测试与进度/实现文档 | 满足 | 新增 `sandbox_restart_test.go`；`progress.md` 仅将 P1-4 由 `[ ]` 改 `[x]`；`implementation.md` 追加 P1-4 段落；新增 `step-notes/P1-4.md` |

## 越界与规范检查

- 提交 `ce7c6b2` 仅触及 `internal/controlplane/control/sandbox_launch.go`、`internal/controlplane/control/sandbox_restart_test.go` 与 `docs/loop/{implementation.md,progress.md,step-notes/P1-4.md}`；未改动 `docs/logs/fixes/SANDBOX_FIXES.md`、`docs/logs/plans/SANDBOX_PATH.md`（`git diff ce7c6b2^ ce7c6b2 --stat` 上述路径为空）。
- 未顺手实现其它条目；`progress.md` 仅勾选 P1-4，其余条目状态不变。
- 未新增依赖：提交未触及 `go.mod`/`go.sum`；测试仅引用既有 `acceptanceProvider`/`newAcceptanceReaper`/`sandbox` 符号。
- 与仓库风格一致：`gofmt -l` 对两个改动 Go 文件无输出；`go vet` 退出 0；注释风格与相邻代码一致。
- `implementation.md` 与 `progress.md` 的描述（收养流程、停止替换、列表失败延后、reaper 兜底、验证命令）与实际改动一致。
- 说明：工作区另有上一轮遗留的未提交 `docs/loop/*`（`step-notes/P0-5`、`P1-1`、`P1-2`、`user-summary`、旧 `review.md`），非本提交、非产品代码；本次仅覆盖 `review.md`。

## 执行命令与结果

在 `repo`（分支 `feature/fix-20261209-0312-1a3224`，HEAD `ce7c6b2`）内执行；镜像无 `make`/`docker`，改用等价 `go` 命令：

```sh
go build ./...                                                  # 退出 0，PASS
go vet ./internal/controlplane/control ./internal/runtime/sandbox ./cmd/levier  # 退出 0，PASS
gofmt -l internal/controlplane/control/sandbox_launch.go \
         internal/controlplane/control/sandbox_restart_test.go  # 无输出，PASS
go test ./internal/controlplane/control \
  -run 'TestSandboxLauncherAdoptsContainerAcrossRestart|TestSandboxLauncherReplacesStoppedContainerAfterRestart|TestSandboxLauncherReportsListFailureAfterRestart' \
  -count=1 -v                                                   # 3 个用例全部 PASS
go test ./internal/controlplane/control ./internal/runtime/sandbox -count=1  # 两包 ok，PASS
go test -race ./internal/controlplane/control ./internal/runtime/sandbox -count=1  # 两包 ok，PASS
go test ./... -count=1                                          # 仅 cmd/levier 两个既有环境用例失败
# FAIL: TestStackUpDryRunFromOutsideRepository / TestUpDryRunStartsCoreServices
# 原因：stack: docker compose is not installed or not on PATH（本沙箱无 compose，与本条无关）
```

## 必须修复项

无。

## 可选建议（不阻塞）

- 收养的容器沿用旧 token（已随进程丢失），无法重新 Hello；本轮按验收只保证“不重复容器”、由 reaper 兜底清理。若后续要求重启后无缝续连，可另行持久化短期凭据。
- `adoptExisting` 目前按 `ListManaged` 全量扫描再过滤；容器量大时可考虑引擎侧同时按 `levier.run` 过滤，减少列表开销（非正确性问题）。
