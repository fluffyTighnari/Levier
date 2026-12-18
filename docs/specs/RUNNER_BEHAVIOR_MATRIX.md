# Runner 身份与边界行为清单

> 目的：把 `kind: app` 的“初始化身份”和“运行进程”之间的边界写成可验收的行为，而不是继续靠个案修补。
> 范围：Runner 本机预检、App 连接关联、App 初始化闭环、进程/连接状态展示。
> 不在本轮默认范围：崩溃熔断、强杀孤儿回收、rotate/disable 自动联动、跨主机同一 `app_id` 多实例。

## 0. 当前状态：Beta

Runner 涉及宿主机进程、凭据文件和本机批准的交互，当前标记为 **Beta**：

- **已验证（Round 1–4 + 实机）**：`kind: app` 本机预检与 `blocked`、`app_id` 来源关联、App init 重检、重复 `app_id` 拒绝、同 `runner_id` 进程锁、心跳不绕过 `restart` 策略/backoff、Runners/Apps 联合状态展示。
- **Beta / 仍待加固**：强杀 Runner 后的孤儿进程、spec 改名/删除、rotate/disable/delete 联动、跨主机同一 `app_id` 归属、最大尝试次数/熔断、手工重复连接强制关闭、跨用户/`PrivateTmp` 锁。
- **当前本地栈状态（检查时）**：Runner `lilexiang` 在线，`counter_agent` 进程 `running`，`counter-agent` 1 条 WebSocket，来源 `lilexiang/counter_agent`，Pair probe 通过；Runner 页面与文档均显示 **Beta** 标识。

## 1. 不变量

1. **App 身份只使用 `app_id`**。`spec.name`、目录名、`app_name` 只用于展示，不能用于跨侧匹配。
2. **Runner online ≠ App online**。Runner 心跳、OS 进程存活、App WebSocket 连接是三个独立事实，Console 必须分别展示。
3. **`kind: app` 是 Levier App 项目的声明**。必须有 `.levier.json`；缺少 locator 时标记 `blocked`，不启动进程。
4. **`kind: process` 是普通前台进程**。没有 Levier App 身份，不要求 locator，不显示为 App。
5. **一个 Runner 上同一个 `app_id` 只能有一个 managed spec**；重复绑定在配置加载阶段拒绝。
6. **一个宿主机同一个 `runner_id` 目标上只能有一个 Runner 进程**；当前锁在同一个 temp namespace 内保证，跨用户/`PrivateTmp` 仍需强化。
7. **配置/身份错误不可重试**。`blocked` 不进入 `on-failure` 重启循环；只有崩溃类错误才按重启策略处理。
8. **凭据 key 不进控制面**。Runner 只上报 `app_id`、`app_name`、`server` 等非秘密元数据。
9. **心跳只更新实际状态**。`actual_state` / `updated_at` 可以随心跳变化，但 `desired_updated_at` 只由显式 Start/Stop/Restart 推进；心跳不能绕过 `restart` 策略重新拉起已退出进程。

## 2. 状态定义

| 层 | 值 | 含义 |
|---|---|---|
| 进程 | `unknown` / `stopped` / `starting` / `running` / `stopping` / `exited` / `failed` / `blocked` | OS 进程或本机预检状态 |
| 绑定 | `linked` / `unlinked` / `needs_init` / `mismatch` | 进程与 App 身份是否已确认 |
| App 连接 | `connected` / `offline` / `duplicate` | 控制面 WebSocket 事实，来自 `app_connections` |
| 展示 | `healthy` / `degraded` / `blocked` / `ghost` | 上述事实的组合，不能折叠成单一“在线” |

## 3. 验收矩阵

状态说明：`done` 已实现并有测试/实机验证；`partial` 主路径可用但有已知缺口；`deferred` 明确不在本轮；`todo` 需要修改。

### A. 身份与关联

| ID | Given / When | 期望行为 | 状态 |
|---|---|---|---|
| A1 | App 项目有匹配的 `.levier.json` 和 credentials，Runner 启动 `kind: app` | 进程启动；SDK hello 带 `runner_id`/`spec_name`；App 连接来源显示 `runner/spec`；`managed_processes.app_id` 有值 | done |
| A2 | spec 名 `counter_agent`，App 名 `counter-agent` | Console 显示 `app counter-agent`，不要求名称相等；身份仍为 `app_id` | done |
| A3 | App 手工启动，不经过 Runner | 连接来源为空/“手工启动”；不会错误归属到某个 Runner spec | done |
| A4 | 同一 `app_id` 出现两条连接 | `websocket_connections=2`，连接来源两条；Runners/Apps/PairGraph 显示重复连接警告；只允许一个 execution lease | partial：展示警告已实现，手工重复连接仍不强制关闭 |
| A5 | `kind: process` 的普通脚本 | 显示 Process；不显示 App 连接；不会把进程 running 当成 App online；服务端在与 RunnerStore 同进程或 app-gateway 角色下拒绝非 app spec 的来源 | done |

### B. App 预检

| ID | Given / When | 期望行为 | 状态 |
|---|---|---|---|
| B1 | cwd 无 `.levier.json` | 进程 `blocked`，`last_error` 指向缺失文件；PID=0；不启动 | done |
| B2 | `.levier.json` 存在但 credentials 路径缺失/文件缺失 | `blocked`，错误说明 credentials；不启动 | done |
| B3 | `.levier.json` 或 credentials JSON 非法 | `blocked`，解析错误可读；不启动 | done |
| B4 | locator 与 credentials 的 `app_id` 不一致 | `blocked`，错误说明不一致 | done |
| B5 | locator 与 credentials 的 `server` 不一致 | `blocked`，错误说明 server 不一致 | done |
| B6 | App server 与 runner server 不一致 | `blocked`，提示重新 `levier init --server`；不启动 | done |
| B7 | 旧 `.levier.json` 没有 `app_id`，credentials 有 | 从 credentials 回退取 `app_id`，正常绑定 | done |
| B8 | credentials 使用项目相对路径 | 相对 cwd 解析；项目复制/移动后仍可用（Runner App init 或 `levier init --credentials-out`） | done |
| B9 | 两个 spec 指向同一 `app_id` | 配置加载失败，错误指出两个 spec | done |
| B10 | 预检失败的 spec 期望状态为 `stopped` | 仍保持 `blocked` 并保留 `last_error`，不显示为普通 stopped | done |
| B11 | 预检失败的 spec 期望状态为 `running` | 保持 `blocked`；不进入崩溃重启循环；心跳只刷新实际状态，不反复触发 Start/日志；可接收 init task | done |

### C. 进程类型

| ID | Given / When | 期望行为 | 状态 |
|---|---|---|---|
| C1 | `kind: process` 的普通脚本立即退出 0 | 状态稳定为 `exited`，exit_code=0；心跳不会重新拉起；无 App 来源；不判为 App 健康 | done |
| C2 | `kind: process` 的普通脚本常驻 | 状态 `running`；无 App 连接；UI 显示 Process, App 未连接/N/A | done |
| C3 | `kind: process` 非零退出且 `restart: on-failure` | 只由 supervisor 按 backoff 重试；心跳不会绕过策略；最大尝试次数仍未定义 | done |
| C4 | `kind: app` 已初始化，但 `app.py` 不连接 Levier | 进程可 running/exited；App 显示 offline，不显示 healthy | done |

### D. 初始化与运行闭环

| ID | Given / When | 期望行为 | 状态 |
|---|---|---|---|
| D1 | Runner 启动时 App 未初始化 | Runner 仍在线；spec 显示 `blocked`；可以接收 App init task | done |
| D2 | App init task 成功 | 写 `.levier.json`（含 `app_id`）和相对 credentials；Runner 重新预检；若期望 running 则启动 | done |
| D3 | App init task 失败 | `.levier.json` 不落盘或保持原状；spec 仍 `blocked`，错误保留 | done |
| D4 | init task 成功但期望状态为 stopped | 清除 blocked，但保持 stopped，等待显式 Start | done |
| D5 | App 已初始化但进程不连接 | 进程状态与 App 连接状态分别展示；不得把 Runner heartbeat 当作 App online | done |

### E. 生命周期与重复实例

| ID | Given / When | 期望行为 | 状态 |
|---|---|---|---|
| E1 | 停止 managed App | 进程 stopped；App WS 断开并显示 offline | done |
| E2 | 再次 Start | 新 PID/新连接；来源仍为该 runner/spec | done |
| E3 | 同一 runner_id 启动第二个 `levier runner` | 第二个进程因本机锁退出，不能启动重复 App | partial：同用户/同 temp namespace 已保证；跨用户或 systemd `PrivateTmp` 不保证 |
| E4 | 启动第二个同 `app_id` 的 managed process | 控制面拒绝，提示先停止已有进程 | done |
| E5 | Runner 被强制杀死 | 子进程可能成为孤儿；需要 Job Object/PDEATHSIG 或 PID 文件回收 | deferred |
| E6 | spec 改名或从 YAML 删除 | 旧进程可能残留；需要本地状态文件或孤儿回收 | deferred |
| E7 | App rotate-key / disable / delete | 已建立连接不会自动撤销；需要生命周期联动 | deferred |
| E8 | 跨主机同一 `app_id` 多实例 | 未定义连接归属；当前只通过连接来源展示/警告 | deferred |
| E9 | `on-failure` 无限崩溃 | 需要最大尝试次数/熔断；当前只有指数退避 | deferred |

### F. API / UI 观察面

| ID | Given / When | 期望行为 | 状态 |
|---|---|---|---|
| F1 | `GET /admin/managed-processes` | 返回 `app_id`、`app_name`、`kind`、`actual_state`、`last_error` | done |
| F2 | `GET /admin/apps` | 返回 `connections[]`：`connection_id`、`runner_id`、`spec_name`、`connected_at` | done |
| F3 | Runners 页面 | 显示 spec、app 名称、App connected/offline、blocked 原因、连接数警告 | done |
| F4 | Apps 页面 | 显示连接数及来源 `runner/spec`；手工启动显示手工 | done |
| F5 | Pair probe | App 声明 local tools 且 offline 时失败；无 local tools 的 offline App 可通过，但 detail 必须明确 0 连接；UI 仍显示 App offline，不显示 connected | done |

### G. CLI 与文档

| ID | Given / When | 期望行为 | 状态 |
|---|---|---|---|
| G1 | `levier init --credentials-out .levier/credentials.json` | 写 `.levier.json` 的 `app_id` 和项目内相对 credentials 路径 | done |
| G1b | 默认 `levier init` | 使用 profile/default credentials 路径；locator 记录绝对路径；文档明确此差异 | done |
| G2 | `levier runner` 预检失败 | 进程 `blocked`；错误提示 `levier init` 或改用 `kind: process` | done |
| G3 | Console 生成 runner.yaml | 支持 App / Runtime / Process；Process 默认 `python app.py`，可编辑 command | done |
| G4 | 低层 `levier app init --credentials-out` | 不写 `.levier.json`；文档说明 Runner 项目应使用 `levier init` | done |

## 4. 本轮验收命令

```sh
go test ./...
go vet ./...
```

```sh
cd console
npm run typecheck
npm test
npm run build
```

```sh
PYTHONPATH="sdk/python/src;sdk/levier/src" python -m unittest discover -s sdk/python/tests
```

真实栈只读检查：

```sh
curl -H "Authorization: Bearer $ADMIN" http://127.0.0.1:3520/admin/apps
curl -H "Authorization: Bearer $ADMIN" http://127.0.0.1:3520/admin/managed-processes
```

## 5. 已知缺口

- `on-failure` 没有最大尝试次数；长时间崩溃会持续退避重试。
- Runner 被强杀时子进程可能成为孤儿；当前没有 Job Object/PDEATHSIG/PID 文件回收。
- spec 改名/删除、rotate/disable/delete 没有自动清理关联进程。
- 同一 `app_id` 的手工多实例仍可能出现两条 WS；当前只展示和警告，不强制关闭。
- 无 local tools 的 App offline 时 Pair probe 仍可通过（detail 明确 0 连接）；这是工具路由语义，不是 App 健康信号。
- 跨 Runner 的同一 `app_id` 多实例没有连接归属策略。
- `hello.runner_id/spec_name` 在标准部署和 app-gateway 角色都会与 `managed_processes` 强校验（kind/app_id）；只有未配置 RunnerStore 的测试/嵌入场景仍只做展示。

这些缺口不应被“Runner online”掩盖；在修复前保持 `blocked`/`offline`/`duplicate` 的显式展示，而不是折叠成健康状态。
