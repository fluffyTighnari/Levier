<!-- Levier — shared profile / credential resolution baseline (language-neutral). -->

# Profile / 凭据解析基线（v1）

所有语言 SDK 的 App 与 Runtime 绑定必须使用同一组优先级与路径规则。规范实现见
`contracts/sdk/profile_resolution.py`；Python 两个 SDK 包内各有一份逐字节相同的 vendored 副本
（`levier_app/_profile_resolution.py`、`levier_runtime/_profile_resolution.py`），由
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

- 去除首尾空白；空行、`#` 开头、不含 `:` 的行忽略；
- 以第一个 `:` 分割 key/value，各自 strip；
- 两端同为单引号或双引号时去掉一层引号；
- 同 key 后出现者覆盖前者；
- 文件不存在/不可读时返回空映射（不抛异常）。

## 3. 项目配置 `.levier.json`

从当前工作目录读取 `.levier.json`；仅接受 JSON 对象，否则视为空映射。

## 4. App 凭据路径优先级

1. `LEVIER_APP_CREDENTIALS`
2. `LEVIER_CREDENTIALS`
3. 项目 `.levier.json.credentials`（字符串且非空）
4. profile `credentials`
5. profile 所在目录下 `<app_name>.json`（默认 `app.json`）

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
- Runtime 名称 fallback：`LEVIER_RUNTIME_NAME` > profile `runtime_name` > `local`（由 config loader 应用）。
- Runtime token fallback：`LEVIER_RUNTIME_TOKEN` / `auth_token_file` > profile `runtime_token`；本地默认地址在允许本地默认值时可用开发凭据 `change-me`。
- MCP socket：`LEVIER_MCP_RUNTIME_SOCKET` > profile `mcp_socket`。
- 中间件地址 fallback：显式/环境变量 `LEVIER_MIDDLEWARE_ADDRESS` > `middleware.address` > profile `middleware_address` > 从 profile `server` 推导 `host:3522` > `127.0.0.1:3522`。

## 8. 变更规则

新增/调整任何优先级必须：

1. 先改本节与 `contracts/sdk/profile_resolution.py`；
2. 运行 `python scripts/sync_sdk_profile.py` 同步两份 vendored 副本；
3. 更新 `tests/contract/test_contract.py` 的共享用例；
4. 所有语言绑定按同一份用例验收。
