<!-- Levier — TypeScript SDK. -->

# Levier TypeScript SDK

Node.js (`>= 22`) ESM TypeScript SDK for Levier Apps and Runtimes.

- `levier-app` (`app/`): low-level App SDK — credentials/profile, HTTP, WebSocket bridge, local tools, Run/Session context operations, progress and cancellation.
- `levier-runtime` (`runtime/`): low-level Runtime SDK — RuntimeChannel gRPC, `run(ctx)`, events, tools, sessions, checkpoints, LLM providers, MCP client, health endpoint and offline harness.
- `levier-conformance` (`conformance/`, private workspace): language-neutral fixture runner used by the root `npm run conformance` command.

The normative contract is `docs/specs/SDK_PARADIGM.md` together with `contracts/sdk/`, `contracts/app-ws.schema.json`,
`proto/middleware/runtime/v1/runtime.proto` and `docs/api/openapi.yaml`. This README only documents the TypeScript package
layout, naming/idiom differences, deliberate limitations and conformance results.

## Install / build from source

Publishing to npm is deferred; build from this repository:

```sh
cd sdk/typescript
npm ci --no-audit --no-fund
npm run build
```

Workspace packages: `levier-app`, `levier-runtime` (runtime dependencies: `@grpc/grpc-js`, `yaml`, `@bufbuild/protobuf`;
gRPC and `yaml` are loaded lazily), and the private `levier-conformance` runner. `levier-app` has **zero runtime
dependencies**. Node 22+ is required (built-in `fetch`/`WebSocket`/`AbortController`/`AsyncLocalStorage`).

Runtime subpaths: `levier-runtime`, `levier-runtime/session`, `levier-runtime/mcp`, `levier-runtime/llm`,
`levier-runtime/testing`. Importing `levier-runtime` must not eagerly load gRPC, YAML, LLM, MCP or testing modules.

## App SDK

### App lifecycle

- `LevierApp.serve()` (alias `run()`) owns the active check, tool registration, ws-token exchange, App Bridge v2 hello,
  reconnect/backoff, ping/pong, cursor replay and graceful stop.
- `start(timeout)` connects in the background and resolves after `hello_ack`; `close()` stops the background loop and
  waits for cleanup; `stop()` requests a stop synchronously; `waitConnected(timeout)` reports bridge readiness. All are
  safe to repeat after close.
- Auth/permission/inactive HTTP responses and `AppInactiveError` fail without retry. `serve()` returns stable exit codes
  (2/3/4/5) matching the shared CLI exit-code table.
- Tool handlers may be sync or async and receive parsed JSON arguments. All WebSocket writes pass through one serialized
  send queue. Async handlers and worker-executed handlers never block the App read loop, so concurrent calls, ping/pong,
  progress and cancel stay responsive.
- **Worker execution (`execution: "worker"`)** is available for self-contained synchronous handlers. The handler source
  is evaluated inside a bounded worker pool (`LevierAppOptions.workerPoolSize`, default 4); it receives a second
  `WorkerCallContext` argument with `invocation_id`/`run_id`/`correlation_id`, `cancelled`, `wait(timeoutSeconds)` and
  `progress(value)`. Worker handlers must not capture main-thread closures, modules or `LevierApp` instances (a captured
  reference fails inside the worker with `TOOL_EXEC_ERROR`); use inline/async handlers for closures. Cancelling or
  timing out a worker call terminates its worker, and `close()`/`stop()` drain and terminate the pool. The build emits
  `dist/worker.js` (the worker script string is bundled from `worker.ts`).
- **Inline synchronous handlers (`execution: "inline"`, default)** run on the Node event loop for compatibility. A pure
  synchronous handler that blocks CPU or sleeps without yielding will block the read loop and cannot be preempted;
  cancellation is cooperative. Write async handlers (or yield with `await app.currentCall()?.wait(0.01)`) or use
  `execution: "worker"` for blocking tools.
- `app.currentCall()` is backed by `AsyncLocalStorage`, so concurrent invocations keep isolated `invocation_id`/`run_id`/
  correlation context. `app.progress(value)` sends advisory `local_tool_progress` frames; failures never change the final
  result. A `cancel` message sets `cancelled`, wakes `ToolCallContext.wait()`, aborts the call's `AbortSignal`, and maps
  the final result to `TOOL_CANCELLED` immediately, including handlers that ignore cancellation.
- `local_tool_call.deadline_ms` is treated as a relative millisecond deadline from receipt; expiry cancels the call and
  returns `TOOL_TIMEOUT` (`retryable=true`). Completed invocation results are cached per App instance for
  `idempotencyTtlMs` (default 5 minutes) up to `idempotencyMaxEntries` (default 1024), survive reconnects, are cleared by
  `stop()`/`close()`/shutdown, and are not cached for `TOOL_CANCELLED`/`TOOL_TIMEOUT`.
- `waitRun` timeout raises `WaitTimeoutError` with `code="TRANSPORT_ERROR"`, `retryable=true`.

### App compliance (G0 + G1 + L3/L4)

- Package layout: `app/src/{app,tools,facade,cli,worker,worker-pool,websocket,http,pending,credentials,profile,errors,types}.ts`;
  generated OpenAPI types at `app/src/generated/openapi.ts` (generated from `docs/api/openapi.yaml`, not imported from
  `console/`).
- Public exports from `levier-app`: `LevierApp`, low-level `ToolSpec`/`tool` types, high-level `App`, `Tool`, `tool`,
  `schemaFromFunction`, `ToolCallContext`, `WorkerCallContext`, `LevierClient`, `runCli`/`run_cli`, `parseAppCliArgs`,
  `normalizeRunInput`, `describePendingRequest`, `pendingRequest`, `Secret`, `Credentials`, `loadCredentials`,
  `saveCredentials`, `resolveServer`, `defaultCredentialsPath`, profile helpers (`resolveAppName`, `resolveAppServer`,
  `resolveAppCredentialsPath`, `parseFlatProfile`, `boundRuntimeToken`,
  `defaultMiddlewareAddress`, `defaultMcpRefs`, `defaultMcpSocket`, `defaultRuntimeName`, `defaultRuntimeConfig`,
  `defaultRuntimeToken`), `FetchTransport`, `websocketUrl`, `createWebSocket`, `helloMessage`, `CLIENT_CAPABILITIES`,
  error classes (`LevierError`, `HTTPError`, `TransportError`, `ProtocolError`, `AppInactiveError`,
  `CredentialsError`, `ToolExecutionError`, `ToolCancelledError`, `WaitTimeoutError`, `InvalidArgumentError`) and public
  data types.
- G0 implemented: credential/profile resolution; low-level tool declaration and local dispatch; serve lifecycle with
  reconnect/cursor/stop; `submitRun`/`getRun`/`waitRun`/`getEvents`/`listEvents`/`cancelRun`/`listModelProviders`;
  `messages.json` normalization; `run.submit`; WS schema/golden shapes; fatal setup exit codes.
- G1 implemented: `context.list/get/events/close/rotate`, `context.attach/open` via `submitRun` (`session_id` /
  `runtime_type`), `resumeRun`, `pendingRequest`, `progress`, `currentCall` (AsyncLocalStorage), `cancel`
  (cooperative + AbortSignal), all five hello capabilities (`tool_call_v2`, `tool_progress`, `tool_cancel`,
  `idempotent_result`, `resume_cursor`). No App G1 operation is skipped.
- App L3/L4 implemented: high-level `App` (`add`/`tool`, `run(prompt, ..., onWait)` with background serve, wait/resume,
  final `MESSAGE_COMPLETED`, cleanup, permission bool→`{approve: bool}`, no-callback waiting return) and forwarding of
  all Run/Session/context helpers; `Tool` + `tool()` + `schemaFromFunction`; App CLI `runCli`/`run_cli`/`LevierApp.runCli`
  /`App.runCli` with `--credentials`, `--server`, `--mcp-ref` (comma-separated), `--max-calls`, `--idle-timeout`,
  `--ping-interval`, `--reconnect-initial`, `--reconnect-max`, `--log-level`, `--config`, `--check`,
  `--print-config` (redacted), `--version`, `--help`/`-h`.
- Schema inference descent: explicit `schema` overrides always win. Without it, `schemaFromFunction` performs only
  best-effort parsing of runtime function source parameter names/default literals (string/integer/number/boolean/
  array/object); TypeScript types are erased and are not inferred. JSDoc descriptions are read only when present in the
  runtime function header source (leading comments before a top-level declaration are often stripped by JS engines;
  explicit `description` is recommended). Unsupported parameters (destructuring, rest, unknown default expressions) are omitted,
  producing an empty property schema with `additionalProperties: false`; pass explicit `schema` for enum/typed contracts.
- Deferred L3/G2 items: framework bridge templates, standalone `levier` meta-package. Methods and options use
  TypeScript-idiomatic camelCase (`submitRun`, `sessionId`, `runtimeType`; facade also exposes snake_case aliases), while
  public model fields and wire payloads keep canonical snake_case names (for example `ToolSpec.input_schema`,
  `Message.tool_call_id`, `ToolCall.call_id`, `ToolCallContext.run_id`, `SessionHandle.session_id`,
  `WaitTimeoutError.run_id`), with identical semantics and canonical error codes.

### App conformance

- App G0: 11/11 (`messages` 10 + `context_operations:run.submit` 1).
- App G1: 9/9 (`context.*` 7 + `pending_request` 2).
- App total: 20/20.

## Runtime SDK

### Runtime usage

```ts
import { Runtime, RuntimeCapabilities } from "levier-runtime";

await Runtime.start(
  async (ctx) => {
    await ctx.reply("hello");
    return "completed";
  },
  { capabilities: new RuntimeCapabilities({ runtime_tools: true }) },
);
```

### Runtime chat streaming convention

`ctx.chat(messages?, { tools?, on_delta? })` wraps every provider delta: each text increment is written through the
run's `EventWriter` as an ephemeral `MESSAGE_DELTA` event with `seq="0"` and one stable `message_id` per `ctx.chat`
call (deltas are coalesced per the EventWriter 50ms/256-char policy), then forwarded to the caller's `on_delta`
callback. The authoritative final message is still a persistent `MESSAGE_COMPLETED`. Passing `messages=null` uses
`ctx.input`; passing `tools=null` uses the run's visible toolbox specs.

### Runtime compliance (G0 + G1 + G2/L3)

- Package layout: `runtime/src/{runtime,manager,context,events,types,driver,config,profile,errors,health,session,subagents,suspend,human,toolbox,tool-worker,testing,ids,cli}.ts`,
  `runtime/src/tools/{base,index}.ts`, `runtime/src/react/{checkpoint,agent,index}.ts`,
  `runtime/src/channel/{client,envelope}.ts`, `runtime/src/llm/{base,http,openai,anthropic,router}.ts`,
  `runtime/src/mcp/client.ts`, generated protobuf messages/stubs under `runtime/src/gen/{messages,grpc}/` (generated by
  `buf.gen.ts.yaml`; messages and gRPC service stubs are separate files; gRPC is loaded only dynamically by the channel).
- Public exports from `levier-runtime` (§7.1): `Runtime`, `RunContext`/`Context`, `RunFunction`, `RuntimeConfig`,
  `MiddlewareConfig`, `loadRuntimeConfig`, `RuntimeCapabilities`, `RuntimeDriver`, `Toolbox`, `Tool`, `ToolResult`,
  `ToolCall`, `ToolCallError`, `ToolSpec`, `Message`, `ModelConfig`, `Timeouts`, `McpBinding`, `SessionHandle`,
  `SessionEditScope`, `SessionUnavailableError`, `SessionStateError`, `SessionStoreError`, `TransportError`,
  `RuntimeUsageError`, `ConfigError`, `RuntimeStartupError`,
  `SubagentContext`/`SubagentSession`, `SubagentInfo`, `SubagentRegistry`, `ChannelClient`, `EventWriter`, `HealthServer`/
  `optionalServer`/`parseAddress`, and canonical helpers (`messageFromProto`, `messageToProto`, `paramsFromProto`,
  `mcpBindingFromProto`, `driverCapabilities`, `driverRunFunction`, `normalizeCapabilities`). Session stores are exported
  from `levier-runtime/session` (`SessionStore`, `MemorySessionStore`, `FileSessionStore`, `fromConfig` / `from_config`)
  and also re-exported for convenience; `testing` is only in `levier-runtime/testing`. Optional L3/G2 helpers live on
  explicit lazy subpaths: `levier-runtime/human` (`askHuman`/`registerAskHuman`/`ask_human`/`register_ask_human`/`SuspendRun`),
  `levier-runtime/tools` (`ToolProvider`/`ToolExecutor`/`UnavailableToolProvider`/`UnavailableToolExecutor`/
  `ExecutorToolProvider`/`asToolProvider`), `levier-runtime/react` (`ReactAgent`/`CheckpointState`/`CheckpointError`/`capture`),
  and `levier-runtime/cli` (`runCli`/`run_cli`/`parseRuntimeCliArgs`/`redactedRuntimeConfig`).
- G0 implemented: Runtime profile/config loading (`runtime.yaml`, env overrides, strict validation, forbidden
  `runtime.capabilities`, session store validation, lazy YAML); capability declaration/normalization (strict non-empty,
  explicit empty, legacy permissive, `waiting` implies `checkpoint`, unknown capability `INVALID_ARGUMENT`); EventWriter
  (persistent/ephemeral sequencing, fixed event validation, delta coalescing/flush, terminal lock, checkpoint envelope);
  ChannelClient (single bidi gRPC stream, Hello/heartbeat/control priority, bounded configurable queues with default
  control 64/event 256, drops oldest events with warning, rejects full control queue, preserves pending control across
  reconnect, initial connection/Hello failures fail readyz without retry, reconnect backoff jitter/reset/correlation
  requests/timeouts); RunManager (serialized TaskAssign validation/ack, capacity/epoch rules, Cancel/Reconcile, terminal
  guarantees, late persistent event rejection/logging, close waiting runner cleanup, waiting gates, invalid status,
  toolbox cleanup); Runtime lifecycle (`start`, `fromConfig`, `serve`, `serveDriver`,
  signal/stop); RunContext basics (`reply`, `error`, logger, cancel AbortController/cancelPromise); unified `callTool`
  routing (control-plane bridge request/response, runtime-local tools, event single emitter with invocation dedupe,
  timeout/error mapping), `registerTool`/`tool`, `Toolbox`/`Tool` basics, `callJson`, `invoke`, `invokeAll`.
  Self-contained synchronous runtime-local handlers execute in a bounded worker pool (default 4) via
  `tool-worker.ts`, so blocking handlers do not freeze heartbeat/other runs/tools; timeout and cancellation terminate
  the worker (`TOOL_TIMEOUT`/`TOOL_CANCELLED`). Async handlers stay on the main event loop. Handlers that capture
  closures fall back to inline execution for compatibility (and therefore cannot be preempted); register a
  self-contained function for non-blocking isolation.
- G1 implemented: Session (C3) stores/handle/errors and `ctx.session` capability admission; full RunContext operations
  (`finish`, `emit`/`emitCustom`, `checkpoint`, `wait`, resume fields with `resume_value_set`, `callJson` defaults/
  `BAD_TOOL_RESULT`, `invoke`/`invokeAll`, minimal `agent()`/`runAgent`/SubagentRegistry with automatic cancel/error
  finalization); Toolbox full surface with conflict skipping, lazy MCP client (newline JSON-RPC over TCP/Unix socket,
  `mcp.open/call/close/health`, ids/timeouts/disconnect cleanup, error mapping, `tool_ms+1s` grace → `TOOL_TIMEOUT`);
  LLM providers (`OpenAICompatibleProvider` for openai/deepseek, `AnthropicProvider`, `ProviderRouter`, JSON/SSE
  streaming, usage/tool calls, parameter validation and normalized `LLMError`); `ctx.chat` with delta wrapper;
  `RuntimeHarness`/`ScriptedModel`/`FakeTool` offline harness; health `/healthz`/`/readyz`; lazy import isolation.
- G2/L3 implemented as explicit subpaths: `human` (`ask_human` idempotent registration, argument validation, `SuspendRun`
  answer/permission kinds); full subagent session delegation to parent context, tagged `AGENT_STARTED`/`AGENT_FINISHED`
  payloads, auto-finalization on return/error/cancel with `AGENT_FINISHED` ordered before terminal run status; tool
  provider/executor adapters and `TOOL_NOT_AVAILABLE`; `ReactAgent` (`run`/`__call__`, derived `capabilities()`,
  max_steps/step_timeout_ms/tool timeout defaults and overrides, streaming delta + usage events, session C3/C4 separation,
  pending answer/permission resume, single tool event bridge, approval pause with `TOOL_APPROVAL_REQUIRED`); Runtime CLI
  common flags, redacted config and exit codes 2/3/4/1. `levier-runtime/mcp`, `levier-runtime/llm`, `levier-runtime/human`,
  `levier-runtime/tools`, `levier-runtime/react` and `levier-runtime/cli` are explicit subpaths and are not loaded by the root entry.
- Deferred G2/optional L3: LangGraph/CrewAI helpers (explicitly optional), provider traits, sandbox deployment, parallel
  tool/agent orchestration beyond the sequential ReAct loop.
- Session API notes: TS uses `fromConfig` (with `from_config` alias). `SessionHandle.edit` is an async callback API:
  `await session.edit(defaultState, async (state) => { ... })` (or `edit(async (state) => ...)`); it saves only on
  normal completion and does not save when the callback throws. `SessionHandle.withSessionEdit(defaultState)` returns an
  async-disposable `SessionEditScope` (`state`, `commit()`, `rollback()`, `[Symbol.asyncDispose]()`): mutations are
  persisted only when `commit()` is awaited, so disposing without commit (for example after an exception) leaves the
  stored state unchanged. A callback overload `withSessionEdit(defaultState, mutate)` mirrors `edit`. Store failures
  are normalized to `SessionStoreError` (`SESSION_STORE_ERROR`).
- D13 tool fields: L1 `Message.tool_call_id`/`tool_calls` (and `ToolCall`) are carried across the v1 `ChatMessage` proto
  boundary and preserved through RunContext/Manager/harness paths; `ToolSpec.timeout_ms`/`approval` and
  `ToolManifest.timeout_ms` are likewise preserved (covered by contract and runtime tests).
- Public model naming follows `contracts/sdk/canonical-models.schema.json`: `ToolSpec.input_schema` is an object;
  `input_schema_json` exists only at wire boundaries and is converted once.
- Known doc drift deferred: `docs/api/openapi.yaml` `/ws` summary still says protocol v1 while the schema and Python/TS
  implementations use protocol 2 hello negotiation; `openapi.yaml` and `console/src/api/generated.ts` are intentionally
  untouched in this change.

### Runtime conformance

- Runtime G0: 11/11 (RuntimeChannel envelope golden messages).
- Runtime G1: 14/14 (`capabilities.json`, including the minimal agent gate stub; no skips).
- Runtime total: 25/25.

## Combined conformance & tests

`npm run conformance` runs all sides/tiers: 45/45 passed, 0 failed, 0 skipped. The canonical-model and contract fixtures also
include the D13 tool-field envelopes plus the legacy v1 fixture. Unit/behavior coverage currently spans 45 test files / 259
tests: profile/config, App G0/G1 and L3/L4 (facade, `@tool` inference, CLI, worker execution), Runtime G0/G1 and G2/L3
(deviation fixes, human/approval pause-resume, complete subagents, tool providers, ReactAgent/sessions/checkpoints, Runtime CLI),
sessions, MCP, LLM/chat, harness, health, exports, canonical models and lazy loading.

## Development

```sh
cd sdk/typescript
npm ci
npm run typecheck
npm test
npm run build
npm run conformance
npm run check-generated
npm run check:proto
node scripts/check-boundaries.mjs
```
