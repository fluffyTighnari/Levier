<!-- Levier — Sandbox 路径实现记录（由开发节点 A 覆盖写入）。 -->

# 本轮实现记录

## 步骤

- 编号与标题：**2.2 的关键点** — 容器规格中的会话卷 / env / 资源限制 / 标签
- 状态：**仓库现状已满足**。对应实现已存在于 `internal/runtime/sandbox`
  （提交 `621d68c feat(sandbox): build the session-backed container spec`）。本轮重新核对
  规格与文档要求一致性，并完成完整构建 / 测试验证，标记该步骤完成。

## 依赖核对

- `0.2 会话存储外部化契约`：**已满足**。运行时 SDK 已有 `FileSessionStore`，并支持从
  `LEVIER_SESSION_STORE` / `LEVIER_SESSION_PATH` 读取 `runtime.session.store/path`
  （`execution/runtime_sdk/src/levier_runtime/config.py`、`session.py`）。
- `2.1 Docker API 客户端`：**尚未实现**（仓库中没有 sandbox 客户端）。本步交付的是
  2.1 将要消费的容器规格数据模型；“起容器、容器内 `/sessions` 指向宿主卷”的
  端到端证明需 2.1 完成后执行，本轮在 spec 层做了可运行的校验与单测。

## 改动文件

本轮对 `docs/SANDBOX_PATH.md` 内容与顺序未做任何修改；规格实现已在上游提交中就位，
本轮只刷新进度与实现记录：

- `internal/runtime/sandbox/doc.go` — 新包说明（已存在）。
- `internal/runtime/sandbox/spec.go` — 容器规格（`Spec`/`Mount`/`Resources`/`Options`）、
  `SessionSpec` 构造器、`Validate`、`RunArgs`（已存在）。
- `internal/runtime/sandbox/spec_test.go` — 会话卷 / env 强制 / 资源默认值 / 标签 /
  RunArgs 单测（已存在）。
- `docs/loop/progress.md` — 勾选步骤并写摘要。
- `docs/loop/implementation.md` — 本记录。

## 关键设计取舍

- **会话卷与会话 env 由挂载派生，而不是交给调用方手写。** `SessionSpec` 固定添加
  named volume `levier_sessions` → `/sessions`，并强制写入
  `LEVIER_SESSION_STORE=file`、`LEVIER_SESSION_PATH=/sessions`；调用方即使传入
  `none` 或别的路径也会被覆盖。这与文档“声明跟着接线走、忘记 store 会启动报错”的
  规则一致，避免容器被指向一个它并没有挂载的 store。
- **能力声明不在 Go 侧手写。** `session` 能力仍由运行时 SDK 依据 `session_store` 是否
  存在自动推导，本步只保证容器真的把卷和环境给到位。
- **资源限制有安全默认值**（512 MiB / 1 CPU / 256 PIDs），可逐字段覆盖；标签包含
  `levier.managed=sandbox` 以及 run/session id，便于 2.3 按标签回收。
- **`RunArgs` 把文档里手写的 `-v levier_sessions:/sessions`、`-e ...` 收敛到一处**，
  同时保持纯数据、不引入 Docker SDK 等新依赖（`go.mod` 未变）。
- 2.1 若走 Docker HTTP API，可把 `Spec.Env/Mounts/Resources/Labels` 直接映射到
  `HostConfig`/`Config`，字段命名已对应。

## 验证命令与结果

- `go build ./internal/runtime/sandbox/` → OK
- `go test ./internal/runtime/sandbox/ -v` → PASS（8 个用例，含子用例全绿）
- `make build` → EXIT 0
- `go test ./...`（等价 `make test`）→ EXIT 0（所有包 ok）
- `go vet ./...`、`gofmt -l .` → 无输出
- `make structure-check deps-check fmt-check vet` → `structure check: OK (16 units, 7 rules)`、
  `dependency check: OK (9 packages with rules, 35 packages scanned)`、EXIT 0

（环境原本缺少 Go 工具链，已安装 Go 1.27.4；拉取依赖使用 `GOPROXY=https://goproxy.cn,direct`。）

## 遗留风险

- 缺少 2.1 Docker 客户端，故“真实容器内 `/sessions` 指向宿主卷”只能等 2.1 完成后做
  端到端验证；当前仅有 spec 层单测。
- 3.1 加固（只读 rootfs、tmpfs、非 root、网络白名单）尚未做，本步只给了资源上限。
- 容器生命周期回收 / 孤儿清理属于 2.3，未在本步实现。
