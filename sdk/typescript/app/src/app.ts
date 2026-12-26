/**
 * Levier App adapter: credentials, tools, App Bridge lifecycle and Run client.
 *
 * Copyright 2026 The Levier Authors.
 */
import { AsyncLocalStorage } from "node:async_hooks";

import { Credentials, type CredentialsOptions, loadCredentials, resolveServer } from "./credentials.js";
import {
  AppInactiveError,
  CredentialsError,
  HTTPError,
  InvalidArgumentError,
  ProtocolError,
  ToolCancelledError,
  ToolExecutionError,
  TransportError,
} from "./errors.js";
import { LevierClient, strictJsonStringify, type LevierClientOptions } from "./http.js";
import { pendingRequest, type PendingRequest } from "./pending.js";
import {
  defaultMcpRefs,
  type EnvMap,
  type ProfileOptions,
} from "./profile.js";
import type {
  ListEventsOptions,
  ListSessionsOptions,
  SubmitRunOptions,
  WaitRunOptions,
} from "./types.js";
import {
  createWebSocket,
  defaultWebSocketFactory,
  websocketUrl,
  type WebSocketFactory,
  type WebSocketLike,
} from "./websocket.js";
import {
  WorkerCancelledError,
  WorkerPool,
  WorkerToolError,
  type WorkerCallContext,
  type WorkerTaskHandle,
} from "./worker-pool.js";

export const SDK_VERSION = "1.0.0";
export const PROTOCOL_VERSION = 2;
export const FEATURE_TOOL_CALL_V2 = "tool_call_v2";
export const FEATURE_PROGRESS = "tool_progress";
export const FEATURE_CANCEL = "tool_cancel";
export const FEATURE_IDEMPOTENT_RESULT = "idempotent_result";
export const FEATURE_RESUME_CURSOR = "resume_cursor";

export const CLIENT_CAPABILITIES = [
  FEATURE_TOOL_CALL_V2,
  FEATURE_PROGRESS,
  FEATURE_CANCEL,
  FEATURE_IDEMPOTENT_RESULT,
  FEATURE_RESUME_CURSOR,
];

export type ToolHandler = (
  arguments_: Record<string, unknown>,
  context?: WorkerCallContext,
) => unknown | Promise<unknown>;
export type EventCallback = (message: Record<string, unknown>) => void;
export type ToolExecutionMode = "inline" | "worker";

export const IDEMPOTENCY_MAX_ENTRIES = 1024;
export const IDEMPOTENCY_TTL_MS = 5 * 60 * 1000;

export interface LoggerLike {
  debug?(message: string, meta?: Record<string, unknown>): void;
  info?(message: string, meta?: Record<string, unknown>): void;
  warn?(message: string, meta?: Record<string, unknown>): void;
  error?(message: string, meta?: Record<string, unknown>): void;
}

const silentLogger: LoggerLike = {};

export interface ResumeCursor {
  run_id: string;
  last_attempt: number;
  last_seq: number;
}

export interface HelloMessage {
  type: "hello";
  protocol: number;
  protocol_version: number;
  client: string;
  version: string;
  capabilities: string[];
  resume_cursor?: ResumeCursor;
  tools?: Array<Record<string, unknown>>;
  runner_id?: string;
  spec_name?: string;
}

export function helloMessage(
  resumeCursor?: ResumeCursor | null,
  tools?: Array<Record<string, unknown>> | null,
  environ: EnvMap = process.env,
): HelloMessage {
  const message: HelloMessage = {
    type: "hello",
    protocol: PROTOCOL_VERSION,
    protocol_version: PROTOCOL_VERSION,
    client: "levier-app-typescript",
    version: SDK_VERSION,
    capabilities: [...CLIENT_CAPABILITIES],
  };
  const runnerId = (environ.LEVIER_RUNNER_ID ?? "").trim();
  const specName = (environ.LEVIER_SPEC_NAME ?? "").trim();
  if (runnerId && specName) {
    message.runner_id = runnerId;
    message.spec_name = specName;
  }
  if (resumeCursor) message.resume_cursor = resumeCursor;
  if (tools && tools.length > 0) message.tools = tools;
  return message;
}

export interface ToolSpecInit {
  name: string;
  handler: ToolHandler;
  description?: string;
  schema?: Record<string, unknown>;
  timeout_ms?: number;
  execution?: ToolExecutionMode;
}

export class ToolSpec {
  readonly name: string;
  readonly handler: ToolHandler;
  readonly description: string;
  readonly schema: Record<string, unknown>;
  readonly timeout_ms: number;
  readonly execution: ToolExecutionMode;

  constructor(init: ToolSpecInit) {
    const normalized = init.name.trim();
    if (!normalized) throw new InvalidArgumentError("tool name is required");
    if (normalized.includes(" ")) throw new InvalidArgumentError("tool name must not contain spaces");
    if (init.schema !== undefined && (typeof init.schema !== "object" || init.schema === null || Array.isArray(init.schema))) {
      throw new InvalidArgumentError("tool schema must be a mapping");
    }
    const schema = init.schema ?? {
      type: "object",
      properties: {},
      additionalProperties: false,
    };
    try {
      strictJsonStringify(schema);
    } catch (error) {
      throw new InvalidArgumentError(
        `tool schema must be valid JSON: ${error instanceof Error ? error.message : String(error)}`,
      );
    }
    const timeout = init.timeout_ms ?? 10000;
    if (!Number.isInteger(timeout) || timeout <= 0) {
      throw new InvalidArgumentError("tool timeout_ms must be positive");
    }
    const execution = init.execution ?? "inline";
    if (execution !== "inline" && execution !== "worker") {
      throw new InvalidArgumentError("tool execution must be 'inline' or 'worker'");
    }
    this.name = normalized;
    this.handler = init.handler;
    this.description = init.description ?? "";
    this.schema = { ...schema };
    this.timeout_ms = timeout;
    this.execution = execution;
  }

  manifest(): Record<string, unknown> {
    return {
      name: this.name,
      description: this.description,
      schema: this.schema,
      timeout_ms: this.timeout_ms,
    };
  }
}

export interface ToolOptions {
  description?: string;
  schema?: Record<string, unknown>;
  timeout_ms?: number;
  execution?: ToolExecutionMode;
}

class Invocation {
  readonly correlationId: string;
  readonly invocationId: string;
  readonly runId: string;
  readonly ws: WebSocketLike;
  readonly workerPool: WorkerPool;
  cancelled = false;
  timedOut = false;
  workerCancel?: () => void;
  readonly abortController = new AbortController();
  readonly cancelWaiters = new Set<() => void>();
  readonly cancelling: Promise<void>;
  private resolveCancelled!: () => void;
  promise?: Promise<void>;

  constructor(
    correlationId: string,
    invocationId: string,
    runId: string,
    ws: WebSocketLike,
    workerPool: WorkerPool,
  ) {
    this.correlationId = correlationId;
    this.invocationId = invocationId;
    this.runId = runId;
    this.ws = ws;
    this.workerPool = workerPool;
    this.cancelling = new Promise((resolve) => {
      this.resolveCancelled = resolve;
    });
  }

  cancel(): void {
    if (this.cancelled) return;
    this.cancelled = true;
    try {
      this.abortController.abort();
    } catch {
      // ignore
    }
    try {
      this.workerCancel?.();
    } catch {
      // ignore worker cancellation failures
    }
    for (const resolve of this.cancelWaiters) resolve();
    this.cancelWaiters.clear();
    this.resolveCancelled();
  }
}

export class ToolCallContext {
  readonly invocation_id: string;
  readonly run_id: string;
  readonly correlation_id: string;
  readonly signal: AbortSignal;
  #invocation: Invocation;

  constructor(invocation: Invocation) {
    this.#invocation = invocation;
    this.invocation_id = invocation.invocationId;
    this.run_id = invocation.runId;
    this.correlation_id = invocation.correlationId;
    this.signal = invocation.abortController.signal;
  }

  get cancelled(): boolean {
    return this.#invocation.cancelled;
  }

  wait(timeoutSeconds?: number): Promise<boolean> {
    if (this.#invocation.cancelled) return Promise.resolve(true);
    return new Promise((resolve) => {
      let timer: ReturnType<typeof setTimeout> | undefined;
      const done = (value: boolean): void => {
        if (timer !== undefined) clearTimeout(timer);
        this.#invocation.cancelWaiters.delete(onCancel);
        resolve(value);
      };
      const onCancel = (): void => done(true);
      this.#invocation.cancelWaiters.add(onCancel);
      if (timeoutSeconds !== undefined) {
        timer = setTimeout(() => done(false), Math.max(0, timeoutSeconds * 1000));
      }
    });
  }
}

export interface LevierAppOptions
  extends ProfileOptions,
    Omit<CredentialsOptions, "server">,
    LevierClientOptions {
  server?: string | null;
  logger?: LoggerLike;
  onEvent?: EventCallback;
  mcpRefs?: readonly string[] | null;
  webSocketFactory?: WebSocketFactory;
  sleep?: (milliseconds: number) => Promise<void>;
  random?: () => number;
  connectTimeout?: number;
  workerPoolSize?: number;
  idempotencyTtlMs?: number;
  idempotencyMaxEntries?: number;
}

export interface ServeOptions {
  maxCalls?: number;
  idleTimeout?: number;
  pingInterval?: number;
  reconnectInitial?: number;
  reconnectMax?: number;
  handleSignals?: boolean;
}

interface IncomingEvent {
  kind: "message" | "close" | "protocol_error";
  message?: Record<string, unknown>;
}

class MessageQueue {
  private readonly items: IncomingEvent[] = [];
  private waiter: ((event: IncomingEvent | null) => void) | null = null;
  private closed = false;

  push(event: IncomingEvent): void {
    if (this.waiter) {
      const waiter = this.waiter;
      this.waiter = null;
      waiter(event);
    } else {
      this.items.push(event);
    }
  }

  close(): void {
    if (this.closed) return;
    this.closed = true;
    this.push({ kind: "close" });
  }

  next(timeoutMs: number | null): Promise<IncomingEvent | null> {
    if (this.items.length > 0) return Promise.resolve(this.items.shift()!);
    if (this.closed) return Promise.resolve({ kind: "close" });
    return new Promise((resolve) => {
      let timer: ReturnType<typeof setTimeout> | undefined;
      const waiter = (event: IncomingEvent | null): void => {
        if (timer !== undefined) clearTimeout(timer);
        resolve(event);
      };
      this.waiter = waiter;
      if (timeoutMs !== null) {
        timer = setTimeout(() => {
          if (this.waiter === waiter) this.waiter = null;
          resolve(null);
        }, Math.max(0, timeoutMs));
      }
    });
  }
}

function parseMcpRefs(
  value: readonly string[] | null | undefined,
  options: ProfileOptions,
): string[] | null {
  if (value === undefined || value === null) {
    const refs = defaultMcpRefs(options);
    return refs.length > 0 ? refs : null;
  }
  const result: string[] = [];
  for (const item of value) {
    const name = String(item).trim();
    if (name && !result.includes(name)) result.push(name);
  }
  return result.length > 0 ? result : null;
}

function httpErrorExitCode(error: HTTPError): number {
  const status = Number(error.status) || 0;
  if (status === 401 || status === 403) return 3;
  if (status === 400 || status === 404 || status === 422) return 2;
  if (status === 409 || status === 412) return 5;
  if (status === 429 || (status >= 500 && status < 600)) return 4;
  const code = String(error.code || "").toUpperCase();
  if (code === "BAD_RESPONSE" || code === "HTTP_ERROR") return 4;
  if (["AUTH_REQUIRED", "CREDENTIALS_ERROR", "UNAUTHORIZED", "FORBIDDEN"].includes(code)) return 3;
  if (["INVALID_ARGUMENT", "CONFIG_ERROR", "NOT_FOUND"].includes(code)) return 2;
  if (
    ["CONFIRMATION_REQUIRED", "CONFLICT", "PRECONDITION_FAILED", "CANCELLED", "OPERATION_TIMEOUT"].includes(code)
  ) {
    return 5;
  }
  if (["NETWORK_ERROR", "UPSTREAM_ERROR", "RATE_LIMITED", "REQUEST_TIMEOUT", "RESPONSE_TOO_LARGE"].includes(code)) {
    return 4;
  }
  if (["CHECK_FAILED", "CONFIG_VALIDATION_FAILED", "EXECUTION_FAILED", "INTERNAL"].includes(code)) return 1;
  if (status < 400) return 4;
  return status >= 400 && status < 500 ? 4 : 1;
}

function subscriptionMessage(runId: string, cursor: ResumeCursor | null): Record<string, unknown> {
  const message: Record<string, unknown> = {
    type: "subscribe",
    run_id: runId,
    last_attempt: 0,
    last_seq: 0,
  };
  if (cursor && cursor.run_id === runId) {
    message.last_attempt = cursor.last_attempt;
    message.last_seq = cursor.last_seq;
  }
  return message;
}

function toolError(
  correlationId: string,
  invocationId: string,
  code: string,
  message: string,
  retryable = false,
  runId = "",
  idempotent = true,
): Record<string, unknown> {
  return {
    type: "local_tool_result",
    correlation_id: correlationId,
    invocation_id: invocationId,
    run_id: runId,
    ok: false,
    idempotent,
    error: { code, message, retryable },
  };
}

function parseArguments(value: unknown): Record<string, unknown> {
  if (value === null || value === undefined || value === "") return {};
  if (typeof value !== "string") throw new InvalidArgumentError("arguments_json must be a string");
  const parsed: unknown = JSON.parse(value);
  if (parsed === null || typeof parsed !== "object" || Array.isArray(parsed)) {
    throw new InvalidArgumentError("arguments_json must be a JSON object");
  }
  return parsed as Record<string, unknown>;
}

export class LevierApp {
  readonly credentials: Credentials;
  readonly server: string;
  readonly client: LevierClient;
  readonly logger: LoggerLike;
  readonly onEvent?: EventCallback;
  readonly mcpRefs: string[] | null;

  readonly #tools = new Map<string, ToolSpec>();
  readonly #webSocketFactory: WebSocketFactory;
  readonly #sleep: (milliseconds: number) => Promise<void>;
  readonly #random: () => number;
  readonly #connectTimeout: number;
  readonly #storage = new AsyncLocalStorage<Invocation>();
  readonly #activeInvocations = new Map<string, Invocation>();
  readonly #completedResults = new Map<string, { response: Record<string, unknown>; expiresAt: number }>();
  #workerPool: WorkerPool;
  readonly #workerPoolSize: number;
  readonly #idempotencyTtlMs: number;
  readonly #idempotencyMaxEntries: number;
  readonly #sendQueue: Array<{ ws: WebSocketLike; payload: Record<string, unknown> }> = [];
  #drainingSend = false;

  #stopRequested = false;
  #activeWs: WebSocketLike | null = null;
  #queue: MessageQueue | null = null;
  #connectedFlag = false;
  #connectedWaiters: Array<(ok: boolean) => void> = [];
  #protocol = PROTOCOL_VERSION;
  #serverCapabilities = new Set<string>();
  #connectionId = "";
  #heartbeatIntervalMs = 0;
  #resumeCursor: ResumeCursor | null = null;
  #helloAcked = false;
  #pendingSubscriptions = new Set<string>();
  #lastWorkerActivity = 0;
  #loopPromise: Promise<number> | null = null;
  #firstConnect: { resolve: () => void; reject: (error: Error) => void } | null = null;
  #environ: EnvMap;

  constructor(credentials: Credentials, options: LevierAppOptions = {}) {
    this.#environ = options.environ ?? process.env;
    const expectedAppId = (this.#environ.LEVIER_APP_ID ?? "").trim();
    if (expectedAppId && expectedAppId !== credentials.app_id) {
      throw new CredentialsError(
        `LEVIER_APP_ID ${expectedAppId} does not match credentials app_id ${credentials.app_id}`,
      );
    }
    this.credentials = credentials;
    this.server = resolveServer(credentials, options.server ?? null, options);
    this.client = new LevierClient(
      this.server,
      credentials.app_id,
      credentials.api_key,
      options.transport,
      options.timeout,
    );
    this.logger = options.logger ?? silentLogger;
    this.onEvent = options.onEvent;
    this.mcpRefs = parseMcpRefs(options.mcpRefs, options);
    this.#webSocketFactory = options.webSocketFactory ?? defaultWebSocketFactory;
    this.#sleep =
      options.sleep ??
      ((milliseconds: number) => new Promise((resolve) => setTimeout(resolve, milliseconds)));
    this.#random = options.random ?? Math.random;
    this.#connectTimeout = options.connectTimeout ?? 5.0;
    const poolSize = options.workerPoolSize ?? 4;
    const ttl = options.idempotencyTtlMs ?? IDEMPOTENCY_TTL_MS;
    const maxEntries = options.idempotencyMaxEntries ?? IDEMPOTENCY_MAX_ENTRIES;
    if (!Number.isInteger(ttl) || ttl <= 0) {
      throw new InvalidArgumentError("idempotencyTtlMs must be a positive integer");
    }
    if (!Number.isInteger(maxEntries) || maxEntries <= 0) {
      throw new InvalidArgumentError("idempotencyMaxEntries must be a positive integer");
    }
    try {
      this.#workerPool = new WorkerPool(poolSize);
    } catch (error) {
      throw new InvalidArgumentError(error instanceof Error ? error.message : String(error));
    }
    this.#workerPoolSize = poolSize;
    this.#idempotencyTtlMs = ttl;
    this.#idempotencyMaxEntries = maxEntries;
  }

  #ensureWorkerPool(): WorkerPool {
    if (this.#workerPool.closed) {
      this.#workerPool = new WorkerPool(this.#workerPoolSize);
    }
    return this.#workerPool;
  }

  static fromCredentials(
    path?: string | null,
    options: LevierAppOptions = {},
  ): LevierApp {
    return new LevierApp(loadCredentials(path, options), options);
  }

  get appId(): string {
    return this.credentials.app_id;
  }

  get appName(): string {
    return this.credentials.app_name;
  }

  get protocolVersion(): number {
    return this.#protocol;
  }

  get connectionId(): string {
    return this.#connectionId;
  }

  get serverCapabilities(): ReadonlySet<string> {
    return this.#serverCapabilities;
  }

  get heartbeatIntervalMs(): number {
    return this.#heartbeatIntervalMs;
  }

  tool(name: string, options: ToolOptions = {}): (handler: ToolHandler) => ToolHandler {
    const normalized = name.trim();
    if (!normalized) throw new InvalidArgumentError("tool name is required");
    if (this.#tools.has(normalized)) {
      throw new InvalidArgumentError(`tool already registered: ${normalized}`);
    }
    // Validate options eagerly, before the decorator receives a handler.
    if (
      options.schema !== undefined &&
      (typeof options.schema !== "object" || options.schema === null || Array.isArray(options.schema))
    ) {
      throw new InvalidArgumentError("tool schema must be a mapping");
    }
    const schema = options.schema ?? {
      type: "object",
      properties: {},
      additionalProperties: false,
    };
    try {
      strictJsonStringify(schema);
    } catch (error) {
      throw new InvalidArgumentError(
        `tool schema must be valid JSON: ${error instanceof Error ? error.message : String(error)}`,
      );
    }
    const timeout = options.timeout_ms ?? 10000;
    if (!Number.isInteger(timeout) || timeout <= 0) {
      throw new InvalidArgumentError("tool timeout_ms must be positive");
    }
    if (options.execution !== undefined && options.execution !== "inline" && options.execution !== "worker") {
      throw new InvalidArgumentError("tool execution must be 'inline' or 'worker'");
    }
    return (handler: ToolHandler): ToolHandler => {
      if (this.#tools.has(normalized)) {
        throw new InvalidArgumentError(`tool already registered: ${normalized}`);
      }
      this.#tools.set(
        normalized,
        new ToolSpec({
          name: normalized,
          handler,
          description: options.description ?? "",
          schema,
          timeout_ms: timeout,
          execution: options.execution ?? "inline",
        }),
      );
      return handler;
    };
  }

  registerTool(name: string, handler: ToolHandler, options: ToolOptions = {}): ToolHandler {
    return this.tool(name, options)(handler);
  }

  toolsManifest(): Array<Record<string, unknown>> {
    return [...this.#tools.values()].map((spec) => spec.manifest());
  }

  async listModelProviders(): Promise<Array<Record<string, unknown>>> {
    return this.client.listModelProviders();
  }

  async submitRun(
    prompt: string | null | undefined = null,
    options: SubmitRunOptions = {},
  ): Promise<Record<string, unknown>> {
    const submitted = await this.client.submitRun(prompt, options);
    const runId = typeof submitted.run_id === "string" ? submitted.run_id : "";
    if (runId) this.subscribeRun(runId);
    return submitted;
  }

  subscribeRun(runId: string): boolean {
    const normalized = String(runId ?? "").trim();
    if (!normalized) return false;
    this.#pendingSubscriptions.add(normalized);
    const ws = this.#activeWs;
    if (!ws || !this.#helloAcked || this.#protocol < 2) return false;
    return this.#sendJson(ws, subscriptionMessage(normalized, this.#resumeCursor));
  }

  async waitRun(runId: string, options: WaitRunOptions = {}): Promise<Record<string, unknown>> {
    return this.client.waitRun(runId, options);
  }

  async getRun(runId: string): Promise<Record<string, unknown>> {
    return this.client.getRun(runId);
  }

  async getEvents(runId: string, options: ListEventsOptions = {}): Promise<Array<Record<string, unknown>>> {
    return this.client.getEvents(runId, options);
  }

  async listEvents(runId: string, options: ListEventsOptions = {}): Promise<Record<string, unknown>> {
    return this.client.listEvents(runId, options);
  }

  async cancelRun(runId: string): Promise<Record<string, unknown>> {
    return this.client.cancelRun(runId);
  }

  async resumeRun(runId: string, resume?: unknown): Promise<Record<string, unknown>> {
    return this.client.resumeRun(runId, resume);
  }

  async listSessions(options: ListSessionsOptions = {}): Promise<Array<Record<string, unknown>>> {
    return this.client.listSessions(options);
  }

  async getSession(sessionId: string): Promise<Record<string, unknown>> {
    return this.client.getSession(sessionId);
  }

  async listSessionEvents(sessionId: string, options: ListEventsOptions = {}): Promise<Record<string, unknown>> {
    return this.client.listSessionEvents(sessionId, options);
  }

  async getSessionEvents(sessionId: string, options: ListEventsOptions = {}): Promise<Array<Record<string, unknown>>> {
    return this.client.getSessionEvents(sessionId, options);
  }

  async closeSession(sessionId: string): Promise<Record<string, unknown>> {
    return this.client.closeSession(sessionId);
  }

  async rotateSession(sessionId = "", close = true): Promise<string> {
    return this.client.rotateSession(sessionId, close);
  }

  async pendingRequest(runId: string): Promise<PendingRequest> {
    return pendingRequest(this.client, runId);
  }

  currentCall(): ToolCallContext | null {
    const invocation = this.#storage.getStore();
    return invocation ? new ToolCallContext(invocation) : null;
  }

  get cancelled(): boolean {
    return this.currentCall()?.cancelled ?? false;
  }

  progress(value: unknown): boolean {
    const invocation = this.#storage.getStore();
    if (!invocation) return false;
    return this.#sendProgress(invocation, value);
  }

  #sendProgress(invocation: Invocation, value: unknown): boolean {
    let progressJson: string;
    try {
      progressJson = strictJsonStringify(value);
    } catch {
      return false;
    }
    return this.#sendJson(invocation.ws, {
      type: "local_tool_progress",
      correlation_id: invocation.correlationId,
      invocation_id: invocation.invocationId,
      run_id: invocation.runId,
      progress_json: progressJson,
    });
  }

  stop(): void {
    this.#stopRequested = true;
    const ws = this.#activeWs;
    if (ws) this.#closeWs(ws);
    this.#cancelAllInvocations();
    this.#completedResults.clear();
    this.#sendQueue.length = 0;
    void this.#workerPool.close();
  }

  async waitConnected(timeout = 10.0): Promise<boolean> {
    if (this.#connectedFlag) return true;
    return new Promise((resolve) => {
      let done = false;
      const timer = setTimeout(() => {
        if (done) return;
        done = true;
        resolve(false);
      }, timeout * 1000);
      this.#connectedWaiters.push((ok) => {
        if (done) return;
        done = true;
        clearTimeout(timer);
        resolve(ok);
      });
    });
  }

  async start(timeout = 15.0, options: ServeOptions = {}): Promise<void> {
    if (this.#loopPromise && this.#stopRequested) {
      const previous = this.#loopPromise;
      await previous.catch(() => {});
      if (this.#loopPromise === previous) this.#loopPromise = null;
    }
    if (this.#loopPromise && !this.#stopRequested) {
      const connected = await this.waitConnected(timeout);
      if (!connected) throw new TransportError(`app did not connect within ${timeout}s`);
      return;
    }
    this.#stopRequested = false;
    const first = new Promise<void>((resolve, reject) => {
      this.#firstConnect = { resolve, reject };
    });
    const loop = this.serve({ ...options, handleSignals: options.handleSignals ?? false });
    this.#loopPromise = loop;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const timeoutPromise = new Promise<never>((_, reject) => {
      timer = setTimeout(() => reject(new TransportError(`app did not connect within ${timeout}s`)), timeout * 1000);
    });
    try {
      await Promise.race([
        first,
        timeoutPromise,
        loop.then((code) => {
          throw new TransportError(`app exited before connecting (code ${code})`);
        }),
      ]);
    } catch (error) {
      this.stop();
      await loop.catch(() => {});
      throw error;
    } finally {
      if (timer !== undefined) clearTimeout(timer);
      this.#firstConnect = null;
    }
  }

  async close(): Promise<void> {
    this.#stopRequested = true;
    const ws = this.#activeWs;
    if (ws) this.#closeWs(ws);
    this.#cancelAllInvocations();
    this.#completedResults.clear();
    this.#sendQueue.length = 0;
    await this.#workerPool.close();
    const loop = this.#loopPromise;
    if (loop) {
      await loop.catch(() => {});
      if (this.#loopPromise === loop) this.#loopPromise = null;
    }
  }

  async serve(options: ServeOptions = {}): Promise<number> {
    if (this.#loopPromise && this.#stopRequested) {
      const previous = this.#loopPromise;
      await previous.catch(() => {});
      if (this.#loopPromise === previous) this.#loopPromise = null;
    }
    const loop = this.#serveLoop(options);
    this.#loopPromise = loop;
    try {
      return await loop;
    } finally {
      if (this.#loopPromise === loop) this.#loopPromise = null;
    }
  }

  async run(options: ServeOptions = {}): Promise<number> {
    return this.serve(options);
  }

  async runCli(
    register?: (app: LevierApp) => void,
    options: import("./cli.js").AppCliOptions = {},
  ): Promise<number> {
    const cli = await import("./cli.js");
    return cli.runCli(register, { ...options, existingApp: this });
  }

  run_cli(
    register?: (app: LevierApp) => void,
    options: import("./cli.js").AppCliOptions = {},
  ): Promise<number> {
    return this.runCli(register, options);
  }

  async #serveLoop(options: ServeOptions): Promise<number> {
    const pool = this.#ensureWorkerPool();
    const maxCalls = options.maxCalls ?? 0;
    const idleTimeout = options.idleTimeout ?? 0;
    const pingInterval = options.pingInterval ?? 20;
    const reconnectInitial = options.reconnectInitial ?? 0.5;
    const reconnectMax = options.reconnectMax ?? 30;
    this.#stopRequested = false;
    let ws: WebSocketLike | null = null;
    let queue: MessageQueue | null = null;
    let calls = 0;
    let lastActivity = Date.now();
    let backoff = reconnectInitial;
    let connectedOnce = false;
    const signals: Array<[NodeJS.Signals, () => void]> = [];

    if (options.handleSignals !== false) {
      for (const signal of ["SIGINT", "SIGTERM"] as NodeJS.Signals[]) {
        const handler = (): void => {
          this.stop();
        };
        signals.push([signal, handler]);
        process.on(signal, handler);
      }
    }

    try {
      while (!this.#stopRequested) {
        if (!ws) {
          try {
            ws = await this.#connect();
            queue = this.#queue!;
            connectedOnce = true;
            lastActivity = Date.now();
            backoff = reconnectInitial;
            if (this.#stopRequested) {
              this.#closeWs(ws);
              return 0;
            }
          } catch (error) {
            ws = null;
            queue = null;
            if (error instanceof HTTPError) {
              this.logger.error?.("app setup rejected", { code: httpErrorExitCode(error) });
              this.#failFirstConnect(error);
              return httpErrorExitCode(error);
            }
            if (error instanceof AppInactiveError) {
              this.logger.error?.("app is not active");
              this.#failFirstConnect(error);
              return 5;
            }
            if (error instanceof TransportError || error instanceof ProtocolError) {
              if (!connectedOnce) {
                this.logger.error?.("initial connection failed", { error: error.message });
                this.#failFirstConnect(error);
                return 4;
              }
              this.logger.warn?.("connect failed", { error: error.message });
              if (await this.#sleepBackoff(backoff)) return 0;
              backoff = Math.min(backoff * 2, reconnectMax);
              continue;
            }
            throw error;
          }
        }

        const timeout =
          idleTimeout > 0 && pingInterval > 0
            ? Math.min(idleTimeout, pingInterval) * 1000
            : idleTimeout > 0
              ? idleTimeout * 1000
              : pingInterval > 0
                ? pingInterval * 1000
                : null;
        let event: IncomingEvent | null;
        try {
          event = await queue!.next(timeout);
        } catch {
          event = { kind: "close" };
        }
        if (this.#stopRequested) return 0;
        if (event === null) {
          if (
            idleTimeout > 0 &&
            this.#activeInvocations.size === 0 &&
            Date.now() - Math.max(lastActivity, this.#lastWorkerActivity) >= idleTimeout * 1000
          ) {
            await this.#waitForWorkers();
            return 0;
          }
          if (pingInterval > 0 && !this.#sendJson(ws, { type: "ping" })) {
            this.#disconnect(ws);
            ws = null;
            queue = null;
            if (await this.#sleepBackoff(backoff)) return 0;
            backoff = Math.min(backoff * 2, reconnectMax);
          }
          continue;
        }
        if (event.kind === "close" || event.kind === "protocol_error") {
          this.#disconnect(ws);
          ws = null;
          queue = null;
          if (this.#stopRequested) return 0;
          if (await this.#sleepBackoff(backoff)) return 0;
          backoff = Math.min(backoff * 2, reconnectMax);
          continue;
        }
        lastActivity = Date.now();
        let handled = false;
        try {
          handled = this.#handleMessage(ws, event.message!);
        } catch (error) {
          if (error instanceof TransportError || error instanceof ProtocolError) {
            this.#disconnect(ws);
            ws = null;
            queue = null;
            if (!this.#stopRequested && (await this.#sleepBackoff(backoff))) return 0;
            backoff = Math.min(backoff * 2, reconnectMax);
            continue;
          }
          throw error;
        }
        if (handled) {
          calls += 1;
          if (maxCalls > 0 && calls >= maxCalls) {
            await this.#waitForWorkers();
            return 0;
          }
        }
      }
      return 0;
    } finally {
      this.#cancelAllInvocations();
      await this.#waitForWorkers(5.0);
      await pool.close();
      this.#completedResults.clear();
      this.#sendQueue.length = 0;
      if (ws) this.#closeWs(ws);
      this.#activeWs = null;
      this.#queue = null;
      this.#helloAcked = false;
      this.#setDisconnected();
      for (const [signal, handler] of signals) process.off(signal, handler);
    }
  }

  #failFirstConnect(error: Error): void {
    const waiter = this.#firstConnect;
    this.#firstConnect = null;
    waiter?.reject(error);
  }

  async #sleepBackoff(seconds: number): Promise<boolean> {
    const jittered = seconds * (0.75 + this.#random() * 0.25);
    const deadline = Date.now() + jittered * 1000;
    while (!this.#stopRequested && Date.now() < deadline) {
      await this.#sleep(Math.max(1, Math.min(10, deadline - Date.now())));
    }
    return this.#stopRequested;
  }

  async #connect(): Promise<WebSocketLike> {
    const app = await this.client.getApp();
    const status = String(app.status ?? "");
    if (status !== "active") {
      throw new AppInactiveError(`app status is '${status}', want active`);
    }
    await this.client.updateTools(this.credentials.app_name, this.toolsManifest(), {
      mcpRefs: this.mcpRefs,
    });
    const token = await this.client.createWsToken();
    const url = websocketUrl(
      this.server,
      token.ws_url,
      this.credentials.app_id,
      token.token.reveal(),
    );
    const ws = await createWebSocket(this.#webSocketFactory, url, this.#connectTimeout);
    const queue = new MessageQueue();
    this.#queue = queue;
    this.#activeWs = ws;
    this.#helloAcked = false;
    this.#protocol = PROTOCOL_VERSION;
    this.#serverCapabilities.clear();
    this.#connectionId = "";
    this.#heartbeatIntervalMs = 0;
    ws.onmessage = (event) => {
      if (this.#activeWs !== ws) return;
      const raw = typeof event.data === "string" ? event.data : String(event.data ?? "");
      try {
        const parsed: unknown = JSON.parse(raw);
        if (parsed === null || typeof parsed !== "object" || Array.isArray(parsed)) {
          queue.push({ kind: "protocol_error" });
        } else {
          queue.push({ kind: "message", message: parsed as Record<string, unknown> });
        }
      } catch {
        queue.push({ kind: "protocol_error" });
      }
    };
    ws.onerror = () => {
      if (this.#activeWs === ws) queue.close();
    };
    ws.onclose = () => {
      if (this.#activeWs === ws) queue.close();
    };
    try {
      if (!this.#sendJson(ws, { ...helloMessage(this.#resumeCursor, this.toolsManifest(), this.#environ) })) {
        throw new ProtocolError("failed to send App Bridge hello");
      }
    } catch (error) {
      this.#closeWs(ws);
      this.#activeWs = null;
      this.#queue = null;
      throw error;
    }
    return ws;
  }

  #disconnect(ws: WebSocketLike): void {
    this.#closeWs(ws);
    if (this.#activeWs === ws) this.#activeWs = null;
    this.#queue = null;
    this.#helloAcked = false;
    this.#setDisconnected();
    this.#cancelAllInvocations();
    this.#dropQueuedSends(ws);
  }

  #dropQueuedSends(ws: WebSocketLike): void {
    for (let index = this.#sendQueue.length - 1; index >= 0; index -= 1) {
      if (this.#sendQueue[index]!.ws === ws) this.#sendQueue.splice(index, 1);
    }
  }

  #handleMessage(ws: WebSocketLike, message: Record<string, unknown>): boolean {
    const kind = message.type;
    if (kind === "hello_ack") {
      this.#handleHelloAck(message);
      return false;
    }
    if (kind === "local_tool_call") {
      return this.#startLocalTool(ws, message);
    }
    if (kind === "cancel") {
      this.#cancelLocalTool(message);
      return false;
    }
    if (kind === "event") {
      this.#rememberCursor(message);
    } else if (kind === "run_completed") {
      if (this.#resumeCursor && this.#resumeCursor.run_id === message.run_id) {
        this.#resumeCursor = null;
      }
    }
    if (kind === "ping") {
      this.#sendJson(ws, { type: "pong" });
      return false;
    }
    if (kind === "pong") return false;
    if (this.onEvent) {
      try {
        this.onEvent(message);
      } catch (error) {
        this.logger.error?.("event callback failed", { error: String(error) });
      }
    }
    return false;
  }

  #handleHelloAck(message: Record<string, unknown>): void {
    const protocolValue = Number(message.protocol);
    this.#protocol = Number.isInteger(protocolValue) && protocolValue > 0 ? protocolValue : PROTOCOL_VERSION;
    this.#connectionId = String(message.connection_id ?? "");
    const heartbeat = message.heartbeat_interval_ms;
    if (typeof heartbeat === "number" && Number.isFinite(heartbeat) && heartbeat >= 0) {
      this.#heartbeatIntervalMs = Math.floor(heartbeat);
    } else if (typeof heartbeat === "string" && /^\d+$/.test(heartbeat.trim())) {
      this.#heartbeatIntervalMs = Number(heartbeat.trim());
    }
    if (Array.isArray(message.capabilities)) {
      this.#serverCapabilities = new Set(message.capabilities.map((item) => String(item)));
    }
    this.#helloAcked = true;
    this.#setConnected();
    const ws = this.#activeWs;
    if (ws && this.#protocol >= 2) {
      for (const runId of [...this.#pendingSubscriptions].sort()) {
        if (!this.#sendJson(ws, subscriptionMessage(runId, this.#resumeCursor))) break;
      }
    }
    const waiter = this.#firstConnect;
    this.#firstConnect = null;
    waiter?.resolve();
  }

  #setConnected(): void {
    this.#connectedFlag = true;
    const waiters = this.#connectedWaiters;
    this.#connectedWaiters = [];
    for (const waiter of waiters) waiter(true);
  }

  #setDisconnected(): void {
    this.#connectedFlag = false;
  }

  #rememberCursor(message: Record<string, unknown>): void {
    const runId = String(message.run_id ?? "");
    if (!runId) return;
    const attempt = Number(message.attempt ?? 0);
    const seq = Number(message.seq ?? 0);
    if (!Number.isFinite(seq) || seq <= 0) return;
    this.#resumeCursor = {
      run_id: runId,
      last_attempt: Number.isFinite(attempt) ? attempt : 0,
      last_seq: seq,
    };
  }

  #startLocalTool(ws: WebSocketLike, message: Record<string, unknown>): boolean {
    const correlationId = String(message.msg_id ?? "");
    const invocationId = String(message.invocation_id ?? "");
    if (!correlationId || !invocationId) {
      this.logger.warn?.("ignored local_tool_call without correlation ids");
      return false;
    }
    if (this.#activeInvocations.has(invocationId)) {
      this.logger.warn?.("duplicate local_tool_call invocation; ignoring", { invocation_id: invocationId });
      return false;
    }
    const cached = this.#getCachedResult(invocationId);
    if (cached) {
      const replay: Record<string, unknown> = {
        ...cached,
        correlation_id: correlationId,
        invocation_id: invocationId,
        run_id: String(message.run_id ?? ""),
        idempotent: this.#protocol >= 2,
      };
      this.#sendJson(ws, replay);
      return false;
    }
    const invocation = new Invocation(
      correlationId,
      invocationId,
      String(message.run_id ?? ""),
      ws,
      this.#ensureWorkerPool(),
    );
    this.#activeInvocations.set(invocationId, invocation);
    const promise = this.#runInvocation(message, invocation);
    invocation.promise = promise;
    return true;
  }

  async #runInvocation(message: Record<string, unknown>, invocation: Invocation): Promise<void> {
    try {
      const result = await this.#dispatchTool(message, invocation);
      if (result) {
        if (!invocation.cancelled) this.#cacheResult(invocation.invocationId, result);
        this.#sendJson(invocation.ws, result);
      }
    } catch (error) {
      this.logger.error?.("local tool worker failed", {
        invocation_id: invocation.invocationId,
        error: String(error),
      });
    } finally {
      if (this.#activeInvocations.get(invocation.invocationId) === invocation) {
        this.#activeInvocations.delete(invocation.invocationId);
      }
      this.#lastWorkerActivity = Date.now();
    }
  }

  async #dispatchTool(
    message: Record<string, unknown>,
    invocation: Invocation,
  ): Promise<Record<string, unknown>> {
    const { correlationId, invocationId, runId } = invocation;
    const idempotent = this.#protocol >= 2;
    const fail = (code: string, text: string, retryable = false): Record<string, unknown> =>
      toolError(correlationId, invocationId, code, text, retryable, runId, idempotent);
    const toolName = String(message.tool_name ?? "");
    let arguments_: Record<string, unknown>;
    try {
      arguments_ = parseArguments(message.arguments_json);
    } catch (error) {
      return fail("TOOL_EXEC_ERROR", String(error instanceof Error ? error.message : error), false);
    }
    const spec = this.#tools.get(toolName);
    if (!spec) {
      return fail("TOOL_NOT_FOUND", `unknown tool ${toolName}`, false);
    }
    if (invocation.cancelled) {
      return fail("TOOL_CANCELLED", "tool call was cancelled before it started", false);
    }
    type Outcome =
      | { kind: "value"; value: unknown }
      | { kind: "error"; error: unknown }
      | { kind: "cancelled" };
    let deadlineTimer: ReturnType<typeof setTimeout> | undefined;
    const rawDeadline = Number(message.deadline_ms ?? 0);
    if (Number.isFinite(rawDeadline) && rawDeadline > 0) {
      deadlineTimer = setTimeout(() => {
        invocation.timedOut = true;
        invocation.cancel();
      }, Math.min(rawDeadline, 2_147_483_647));
    }
    let executionPromise: Promise<Outcome>;
    if (spec.execution === "worker") {
      const handle: WorkerTaskHandle = invocation.workerPool.execute({
        source: spec.handler.toString(),
        args: arguments_,
        context: {
          invocation_id: invocationId,
          run_id: runId,
          correlation_id: correlationId,
        },
        onProgress: (value) => {
          if (!invocation.cancelled) this.#sendProgress(invocation, value);
        },
      });
      invocation.workerCancel = () => handle.cancel();
      executionPromise = handle.promise.then(
        (value): Outcome => ({ kind: "value", value }),
        (error): Outcome =>
          error instanceof WorkerCancelledError
            ? { kind: "cancelled" }
            : { kind: "error", error },
      );
    } else {
      const handlerPromise = this.#storage.run(invocation, async () => await spec.handler(arguments_));
      executionPromise = handlerPromise.then(
        (value): Outcome => ({ kind: "value", value }),
        (error): Outcome => ({ kind: "error", error }),
      );
    }
    let outcome: Outcome;
    try {
      outcome = await Promise.race([
        executionPromise,
        invocation.cancelling.then((): Outcome => ({ kind: "cancelled" })),
      ]);
    } finally {
      if (deadlineTimer !== undefined) clearTimeout(deadlineTimer);
      invocation.workerCancel = undefined;
    }
    if (outcome.kind === "cancelled" || invocation.cancelled) {
      if (outcome.kind === "error" && outcome.error instanceof WorkerToolError && invocation.timedOut) {
        return fail("TOOL_TIMEOUT", "tool call exceeded deadline_ms", true);
      }
      return invocation.timedOut
        ? fail("TOOL_TIMEOUT", "tool call exceeded deadline_ms", true)
        : fail("TOOL_CANCELLED", "tool call was cancelled", false);
    }
    if (outcome.kind === "error") {
      const error = outcome.error;
      if (error instanceof ToolCancelledError || error instanceof ToolExecutionError) {
        return fail(error.code, error.message, error.retryable);
      }
      if (error instanceof WorkerToolError) {
        if (error.error_code) return fail(error.error_code, error.message, error.retryable);
        return fail("TOOL_EXEC_ERROR", error.message, false);
      }
      return fail(
        "TOOL_EXEC_ERROR",
        error instanceof Error ? error.message : String(error),
        false,
      );
    }
    try {
      const resultJson = strictJsonStringify(outcome.value);
      return {
        type: "local_tool_result",
        correlation_id: correlationId,
        invocation_id: invocationId,
        run_id: runId,
        ok: true,
        result_json: resultJson,
        idempotent,
      };
    } catch (error) {
      return fail(
        "TOOL_EXEC_ERROR",
        error instanceof Error ? error.message : String(error),
        false,
      );
    }
  }

  #cancelLocalTool(message: Record<string, unknown>): void {
    const invocationId = String(message.invocation_id ?? "");
    const invocation = this.#activeInvocations.get(invocationId);
    if (invocation) invocation.cancel();
  }

  #cancelAllInvocations(): void {
    for (const invocation of this.#activeInvocations.values()) invocation.cancel();
  }

  async #waitForWorkers(timeoutSeconds?: number): Promise<void> {
    const deadline = timeoutSeconds === undefined ? null : Date.now() + timeoutSeconds * 1000;
    for (;;) {
      const pending = [...this.#activeInvocations.values()]
        .map((invocation) => invocation.promise)
        .filter((promise): promise is Promise<void> => promise !== undefined);
      if (pending.length === 0) return;
      if (deadline !== null && Date.now() >= deadline) return;
      const remaining = deadline === null ? undefined : Math.max(0, deadline - Date.now());
      if (remaining !== undefined) {
        await Promise.race([
          Promise.allSettled(pending),
          new Promise((resolve) => setTimeout(resolve, remaining)),
        ]);
      } else {
        await Promise.allSettled(pending);
      }
      if (deadline !== null && Date.now() >= deadline) return;
    }
  }

  #pruneCompletedResults(now = Date.now()): void {
    for (const [key, entry] of this.#completedResults) {
      if (entry.expiresAt <= now) this.#completedResults.delete(key);
    }
  }

  #getCachedResult(invocationId: string): Record<string, unknown> | null {
    const entry = this.#completedResults.get(invocationId);
    if (!entry) return null;
    if (entry.expiresAt <= Date.now()) {
      this.#completedResults.delete(invocationId);
      return null;
    }
    return { ...entry.response };
  }

  #cacheResult(invocationId: string, response: Record<string, unknown>): void {
    const error = response.ok === false ? (response.error as Record<string, unknown> | undefined) : undefined;
    const code = typeof error?.code === "string" ? error.code : "";
    if (code === "TOOL_CANCELLED" || code === "TOOL_TIMEOUT") return;
    this.#pruneCompletedResults();
    while (this.#completedResults.size >= this.#idempotencyMaxEntries) {
      const oldest = this.#completedResults.keys().next().value;
      if (oldest === undefined) break;
      this.#completedResults.delete(oldest);
    }
    this.#completedResults.set(invocationId, {
      response: { ...response },
      expiresAt: Date.now() + this.#idempotencyTtlMs,
    });
  }

  #sendJson(ws: WebSocketLike, payload: Record<string, unknown>): boolean {
    const item = { ws, payload };
    this.#sendQueue.push(item);
    if (this.#drainingSend) return true;
    this.#drainingSend = true;
    let itemResult: boolean | null = null;
    let failedWs: WebSocketLike | null = null;
    try {
      while (this.#sendQueue.length > 0) {
        const current = this.#sendQueue.shift()!;
        let ok = failedWs !== current.ws;
        if (ok) {
          try {
            current.ws.send(JSON.stringify(current.payload));
          } catch {
            ok = false;
            failedWs = current.ws;
          }
        }
        if (current === item) itemResult = ok;
      }
    } finally {
      this.#drainingSend = false;
    }
    return itemResult ?? true;
  }

  #closeWs(ws: WebSocketLike): void {
    try {
      ws.close();
    } catch {
      // ignore
    }
  }
}
