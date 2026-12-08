<!-- Levier — Sandbox 路径实现记录（由开发节点 A 覆盖写入）。 -->

# 本轮实现记录

## 步骤

- 编号与标题：**0.3 派发重试抽象** — 把「daemon 还没连上」泛化成可重试原因 + 一个 ensure 钩子。
- 状态：**已完成**。依赖为文档标注的「现有 `errSessionDaemonPending`」，本轮在其上抽象，未跳步。

## 做了什么

按文档 0.3 的「做什么 / 依赖 / 证明」实现：

1. **把「资源未就绪」泛化成统一的可重试原因**：新增 `dispatchDeferredError`（`schedule.go`），
   包装具体 cause 并实现 `Unwrap`。这样「会话 daemon 在重连」「sandbox 还没起来」等
   「现在选不到，但重试能成」的失败都以同一形状返回，dispatch 不再在每个返回点各造 sentinel。
   `errSessionDaemonPending` 保留为具体 cause，仍可用 `errors.Is` 精确匹配（旧用例不回退）；
   新增 `isDispatchDeferred` 判别该形状。
2. **一个 ensure 钩子**：`Config` 新增可选 `EnsureDispatch(ctx, run, request)` 字段，由 `Control`
   在可重试的选点失败时调用一次，给上层一个「把资源弄起来」的机会（1.3 的 launch-on-miss
   将在此接 `SandboxProvider.Launch`）。钩子失败只记 warn 并照常返回可重试 deferral——
   资源也可能自行就绪，不因 ensure 失败把 run 判死。
3. **接线点**：会话 sticky daemon 未连上（grace 内）与「选点无任何 eligible daemon」两处
   改为经 `deferDispatch` 返回；ack 超时/被拒属于 dispatch 层重试，语义不同，保持原样。

## 改动文件

- `internal/controlplane/control/control.go` — `Config` 增加 `EnsureDispatch` 钩子字段（可选）。
- `internal/controlplane/control/schedule.go` — 新增 `dispatchDeferredError` / `isDispatchDeferred`
  / `deferDispatch`；会话 pending 与选点 miss 路径改用之。
- `internal/controlplane/control/schedule_ensure_test.go` — 新增假 daemon 用例
  `TestHandleEnsuresAReadyDaemonOnAMiss`：无 daemon 时 ensure 拉起假 daemon、返回可重试
  deferral 且不失败；重试后成功派发。另加 `TestSessionDaemonPendingIsADispatchDeferral`
  证明会话原因仍可 `errors.Is` 且归入统一 deferral 形状。
- `docs/loop/progress.md` — 勾选 0.3 并写摘要。

未引入新依赖，未改协议/存储层。

## 关键设计取舍

- **只抽象「可重试未就绪」，不动真失败路径**：ack 超时、daemon 拒绝等仍走原有逻辑，
  避免把「daemon 在但不干活」误当成「资源没起来」去触发 ensure。
- **ensure 放 Control 而非 Scheduler**：选点失败与 run 的必需能力在 `Handle` 里最完整，
  钩子拿到 `PlacementRequest`（含 `RequiredCapabilities`），1.3 可据此只对 `sandbox` 触发 Launch。
- **钩子 best effort**：ensure 出错仍返回可重试 deferral，让 workflow 的退避重试兜底；
  否则一次瞬时 launch 失败会把本可恢复的 run 直接判死。
- **保留具体 sentinel 作为 cause**：`dispatchDeferredError` 只做形状统一，不吞掉原因，
  现有 `errors.Is(err, errSessionDaemonPending)` 断言与错误串（含 "no eligible daemon"）不变。

## 验证命令与结果

环境：Go `go1.27.4`（系统 `/usr/local/bin/go`），无需额外安装。

- `go build ./...` → EXIT 0。
- `go test ./internal/controlplane/control/` → `ok`（全包通过）。
- `go test ./internal/controlplane/control/ -run 'TestHandleEnsuresAReadyDaemonOnAMiss|TestSessionDaemonPendingIsADispatchDeferral|TestHandleWaitsForARestartingSessionDaemon|TestHandleQueuesSecondRunOfAHeldSession|TestHandleNoDaemonRetries' -v`
  → 5 个用例全部 PASS（含新假 daemon 用例与会话不回退用例）。
- `go test ./...` → 仅 `cmd/levier` 两例失败：`TestStackUpDryRunFromOutsideRepository`、
  `TestUpDryRunStartsCoreServices`，stderr 均为 `docker compose is not installed or not on PATH`；
  本沙箱无 docker compose，属环境限制，与本步无关，其余包全 `ok`。
- `go vet ./internal/controlplane/control/` → EXIT 0。
- `gofmt -l`（含新文件）→ 无输出。
- `bash tests/checks/check_structure.sh` → `structure check: OK (16 units, 7 rules)`。
- `bash tests/checks/check_deps.sh` → `dependency check: OK (9 packages with rules, 35 packages scanned)`。

## 遗留风险

- **「一次提交只触发一次 launch」尚未实现**：0.3 只提供 ensure 钩子与可重试形状；去重/幂等
  属于 1.3 的 launch-on-miss 接线，届时需保证同一 run 的多次重试不重复拉起容器。
- **ensure 对会话 sticky 也会被调用**：当前 `deferDispatch` 对会话 pending 同样触发钩子；
  1.3 的钩子需按能力（仅 `sandbox`）与幂等自行过滤，避免为纯 session 恢复做无意义 launch。
- **尚无真实 Provider**：本步只用假 daemon 证明钩子被调用且重试能成功；真正 `Launch/Stop/Inspect`
  在 1.1、2.1 落地后接入。
