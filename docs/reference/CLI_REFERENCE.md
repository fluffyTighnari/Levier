# Levier CLI reference

This page describes the supported operational surface. The main onboarding
walkthrough lives in the repository [`README.md`](../README.md).

## Public surface

The golden path is intentionally small:

```text
levier up
levier init [name]
levier model connect --url URL --key KEY --model MODEL
levier dev
levier run "prompt"
levier runtime init
levier runtime start
levier status
levier console
levier runner
levier logs
levier down
```

Advanced/compatibility commands remain available but are not part of the main
help:

```text
levier setup
levier doctor
levier serve
levier app init|show|check|list|rotate-key   # internal/automation
levier mcp list|add|remove
levier run submit|watch|show|cancel
levier runtime list
levier stack up|down|ps|logs
```

`levier setup` writes a user-level profile (locators only, never an App key or
admin token). Client commands read it before falling back to built-in defaults.
The profile is stored at `%APPDATA%\levier\config.yaml` on Windows and
`~/.config/levier/config.yaml` on Linux/macOS; `LEVIER_HOME` overrides it.

Admin/operator commands are grouped under `levier admin`:

```text
levier admin ops runs|daemons|tasks
levier admin migrate status|up
levier admin maintenance status|prune
levier admin config check|print
levier admin daemon check
levier admin describe
levier admin selfcheck [--deep]
```

Old top-level aliases remain for deployment compatibility, but new scripts
should use `levier admin ...`.

## Golden path

```sh
levier up                      # prepare .env, start the local stack, wait, sync profile
# console: http://127.0.0.1:3521
levier model connect --url https://api.deepseek.com --key sk-... --model deepseek-chat
levier init --runtime echo1    # App name defaults to the current directory
levier dev                     # serves ./app.py with profile defaults
levier run "hello"             # uses the profile App, runtime, and provider
levier run "hello" --with-app  # starts ./app.py for the duration of the Run
levier runtime init            # writes ./runtime.py, ./RUNTIME_GUIDE.md, ./.levier-runtime.json; registers the runtime when Admin token is available
levier runtime init --template session-chat  # writes a session-aware runtime.py and starter runtime.yaml (existing runtime.yaml is kept)
levier runtime start           # serves the runtime with profile defaults
```

`levier init` writes the App identity to the default 0600 credentials location
and records `server`, `runtime`, `app_name`, and MCP refs in the user profile.
It also writes an `APP_GUIDE.md` quick guide in the current project directory
without overwriting an existing guide or the project `README.md`. The paths
and tokens are not part of the onboarding surface. After `levier up` on the
local stack, the Admin token is stored in the 0600 user profile, so this
command does not need `--admin-token`.

If `--runtime` is omitted and no project/profile runtime is configured, the
control plane resolves the App's default Runtime binding. Set the binding from
the console's Apps page, or pass `--runtime`. A Run without either is rejected
with a message that names both options.

`levier model connect` infers the provider name and adapter from the URL,
generates the secret reference, stores the key through the Admin API, and makes
the provider the default. `--name` and `--adapter` remain available if the URL
is ambiguous.

## Local stack lifecycle

`levier up` is the single local-stack entry point. Before starting Compose it
creates `data/`, initializes `.env` (mode 0600) with generated
`POSTGRES_PASSWORD` and token values while preserving existing values and the
running database password, rejects placeholder tokens unless
`--allow-weak-secrets` is passed, and checks that the local ports are free when
no console is already responding. It builds images only when required images
are missing; `--build` forces a rebuild and `--no-build` fails if images are
missing. After Compose starts it waits for the control plane and console
`/readyz` endpoints, syncs the loopback profile (admin/runtime tokens, stack
file, gRPC and MCP addresses), and opens the console when stdout is a terminal
(`--no-open` disables that).

```sh
levier up [--file PATH] [--server URL] [--profile CSV] [--build|--no-build]
          [--env-file PATH] [--all|--demo] [--wait=false] [--dry-run]
          [--mode containers|host] [--runner-config PATH] [--no-open]
          [--allow-weak-secrets] [--timeout DUR]
levier down [--file PATH] [--env-file PATH] [--volumes] [--dry-run]
levier logs [--file PATH] [--env-file PATH] [--tail N] [--follow|-f] [--dry-run] [service...]
levier ps [--file PATH] [--env-file PATH] [--dry-run]
```

- `--all` and `--demo` initialize the `counter-agent` credentials in
  `data/agent/credentials.json` (when missing) and start the `agent` container;
  `--all` is kept as an alias for `--demo`.
- `--mode host` starts only the core containers and starts a local
  `levier runner --config runner.yaml` in the background (pid/token/log files
  under `data/run` and `data/logs`). `levier down` stops that host runner.
- `--dry-run` prints the planned Compose commands without writing `.env` or
  `data/` and without contacting Docker.
- `levier stack up|down|ps|logs` remains the low-level raw Compose wrapper.
- In a source checkout, `./start.sh` and `.\start.ps1` are thin wrappers over
  these commands: they locate or build `bin/levier` and forward the legacy
  flags; stack behavior lives in the CLI.

## Web console

`levier console` serves the browser console on its own listener and proxies the
API to the control plane. The admin token is injected on the server; the browser
never receives it.

```sh
LEVIER_ADMIN_TOKEN=... levier console \
  --listen 127.0.0.1:3521 \
  --upstream http://127.0.0.1:3520
```

- `--admin-token-file PATH` is preferred over `--admin-token`; otherwise
  `LEVIER_ADMIN_TOKEN`, `LEVIER_HTTP_ADMIN_TOKEN`, or the user profile is used.
- `--console-token` / `--console-token-file` sets `X-Console-Token` for actor
  trust on future write endpoints.
- `--allow-origin http://localhost:5173` is required for the Vite dev server.
- Non-GET proxy requests with a cross-site `Origin`/`Referer` are rejected with
  403.
- The SPA is embedded after `make console-build`; a clean checkout serves a
  placeholder page. `make console-test` runs the frontend tests, and
  `make console-smoke` checks a running console.

## Host runner

> **Beta**: Runner host interaction, orphan cleanup, spec lifecycle, and credential-rotation linkage are still being validated. See `docs/specs/RUNNER_BEHAVIOR_MATRIX.md` for verified boundaries.

`levier runner` supervises processes that the host operator has explicitly
approved in `runner.yaml`. The control plane can only change their desired
state; it never sends a command line.

```sh
levier runner --config runner.yaml \
  --server http://127.0.0.1:3520 \
  --token-file ./deploy/secrets/levier_runner_token
```

- `--config` defaults to `runner.yaml` or `LEVIER_RUNNER_CONFIG`.
- `--server` overrides the config file.
- `--token` / `--token-file` override the config token.
- `--id` overrides the runner id; `--interval` overrides the heartbeat interval.
- `token_file` in `runner.yaml` is resolved relative to the config file; the
  `--token-file` flag overrides it.
- `app_roots` is an optional restriction. When omitted, the Console’s “Runner
  初始化” may initialize any existing host project directory. The runner writes
  `.levier.json`, `.levier/credentials.json`, `.levier/.gitignore`, and an
  `APP_GUIDE.md` quick guide (left unchanged if it already exists), never
  `app.py`, requirements, or a virtual environment. Set a root only when you
  want to harden a shared host.
- `runtime_roots` is the same optional restriction for host-local Runtime
  initialization. The runner writes `runtime.py`, `RUNTIME_GUIDE.md`, an optional host
  `.venv` from the project’s `requirements.txt`, and `.levier-runtime.json` into
  the chosen directory. It never edits `runner.yaml`; the operator approves the generated
  spec locally. The project must include the Levier runtime SDK in its
  requirements if the venv is expected to run it.
- The Console Runners page can generate a ready-to-run `runner.yaml` from the
  host App/Runtime paths you add. It embeds the Runner token and Runtime token
  automatically; copy or download it, then run `levier runner --config runner.yaml`.
  The builder also offers a `Process` kind for a generic `python app.py`; edit
  the generated command for any other entrypoint.
  For manual configs, `token`, `token_file`, `--token-file`, `LEVIER_RUNNER_TOKEN`,
  and a `.env` file next to `runner.yaml` are also accepted. The file contains
  secrets, so keep it private (0600).
- The control plane must configure the same `runner.token` / `LEVIER_RUNNER_TOKEN`.
- Start/stop is available from the Runners page; the runner keeps the approved
  command, cwd, and environment locally.
- `restart: never|on-failure|always` selects supervisor restart behavior per
  spec. `restart_backoff` and `restart_max_backoff` bound the exponential delay.
- `sandbox.workspace_root` must point at the same `data/` directory the control
  plane uses (`data/workspaces`, `data/revisions`). Revision tests pass only a
  source hash; the runner resolves it beneath this root. Docker mode is offline
  and read-only; `sandbox.python` is used for the static `py_compile` fallback.
- `runtime_name` maps a `kind: runtime` spec to the control-plane Runtime name
  used by "apply and restart". It defaults to the spec `name`.
- `kind: app` means the working directory is a Levier App project. The runner
  reads `.levier.json` (falling back to `.levier/credentials.json` for older
  projects), compares its `server` with the runner server, and reports the
  non-secret `app_id`/`app_name`. It never reads or uploads the API key to the
  control plane. A missing locator, missing credentials, a server mismatch, or
  a duplicate `app_id` leaves the process `blocked` with an actionable
  `last_error` instead of starting it. This lets the same runner receive an App
  init task and re-check the spec afterwards.
- For a portable Runner project, initialize with
  `levier init --credentials-out .levier/credentials.json`. Without that flag,
  `levier init` keeps using the profile/default credentials path; the locator
  records that absolute path.
- Use `kind: process` for a generic foreground command. It has no Levier App
  identity and is intentionally not shown as an App in the Console.
- For every started App the runner injects `LEVIER_RUNNER_ID`,
  `LEVIER_SPEC_NAME`, and (when known) `LEVIER_APP_ID`. The Python SDK reports
  the runner/spec pair in its WebSocket hello, and the control plane joins the
  live connection to the Runner process. This is the authoritative link; folder
  and App names are never used to match identities.
- Duplicate live connections for the same `app_id` are visible as multiple
  connection sources in the Console. Starting a second managed process for the
  same App is rejected; stop the existing process first.
- A host may run only one `levier runner` process per `runner_id`. A second
  invocation exits with a lock error; this prevents two runners from starting
  duplicate App processes with the same identity.
- `levier runner approve <revision-id> --config runner.yaml` writes a host-local
  approval under `data/approvals/`; `revoke` removes it. The Console cannot
  create approvals. `POST .../apply?restart=true` checks this file and writes a
  restart request; the runner re-checks approval, stops the process, checks out
  the snapshot to `workspaces/<runtime>/current`, and starts it again.
- `--log-file PATH` appends runner diagnostics to a file; useful when the runner
  is started by a service manager.
- `levier runner service install --config runner.yaml` installs an OS service
  (Windows SCM or Linux systemd). `status` and `uninstall` manage it. Installing
  a system service requires root/administrator; Linux supports `--user` for a
  per-user unit. `--service-name` is an internal startup flag used by the
  installed service.

## Common flags

```text
--server URL        Levier HTTP address (or profile / LEVIER_SERVER)
--admin-token TOKEN Admin token (or LEVIER_ADMIN_TOKEN)
--credentials PATH  App credentials file (or profile / LEVIER_CREDENTIALS)
--json              Machine-readable output
--timeout DURATION  Per-request timeout
```

`levier init` and `levier model connect` resolve the admin token from
`--admin-token`, `LEVIER_ADMIN_TOKEN`, the 0600 profile (if saved), or the
development default when the profile server is loopback. An App API key is used
to submit and inspect that App's Runs.

## Setup

```sh
levier setup --server http://127.0.0.1:3520
levier setup --show
levier setup --credentials ~/.config/levier/my-app.json
levier setup --stack-file /path/to/docker-compose.yml
```

The profile contains server, default credentials, runtime, runtime config, MCP
socket, and Compose paths. It does not contain the App API key. Admin and
runtime tokens are written only when explicitly passed to `--admin-token` /
`--runtime-token`; omit them to keep using environment variables.

## App（内部/自动化）

日常使用 `levier init`、`levier dev` 和 `levier run`。以下低层命令只用于显式
控制凭据路径、轮换和诊断。

```sh
levier app init \
  --name counter-agent \
  --credentials-out ./data/agent/credentials.json \
  [--mcp-ref github,e2e-echo]

levier app show --credentials ./data/agent/credentials.json
levier app check --credentials ./data/agent/credentials.json
levier app list
levier app rotate-key --credentials ./data/agent/credentials.json --yes
```

`app init` writes a 0600 credentials file and an `APP_GUIDE.md` quick guide in
the current project directory (existing guide or project `README.md` files are
left unchanged). The opt-in `--template fastapi-bridge` flag also writes a
framework-agnostic `levier_bridge.py` scaffold (`LevierBridge.start/chat/close`
around `levier.App`); an existing copy is left unchanged and `--dry-run` only
reports the planned filename. The App API key is returned only once; rotating
it invalidates the previous key immediately. If `--credentials-out` is omitted,
the file is placed next to the user profile and that path becomes the default
for later commands.

## Models

用户只使用 `model` 命令；`provider` 是控制面内部术语，不再暴露为公开命令。

```sh
levier model connect \
  --url https://api.deepseek.com \
  --key sk-... \
  --model deepseek-flash \
  --models deepseek-flash,deepseek-reasoner \
  --temperature 0.3 \
  --max-tokens 4096 \
  --default

levier model list
levier model check --name deepseek
levier model remove --name deepseek --yes
```

Optional response strategy flags are `--temperature` (0–2), `--top-p` (0–1),
and `--max-tokens` (positive integer). Omit them to use the defaults
(`temperature=0.2`, `max_tokens=4096`). `levier provider check --name <name>`
and `levier model check --name <name>` perform a live minimal completion and
print the probed model, latency, and reply. The CLI request timeout defaults to
35 seconds so slow providers have room to answer the probe.

Supported adapters:

```text
openai_compatible   OpenAI-style /chat/completions (DeepSeek, local vLLM, ...)
anthropic           Anthropic Messages API
```

## MCP

MCP server definitions are managed centrally. The Runtime connects through the
shared MCP Runtime socket.

```sh
levier mcp add \
  --name e2e-echo \
  --transport stdio \
  --config-file ./mcp-echo.json \
  --allowed-tools echo_token

levier mcp list
levier mcp remove --name e2e-echo --yes [--force]
```

`config-file` contains the MCP server command/args/env or URL/headers. Secret
placeholders use `${secret:name}` and are resolved by the MCP Runtime, not the
control plane.

## Runs

```sh
levier run submit \
  --credentials ./data/agent/credentials.json \
  --runtime react1 \
  --prompt "Add 2, then add 3." \
  [--provider deepseek] \
  [--model deepseek-flash] \
  --watch

levier run watch --run-id <id> --credentials ./data/agent/credentials.json
levier run show --run-id <id> --events --credentials ./data/agent/credentials.json
levier run cancel --run-id <id> --yes --credentials ./data/agent/credentials.json
```

If `--provider` is omitted, the control plane uses the default provider. If
`--model` is omitted, the provider default model is used.

## Runtime

```sh
levier runtime list [--json]
```

This shows connected runtime names, instances, health, capacity, and heartbeat.

Built-in Runtime CLIs:

```text
levier-echo-runtime
  --config PATH
  --check
  --print-config
  --version
  --log-level LEVEL

levier-react-runtime
  --config PATH
  --check
  --print-config
  --version
  --log-level LEVEL
```

## Environment

```text
LEVIER_HOME                   alternate user profile/data directory
LEVIER_SERVER                 default HTTP address
LEVIER_ADMIN_TOKEN            admin operations
LEVIER_CREDENTIALS            App credentials file
LEVIER_MODEL_API_KEY          alternative to --key for model connect
LEVIER_SECRET_<REF>           model provider secret
LEVIER_SECRETS_FILE           control-plane read-only secret JSON file
LEVIER_SECRETS_WRITE_FILE     control-plane managed secret JSON file
LEVIER_MCP_SECRETS_FILE       MCP Runtime secret JSON file
LEVIER_MCP_ADDR               MCP Runtime TCP listen address
LEVIER_RUNTIME_CONFIG         runtime YAML
LEVIER_PYTHON                 Python executable for levier dev/runtime start
LEVIER_MIDDLEWARE_ADDRESS     runtime gRPC address
LEVIER_RUNTIME_NAME           runtime routing name
LEVIER_RUNTIME_INSTANCE_ID    runtime instance id
LEVIER_APP_MCP_REFS           comma-separated App MCP refs
LEVIER_STACK_FILE             default compose file for levier up/down/logs/ps
LEVIER_COMPOSE_FILE           alternate compose file override for stack commands
LEVIER_ENV_FILE               environment file for levier up/down/logs/ps
LEVIER_CONSOLE_URL            console readiness/browser URL for levier up
LEVIER_RUNNER_CONFIG          default host runner YAML
LEVIER_MCP_SOCKET             MCP Runtime socket
```

Secret values must be 0600 files or environment variables. They are never
printed by `status`, `doctor`, provider commands, or Runtime `--print-config`.

## Exit codes

```text
0  success
1  operation failed
2  invalid command or arguments
3  authentication / authorization failure
4  retryable/upstream failure
5  refused or timed out
```
