# Levier App 快速指南

本目录对应 Levier App `{{APP_NAME}}`，凭据文件是 `{{CREDENTIALS}}`。

SDK 负责凭据读取、HTTP 鉴权、WebSocket 生命周期与重连、工具注册和本地工具调用的传输；你只需要写普通 Python 函数并用 `@tool` 声明工具，然后交给 `App`。

## 快速开始

`app.py`：

```python
from levier import App, tool

counter = {"value": 0}


@tool
def counter_add(delta: int) -> dict:
    """Add an integer delta to the counter."""
    counter["value"] += delta
    return {"value": counter["value"]}


@tool
def counter_get() -> dict:
    """Read the current counter value."""
    return {"value": counter["value"]}


app = App(tools=[counter_add, counter_get])


if __name__ == "__main__":
    app.run()
```

启动并保持连接：

```sh
levier dev
# 或显式指定凭据直接运行：
python app.py
```

`levier dev` 默认运行当前目录的 `app.py`，并从项目 `.levier.json` 或用户 profile 读取凭据。如果是低层 `levier app init --credentials-out` 初始化的项目，使用 `levier dev --credentials {{CREDENTIALS}}` 或设置 `LEVIER_CREDENTIALS`。

## 工具（Tools）

- `@tool` 从函数签名生成 JSON Schema，支持 `int`、`str`、`float`、`bool`、`list`、`dict` 以及带默认值或 `Optional` 的参数；函数 docstring 的第一行作为工具描述。
- 自定义名称、描述、schema 或超时时使用 `@tool(name="...", description="...", schema={...}, timeout_ms=...)`，或在 `App` 上使用 `@app.tool(...)` / `app.add(fn)`。
- 工具 handler 运行在 App 进程内，可以直接访问进程内状态；抛出的异常会映射为工具错误结果。
- 工具超时默认 10 秒，可按工具通过 `timeout_ms` 覆盖。

## App 接口

- `App(tools=[...], mcp=["github"], runtime="react1", credentials=..., server=...)`：加载凭据并注册工具；`mcp` 可以传一个名称或名称列表。
- `app.run()` / `app.serve()`：连接控制面并持续服务工具调用，直到收到信号或调用 `app.stop()`。
- `app.run("Add 2, then add 3.")`：临时启动连接、提交一次 Run、等待并打印最终回复后关闭；可通过 `runtime`、`provider`、`model`、`max_steps`、`run_ms`、`tool_ms`、`on_wait` 覆盖默认值。
- `app.submit_run(prompt, ...)` / `app.wait_run(run_id)` / `app.get_run(run_id)` / `app.get_events(run_id)` / `app.cancel_run(run_id)` / `app.resume_run(run_id, ...)`：直接操作 Run（需要先保持连接，例如在后台线程里调用 `serve()`）。
- `app.list_model_providers()` / `app.tools_manifest()` / `app.list_sessions()`：读取控制面可用的 provider、已注册工具和会话。
- `app.stop()`：停止正在运行的 `run()` / `serve()`。

一次性的 App 内 Run 示例：

```python
result = app.run("Add 2, then add 3.", runtime="react1")
```

## MCP 引用

App 本身不需要 MCP 客户端代码；声明需要的 MCP Server 名称即可：

```python
app = App(tools=[counter_add], mcp=["github", "e2e-echo"])
```

也可以在初始化时固定：

```sh
levier app init --name {{APP_NAME}} --mcp-ref github,e2e-echo
```

或设置环境变量 `LEVIER_APP_MCP_REFS=github,e2e-echo`。Runtime 会把这些引用解析成本次 Run 可用的 MCP 工具。

## Run 与模型

- Run 由控制面调度，App 只负责提供本地工具。模型 provider 和 API key 配置在控制面，不会进入 App 进程。
- 未指定 `provider` / `model` 时使用控制面的默认模型；控制面未配置时，可在 Models 页面或 `levier model connect` 配置。
- 本地开发也可以用 CLI 提交 Run：

```sh
levier run "hello" --runtime echo1
levier run "Add 2, then add 3." --runtime react1
```

- 需要跨 Run 上下文时，不要依赖 App 进程内存；给 `app.run` / `submit_run` 传同一个 `session_id`，并使用声明 `session` 能力且配置持久化 store 的 Runtime（`runtime_type="longterm"` 是兼容写法）。

## 凭据与安全

- `{{CREDENTIALS}}` 是 0600 凭据文件，包含 App ID、名称、服务地址和 App API key；不要提交到 Git。
- 运行中的 App 只需要凭据文件，不需要 Admin token。
- 检查接入：`levier app check --credentials {{CREDENTIALS}}`。
- 凭据丢失时轮换 key：`levier init --rotate`，或 `levier app rotate-key --credentials {{CREDENTIALS}} --yes`；轮换后旧 key 立即失效。
- 多 App 或 Runner 监管的项目用 `.levier.json` 固定 `app_id`、`credentials`、`server`、`runtime`；可用 `levier init --credentials-out .levier/credentials.json` 写入项目内凭据。

## 参考

- 本文件只覆盖常用接口的一句话说明；完整签名、参数和边界语义以 [Levier 文档](https://fluffytighnari.github.io/Levier/docs/) 与 SDK docstring 为准。
- 首选写法是 `from levier import App, tool`；低层 `levier_app.LevierApp` 仍可用于已有接入。
- 当前入口约定为 `app.py`；如需其他文件名，用 `levier dev --file <path>` 显式指定。
