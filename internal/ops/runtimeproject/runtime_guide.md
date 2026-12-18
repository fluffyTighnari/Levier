# Levier Runtime 快速指南

本目录由 Levier 初始化，入口文件是 `{{ENTRYPOINT}}`。

SDK 负责连接、心跳、重连、事件序列、取消和工具传输；你只需要实现 `run(ctx)`。
详细参数、类型和边界语义优先查阅 [Levier 文档](https://fluffytighnari.github.io/Levier/docs/) 与 SDK docstring，这份指南只提供能力、通用接口和可选模块的一句话说明。

## 快速开始

```python
from levier import Context, Runtime, RuntimeCapabilities

CAPABILITIES = RuntimeCapabilities(custom_events=True, session=True)


async def run(ctx: Context) -> str:
    text = ctx.input[-1].content if ctx.input else "hello"

    # Runtime holds the conversation across Runs in its session store.
    state = await ctx.session.load(default={"messages": []})
    history = list(state.get("messages") or [])
    messages = [*history, {"role": "user", "content": text}]

    response = await ctx.chat(messages, tools=[])
    answer = str(getattr(response, "content", "") or "").strip()

    # One final reply, then optional custom events.
    await ctx.finish(
        answer,
        events=[("intent", {"intent_type": "chat", "ended": False})],
    )
    history.extend([
        {"role": "user", "content": text},
        {"role": "assistant", "content": answer},
    ])
    state["messages"] = history[-50:]
    await ctx.session.save(state)
    return "completed"


if __name__ == "__main__":
    Runtime.start(run, capabilities=CAPABILITIES)
```

对应的 `runtime.yaml` 会话配置：

```yaml
runtime:
  type: longterm
  session:
    store: file        # memory 仅用于本地测试；相对 path 按 runtime.yaml 所在目录解析
    path: sessions
```

完整的 session + App 工具 + `ctx.call_json()` 示例可用 `levier runtime init --template session-chat` 生成。

启动：

```sh
python {{ENTRYPOINT}}
# 或使用 Levier profile：
levier runtime start --file {{ENTRYPOINT}}
```

`run(ctx)` 返回 `"completed"`、`"failed"`、`"cancelled"`；需要暂停等待外部恢复时使用 `ctx.wait()` 并返回 `"waiting"`。

## 能力（Capabilities）

能力只写在 Python 入口代码的 `Runtime.start(..., capabilities=...)` 中，不要写进 `runtime.yaml`（`runtime.capabilities` 会被拒绝）。能力可以任意组合；Run 请求某个能力时，控制面只会把 Run 调度到声明了全部所需能力的 Runtime。

```python
from levier import Context, Runtime, RuntimeCapabilities

CAPABILITIES = RuntimeCapabilities(
    checkpoint=True,
    waiting=True,
    custom_events=True,
)


if __name__ == "__main__":
    Runtime.start(run, capabilities=CAPABILITIES)
```

也可以直接写名称列表：`Runtime.start(run, capabilities=["checkpoint", "waiting"])`。

- `checkpoint`：允许 `await ctx.checkpoint(state)` 保存 bytes 或 mapping 形式的不透明状态，供重试/恢复读取。
- `waiting`：允许 `return await ctx.wait(state)` 暂停并等待外部 resume，会自动隐含 `checkpoint`。
- `session`：允许跨同一 session 的多次 Run 保存状态（使用 `ctx.session_id`），需要配置 `runtime.session.store`（`memory` 或 `file`）及 file store 的 `path`，否则启动会报错。
- `custom_events`：允许 `ctx.emit_custom(...)` 以及 `ctx.agent(...)` 发出的子代理事件。
- `runtime_tools`：允许用 `ctx.register_tool(...)` 或 `@ctx.tool(...)` 注册进程内本地工具。
- `providers`：声明 Runtime 会自行接入模型 provider 调用能力，而不是只依赖平台解析的 `ctx.chat`。
- `sandbox`：声明 Runtime 运行在隔离沙箱执行环境中。

需要 `on_start` / `on_shutdown` 生命周期钩子时，使用 `Runtime.start_driver(driver)`，并在 Driver 上提供 `capabilities = RuntimeCapabilities(...)` 属性。

## 通用接口（核心 SDK）

入口与类型：
- `Runtime.start(run, *, capabilities=None, config=None, environ=None, handle_signals=True)`：用默认配置启动一个 `run(ctx)` Runtime 进程。
- `Runtime.start_driver(driver, ...)`：启动带 `on_start` / `on_shutdown` 钩子的 Runtime Driver。
- `Runtime.from_config(path=None, ...)`：从 `runtime.yaml`、用户 profile 或默认值构造 Runtime，可继续 `.run(run, capabilities=...)`。
- `RuntimeCapabilities(...)` / `.from_names([...])`：声明或规范化能力集合，`waiting` 会自动展开为 `checkpoint + waiting`。
- `RuntimeDriver`：带 `capabilities`、`run(ctx)` 以及可选生命周期钩子的驱动协议。

`RunContext`（别名 `Context`）常用输入：
- `ctx.input`：本次 Run 的输入消息 `list[Message]`，最后一条通常是用户输入。
- `ctx.params`：本次 Run 的参数映射。
- `ctx.model`：控制面解析好的 `ModelConfig`，未配置模型时为 `None`。
- `ctx.tools`：本次可见工具的 `ToolSpec` 列表。
- `ctx.mcp_bindings`：本次可用的 MCP 绑定 `McpBinding` 列表。
- `ctx.timeouts`：Run 与工具的毫秒级超时配置 `Timeouts`。
- `ctx.session_id` / `ctx.resume_from`：会话 ID 与上次 checkpoint 字节，用于 session/resume。
- `ctx.session`：当前 session 的 JSON 状态 helper（`load(default=None)` / `save(state)` / `edit(default=None)` / `load_raw()` / `save_raw(bytes)` / `delete()` / `available` / `session_id`）；需要 `session` 能力、非空 `session_id` 与已配置的 `runtime.session.store`。
- `ctx.resume_value` / `ctx.resume_value_set`：外部恢复值及是否显式提供（可区分 JSON null 与未提供）。
- `ctx.cancelled`：控制面是否已请求取消当前 Run。
- `ctx.runtime_name` / `ctx.run_id` / `ctx.app_id` / `ctx.trace_id` / `ctx.attempt`：当前 Run 的身份与尝试次数。
- `ctx.logger`：已带 run/app/runtime/attempt/trace 上下文的 logger。
- `ctx.subagents`：当前 Run 的子代理注册表，可用 `all()` / `running()` / `get()` / `as_dicts()` 查询。

`RunContext` 常用方法（均为 async）：
- `await ctx.reply(text, *, role="assistant")`：发送一条完成的 assistant 消息。
- `await ctx.finish(text, *, role="assistant", events=None)`：发送一条最终回复，随后按顺序发送 `(name, payload)` 形式的 custom events，避免重复 `MESSAGE_COMPLETED`。
- `await ctx.emit(event_type, data, *, ephemeral=False, name="", schema_version="")`：发送固定协议事件，SDK 负责序号和封包。
- `await ctx.emit_custom(name, data, *, schema_version="1", ephemeral=False)`：发送自定义事件（需要 `custom_events`）。
- `await ctx.toolbox()`：构建并返回包含 App、global、MCP 与 Runtime-local 工具的统一 `Toolbox`。
- `await ctx.chat(messages=None, *, tools=None, on_delta=None)`：用本次 Run 解析的模型发起 chat completion，默认使用全部可见工具。
- `await ctx.invoke(call, *, toolbox=None)`：执行单个模型 tool call 并返回 `ToolResult`。
- `await ctx.invoke_all(response, *, toolbox=None)`：执行模型响应里的全部 tool calls，返回 `ToolResult` 列表。
- `await ctx.call_tool(name, arguments=None, *, timeout_ms=None, emit_events=True, invocation_id="")`：调用 Runtime-local 或经桥接的 App/global/MCP 工具。
- `await ctx.call_json(name, arguments=None, *, timeout_ms=None, emit_events=True, invocation_id="", default=...)`：调用工具并解析 JSON；失败时抛 `ToolCallError`，传 `default` 时失败返回默认值。
- `ctx.register_tool(name, handler, *, description="", schema=None, timeout_ms=0)`：注册进程内 Runtime-local 工具（需要 `runtime_tools`，且在首次 `toolbox()`/`chat()` 前）。
- `@ctx.tool(name=None, ...)`：`register_tool` 的装饰器形式。
- `await ctx.error(code, message, *, retryable=False, data=None)`：发送标准化 `ERROR` 事件。
- `await ctx.checkpoint(state)`：保存不透明 checkpoint（需要 `checkpoint`）。
- `await ctx.wait(state)`：保存 checkpoint 并返回 `"waiting"`，用于暂停等待外部恢复（需要 `waiting`）。
- `await ctx.close_toolbox()`：关闭 toolbox 打开的 MCP 会话。
- `async with ctx.agent(name, *, agent_id=None) as sub`：在同一 Run 内启动子代理 `SubagentContext`（需要 `custom_events`）。

工具与结果：
- `Toolbox`：可迭代、可索引的工具集合，提供 `find(name)`、`local()`、`mcp()`、`specs()`、`call(...)`、`close()`。
- `Tool`：统一工具对象，含 `name`、`description`、`schema_json`、`scope` 和 `await call(arguments)`。
- `ToolResult`：统一工具结果，含 `ok`、`result_json`、`error_code`、`error_message`、`retryable` 与 `.json(default=...)` 解析方法。
- `ToolCallError`：`call_json` / `ToolResult.json()` 失败时抛出的异常，带 `tool_name`、`error_code`、`error_message`、`retryable` 和原始 `result`。
- `SubagentContext`：子代理视图，带 `agent_id`、`name`、`reply`/`error`/`emit`/`emit_custom`，其余属性委托父 `RunContext`。

数据与配置类型：
- `Message` / `ModelConfig` / `ToolSpec` / `McpBinding` / `Timeouts`：Run 输入与工具交互使用的纯数据结构。
- `RuntimeConfig` / `MiddlewareConfig` / `load_runtime_config(path=None, ...)`：读取 Runtime 进程身份、连接、会话存储等配置。
- `RuntimeUsageError` / `ConfigError` / `SessionUnavailableError`：Runtime 用法错误、配置错误与 session 未配置错误。

常见调用组合：

```python
tools = await ctx.toolbox()
reply = await ctx.chat(ctx.input, tools=tools)
results = await ctx.invoke_all(reply, toolbox=tools)

result = await ctx.call_tool("tool_name", {"arg": "value"})
await ctx.reply(result.result_json)
```

## 专有包接口（可选模块）

核心包不会自动导入这些模块，只在需要时显式导入：

- `levier_runtime.human`：`register_ask_human(ctx, ...)` 注册 `ask_human` 工具；`ask_human(arguments)` 抛出暂停异常让 Run 进入 `waiting`，适合需要人工回答或审批的流程。
- `levier_runtime.session`：会话存储层——`SessionStore` 协议、`MemorySessionStore`、`FileSessionStore`、`SessionHandle`、`from_config(store, path)`；使用 `session` 能力时配置 `runtime.session.store` 与 `path`。
- `levier_runtime.llm`：可选模型调用层——`ProviderRouter`、`OpenAICompatibleProvider`、`AnthropicProvider`、`LLMProvider`、`LLMResponse` 以及 `Message`/`ModelConfig`/`ToolSpec` 等，适合自己编写模型循环。
- `levier_runtime.react`：可选 ReAct 循环——`ReactAgent(provider, ..., session_store=..., human_tools=..., sandbox=...)`、`.capabilities()`、`.run(ctx)`，以及 `CheckpointState`/`capture`/`CheckpointError`。
- `levier_runtime.mcp`：MCP Runtime JSON-RPC 客户端——`McpRuntimeClient`（`health`/`open`/`call`/`close_session`/`close`）、`McpSessionInfo`、`McpRuntimeError`；通常直接用 `ctx.toolbox()` 即可，不需要手动创建。
- `levier_runtime.tools`：低层工具适配接口——`ToolProvider`、`ToolExecutor`、`as_tool_provider` 等，用于把自定义工具源接入 `ReactAgent`。

本地工具示例：

```python
async def run(ctx: Context) -> str:
    @ctx.tool(
        "lookup_order",
        description="Look up one order.",
        schema={
            "type": "object",
            "properties": {"order_id": {"type": "string"}},
            "required": ["order_id"],
        },
    )
    async def lookup_order(arguments):
        return {"order_id": arguments["order_id"], "status": "paid"}

    result = await ctx.call_tool("lookup_order", {"order_id": "o-1"})
    await ctx.reply(result.result_json)
    return "completed"
```

## 参考

- 本文件只覆盖常用接口的一句话说明；完整签名、参数、返回值和边界语义以 [Levier 文档](https://fluffytighnari.github.io/Levier/docs/) 与 SDK docstring 为准。
- 当前 `{{ENTRYPOINT}}` 默认是业务逻辑示例；按需在 `Runtime.start(..., capabilities=...)` 中声明能力。
