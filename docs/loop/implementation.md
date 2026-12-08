<!-- Levier — Sandbox 路径实现记录（由开发节点 A 覆盖写入）。 -->

# 本轮实现记录

## 步骤

- 编号与标题：**1.2 临时 daemon 凭据** — hub 支持运行期注册一次性 daemon token。
- 状态：**已完成**。依赖 1.1（`SandboxProvider` 抽象）已在上一轮完成，无阻塞、未跳步。

## 做了什么

按文档 1.2 的「做什么 / 依赖 / 证明」给连接层加上**不来自配置文件**的 daemon 凭据：

1. **运行期令牌表**：在 `internal/runtime/connection/tokens.go` 新增
   - `Hub.RegisterDaemonToken(daemonID, token string) error`：把一对 daemon 凭据登记到 Hub 的内存表；
     只存在于进程内，重启即失效，供按需创建的 runtime（例如 launch-on-miss 起的 sandbox 容器）使用。
   - `Hub.RevokeDaemonToken(daemonID string)`：删除运行期凭据，并关闭该 daemon 当前仍在连的流。
   - 空 daemon id 或空 token 返回哨兵错误 `ErrInvalidDaemonToken`，避免登记「永远匹配空串」的凭据。
2. **Hello 鉴权接入**：`Hub.Channel` 的认证从直接调用 `cfg.Authenticate` 改为
   `authorizeDaemonToken`（`daemonhub.go:232`）。它**先查运行期令牌表**，再回落到静态 `Authenticator`：
   - 运行期 token 与静态 token 同时可用，登记动态 token 不会放宽静态白名单；
   - 动态表优先于静态 `Authenticator`，使撤销不会被静态名单掩盖。
   - 常量时间比较复用 `crypto/subtle`，与 `cmd/levier` 的 `daemonAuthenticator` 保持一致。
3. **撤销即时生效**：`RevokeDaemonToken` 在删除令牌后调用既有的 `Hub.Disconnect`，因此撤销同时作用于
   「已用该 token 建立的连接」和「用同一 token 重连」，不需要等心跳/超时。
4. **证明**：新增 `internal/runtime/connection/tokens_test.go`：
   - `TestRuntimeRegisteredDaemonTokenPassesHello`：`Authenticate` 恒为 `false`（模拟静态文件里没有该凭据），
     登记运行期 token 后假 daemon 通过 Hello 并出现在 Hub。
   - `TestRevokeDaemonTokenRejectsReconnectAndLiveStream`：撤销后在线流被断开（`Count()==0`），
     同一 token 重连返回 `Unauthenticated`。
   - `TestRegisterDaemonTokenRejectsEmptyValues`：空值被拒。

本步只做**通用连接层能力**，未改动 launch-on-miss 接线（属 1.3），未触碰 Docker 实现（属 2.1）。

## 改动文件

- `internal/runtime/connection/tokens.go`（新增）— 运行期令牌注册/撤销与 Hello 鉴权辅助。
- `internal/runtime/connection/daemonhub.go` — `Hub` 增加 `tokensMu`/`tokens` 字段与初始化；`Channel` 改用 `authorizeDaemonToken`。
- `internal/runtime/connection/tokens_test.go`（新增）— 非文件来源 token 通过 Hello、撤销拒绝、空值校验三个用例。
- `docs/loop/progress.md` — 勾选 1.2 并写摘要。

未引入新依赖（仅标准库 `crypto/subtle`/`errors`、仓内既有 `fakedaemon`），未改协议、配置或静态 token 路径。

## 关键设计取舍

- **令牌表放在 `Hub` 内、按 daemonID 存储**：sandbox 容器每次启动有唯一 daemon id，一对凭据即可表达；
  与静态 `map[string]string` 的 `daemon_tokens` 形状一致，1.3 接入时无需新概念。
- **动态优先于静态 `Authenticator`**：若让静态先判，撤销一个恰好与静态同 id 的 token 时会被静态名单放行，
  违背「撤销后立刻被拒」。动态优先保证撤销语义确定。
- **撤销同时断开在连流**：文档要求「撤销后立刻被拒」，仅拒绝后续 Hello 会让坏凭据继续持有已有连接；
  复用既有 `Disconnect` 成本极低且与 daemon 掉线处理路径一致（控制面据此重新排队 run）。
- **不自动消耗（不单一使用即删）**：sandbox 容器在短暂断线后可能需要用同一凭据重连；
  「一次性」在本步表达为「内存态、可随时撤销的临时凭据」，由持有者（1.3 接线/2.3 回收）决定何时撤销。

## 验证命令与结果

环境：Go `go1.27.4`（系统 `/usr/local/bin/go`），本环境**无 `make`**，按 Makefile 等价目标直接执行。

- `gofmt -l`（tracked `*.go`，排除 `gen/`）→ 无输出。
- `go build ./...` → EXIT 0。
- `go vet ./internal/runtime/connection/` → EXIT 0；`go vet ./...` → EXIT 0。
- `go test ./internal/runtime/connection/ -count=1` → `ok`（含全部既有 Hub 用例）。
- `go test ./internal/runtime/connection/ -run 'TestRuntimeRegisteredDaemonTokenPassesHello|TestRevokeDaemonTokenRejectsReconnectAndLiveStream|TestRegisterDaemonTokenRejectsEmptyValues' -v` → 3 个用例全部 PASS。
- `bash tests/checks/check_structure.sh` → `structure check: OK (16 units, 7 rules)`。
- `bash tests/checks/check_deps.sh` → `dependency check: OK (9 packages with rules, 35 packages scanned)`。
- `go test ./...` → 仅 `cmd/levier` 两例失败：`TestStackUpDryRunFromOutsideRepository`、
  `TestUpDryRunStartsCoreServices`，stderr 均为 `docker compose is not installed or not on PATH`；
  属本沙箱无 docker compose 的环境限制，与本步无关，其余包全 `ok`。

## 遗留风险

- **尚无生产接线**：本步只提供 Hub 能力；由控制面在 launch 时登记 token、把 token 交给容器、
  在回收时撤销，属 1.3（launch-on-miss）与 2.3（终态回收）。
- **运行期令牌不跨进程/不持久**：多副本或控制面与 runtime-gateway 分进程部署时，需要 1.3 决定
  如何把 token 送达实际承载 Hub 的副本（例如经内部 API）；本步不假设这一点。
- **按 daemonID 单 token**：同一 daemon id 重新登记会覆盖旧 token；sandbox 每次容器 id 唯一，当前足够。
