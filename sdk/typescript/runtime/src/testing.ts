/** Offline RuntimeHarness / ScriptedModel / FakeTool utilities (import via ./testing). */
import { EventWriter } from "./events.js";
import { RuntimeUsageError } from "./errors.js";
import { newUlid } from "./ids.js";
import { LLMResponse } from "./llm/base.js";
import { RunContext, type RunChannel } from "./context.js";
import { MemorySessionStore, type SessionStore } from "./session.js";
import { responseEnvelope } from "./channel/envelope.js";
import { ModelConfig, Timeouts, ToolResult, ToolSpec, type Message } from "./types.js";
import type { Envelope } from "./gen/messages/middleware/runtime/v1/runtime.js";

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function strictSerialize(value: unknown): string {
  const seen = new WeakSet<object>();
  const visit = (item: unknown): void => {
    if (typeof item === "number" && !Number.isFinite(item)) {
      throw new TypeError("non-finite JSON number");
    }
    if (typeof item === "function" || typeof item === "symbol" || typeof item === "bigint") {
      throw new TypeError("value is not JSON serializable");
    }
    if (item !== null && typeof item === "object") {
      if (seen.has(item)) throw new TypeError("cycle in JSON value");
      seen.add(item);
      if (Array.isArray(item)) item.forEach(visit);
      else Object.values(item as Record<string, unknown>).forEach(visit);
      seen.delete(item);
    }
  };
  visit(value);
  const text = JSON.stringify(value);
  if (text === undefined) throw new TypeError("value is not JSON serializable");
  return text;
}

export class FakeTool {
  result: unknown;
  description: string;
  schema: Record<string, unknown>;
  timeout_ms: number;
  error_code: string;
  error_message: string;
  retryable: boolean;
  handler?: (arguments_: Record<string, unknown>) => unknown | Promise<unknown>;

  constructor(
    result: unknown = null,
    options: {
      description?: string;
      schema?: Record<string, unknown>;
      timeout_ms?: number;
      error_code?: string;
      error_message?: string;
      retryable?: boolean;
      handler?: (arguments_: Record<string, unknown>) => unknown | Promise<unknown>;
    } = {},
  ) {
    this.result = result;
    this.description = options.description ?? "";
    this.schema = options.schema ?? { type: "object" };
    this.timeout_ms = options.timeout_ms ?? 1000;
    this.error_code = options.error_code ?? "";
    this.error_message = options.error_message ?? "";
    this.retryable = options.retryable ?? false;
    this.handler = options.handler;
  }

  async call(arguments_: Record<string, unknown>): Promise<ToolResult> {
    if (this.error_code) {
      return new ToolResult({
        ok: false,
        error_code: this.error_code,
        error_message: this.error_message || this.error_code,
        retryable: this.retryable,
      });
    }
    let value: unknown = this.result;
    if (this.handler) value = await this.handler(arguments_);
    if (value instanceof ToolResult) return value;
    return new ToolResult({ ok: true, result_json: strictSerialize(value) });
  }
}

export type ScriptedItem =
  | string
  | LLMResponse
  | ((messages: unknown, tools: unknown) => unknown | Promise<unknown>)
  | Error
  | { throw: unknown }
  | Record<string, unknown>;

export class ScriptedModel {
  readonly responses: ScriptedItem[];
  readonly calls: Array<{ messages: unknown[]; tools: unknown[] }> = [];

  constructor(responses: Iterable<ScriptedItem> | string = []) {
    if (typeof responses === "string") this.responses = [responses];
    else this.responses = Array.from(responses);
  }

  private async next(
    messages: unknown,
    tools: unknown,
    onDelta?: (text: string) => void | Promise<void>,
  ): Promise<LLMResponse> {
    const messageList = messages === null || messages === undefined ? [] : Array.from(messages as Iterable<unknown>);
    const toolList = tools === null || tools === undefined ? [] : Array.from(tools as Iterable<unknown>);
    this.calls.push({ messages: messageList, tools: toolList });
    if (this.responses.length === 0) {
      throw new Error("ScriptedModel has no scripted response left");
    }
    let item: unknown = this.responses.shift()!;
    if (item instanceof Error) throw item;
    if (isPlainObject(item) && "throw" in item) throw item.throw;
    if (typeof item === "function") {
      item = await (item as (messages: unknown, tools: unknown) => unknown)(messages, tools);
    }
    let response: LLMResponse;
    if (typeof item === "string") response = new LLMResponse({ content: item, model: "scripted" });
    else if (item instanceof LLMResponse) response = item;
    else if (isPlainObject(item) && ("content" in item || "tool_calls" in item)) {
      response = new LLMResponse({
        content: String((item as Record<string, unknown>).content ?? ""),
        tool_calls: Array.isArray((item as Record<string, unknown>).tool_calls)
          ? ((item as Record<string, unknown>).tool_calls as LLMResponse["tool_calls"])
          : [],
        usage: ((item as Record<string, unknown>).usage as Record<string, number>) ?? {},
        model: String((item as Record<string, unknown>).model ?? "scripted"),
      });
    } else {
      throw new TypeError(`unsupported scripted model response: ${String(item)}`);
    }
    if (onDelta && response.content) await onDelta(response.content);
    return response;
  }

  async complete(
    messages: unknown,
    tools: unknown,
    _model?: unknown,
    options?: { on_delta?: (text: string) => void | Promise<void> },
  ): Promise<LLMResponse> {
    let onDelta = options?.on_delta;
    if (onDelta === undefined && _model && typeof _model === "object" && "on_delta" in (_model as object)) {
      onDelta = (_model as { on_delta?: typeof onDelta }).on_delta;
    }
    return this.next(messages, tools, onDelta);
  }

  async chat(
    messages?: unknown,
    toolsOrOptions?: unknown,
    maybeOnDelta?: (text: string) => void | Promise<void>,
  ): Promise<LLMResponse> {
    let tools: unknown = [];
    let onDelta = maybeOnDelta;
    if (Array.isArray(toolsOrOptions)) tools = toolsOrOptions;
    else if (isPlainObject(toolsOrOptions)) {
      if ("tools" in toolsOrOptions) tools = toolsOrOptions.tools ?? [];
      if (typeof toolsOrOptions.on_delta === "function") {
        onDelta = toolsOrOptions.on_delta as typeof onDelta;
      }
    }
    return this.next(messages, tools, onDelta);
  }
}

export class HarnessResult {
  status: string;
  events: Array<Record<string, unknown>> = [];
  messages_completed: Array<Record<string, unknown>> = [];
  custom_events: Array<Record<string, unknown>> = [];
  tool_calls: string[] = [];
  tool_results: Array<Record<string, unknown>> = [];
  model_calls: Array<{ messages: unknown[]; tools: unknown[] }> = [];
  session_state: Record<string, unknown> | null = null;
  error: string | null = null;

  constructor(status = "failed") {
    this.status = status;
  }

  get replies(): string[] {
    return this.messages_completed.map((item) => String(item.content ?? ""));
  }
}

class HarnessChannel implements RunChannel {
  readonly tools: Map<string, FakeTool>;
  readonly result: HarnessResult;
  readonly envelopes: Envelope[] = [];

  constructor(tools: Map<string, FakeTool>, result: HarnessResult) {
    this.tools = tools;
    this.result = result;
  }

  async send(envelope: Envelope): Promise<void> {
    this.envelopes.push(envelope);
  }

  async request(envelope: Envelope): Promise<Envelope> {
    const payload = envelope.tool_call_request!;
    const tool = this.tools.get(payload.tool_name);
    this.result.tool_calls.push(payload.tool_name);
    let args: unknown = {};
    try {
      args = JSON.parse(payload.arguments_json || "{}");
    } catch {
      args = {};
    }
    let toolResult: ToolResult;
    if (!tool) {
      toolResult = new ToolResult({
        ok: false,
        error_code: "TOOL_NOT_FOUND",
        error_message: `unknown tool '${payload.tool_name}'`,
      });
    } else {
      toolResult = await tool.call(isPlainObject(args) ? args : {});
    }
    this.result.tool_results.push({
      tool_name: payload.tool_name,
      ok: toolResult.ok,
      result_json: toolResult.result_json,
      error_code: toolResult.error_code,
      error_message: toolResult.error_message,
    });
    return responseEnvelope(
      envelope,
      {
        invocation_id: payload.invocation_id,
        ok: toolResult.ok,
        result_json: toolResult.result_json,
        error: toolResult.ok
          ? undefined
          : {
              code: toolResult.error_code,
              message: toolResult.error_message,
              retryable: toolResult.retryable,
            },
      },
      "tool_call_result",
    );
  }
}

function normalizeTools(
  tools: Record<string, FakeTool> | Map<string, FakeTool> | undefined,
): Map<string, FakeTool> {
  if (!tools) return new Map();
  if (tools instanceof Map) return new Map(tools);
  return new Map(Object.entries(tools));
}

function normalizeInputMessage(item: Record<string, unknown>): Message {
  const allowedRoles = new Set(["system", "user", "assistant", "tool"]);
  let role: Message["role"] = "user";
  if (Object.hasOwn(item, "role") && item.role !== undefined) {
    if (typeof item.role !== "string" || !allowedRoles.has(item.role)) {
      throw new RuntimeUsageError("message role must be system, user, assistant, or tool");
    }
    role = item.role as Message["role"];
  }
  if (item.content !== undefined && item.content !== null && typeof item.content !== "string") {
    throw new RuntimeUsageError("message content must be a string");
  }
  const message: Message = {
    role,
    content: typeof item.content === "string" ? item.content : "",
  };
  if (item.name !== undefined && item.name !== null) {
    if (typeof item.name !== "string") throw new RuntimeUsageError("message name must be a string");
    if (item.name) message.name = item.name;
  }
  if (item.tool_call_id !== undefined && item.tool_call_id !== null) {
    if (typeof item.tool_call_id !== "string") {
      throw new RuntimeUsageError("message tool_call_id must be a string");
    }
    if (item.tool_call_id) message.tool_call_id = item.tool_call_id;
  }
  if (Object.hasOwn(item, "tool_calls")) {
    if (!Array.isArray(item.tool_calls)) {
      throw new RuntimeUsageError("message tool_calls must be a list");
    }
    message.tool_calls = item.tool_calls.map((call) => {
      if (!isPlainObject(call)) throw new RuntimeUsageError("each tool call must be a mapping");
      if (typeof call.call_id !== "string" || typeof call.name !== "string" || !call.name) {
        throw new RuntimeUsageError("tool call requires string call_id and non-empty name");
      }
      const normalized: NonNullable<Message["tool_calls"]>[number] = {
        call_id: call.call_id,
        name: call.name,
      };
      if (call.arguments_json !== undefined) {
        if (typeof call.arguments_json !== "string") {
          throw new RuntimeUsageError("tool call arguments_json must be a string");
        }
        normalized.arguments_json = call.arguments_json;
      }
      if (call.invocation_id !== undefined) {
        if (typeof call.invocation_id !== "string") {
          throw new RuntimeUsageError("tool call invocation_id must be a string");
        }
        if (call.invocation_id) normalized.invocation_id = call.invocation_id;
      }
      return normalized;
    });
  }
  return message;
}

function normalizeInput(value: unknown): Message[] {
  if (value === null || value === undefined) return [];
  if (typeof value === "string") return [{ role: "user", content: value }];
  if (isPlainObject(value) && "role" in value) {
    return [normalizeInputMessage(value)];
  }
  const items = Array.isArray(value) ? value : Array.from(value as Iterable<unknown>);
  return items.map((item) => {
    if (typeof item === "string") return { role: "user", content: item };
    if (isPlainObject(item)) return normalizeInputMessage(item);
    return { role: "user", content: String(item) };
  });
}

export interface HarnessOptions {
  tools?: Record<string, FakeTool> | Map<string, FakeTool>;
  model?: ScriptedModel | unknown;
  session?: SessionStore | null;
  runtime_name?: string;
  app_id?: string;
}

export class RuntimeHarness {
  private readonly runFunction: (ctx: RunContext) => unknown | Promise<unknown>;
  readonly tools: Map<string, FakeTool>;
  readonly model: unknown;
  readonly session: SessionStore | null;
  readonly runtime_name: string;
  readonly app_id: string;
  private calls = 0;

  constructor(run: (ctx: RunContext) => unknown | Promise<unknown>, options: HarnessOptions = {}) {
    this.runFunction = run;
    this.tools = normalizeTools(options.tools);
    this.model = options.model ?? null;
    this.session = Object.hasOwn(options, "session")
      ? (options.session ?? null)
      : new MemorySessionStore();
    this.runtime_name = options.runtime_name ?? "harness";
    this.app_id = options.app_id ?? "app-harness";
  }

  async runOnce(
    input: unknown = undefined,
    sessionIdOrOptions: string | { session_id?: string; params?: Record<string, unknown>; tools?: Record<string, FakeTool> | Map<string, FakeTool> } = "",
    paramsArg?: Record<string, unknown>,
    toolsArg?: Record<string, FakeTool> | Map<string, FakeTool>,
  ): Promise<HarnessResult> {
    let sessionId = "";
    let params: Record<string, unknown> = {};
    let extraTools: Record<string, FakeTool> | Map<string, FakeTool> | undefined;
    if (typeof sessionIdOrOptions === "string") {
      sessionId = sessionIdOrOptions;
      params = paramsArg ?? {};
      extraTools = toolsArg;
    } else if (sessionIdOrOptions && typeof sessionIdOrOptions === "object") {
      sessionId = sessionIdOrOptions.session_id ?? "";
      params = sessionIdOrOptions.params ?? {};
      extraTools = sessionIdOrOptions.tools;
    }
    this.calls += 1;
    const runId = `harness-run-${this.calls}`;
    const activeTools = new Map([...this.tools, ...normalizeTools(extraTools)]);
    const result = new HarnessResult("failed");
    const channel = new HarnessChannel(activeTools, result);
    const events = new EventWriter(channel, runId, 1, "1");
    const specs = [...activeTools.entries()].map(
      ([name, tool]) =>
        new ToolSpec({
          name,
          description: tool.description || `${name} tool`,
          input_schema: tool.schema,
          scope: "local",
          timeout_ms: tool.timeout_ms,
        }),
    );
    const modelConfig =
      this.model !== null && this.model !== undefined
        ? new ModelConfig({ provider: "scripted", model: "scripted" })
        : null;
    const ctx = new RunContext({
      runtime_name: this.runtime_name,
      run_id: runId,
      app_id: this.app_id,
      input: normalizeInput(input),
      params: { ...params },
      model: modelConfig,
      tools: specs,
      mcp_bindings: [],
      timeouts: new Timeouts({ run_ms: 30000, tool_ms: 5000 }),
      session_id: sessionId || null,
      resume_from: null,
      trace_id: "trace-harness",
      channel,
      events,
      attempt: 1,
      lease_epoch: "1",
      session_store: this.session,
      capabilities: undefined,
    });
    if (this.model !== null && this.model !== undefined) {
      const model = this.model as {
        chat?: (...args: unknown[]) => unknown;
        complete?: (...args: unknown[]) => unknown;
      };
      const fakeChat = async (
        messages?: unknown,
        options: { tools?: unknown; on_delta?: (text: string) => void | Promise<void> } = {},
      ) => {
        const requestedMessages = messages === undefined ? ctx.input : messages;
        const requestedTools = options.tools === undefined ? await ctx.toolbox() : options.tools;
        const messageId = newUlid();
        const wrappedDelta = async (text: string): Promise<void> => {
          await events.emit(
            "MESSAGE_DELTA",
            { message_id: messageId, delta: text },
            { ephemeral: true },
          );
          if (options.on_delta) await options.on_delta(text);
        };
        if (typeof model.chat === "function") {
          return await model.chat(requestedMessages, requestedTools, wrappedDelta);
        }
        if (typeof model.complete === "function") {
          return await model.complete(requestedMessages, requestedTools, modelConfig, {
            on_delta: wrappedDelta,
          });
        }
        return await (this.model as (messages: unknown, tools: unknown) => unknown)(
          requestedMessages,
          requestedTools,
        );
      };
      (ctx as unknown as { chat: typeof fakeChat }).chat = fakeChat;
    }
    const modelCallsBefore =
      this.model !== null &&
      this.model !== undefined &&
      Array.isArray((this.model as { calls?: unknown[] }).calls)
        ? ((this.model as { calls: unknown[] }).calls).length
        : 0;
    try {
      const status = await this.runFunction(ctx);
      result.status = String(status);
    } catch (error) {
      result.status = "failed";
      result.error = error instanceof Error ? error.message : String(error);
    }
    try {
      await events.flushDeltas();
    } catch {
      // best effort
    }
    try {
      await ctx.closeToolbox();
    } catch {
      // best effort
    }
    for (const envelope of channel.envelopes) {
      const event = envelope.event;
      if (!event) continue;
      const item: Record<string, unknown> = {
        seq: Number(event.seq),
        event_type: EventTypeName(event.type),
        ephemeral: event.ephemeral,
        name: event.name,
        data: isPlainObject(event.data) ? event.data : {},
      };
      result.events.push(item);
      if (item.event_type === "MESSAGE_COMPLETED") {
        result.messages_completed.push(item.data as Record<string, unknown>);
      } else if (item.event_type === "CUSTOM") {
        result.custom_events.push({ name: event.name, data: item.data });
      } else if (item.event_type === "ERROR" && result.error === null) {
        const data = item.data as Record<string, unknown>;
        result.error = String(data.message ?? "");
      }
    }
    if (Array.isArray((this.model as { calls?: unknown[] } | null)?.calls)) {
      result.model_calls = [
        ...((this.model as { calls: Array<{ messages: unknown[]; tools: unknown[] }> }).calls.slice(
          modelCallsBefore,
        )),
      ];
    }
    if (this.session !== null && sessionId) {
      try {
        result.session_state = await ctx.session.load({});
      } catch (error) {
        if (result.error === null) {
          result.error = error instanceof Error ? error.message : String(error);
        }
      }
    }
    return result;
  }

  async run(
    input: unknown = undefined,
    sessionIdOrOptions: string | { session_id?: string; params?: Record<string, unknown>; tools?: Record<string, FakeTool> | Map<string, FakeTool> } = "",
    paramsArg?: Record<string, unknown>,
    toolsArg?: Record<string, FakeTool> | Map<string, FakeTool>,
  ): Promise<HarnessResult> {
    return this.runOnce(input, sessionIdOrOptions, paramsArg, toolsArg);
  }
}

function EventTypeName(value: number): string {
  const names: Record<number, string> = {
    1: "RUN_STATUS",
    2: "MESSAGE_DELTA",
    3: "MESSAGE_COMPLETED",
    4: "TOOL_CALL_BEGIN",
    5: "TOOL_CALL_END",
    6: "USAGE",
    7: "ERROR",
    8: "CHECKPOINT_SAVED",
    9: "CUSTOM",
  };
  return names[value] ?? String(value);
}

export { RuntimeHarness as Harness };
