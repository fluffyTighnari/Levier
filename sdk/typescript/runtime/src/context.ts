/** RunContext: execution context and L2 operations for one run attempt. */
import { newEnvelope } from "./channel/envelope.js";
import {
  InvalidArgumentError,
  McpRuntimeError,
  RuntimeUsageError,
  SessionUnavailableError,
  ToolCallError,
  TransportError,
} from "./errors.js";
import { normalizeCapabilities, type CapabilityDeclaration } from "./driver.js";
import { EventWriter } from "./events.js";
import { newUlid } from "./ids.js";
import { defaultMcpSocket } from "./profile.js";
import { SessionHandle, type SessionStore } from "./session.js";
import { SubagentRegistry, type SubagentInfo } from "./subagents.js";
import { Toolbox, Tool } from "./toolbox.js";
import { SuspendRun } from "./suspend.js";
import {
  ToolWorkerCancelledError,
  ToolWorkerError,
  getToolWorkerPool,
} from "./tool-worker.js";
import {
  ModelConfig,
  Timeouts,
  ToolResult,
  ToolSpec,
  UNSET,
  cloneJson,
  type McpBinding,
  type Message,
  type ToolCall,
} from "./types.js";
import type { Envelope } from "./gen/messages/middleware/runtime/v1/runtime.js";

export interface RuntimeLogger {
  debug?: (message: string, meta?: Record<string, unknown>) => void;
  info?: (message: string, meta?: Record<string, unknown>) => void;
  warn?: (message: string, meta?: Record<string, unknown>) => void;
  error?: (message: string, meta?: Record<string, unknown>) => void;
}

export interface RunChannel {
  send(envelope: Envelope): Promise<void> | void;
  request?(envelope: Envelope, timeout?: number): Promise<Envelope>;
}

export type ToolHandler = (arguments_: Record<string, unknown>) => unknown | Promise<unknown>;

export interface RunContextInit {
  runtime_name: string;
  run_id: string;
  app_id: string;
  input?: Message[];
  input_messages?: Message[];
  params?: Record<string, unknown>;
  model?: ModelConfig | null;
  tools?: ToolSpec[];
  mcp_bindings?: McpBinding[];
  timeouts?: Timeouts;
  session_id?: string | null;
  resume_from?: Uint8Array | null;
  resume_value?: unknown;
  resume_value_set?: boolean;
  trace_id?: string;
  channel: RunChannel;
  events: EventWriter;
  attempt: number;
  lease_epoch: number | string;
  session_store?: SessionStore | null;
  capabilities?: CapabilityDeclaration | Set<string>;
  logger?: RuntimeLogger;
  subagents?: SubagentRegistry;
  started_at?: string;
  task?: Promise<void> | null;
  mcp_socket?: string;
}

interface RuntimeToolEntry {
  name: string;
  description: string;
  schema_json: string;
  handler: ToolHandler;
  timeout_ms: number;
}

interface McpEntry {
  client: {
    call(
      sessionId: string,
      toolName: string,
      argumentsJson: string,
      timeoutMs: number,
    ): Promise<ToolResult>;
    close_session(sessionId: string): Promise<void>;
    close(): Promise<void>;
  };
  session_id: string;
  timeout_ms?: number;
}

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function strictJsonStringify(value: unknown, label: string): string {
  const seen = new WeakSet<object>();
  const visit = (item: unknown): void => {
    if (typeof item === "number" && !Number.isFinite(item)) {
      throw new RuntimeUsageError(`${label} is not valid JSON: non-finite number`);
    }
    if (typeof item === "function" || typeof item === "symbol" || typeof item === "bigint") {
      throw new RuntimeUsageError(`${label} is not valid JSON`);
    }
    if (item !== null && typeof item === "object") {
      if (seen.has(item)) throw new RuntimeUsageError(`${label} is not valid JSON: cycle`);
      seen.add(item);
      if (Array.isArray(item)) item.forEach(visit);
      else for (const child of Object.values(item as Record<string, unknown>)) visit(child);
      seen.delete(item);
    }
  };
  visit(value);
  let text: string | undefined;
  try {
    text = JSON.stringify(value);
  } catch (error) {
    throw new RuntimeUsageError(
      `${label} is not valid JSON: ${error instanceof Error ? error.message : String(error)}`,
    );
  }
  if (text === undefined) throw new RuntimeUsageError(`${label} is not valid JSON`);
  return text;
}

function makeLogger(base: RuntimeLogger | undefined, fields: Record<string, unknown>): RuntimeLogger {
  const source = base ?? {};
  const wrap =
    (method: keyof RuntimeLogger) =>
    (message: string, meta?: Record<string, unknown>): void => {
      const fn = source[method];
      if (typeof fn === "function") fn(message, { ...fields, ...(meta ?? {}) });
    };
  return {
    debug: wrap("debug"),
    info: wrap("info"),
    warn: wrap("warn"),
    error: wrap("error"),
  };
}

export class SubagentSession {
  readonly info: SubagentInfo;
  readonly parent: RunContext;
  readonly name: string;
  closed = false;
  private abortCleanup: (() => void) | null = null;
  private closePromise: Promise<SubagentInfo | null> | null = null;

  constructor(parent: RunContext, info: SubagentInfo) {
    this.parent = parent;
    this.info = info;
    this.name = info.name;
    return new Proxy(this, {
      get(target, property, receiver) {
        if (property in target) return Reflect.get(target, property, receiver);
        const value = Reflect.get(parent as object, property, parent);
        return typeof value === "function" ? value.bind(parent) : value;
      },
      has(target, property) {
        return property in target || property in parent;
      },
    });
  }

  asDict(): Record<string, unknown> {
    return this.info.asDict();
  }

  setAbortCleanup(cleanup: () => void): void {
    this.abortCleanup = cleanup;
  }

  get agent_id(): string {
    return this.info.agent_id;
  }

  get cancelled(): boolean {
    return this.parent.cancelled;
  }

  get run_id(): string {
    return this.parent.run_id;
  }

  get app_id(): string {
    return this.parent.app_id;
  }

  get runtime_name(): string {
    return this.parent.runtime_name;
  }

  get attempt(): number {
    return this.parent.attempt;
  }

  get lease_epoch(): number | string {
    return this.parent.lease_epoch;
  }

  get trace_id(): string {
    return this.parent.trace_id;
  }

  get input(): Message[] {
    return this.parent.input;
  }

  get params(): Record<string, unknown> {
    return this.parent.params;
  }

  get model(): ModelConfig | null {
    return this.parent.model;
  }

  get tools(): ToolSpec[] {
    return this.parent.tools;
  }

  get mcp_bindings(): McpBinding[] {
    return this.parent.mcp_bindings;
  }

  get timeouts(): Timeouts {
    return this.parent.timeouts;
  }

  get session_id(): string | null {
    return this.parent.session_id;
  }

  get session(): SessionHandle {
    return this.parent.session;
  }

  get started_at(): string {
    return this.parent.started_at;
  }

  get resume_from(): Uint8Array | null {
    return this.parent.resume_from;
  }

  get resume_value(): unknown {
    return this.parent.resume_value;
  }

  get resume_value_set(): boolean {
    return this.parent.resume_value_set;
  }

  get subagents(): SubagentRegistry {
    return this.parent.subagents;
  }

  get task(): Promise<void> | null {
    return this.parent.task;
  }

  get checkpoint_saved(): boolean {
    return this.parent.checkpoint_saved;
  }

  get outcome(): string {
    return this.parent.outcome;
  }

  get channel(): RunChannel {
    return this.parent.channel;
  }

  get events(): EventWriter {
    return this.parent.events;
  }

  get logger(): RuntimeLogger {
    return this.parent.logger;
  }

  get cancel_event(): AbortController {
    return this.parent.cancel_event;
  }

  get cancelPromise(): Promise<void> {
    return this.parent.cancelPromise;
  }

  get capabilities(): Set<string> | null {
    return this.parent.capabilities;
  }

  callTool(...args: Parameters<RunContext["callTool"]>): ReturnType<RunContext["callTool"]> {
    return this.parent.callTool(...args);
  }

  callJson(...args: Parameters<RunContext["callJson"]>): ReturnType<RunContext["callJson"]> {
    return this.parent.callJson(...args);
  }

  invoke(...args: Parameters<RunContext["invoke"]>): ReturnType<RunContext["invoke"]> {
    return this.parent.invoke(...args);
  }

  invokeAll(...args: Parameters<RunContext["invokeAll"]>): ReturnType<RunContext["invokeAll"]> {
    return this.parent.invokeAll(...args);
  }

  toolbox(...args: Parameters<RunContext["toolbox"]>): ReturnType<RunContext["toolbox"]> {
    return this.parent.toolbox(...args);
  }

  closeToolbox(...args: Parameters<RunContext["closeToolbox"]>): ReturnType<RunContext["closeToolbox"]> {
    return this.parent.closeToolbox(...args);
  }

  chat(...args: Parameters<RunContext["chat"]>): ReturnType<RunContext["chat"]> {
    return this.parent.chat(...args);
  }

  checkpoint(...args: Parameters<RunContext["checkpoint"]>): ReturnType<RunContext["checkpoint"]> {
    return this.parent.checkpoint(...args);
  }

  wait(...args: Parameters<RunContext["wait"]>): ReturnType<RunContext["wait"]> {
    return this.parent.wait(...args);
  }

  registerTool(...args: Parameters<RunContext["registerTool"]>): ReturnType<RunContext["registerTool"]> {
    return this.parent.registerTool(...args);
  }

  tool(...args: Parameters<RunContext["tool"]>): ReturnType<RunContext["tool"]> {
    return this.parent.tool(...args);
  }

  agent(...args: Parameters<RunContext["agent"]>): ReturnType<RunContext["agent"]> {
    return this.parent.agent(...args);
  }

  runAgent<T>(
    name: string,
    body: (session: SubagentSession) => T | Promise<T>,
    options: { agent_id?: string } = {},
  ): Promise<T> {
    return this.parent.runAgent(name, body, options);
  }

  finish(...args: Parameters<RunContext["finish"]>): ReturnType<RunContext["finish"]> {
    return this.parent.finish(...args);
  }

  async reply(text: string, options: { role?: string } = {}): Promise<void> {
    await this.parent.emit(
      "MESSAGE_COMPLETED",
      {
        message_id: newUlid(),
        role: options.role ?? "assistant",
        content: text,
        agent: this.name,
        agent_id: this.agent_id,
      },
    );
  }

  async error(
    code: string,
    message: string,
    options: { retryable?: boolean; data?: Record<string, unknown> } = {},
  ): Promise<void> {
    await this.parent.error(code, message, {
      retryable: options.retryable ?? false,
      data: { ...(options.data ?? {}), agent: this.name, agent_id: this.agent_id },
    });
  }

  async emit(
    eventType: string,
    data: Record<string, unknown>,
    options: { ephemeral?: boolean } = {},
  ): Promise<void> {
    await this.parent.emit(eventType, { ...data, agent: this.name, agent_id: this.agent_id }, options);
  }

  async emitCustom(
    name: string,
    data: Record<string, unknown>,
    options: { schema_version?: string; ephemeral?: boolean } = {},
  ): Promise<void> {
    await this.parent.emitCustom(
      name,
      { ...data, agent: this.name, agent_id: this.agent_id },
      options,
    );
  }

  async [Symbol.asyncDispose](): Promise<void> {
    await this.close(this.parent.cancelled ? "cancelled" : "completed");
  }

  async close(status = "completed", errorMessage = ""): Promise<SubagentInfo | null> {
    if (this.closePromise !== null) return this.closePromise;
    this.closed = true;
    this.abortCleanup?.();
    this.abortCleanup = null;
    const task = (async () => {
      const finished = this.parent.subagents.finish(this.info.agent_id, {
        status,
        error: errorMessage,
      });
      const payload: Record<string, unknown> = {
        agent: this.name,
        agent_id: this.agent_id,
        status: finished?.status ?? status,
        started_at: this.info.started_at,
        finished_at: finished?.finished_at ?? "",
        error: finished?.error ?? errorMessage,
      };
      try {
        await this.parent.emitCustom("AGENT_FINISHED", payload, { schema_version: "1" });
      } catch (error) {
        this.parent.logger.warn?.("subagent finish event failed", {
          agent_id: this.agent_id,
          status: payload.status,
          error: error instanceof Error ? error.message : String(error),
        });
      } finally {
        this.parent._untrackSubagent(this);
      }
      return finished;
    })();
    this.closePromise = task;
    return task;
  }
}

export class RunContext {
  readonly runtime_name: string;
  readonly run_id: string;
  readonly app_id: string;
  readonly attempt: number;
  readonly lease_epoch: number | string;
  readonly trace_id: string;
  readonly started_at: string;
  readonly input: Message[];
  readonly params: Record<string, unknown>;
  readonly model: ModelConfig | null;
  readonly tools: ToolSpec[];
  readonly mcp_bindings: McpBinding[];
  readonly timeouts: Timeouts;
  readonly session_id: string | null;
  readonly session: SessionHandle;
  readonly resume_from: Uint8Array | null;
  readonly resume_value: unknown;
  readonly resume_value_set: boolean;
  readonly channel: RunChannel;
  readonly events: EventWriter;
  readonly logger: RuntimeLogger;
  readonly subagents: SubagentRegistry;
  readonly cancel_event: AbortController;
  readonly cancelPromise: Promise<void>;
  readonly capabilities: Set<string> | null;
  task: Promise<void> | null;
  checkpoint_saved = false;
  outcome = "";
  private readonly mcpSocketOption: string | undefined;

  private cancelResolve!: () => void;
  private readonly runtimeTools = new Map<string, RuntimeToolEntry>();
  private readonly mcpTools = new Map<string, McpEntry>();
  private toolboxInstance: Toolbox | null = null;
  private toolsLocked = false;
  private readonly begunTools = new Set<string>();
  private readonly endedTools = new Set<string>();
  private readonly activeSubagentSessions = new Set<SubagentSession>();

  constructor(init: RunContextInit) {
    this.runtime_name = init.runtime_name;
    this.run_id = init.run_id;
    this.app_id = init.app_id;
    this.attempt = init.attempt;
    this.lease_epoch = init.lease_epoch;
    this.trace_id = init.trace_id ?? "";
    this.started_at = init.started_at ?? new Date().toISOString();
    this.input = [...(init.input ?? init.input_messages ?? [])];
    this.params = { ...(init.params ?? {}) };
    this.model = init.model ?? null;
    this.tools = [...(init.tools ?? [])];
    this.mcp_bindings = [...(init.mcp_bindings ?? [])];
    this.timeouts = init.timeouts ?? new Timeouts();
    this.session_id = init.session_id ? String(init.session_id) : null;
    this.resume_from = init.resume_from ? new Uint8Array(init.resume_from) : null;
    this.resume_value = init.resume_value ?? null;
    this.resume_value_set = init.resume_value_set ?? false;
    this.channel = init.channel;
    this.events = init.events;
    this.subagents = init.subagents ?? new SubagentRegistry();
    this.cancel_event = new AbortController();
    this.cancelPromise = new Promise((resolve) => {
      this.cancelResolve = resolve;
    });
    const declared =
      init.capabilities instanceof Set
        ? normalizeCapabilities(Array.from(init.capabilities, String))
        : normalizeCapabilities(init.capabilities as CapabilityDeclaration);
    this.capabilities = declared ?? null;
    this.session = new SessionHandle(init.session_store ?? null, this.session_id, {
      enabled: this.capabilities === null ? undefined : this.capabilities.has("session"),
    });
    this.logger = makeLogger(init.logger, {
      runtime_name: this.runtime_name,
      run_id: this.run_id,
      app_id: this.app_id,
      attempt: this.attempt,
      trace_id: this.trace_id,
    });
    this.task = init.task ?? null;
    this.mcpSocketOption = init.mcp_socket;
  }

  get cancelled(): boolean {
    return this.cancel_event.signal.aborted;
  }

  cancel(): void {
    if (this.cancelled) return;
    this.cancel_event.abort();
    this.cancelResolve();
  }

  runtimeTool(name: string): RuntimeToolEntry | null {
    return this.runtimeTools.get(name) ?? null;
  }

  _runtime_tool(name: string): RuntimeToolEntry | null {
    return this.runtimeTool(name);
  }

  toolScope(name: string): string {
    if (this.runtimeTools.has(name)) return "runtime";
    if (this.mcpTools.has(name)) return "mcp";
    return this.tools.find((tool) => tool.name === name)?.scope ?? "";
  }

  _toolScope(name: string): string {
    return this.toolScope(name);
  }

  async emitToolBegin(data: Record<string, unknown>): Promise<void> {
    const invocationId = String(data.invocation_id ?? "");
    if (invocationId) {
      if (this.begunTools.has(invocationId)) return;
      this.begunTools.add(invocationId);
    }
    await this.emit("TOOL_CALL_BEGIN", data);
  }

  async emitToolEnd(data: Record<string, unknown>): Promise<void> {
    const invocationId = String(data.invocation_id ?? "");
    if (invocationId) {
      if (this.endedTools.has(invocationId)) return;
      this.endedTools.add(invocationId);
    }
    await this.emit("TOOL_CALL_END", data);
  }

  async _emit_tool_begin(data: Record<string, unknown>): Promise<void> {
    await this.emitToolBegin(data);
  }

  async _emit_tool_end(data: Record<string, unknown>): Promise<void> {
    await this.emitToolEnd(data);
  }

  _trackSubagent(session: SubagentSession): void {
    this.activeSubagentSessions.add(session);
  }

  _untrackSubagent(session: SubagentSession): void {
    this.activeSubagentSessions.delete(session);
  }

  async finishSubagents(status: string): Promise<void> {
    const target =
      status === "cancelled"
        ? "cancelled"
        : status === "failed" || status === "timeout"
          ? "failed"
          : "completed";
    for (const session of [...this.activeSubagentSessions]) {
      try {
        await session.close(target);
      } catch (error) {
        this.logger.warn?.("subagent finish failed", {
          agent_id: session.agent_id,
          error: error instanceof Error ? error.message : String(error),
        });
      }
    }
  }

  private requireCapability(name: string, operation: string): void {
    if (this.capabilities !== null && !this.capabilities.has(name)) {
      throw new RuntimeUsageError(
        `${operation} requires the '${name}' runtime capability; declare RuntimeCapabilities(${name}=True)`,
      );
    }
  }

  async emit(
    eventType: string | number,
    data: Record<string, unknown>,
    options: {
      ephemeral?: boolean;
      name?: string;
      schema_version?: string;
    } = {},
  ): Promise<void> {
    const isCustom = eventType === "CUSTOM" || eventType === 9;
    let name = options.name ?? "";
    let schemaVersion = options.schema_version ?? "";
    if (isCustom) {
      this.requireCapability("custom_events", "emit(CUSTOM)");
      name = String(name).trim();
      if (!name) throw new RuntimeUsageError("custom event name is required");
      schemaVersion = String(schemaVersion).trim();
      if (!schemaVersion) throw new RuntimeUsageError("custom event schema_version is required");
    } else if (name || schemaVersion) {
      throw new RuntimeUsageError("event name and schema_version are only valid for CUSTOM events");
    }
    if (!isPlainObject(data)) throw new RuntimeUsageError("event data must be a mapping");
    try {
      await this.events.emit(eventType, data, {
        ephemeral: options.ephemeral ?? false,
        name,
        schema_version: schemaVersion,
      });
    } catch (error) {
      if (
        error instanceof RuntimeUsageError &&
        error.message.includes("after a terminal RUN_STATUS")
      ) {
        this.logger.warn?.("persistent event rejected after terminal", {
          run_id: this.run_id,
          event_type: String(eventType),
        });
      }
      if (error instanceof InvalidArgumentError || error instanceof RuntimeUsageError) {
        throw new RuntimeUsageError(error.message);
      }
      throw error;
    }
  }

  async emitCustom(
    name: string,
    data: Record<string, unknown>,
    options: { schema_version?: string; ephemeral?: boolean } = {},
  ): Promise<void> {
    this.requireCapability("custom_events", "emit_custom");
    await this.emit("CUSTOM", data, {
      ephemeral: options.ephemeral ?? false,
      name,
      schema_version: options.schema_version ?? "1",
    });
  }

  async reply(text: string, options: { role?: string } = {}): Promise<void> {
    await this.emit("MESSAGE_COMPLETED", {
      message_id: newUlid(),
      role: options.role ?? "assistant",
      content: text,
    });
  }

  async finish(
    text: string,
    options: {
      role?: string;
      events?: Array<[string, Record<string, unknown>] | { name: string; data: Record<string, unknown>; schema_version?: string }>;
    } = {},
  ): Promise<void> {
    const pending = [...(options.events ?? [])];
    if (pending.length > 0) this.requireCapability("custom_events", "finish(events=...)");
    const validated: Array<{ name: string; data: Record<string, unknown>; schema_version: string }> = [];
    for (const item of pending) {
      let name: string;
      let data: unknown;
      let schemaVersion = "1";
      if (Array.isArray(item)) {
        if (item.length !== 2) throw new RuntimeUsageError("finish events must be (name, payload) pairs");
        name = String(item[0] ?? "").trim();
        data = item[1];
      } else if (isPlainObject(item)) {
        name = String(item.name ?? "").trim();
        data = item.data;
        schemaVersion = String(item.schema_version ?? "1").trim() || "1";
      } else {
        throw new RuntimeUsageError("finish events must be (name, payload) pairs");
      }
      if (!name) throw new RuntimeUsageError("finish event name is required");
      if (!isPlainObject(data)) throw new RuntimeUsageError("finish event payload must be a mapping");
      strictJsonStringify(data, "finish event payload");
      validated.push({ name, data: { ...data }, schema_version: schemaVersion });
    }
    await this.reply(text, { role: options.role ?? "assistant" });
    for (const event of validated) {
      await this.emitCustom(event.name, event.data, { schema_version: event.schema_version });
    }
  }

  async error(
    code: string,
    message: string,
    options: { retryable?: boolean; data?: Record<string, unknown> } = {},
  ): Promise<void> {
    const payload: Record<string, unknown> = {
      ...(options.data ?? {}),
      code,
      message,
      retryable: options.retryable ?? false,
    };
    await this.emit("ERROR", payload);
  }

  async checkpoint(state: Uint8Array | Record<string, unknown>): Promise<void> {
    this.requireCapability("checkpoint", "checkpoint");
    let bytes: Uint8Array;
    if (state instanceof Uint8Array) bytes = new Uint8Array(state);
    else if (isPlainObject(state)) bytes = new TextEncoder().encode(strictJsonStringify(state, "checkpoint state"));
    else throw new RuntimeUsageError("checkpoint state must be bytes or a mapping");
    if (bytes.length > 1024 * 1024) {
      throw new RuntimeUsageError("checkpoint state exceeds 1MiB limit");
    }
    const covered = await this.events.emitCheckpoint(this.session_id ?? "", bytes);
    await this.emit("CHECKPOINT_SAVED", {
      session_id: this.session_id ?? "",
      event_seq_watermark: covered,
    });
    this.checkpoint_saved = true;
  }

  async wait(state: Uint8Array | Record<string, unknown>): Promise<"waiting"> {
    this.requireCapability("waiting", "wait");
    await this.checkpoint(state);
    return "waiting";
  }

  registerTool(
    name: string,
    handler: ToolHandler,
    options: {
      description?: string;
      schema?: Record<string, unknown> | string | null;
      timeout_ms?: number;
    } = {},
  ): void {
    if (this.toolboxInstance !== null || this.toolsLocked) {
      throw new RuntimeUsageError("register runtime tools before the first toolbox(), chat(), or invoke()");
    }
    this.requireCapability("runtime_tools", "register_tool");
    const normalized = String(name ?? "").trim();
    if (!normalized) throw new RuntimeUsageError("runtime tool name is required");
    if (/\s/.test(normalized)) throw new RuntimeUsageError("runtime tool name must not contain whitespace");
    if (typeof handler !== "function") throw new RuntimeUsageError("runtime tool handler must be callable");
    if (this.runtimeTools.has(normalized)) {
      throw new RuntimeUsageError(`runtime tool '${normalized}' is already registered`);
    }
    if (this.tools.some((tool) => tool.name === normalized)) {
      throw new RuntimeUsageError(`runtime tool '${normalized}' conflicts with a control-plane tool`);
    }
    const timeout = options.timeout_ms ?? 0;
    if (!Number.isInteger(timeout) || timeout < 0) {
      throw new RuntimeUsageError("runtime tool timeout_ms must not be negative");
    }
    let schema: Record<string, unknown> = {};
    if (options.schema !== undefined && options.schema !== null) {
      if (typeof options.schema === "string") {
        let parsed: unknown;
        try {
          parsed = JSON.parse(options.schema || "{}");
        } catch (error) {
          throw new RuntimeUsageError(
            `runtime tool schema is not valid JSON: ${error instanceof Error ? error.message : String(error)}`,
          );
        }
        if (!isPlainObject(parsed)) throw new RuntimeUsageError("runtime tool schema must be a JSON object");
        schema = parsed;
      } else if (isPlainObject(options.schema)) {
        schema = { ...options.schema };
      } else {
        throw new RuntimeUsageError("runtime tool schema must be a mapping or JSON string");
      }
      strictJsonStringify(schema, "runtime tool schema");
    }
    const description = options.description ?? "";
    const entry: RuntimeToolEntry = {
      name: normalized,
      description,
      schema_json: JSON.stringify(schema),
      handler,
      timeout_ms: timeout,
    };
    this.runtimeTools.set(normalized, entry);
    this.tools.push(
      new ToolSpec({
        name: normalized,
        description,
        input_schema: schema,
        scope: "runtime",
        timeout_ms: timeout,
      }),
    );
  }

  tool(
    name: string,
    options: { description?: string; schema?: Record<string, unknown> | string | null; timeout_ms?: number } = {},
  ): (handler: ToolHandler) => ToolHandler {
    return (handler: ToolHandler): ToolHandler => {
      this.registerTool(name, handler, options);
      return handler;
    };
  }

  async toolbox(): Promise<Toolbox> {
    if (this.toolboxInstance === null) {
      this.toolsLocked = true;
      this.toolboxInstance = await Toolbox.open(this);
    }
    return this.toolboxInstance;
  }

  async openMcpTools(): Promise<{
    tools: Tool[];
    mcp?: {
      close_session(session_id: string): Promise<void>;
      close(): Promise<void>;
    };
    sessions?: string[];
  }> {
    if (this.mcp_bindings.length === 0) return { tools: [] };
    const socketPath =
      this.mcpSocketOption !== undefined ? this.mcpSocketOption.trim() : defaultMcpSocket();
    if (!socketPath) {
      this.logger.warn?.("MCP bindings were provided but no MCP runtime socket is configured");
      return { tools: [] };
    }
    const mcpModule = await import("./mcp/index.js");
    const client = new mcpModule.McpRuntimeClient(socketPath);
    const tools: Tool[] = [];
    const sessions: string[] = [];
    const seen = new Set(this.tools.map((tool) => tool.name));
    for (const binding of this.mcp_bindings) {
      let session: { session_id: string; tools: ToolSpec[] };
      try {
        session = await client.open(binding);
      } catch (error) {
        if (error instanceof McpRuntimeError) {
          await this.error(error.code, error.message, { retryable: error.retryable });
        } else {
          await this.error("MCP_RUNTIME_ERROR", error instanceof Error ? error.message : String(error), {
            retryable: true,
          });
        }
        continue;
      }
      if (!session.session_id) {
        await this.error(
          "MCP_RUNTIME_ERROR",
          `MCP server '${binding.server_name}' returned no session`,
          { retryable: true },
        );
        continue;
      }
      sessions.push(session.session_id);
      for (const spec of session.tools) {
        if (seen.has(spec.name)) {
          this.logger.warn?.("MCP tool conflicts with a visible tool; skipping", { tool: spec.name });
          continue;
        }
        seen.add(spec.name);
        this.mcpTools.set(spec.name, {
          client,
          session_id: session.session_id,
          timeout_ms: spec.timeout_ms,
        });
        tools.push(
          new Tool({
            name: spec.name,
            description: spec.description,
            schema_json: JSON.stringify(spec.input_schema),
            scope: "mcp",
            timeout_ms: spec.timeout_ms,
            approval: spec.approval,
            caller: (payload, invocationId) =>
              this.callTool(spec.name, payload, { invocation_id: invocationId }),
          }),
        );
      }
    }
    return { tools, mcp: client, sessions };
  }

  async closeToolbox(): Promise<void> {
    const toolbox = this.toolboxInstance;
    this.toolboxInstance = null;
    this.mcpTools.clear();
    if (toolbox !== null) await toolbox.close();
  }

  async chat(
    messages?: unknown,
    options: {
      tools?: unknown;
      on_delta?: (text: string) => void | Promise<void>;
    } = {},
  ): Promise<{
    content: string;
    tool_calls: ToolCall[];
    usage: Record<string, number>;
    model: string;
    hasOutput?: boolean;
  }> {
    this.toolsLocked = true;
    if (this.model === null) {
      throw new RuntimeUsageError(
        "this run has no model; configure a provider and make it the default",
      );
    }
    const llm = await import("./llm/index.js");
    const normalizeMessage = (value: unknown): Message => {
      if (typeof value === "string") return { role: "user", content: value };
      if (!isPlainObject(value)) {
        throw new RuntimeUsageError("chat messages must be mappings or strings");
      }
      const allowedRoles = new Set(["system", "user", "assistant", "tool"]);
      let role: Message["role"] = "user";
      if (Object.hasOwn(value, "role") && value.role !== undefined) {
        if (typeof value.role !== "string" || !allowedRoles.has(value.role)) {
          throw new RuntimeUsageError("chat message role must be system, user, assistant, or tool");
        }
        role = value.role as Message["role"];
      }
      let content = "";
      if (value.content !== undefined && value.content !== null) {
        if (typeof value.content !== "string") {
          throw new RuntimeUsageError("chat message content must be a string");
        }
        content = value.content;
      }
      const message: Message = { role, content };
      if (value.name !== undefined && value.name !== null) {
        if (typeof value.name !== "string") throw new RuntimeUsageError("chat message name must be a string");
        if (value.name) message.name = value.name;
      }
      if (value.tool_call_id !== undefined && value.tool_call_id !== null) {
        if (typeof value.tool_call_id !== "string") {
          throw new RuntimeUsageError("chat message tool_call_id must be a string");
        }
        if (value.tool_call_id) message.tool_call_id = value.tool_call_id;
      }
      if (Object.hasOwn(value, "tool_calls")) {
        if (!Array.isArray(value.tool_calls)) {
          throw new RuntimeUsageError("chat message tool_calls must be a list");
        }
        message.tool_calls = value.tool_calls.map((call) => {
          if (!isPlainObject(call)) {
            throw new RuntimeUsageError("each chat tool call must be a mapping");
          }
          const callId = call.call_id ?? call.id;
          const callName = call.name ?? call.tool_name;
          if (typeof callId !== "string" || typeof callName !== "string" || !callName) {
            throw new RuntimeUsageError("chat tool call requires string call_id and non-empty name");
          }
          const toolCall: ToolCall = { call_id: callId, name: callName };
          if (call.arguments_json !== undefined) {
            if (typeof call.arguments_json !== "string") {
              throw new RuntimeUsageError("chat tool call arguments_json must be a string");
            }
            toolCall.arguments_json = call.arguments_json;
          } else if (call.arguments !== undefined) {
            if (typeof call.arguments === "string") toolCall.arguments_json = call.arguments;
            else {
              try {
                toolCall.arguments_json = JSON.stringify(call.arguments);
              } catch {
                throw new RuntimeUsageError("chat tool call arguments are not valid JSON");
              }
              if (toolCall.arguments_json === undefined) {
                throw new RuntimeUsageError("chat tool call arguments are not valid JSON");
              }
            }
          }
          if (call.invocation_id !== undefined) {
            if (typeof call.invocation_id !== "string") {
              throw new RuntimeUsageError("chat tool call invocation_id must be a string");
            }
            if (call.invocation_id) toolCall.invocation_id = call.invocation_id;
          }
          return toolCall;
        });
      }
      return message;
    };
    const sourceMessages =
      messages === undefined || messages === null
        ? this.input
        : Array.isArray(messages)
          ? messages
          : [messages];
    const converted = sourceMessages.map(normalizeMessage);

    const parseSpec = (item: unknown): ToolSpec | null => {
      if (item instanceof ToolSpec) return item;
      if (!isPlainObject(item)) return null;
      const name = String(item.name ?? item.tool_name ?? "").trim();
      if (!name) return null;
      let schema: Record<string, unknown> = {};
      for (const candidate of [item.input_schema, item.schema]) {
        if (isPlainObject(candidate)) {
          schema = { ...candidate };
          break;
        }
      }
      if (Object.keys(schema).length === 0) {
        for (const candidate of [item.input_schema_json, item.schema_json]) {
          if (typeof candidate === "string" && candidate) {
            try {
              const parsed: unknown = JSON.parse(candidate);
              if (isPlainObject(parsed)) schema = parsed;
            } catch {
              // leave empty schema
            }
            break;
          }
        }
      }
      return new ToolSpec({
        name,
        description: String(item.description ?? ""),
        input_schema: schema,
        scope: typeof item.scope === "string" ? item.scope : "global",
        timeout_ms: typeof item.timeout_ms === "number" ? item.timeout_ms : 0,
      });
    };
    const collectSpecs = (value: unknown): ToolSpec[] => {
      if (value instanceof Toolbox) return value.specs();
      if (Array.isArray(value)) {
        return value.map(parseSpec).filter((spec): spec is ToolSpec => spec !== null);
      }
      if (isPlainObject(value) || (value !== null && typeof value === "object")) {
        const maybe = value as { specs?: () => unknown };
        if (typeof maybe.specs === "function") return collectSpecs(maybe.specs());
      }
      return [];
    };
    const requestedTools =
      options.tools === undefined || options.tools === null
        ? await this.toolbox()
        : options.tools;
    const specs = collectSpecs(requestedTools);

    const messageId = newUlid();
    const deltaWrapper = async (text: string): Promise<void> => {
      await this.emit(
        "MESSAGE_DELTA",
        { message_id: messageId, delta: text },
        { ephemeral: true },
      );
      if (options.on_delta) await options.on_delta(text);
    };
    const model = new ModelConfig({
      provider: this.model.provider,
      model: this.model.model,
      api_key: this.model.api_key,
      base_url: this.model.base_url,
      params: { ...this.model.params },
    });
    const router = new llm.ProviderRouter();
    return router.complete(converted, specs, model, { on_delta: deltaWrapper });
  }

  private async callWithEvents(
    name: string,
    argumentsJson: string,
    invocationId: string,
    caller: () => Promise<ToolResult>,
    options: { emit_events?: boolean; tool_scope?: string } = {},
  ): Promise<ToolResult> {
    const emitEvents = options.emit_events ?? true;
    const toolScope = options.tool_scope ?? "";
    if (emitEvents) {
      const begin: Record<string, unknown> = {
        invocation_id: invocationId,
        tool_name: name,
        arguments_json: argumentsJson,
      };
      if (toolScope) begin.tool_scope = toolScope;
      await this.emitToolBegin(begin);
    }
    const started = Date.now();
    let result: ToolResult;
    try {
      result = await caller();
    } catch (error) {
      if (error instanceof SuspendRun) throw error;
      if (error instanceof Error && error.name === "AbortError") throw error;
      const message = error instanceof Error ? error.message : String(error);
      const timedOut =
        error instanceof TransportError && /timed out|timeout/i.test(message);
      result = new ToolResult({
        ok: false,
        error_code: timedOut ? "TOOL_TIMEOUT" : "TOOL_TRANSPORT_ERROR",
        error_message: message,
        retryable: true,
      });
    }
    if (emitEvents) {
      const end: Record<string, unknown> = {
        invocation_id: invocationId,
        tool_name: name,
        ok: result.ok,
        duration_ms: Math.max(0, Date.now() - started),
      };
      if (toolScope) end.tool_scope = toolScope;
      if (result.ok) end.result_json = result.result_json;
      else {
        end.error_code = result.error_code || "TOOL_EXEC_ERROR";
        end.error_message = result.error_message || "";
        end.retryable = result.retryable;
      }
      await this.emitToolEnd(end);
    }
    return result;
  }

  async callTool(
    name: string,
    arguments_: Record<string, unknown> | string | null | undefined = undefined,
    options: {
      timeout_ms?: number;
      emit_events?: boolean;
      invocation_id?: string;
    } = {},
  ): Promise<ToolResult> {
    if (!name) throw new RuntimeUsageError("tool name is required");
    if (options.timeout_ms !== undefined) {
      if (!Number.isInteger(options.timeout_ms)) throw new RuntimeUsageError("timeout_ms must be an integer");
      if (options.timeout_ms < 0) throw new RuntimeUsageError("timeout_ms must not be negative");
    }
    let argumentsJson: string;
    if (isPlainObject(arguments_)) {
      argumentsJson = strictJsonStringify(arguments_, "tool arguments");
    } else if (arguments_ === null || arguments_ === undefined) {
      argumentsJson = "{}";
    } else if (typeof arguments_ === "string") {
      argumentsJson = arguments_;
    } else {
      throw new RuntimeUsageError("tool arguments must be a mapping or JSON string");
    }
    const invocationId = options.invocation_id || newUlid();
    const runtimeTool = this.runtimeTools.get(name);
    if (runtimeTool) {
      return this.callRuntimeTool(runtimeTool, argumentsJson, invocationId, options);
    }
    const mcpEntry = this.mcpTools.get(name);
    if (mcpEntry) {
      return this.callMcpTool(name, mcpEntry, argumentsJson, invocationId, options);
    }
    const spec = this.tools.find((tool) => tool.name === name);
    const timeout =
      options.timeout_ms || spec?.timeout_ms || this.timeouts.tool_ms || 60000;
    const scope = spec?.scope ?? "";
    return this.callWithEvents(
      name,
      argumentsJson,
      invocationId,
      async () => {
        if (typeof this.channel.request !== "function") {
          return new ToolResult({
            ok: false,
            error_code: "TOOL_TRANSPORT_ERROR",
            error_message: "runtime channel does not support request/response",
            retryable: true,
          });
        }
        const request = newEnvelope(
          {
            invocation_id: invocationId,
            tool_name: name,
            arguments_json: argumentsJson,
            timeout_ms: String(timeout),
          },
          "tool_call_request",
          {
            run_id: this.run_id,
            attempt: this.attempt,
            lease_epoch: this.lease_epoch,
          },
        );
        const response = await this.channel.request(request, Math.max(timeout / 1000 + 1, 1));
        if (!response.tool_call_result) {
          return new ToolResult({
            ok: false,
            error_code: "TOOL_TRANSPORT_ERROR",
            error_message: "missing tool_call_result in response",
            retryable: true,
          });
        }
        return ToolResult.fromProto(response.tool_call_result);
      },
      { emit_events: options.emit_events ?? true, tool_scope: scope },
    );
  }

  private async callRuntimeTool(
    tool: RuntimeToolEntry,
    argumentsJson: string,
    invocationId: string,
    options: { timeout_ms?: number; emit_events?: boolean },
  ): Promise<ToolResult> {
    const timeout = options.timeout_ms || tool.timeout_ms || this.timeouts.tool_ms || 60000;
    return this.callWithEvents(
      tool.name,
      argumentsJson,
      invocationId,
      async () => {
        let arguments_: unknown;
        try {
          arguments_ = JSON.parse(argumentsJson);
        } catch (error) {
          return new ToolResult({
            ok: false,
            error_code: "BAD_TOOL_ARGUMENTS",
            error_message: `runtime tool arguments are invalid JSON: ${error instanceof Error ? error.message : String(error)}`,
          });
        }
        if (!isPlainObject(arguments_)) {
          return new ToolResult({
            ok: false,
            error_code: "BAD_TOOL_ARGUMENTS",
            error_message: "runtime tool arguments must be a JSON object",
          });
        }
        const handlerTag = Object.prototype.toString.call(tool.handler);
        if (handlerTag === "[object AsyncFunction]") {
          return this.invokeRuntimeHandlerInline(tool, arguments_, timeout);
        }
        let timer: ReturnType<typeof setTimeout> | undefined;
        let timedOut = false;
        const handle = getToolWorkerPool().execute(
          tool.handler,
          arguments_ as Record<string, unknown>,
        );
        const onAbort = (): void => handle.cancel();
        if (this.cancel_event.signal.aborted) handle.cancel();
        else this.cancel_event.signal.addEventListener("abort", onAbort, { once: true });
        try {
          const timeoutPromise = new Promise<never>((_, reject) => {
            timer = setTimeout(() => {
              timedOut = true;
              handle.cancel();
              reject(new ToolTimeoutError());
            }, Math.max(1, timeout));
          });
          const value = await Promise.race([handle.promise, timeoutPromise]);
          if (timer !== undefined) clearTimeout(timer);
          let resultJson: string;
          try {
            resultJson = strictJsonStringify(value, "runtime tool result");
          } catch (error) {
            return new ToolResult({
              ok: false,
              error_code: "TOOL_EXEC_ERROR",
              error_message: error instanceof Error ? error.message : String(error),
            });
          }
          return new ToolResult({ ok: true, result_json: resultJson });
        } catch (error) {
          if (timer !== undefined) clearTimeout(timer);
          if (error instanceof ToolTimeoutError) {
            return new ToolResult({
              ok: false,
              error_code: "TOOL_TIMEOUT",
              error_message: `runtime tool '${tool.name}' timed out`,
              retryable: true,
            });
          }
          if (
            error instanceof ToolWorkerError &&
            (error.error_name === "ReferenceError" || error.error_name === "SyntaxError")
          ) {
            return this.invokeRuntimeHandlerInline(
              tool,
              arguments_ as Record<string, unknown>,
              timeout,
            );
          }
          if (error instanceof ToolWorkerCancelledError || timedOut) {
            if (this.cancel_event.signal.aborted && !timedOut) {
              return new ToolResult({
                ok: false,
                error_code: "TOOL_CANCELLED",
                error_message: `runtime tool '${tool.name}' was cancelled`,
                retryable: false,
              });
            }
            return new ToolResult({
              ok: false,
              error_code: "TOOL_TIMEOUT",
              error_message: `runtime tool '${tool.name}' timed out`,
              retryable: true,
            });
          }
          if (error instanceof ToolWorkerError) {
            if (error.error_name === "SuspendRun") {
              throw new SuspendRun({
                kind: error.kind === "permission" ? "permission" : "answer",
              });
            }
            if (error.error_code) {
              return new ToolResult({
                ok: false,
                error_code: error.error_code,
                error_message: error.message,
                retryable: error.retryable,
              });
            }
            return new ToolResult({
              ok: false,
              error_code: "TOOL_EXEC_ERROR",
              error_message: error.message,
            });
          }
          if (error instanceof Error && error.name === "AbortError") throw error;
          return new ToolResult({
            ok: false,
            error_code: "TOOL_EXEC_ERROR",
            error_message: error instanceof Error ? error.message : String(error),
          });
        } finally {
          this.cancel_event.signal.removeEventListener("abort", onAbort);
        }
      },
      { emit_events: options.emit_events ?? true, tool_scope: "runtime" },
    );
  }

  private async invokeRuntimeHandlerInline(
    tool: RuntimeToolEntry,
    arguments_: Record<string, unknown>,
    timeout: number,
  ): Promise<ToolResult> {
    let timer: ReturnType<typeof setTimeout> | undefined;
    let onAbort: (() => void) | undefined;
    const cancelPromise = new Promise<never>((_, reject) => {
      onAbort = () => reject(new ToolWorkerCancelledError());
      if (this.cancel_event.signal.aborted) onAbort();
      else this.cancel_event.signal.addEventListener("abort", onAbort, { once: true });
    });
    const timeoutPromise = new Promise<never>((_, reject) => {
      timer = setTimeout(() => reject(new ToolTimeoutError()), Math.max(1, timeout));
    });
    try {
      const value = await Promise.race([
        Promise.resolve().then(() => tool.handler(arguments_)),
        timeoutPromise,
        cancelPromise,
      ]);
      let resultJson: string;
      try {
        resultJson = strictJsonStringify(value, "runtime tool result");
      } catch (error) {
        return new ToolResult({
          ok: false,
          error_code: "TOOL_EXEC_ERROR",
          error_message: error instanceof Error ? error.message : String(error),
        });
      }
      return new ToolResult({ ok: true, result_json: resultJson });
    } catch (error) {
      if (error instanceof SuspendRun) throw error;
      if (error instanceof ToolTimeoutError) {
        return new ToolResult({
          ok: false,
          error_code: "TOOL_TIMEOUT",
          error_message: `runtime tool '${tool.name}' timed out`,
          retryable: true,
        });
      }
      if (
        error instanceof ToolWorkerCancelledError ||
        (error instanceof Error && error.name === "AbortError")
      ) {
        if (this.cancel_event.signal.aborted) {
          return new ToolResult({
            ok: false,
            error_code: "TOOL_CANCELLED",
            error_message: `runtime tool '${tool.name}' was cancelled`,
            retryable: false,
          });
        }
        throw error;
      }
      return new ToolResult({
        ok: false,
        error_code: "TOOL_EXEC_ERROR",
        error_message: error instanceof Error ? error.message : String(error),
      });
    } finally {
      if (timer !== undefined) clearTimeout(timer);
      if (onAbort !== undefined) {
        this.cancel_event.signal.removeEventListener("abort", onAbort);
      }
    }
  }

  private async callMcpTool(
    name: string,
    entry: McpEntry,
    argumentsJson: string,
    invocationId: string,
    options: { timeout_ms?: number; emit_events?: boolean },
  ): Promise<ToolResult> {
    const timeout =
      options.timeout_ms || entry.timeout_ms || this.timeouts.tool_ms || 60000;
    return this.callWithEvents(
      name,
      argumentsJson,
      invocationId,
      async () => {
        let timer: ReturnType<typeof setTimeout> | undefined;
        try {
          const callPromise = entry.client.call(entry.session_id, name, argumentsJson, timeout);
          const timeoutPromise = new Promise<never>((_, reject) => {
            timer = setTimeout(
              () => reject(new ToolTimeoutError()),
              Math.max(1, timeout) + 1000,
            );
          });
          return await Promise.race([callPromise, timeoutPromise]);
        } catch (error) {
          if (timer !== undefined) clearTimeout(timer);
          if (error instanceof ToolTimeoutError) {
            return new ToolResult({
              ok: false,
              error_code: "TOOL_TIMEOUT",
              error_message: `MCP tool '${name}' timed out`,
              retryable: true,
            });
          }
          if (error instanceof McpRuntimeError) {
            return new ToolResult({
              ok: false,
              error_code: error.code,
              error_message: error.message,
              retryable: error.retryable,
            });
          }
          return new ToolResult({
            ok: false,
            error_code: "MCP_RUNTIME_ERROR",
            error_message: error instanceof Error ? error.message : String(error),
            retryable: true,
          });
        } finally {
          if (timer !== undefined) clearTimeout(timer);
        }
      },
      { emit_events: options.emit_events ?? true, tool_scope: "mcp" },
    );
  }

  async callJson(
    name: string,
    arguments_: Record<string, unknown> | string | null | undefined = undefined,
    options: {
      timeout_ms?: number;
      emit_events?: boolean;
      invocation_id?: string;
      default?: unknown;
    } = {},
  ): Promise<unknown> {
    const result = await this.callTool(name, arguments_, {
      timeout_ms: options.timeout_ms,
      emit_events: options.emit_events,
      invocation_id: options.invocation_id,
    });
    if (!result.ok) {
      if (Object.hasOwn(options, "default") && options.default !== UNSET) return options.default;
      throw ToolCallError.fromResult(result, name);
    }
    if (!result.result_json.trim()) return null;
    try {
      return JSON.parse(result.result_json);
    } catch (error) {
      throw new ToolCallError({
        tool_name: name,
        error_code: "BAD_TOOL_RESULT",
        error_message: `tool result is not valid JSON: ${error instanceof Error ? error.message : String(error)}`,
        retryable: false,
        result,
      });
    }
  }

  async invoke(
    call: ToolCall | Record<string, unknown>,
    options: { toolbox?: Toolbox } = {},
  ): Promise<ToolResult> {
    this.toolsLocked = true;
    const record = call as Record<string, unknown>;
    const name = String(record.name ?? record.tool_name ?? "");
    const argumentsValue = Object.hasOwn(record, "arguments_json")
      ? record.arguments_json
      : record.arguments;
    const invocationId = String(record.invocation_id ?? record.call_id ?? "");
    const active = options.toolbox ?? (await this.toolbox());
    return active.call(
      name,
      (argumentsValue as Record<string, unknown> | string | undefined) ?? undefined,
      { invocation_id: invocationId },
    );
  }

  async invokeAll(
    response: unknown,
    options: { toolbox?: Toolbox } = {},
  ): Promise<ToolResult[]> {
    this.toolsLocked = true;
    const calls = Array.isArray(response)
      ? response
      : isPlainObject(response) && Array.isArray(response.tool_calls)
        ? response.tool_calls
        : [];
    const active = options.toolbox ?? (await this.toolbox());
    const results: ToolResult[] = [];
    for (const call of calls) {
      results.push(await this.invoke(call as ToolCall, { toolbox: active }));
    }
    return results;
  }

  async agent(
    name: string,
    options: { agent_id?: string } = {},
  ): Promise<SubagentSession> {
    this.requireCapability("custom_events", "agent");
    const normalized = String(name ?? "").trim();
    if (!normalized) throw new RuntimeUsageError("subagent name is required");
    const info = this.subagents.start(normalized, options);
    await this.emitCustom(
      "AGENT_STARTED",
      {
        agent: info.name,
        agent_id: info.agent_id,
        status: info.status,
        started_at: info.started_at,
        finished_at: info.finished_at ?? "",
        error: info.error,
      },
      { schema_version: "1" },
    );
    const session = new SubagentSession(this, info);
    this._trackSubagent(session);
    if (this.cancelled) {
      await session.close("cancelled");
    } else {
      const onAbort = (): void => {
        void session.close("cancelled").catch(() => {});
      };
      this.cancel_event.signal.addEventListener("abort", onAbort, { once: true });
      session.setAbortCleanup(() => {
        this.cancel_event.signal.removeEventListener("abort", onAbort);
      });
    }
    return session;
  }

  /** Run a scoped subagent body, finalizing AGENT_FINISHED on return/throw/cancel. */
  async runAgent<T>(
    name: string,
    body: (session: SubagentSession) => T | Promise<T>,
    options: { agent_id?: string } = {},
  ): Promise<T> {
    const session = await this.agent(name, options);
    let status = "completed";
    let errorMessage = "";
    try {
      return await body(session);
    } catch (error) {
      if (this.cancelled) {
        status = "cancelled";
      } else {
        status = "failed";
        errorMessage = error instanceof Error ? error.message : String(error);
      }
      throw error;
    } finally {
      if (this.cancelled) status = "cancelled";
      try {
        await session.close(status, errorMessage);
      } catch {
        // Observability failure must not mask the body result/error.
      }
    }
  }
}

class ToolTimeoutError extends Error {}
