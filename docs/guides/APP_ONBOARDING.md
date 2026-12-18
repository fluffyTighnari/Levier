# App onboarding（详细版）

> SDK 分层、能力分级、统一操作与 App 侧上下文管理规范见
> [`SDK_PARADIGM.md`](../specs/SDK_PARADIGM.md)。
>
> 黄金路径见 [`QUICKSTART.md`](QUICKSTART.md)。首选写法是
> `from levier import App, tool`，schema 由函数签名自动生成。
>
> 本文保留为 `levier_app` 低层适配器和协议细节的参考。

This page is the App-side onboarding guide. The full two-sided walkthrough is
in the repository [`README.md`](../README.md); the SDK reference is
[`sdk/python/README.md`](../../sdk/python/README.md).

## 1. What an App owns

An App owns:

- business state
- local tool handlers
- tool JSON schemas
- its own UI/API entry point

The SDK owns:

- reading the App credentials file
- HTTP authentication
- WebSocket lifecycle and reconnect
- tool registration
- `local_tool_call` / `local_tool_result`
- tool error mapping

## 2. Register App credentials

```sh
export LEVIER_ADMIN_TOKEN=admin-change-me

levier app init \
  --name counter-agent \
  --server http://127.0.0.1:3520 \
  --credentials-out ./data/agent/credentials.json
```

For MCP tools, register the server first and add a reference:

```sh
levier mcp add \
  --name e2e-echo \
  --transport stdio \
  --config-file ./mcp-echo.json

levier app init \
  --name counter-agent \
  --mcp-ref e2e-echo \
  --credentials-out ./data/agent/credentials.json
```

The credentials file is 0600. The App API key is separate from any model
provider key. App initialization (both `levier app init` and `levier init`)
writes an `APP_GUIDE.md` quick guide in the project directory without
overwriting an existing guide or the project `README.md`; the Console's App
initialization task does the same with project-relative credentials.

For a project supervised by `levier runner`, use `levier init` instead of
`app init --credentials-out`. Add `--credentials-out .levier/credentials.json`
when you want a project-local, portable locator; `levier init` records the
`app_id` in `.levier.json`. The Console's App initialization task always writes
project-relative credentials. `kind: app` preflight uses that locator to verify
the App/server before starting the process.

## 3. Register local tools

```python
from levier_app import LevierApp

counter = {"value": 0}


def register_tools(app):
    @app.tool(
        "counter_add",
        description="Add an integer to the counter.",
        schema={
            "type": "object",
            "properties": {"delta": {"type": "integer"}},
            "required": ["delta"],
            "additionalProperties": False,
        },
    )
    def counter_add(arguments):
        counter["value"] += arguments["delta"]
        return {"value": counter["value"]}

    @app.tool("counter_get", schema={"type": "object", "properties": {}})
    def counter_get(_arguments):
        return {"value": counter["value"]}


if __name__ == "__main__":
    raise SystemExit(LevierApp.run_cli(register_tools))
```

MCP references can also be declared in code or via environment:

```python
app = LevierApp.from_credentials(mcp_refs=["e2e-echo"])
```

```sh
export LEVIER_APP_MCP_REFS=e2e-echo
```

## 4. Submit a Run

Use `LevierApp` with the same credentials file:

```python
from levier_app import LevierApp

app = LevierApp.from_credentials()

providers = app.list_model_providers()
run = app.submit_run(
    "Add 2, then add 3, then read the counter.",
    runtime="react1",
    provider="deepseek",
    model="deepseek-flash",
)
result = app.wait_run(run["run_id"], timeout=120)
events = app.get_events(run["run_id"])
```

Or use the CLI:

```sh
levier run submit \
  --credentials ./data/agent/credentials.json \
  --runtime react1 \
  --provider deepseek \
  --model deepseek-flash \
  --prompt "Add 2, then add 3, then read the counter." \
  --watch
```

## 5. Public API key vs model key

| Key | Used by | Managed by |
|---|---|---|
| App API key `mw_...` | App HTTP/WS | `levier app init` |
| Model provider key | control plane -> Runtime | `levier model connect` + managed secret |
| Daemon token | Runtime -> control plane | deployment config |

App code never receives the model provider key.

## 6. Useful commands

```sh
levier app show --credentials ./data/agent/credentials.json
levier app check --credentials ./data/agent/credentials.json
levier app rotate-key --credentials ./data/agent/credentials.json --yes
levier run show --run-id <id> --events --credentials ./data/agent/credentials.json
```
