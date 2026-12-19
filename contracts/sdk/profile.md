<!-- Levier — shared profile / credential resolution baseline (language-neutral). -->

# Profile / 凭据解析基线（v1）

所有语言 SDK 的 App 与 Runtime 绑定必须使用同一组优先级与路径规则。规范实现见
`contracts/sdk/profile_resolution.py`；Python 各包内各有一份逐字节相同的 vendored 副本
（`levier_app/_profile_resolution.py`、`levier_runtime/_profile_resolution.py`、
`levier_mcp_runtime/_profile_resolution.py`），由
`tests/contract/test_contract.py` 与同步脚本 `scripts/sync_sdk_profile.py` 锁定，禁止手工分叉。

## 1. 用户 profile 路径

按以下**平台分支**取位置（与 `profile_resolution.py` 完全一致）：

1. `LEVIER_HOME` 非空 → `$LEVIER_HOME/config.yaml`（所有平台优先）
2. Windows（`os.name == "nt"`）：
   - `APPDATA` 非空 → `%APPDATA%/levier/config.yaml`
   - 否则 → `~/.config/levier/config.yaml`（Windows 不读取 `XDG_CONFIG_HOME`）
3. macOS（`sys.platform == "darwin"`）→ `~/Library/Application Support/levier/config.yaml`
   （macOS 不读取 `XDG_CONFIG_HOME`）
4. 其他平台（Linux/Unix）：
   - `XDG_CONFIG_HOME` 非空 → `$XDG_CONFIG_HOME/levier/config.yaml`
   - 否则 → `~/.config/levier/config.yaml`

## 2. 扁平 profile 解析

不引入 YAML 依赖；逐行处理：

- 读取时容忍 UTF-8 BOM 与 CRLF；文件不存在/不可读/非 UTF-8 时返回空映射（不抛异常）；
- 去除首尾空白；空行、`#` 开头、不含 `:` 的行忽略；
- 以第一个 `:` 分割 key/value，各自 strip；空 key 忽略；
- 标量解码：
  - 双引号包围（`"..."`）：按 JSON string 解码转义；非法转义/非法 JSON 时忽略该行；
  - 单引号包围（`'...'`）：去掉外层并把 `''` 还原为 `'`；未闭合时忽略该行；
  - 其他：按 plain 标量使用（trim 后文本）；
- 同 key 后出现者覆盖前者；未知 key 读取时忽略（保证前向兼容）。

### 2.1 规范字段与写入格式

规范 profile 字段全集为：`server`、`admin_token`、`credentials`、`app_name`、`mcp_refs`、
`runtime_name`（旧 `runtime` 只读兼容）、`runtime_token`、`middleware_address`、
`runtime_config`、`mcp_socket`、`control_config`、`stack_file`。新增字段必须先修订本节。

- 写入格式：UTF-8（无 BOM）、LF 换行、每行一个 `key: value` 顶层标量，禁止嵌套映射/列表；
  key 匹配 `[a-z_][a-z0-9_]*`。
- 值编码：安全 plain 标量可不加引号；需要保留首尾空白或包含 `#`、引号、控制字符，
  或可能被 YAML 误解析为布尔/数字/空值时，写入方必须使用双引号 JSON 字符串转义；
  读取方按 §2 解码，保证 Go/Python 等实现逐字节一致。
- 写入必须原子（同目录临时文件 + rename）、父目录 0700、文件 0600（POSIX）；
  写失败不得破坏旧文件。
- `runtime_name` 是**用户 profile** 的规范字段：写入方必须只写 `runtime_name`；读取方必须同时接受旧字段
  `runtime` 与 `runtime_name`，两者同时存在时 `runtime_name` 优先。旧字段兼容的移除必须
  走主版本变更。项目 `.levier.json` 的 runtime 字段名保持为 `runtime`（参考实现按该字段读取）。
- profile 中只允许保存本地/显式 token（`admin_token`、`runtime_token`）；App `api_key`、
  provider key、daemon/runner/console token 禁止写入 profile。`admin_token` 仅可用于
  `profile.server` 对应的目标；`runtime_token` 仅可用于由 profile `middleware_address`
  （或缺省由 `profile.server` 推导的 `host:3522`）对应的 gRPC 目标；目标地址被显式改变时
  必须忽略对应 profile token。具体 CLI 解析与秘密输出规则见 `docs/specs/CLI_PARADIGM.md`。

## 3. 项目配置 `.levier.json`

从当前工作目录读取 `.levier.json`；仅接受 JSON 对象，否则视为空映射。

## 4. App 凭据路径优先级

1. 显式 override（SDK 显式参数 / CLI `--credentials`；`profile_resolution.py` 的 `resolve_app_credentials_path(..., override=...)`）
2. `LEVIER_APP_CREDENTIALS`
3. `LEVIER_CREDENTIALS`
4. 项目 `.levier.json.credentials`（字符串且非空）
5. profile `credentials`
6. profile 所在目录下 `<app_name>.json`（默认 `app.json`）

路径支持 `~` 展开。

## 5. App server 优先级

1. 显式 override 参数
2. `LEVIER_SERVER`
3. `LEVIER_APP_URL`
4. `LEVIER_URL`
5. 项目 `.levier.json.server`
6. profile `server`
7. 凭据文件内 `server`
8. 默认 `http://127.0.0.1:3520`

结果必须去除尾部 `/`。

## 6. App MCP refs 优先级

1. `LEVIER_APP_MCP_REFS`（逗号分隔）
2. 项目 `.levier.json.mcp_refs`
3. profile `mcp_refs`

每一项 strip 后去空。

## 7. Runtime profile 默认值

- 配置文件路径：显式 `--config`/参数 > `LEVIER_RUNTIME_CONFIG` > profile `runtime_config`（当前步骤由 `Runtime.from_config` 应用）。
- Runtime 名称 fallback：`LEVIER_RUNTIME_NAME` > 项目 `.levier.json.runtime` > profile `runtime_name` > profile 旧字段 `runtime` > 空值（由调用方决定静态默认；CLI `runtime init/start` 可先应用 `.levier-runtime.json.runtime_name` 作为显式 override，空值时再使用 cwd basename/local；参考函数 `resolve_runtime_name`）。
- App 名称 fallback：`LEVIER_APP_NAME` > 项目 `.levier.json.app_name` > profile `app_name` > 空值（由调用方决定默认；CLI 非 `app init` 命令回退 cwd basename 安全化 → `my-app`，`app init` 要求显式名或 `LEVIER_APP_NAME`；参考函数 `resolve_app_name`）。
- Runtime token fallback：`LEVIER_RUNTIME_TOKEN` / `auth_token_file` > profile `runtime_token`（仅当目标 gRPC 地址与 profile `middleware_address` 或由 profile `server` 推导的 `host:3522` 绑定匹配时；参考函数 `bound_runtime_token`）；本地默认地址在允许本地默认值时可用开发凭据 `change-me`。
- MCP socket：`LEVIER_MCP_RUNTIME_SOCKET` > profile `mcp_socket`（客户端默认；MCP Runtime 进程自身的服务端 endpoint 解析在保留该规则的前提下，可优先采用 `--socket`/`--addr` 与服务端专用 `LEVIER_MCP_SOCKET`/`LEVIER_MCP_ADDR` 等 env，完整优先级见 `docs/specs/CLI_PARADIGM.md CLI-WRAP-006`）。
- 中间件地址 fallback：显式/环境变量 `LEVIER_MIDDLEWARE_ADDRESS` > `middleware.address` > profile `middleware_address` > 从 profile `server` 推导 `host:3522` > `127.0.0.1:3522`。

## 8. 变更规则

新增/调整任何优先级必须：

1. 先改本节与 `contracts/sdk/profile_resolution.py`；
2. 运行 `python scripts/sync_sdk_profile.py` 同步全部 vendored 副本；
3. 更新 `tests/contract/test_contract.py` 的共享用例；
4. 所有语言绑定按同一份用例验收。
