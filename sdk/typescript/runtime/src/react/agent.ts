/** Optional ReAct agent for Levier TypeScript runtimes. */
import type { RunContext } from "../context.js";
import { RuntimeCapabilities } from "../driver.js";
import { SessionStoreError } from "../errors.js";
import { registerAskHuman, SuspendRun } from "../human.js";
import { newUlid } from "../ids.js";
import { LLMError, type LLMProvider, type LLMResponse } from "../llm/base.js";
import type { SessionStore } from "../session.js";
import {
  asToolProvider,
  type ToolExecutor,
  type ToolProvider,
} from "../tools/base.js";
import {
  ModelConfig,
  ToolResult,
  ToolSpec,
  type Message,
  type ToolCall,
} from "../types.js";
import {
  CheckpointError,
  CheckpointState,
  capture,
  type PendingCallState,
  type PendingToolCall,
} from "./checkpoint.js";

export const APPROVAL_REQUIRED_CODE = "TOOL_APPROVAL_REQUIRED";
export const DEFAULT_MAX_STEPS = 32;
export const DEFAULT_STEP_TIMEOUT_MS = 120_000;
export const DEFAULT_TOOL_TIMEOUT_MS = 60_000;

export interface ReactAgentOptions {
  default_step_timeout_ms?: number;
  default_tool_timeout_ms?: number;
  session_store?: SessionStore | null;
  human_tools?: boolean;
  sandbox?: boolean;
}

function isAgentOptions(value: unknown): value is ReactAgentOptions {
  if (value === null || typeof value !== "object" || typeof value === "function") return false;
  const record = value as Record<string, unknown>;
  if (
    typeof record.open === "function" ||
    typeof record.call === "function" ||
    typeof record.close === "function"
  ) {
    return false;
  }
  return [
    "default_step_timeout_ms",
    "default_tool_timeout_ms",
    "session_store",
    "human_tools",
    "sandbox",
  ].some((key) => Object.hasOwn(record, key));
}

function intParam(
  params: Record<string, unknown>,
  name: string,
  defaultValue: number,
): number {
  const value = params[name];
  if (typeof value === "boolean") return defaultValue;
  if (typeof value === "number" && Number.isFinite(value)) return Math.trunc(value);
  if (typeof value === "string") {
    const parsed = Number.parseInt(value, 10);
    if (Number.isFinite(parsed)) return parsed;
  }
  return defaultValue;
}

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function messageCopy(value: unknown): Message {
  if (!isPlainObject(value)) throw new Error("message must be an object");
  const message: Message = {
    role: String(value.role ?? "") as Message["role"],
    content: typeof value.content === "string" ? value.content : "",
  };
  if (typeof value.name === "string" && value.name) message.name = value.name;
  if (typeof value.tool_call_id === "string" && value.tool_call_id) {
    message.tool_call_id = value.tool_call_id;
  }
  if (Array.isArray(value.tool_calls)) {
    message.tool_calls = value.tool_calls.map((rawCall): ToolCall => {
      const call = (isPlainObject(rawCall) ? rawCall : {}) as Record<string, unknown>;
      const out: ToolCall = {
        call_id: String(call.call_id ?? ""),
        name: String(call.name ?? ""),
        arguments_json:
          typeof call.arguments_json === "string" ? call.arguments_json : "{}",
      };
      if (typeof call.invocation_id === "string" && call.invocation_id) {
        out.invocation_id = call.invocation_id;
      }
      return out;
    });
  }
  return message;
}

function toolSpecCopy(value: unknown): ToolSpec {
  if (value instanceof ToolSpec) return value;
  const item = (isPlainObject(value) ? value : {}) as Record<string, unknown>;
  let schema: Record<string, unknown> = {};
  if (isPlainObject(item.input_schema)) schema = { ...item.input_schema };
  else if (typeof item.input_schema_json === "string") {
    try {
      const parsed: unknown = JSON.parse(item.input_schema_json);
      if (isPlainObject(parsed)) schema = parsed;
    } catch {
      schema = {};
    }
  }
  const timeout = Number(item.timeout_ms ?? 0);
  return new ToolSpec({
    name: String(item.name ?? ""),
    description: String(item.description ?? ""),
    input_schema: schema,
    scope: typeof item.scope === "string" ? item.scope : "global",
    timeout_ms: Number.isFinite(timeout) && timeout > 0 ? Math.floor(timeout) : 0,
    approval: item.approval === "human" ? "human" : "auto",
  });
}

function normalizeCall(value: unknown): ToolCall {
  const call = (isPlainObject(value) ? value : {}) as Record<string, unknown>;
  const argumentsJson =
    typeof call.arguments_json === "string" && call.arguments_json
      ? call.arguments_json
      : "{}";
  const invocationId =
    typeof call.invocation_id === "string" && call.invocation_id
      ? call.invocation_id
      : newUlid();
  return {
    call_id: String(call.call_id ?? ""),
    name: String(call.name ?? ""),
    arguments_json: argumentsJson,
    invocation_id: invocationId,
  };
}

function normalizeUsage(raw: Record<string, number> | undefined): Record<string, number> {
  const source = raw ?? {};
  const int = (value: unknown): number => {
    const number = Number(value ?? 0);
    return Number.isFinite(number) && number >= 0 ? Math.floor(number) : 0;
  };
  const input = int(source.input_tokens ?? source.prompt_tokens);
  const output = int(source.output_tokens ?? source.completion_tokens);
  const total = int(source.total_tokens ?? input + output);
  return {
    input_tokens: input,
    output_tokens: output,
    total_tokens: total,
    cache_read_tokens: int(source.cache_read_tokens ?? source.prompt_cache_hit_tokens),
    cache_write_tokens: int(source.cache_write_tokens),
  };
}

function toolMessage(call: ToolCall, result: ToolResult): Message {
  return {
    role: "tool",
    name: call.name,
    tool_call_id: call.call_id,
    content: result.ok
      ? result.result_json
      : JSON.stringify({
          code: result.error_code,
          message: result.error_message,
        }),
  };
}

function hasUsage(usage: Record<string, number>): boolean {
  return Boolean(
    usage.input_tokens ||
      usage.output_tokens ||
      usage.total_tokens ||
      usage.cache_read_tokens ||
      usage.cache_write_tokens,
  );
}

type RaceOutcome<T> =
  | { kind: "value"; value: T }
  | { kind: "timeout" }
  | { kind: "cancelled" };

async function raceOperation<T>(
  operation: Promise<T>,
  timeoutMs: number,
  ctx: RunContext,
): Promise<RaceOutcome<T>> {
  if (ctx.cancelled) {
    void operation.catch(() => {});
    return { kind: "cancelled" };
  }
  let timer: ReturnType<typeof setTimeout> | undefined;
  const racers: Array<Promise<RaceOutcome<T>>> = [
    operation.then((value) => ({ kind: "value" as const, value })),
    ctx.cancelPromise.then(() => ({ kind: "cancelled" as const })),
  ];
  if (timeoutMs > 0) {
    racers.push(
      new Promise<RaceOutcome<T>>((resolve) => {
        timer = setTimeout(() => resolve({ kind: "timeout" }), timeoutMs);
      }),
    );
  }
  try {
    return await Promise.race(racers);
  } finally {
    if (timer !== undefined) clearTimeout(timer);
  }
}

class ContextToolProvider implements ToolProvider {
  async open(ctx: RunContext): Promise<readonly ToolSpec[]> {
    const toolbox = await ctx.toolbox();
    return toolbox.specs().filter((spec) => spec.scope === "mcp");
  }

  async call(ctx: RunContext, call: ToolCall, timeoutMs: number): Promise<ToolResult> {
    await ctx.toolbox();
    const result = await ctx.callTool(call.name, call.arguments_json ?? "{}", {
      timeout_ms: timeoutMs,
      invocation_id: call.invocation_id ?? "",
      emit_events: false,
    });
    if (result.error_code === APPROVAL_REQUIRED_CODE) {
      const end: Record<string, unknown> = {
        invocation_id: call.invocation_id ?? "",
        tool_name: call.name,
        ok: false,
        duration_ms: 0,
        error_code: result.error_code,
        error_message: result.error_message,
        retryable: result.retryable,
      };
      const scope = ctx.toolScope(call.name);
      if (scope) end.tool_scope = scope;
      await ctx.emitToolEnd(end);
      throw new SuspendRun({ kind: "permission" });
    }
    return result;
  }

  async close(ctx: RunContext): Promise<void> {
    try {
      await ctx.closeToolbox();
    } catch {
      // best effort
    }
  }
}

export class ReactAgent {
  readonly provider: LLMProvider;
  readonly tools: ToolProvider;
  readonly default_step_timeout_ms: number;
  readonly default_tool_timeout_ms: number;
  readonly session_store: SessionStore | null;
  readonly human_tools: boolean;
  readonly sandbox: boolean;

  constructor(
    provider: LLMProvider,
    toolsOrOptions: ToolProvider | ToolExecutor | ReactAgentOptions | object | null | undefined = undefined,
    options: ReactAgentOptions = {},
  ) {
    let tools: unknown = toolsOrOptions;
    let resolvedOptions = options;
    if (isAgentOptions(toolsOrOptions)) {
      resolvedOptions = { ...(toolsOrOptions as ReactAgentOptions), ...options };
      tools = undefined;
    }
    this.provider = provider;
    this.tools =
      tools === null || tools === undefined
        ? new ContextToolProvider()
        : asToolProvider(tools);
    this.default_step_timeout_ms =
      resolvedOptions.default_step_timeout_ms ?? DEFAULT_STEP_TIMEOUT_MS;
    this.default_tool_timeout_ms =
      resolvedOptions.default_tool_timeout_ms ?? DEFAULT_TOOL_TIMEOUT_MS;
    this.session_store = resolvedOptions.session_store ?? null;
    this.human_tools = resolvedOptions.human_tools ?? true;
    this.sandbox = resolvedOptions.sandbox ?? false;
  }

  capabilities(): RuntimeCapabilities {
    return new RuntimeCapabilities({
      checkpoint: true,
      waiting: true,
      session: this.session_store !== null,
      runtime_tools: this.human_tools,
      sandbox: this.sandbox,
    });
  }

  async __call__(ctx: RunContext): Promise<string> {
    return this.run(ctx);
  }

  async run(ctx: RunContext): Promise<string> {
    if (this.human_tools) registerAskHuman(ctx);
    const sessionRun = this.sessionEnabled(ctx);
    const maxSteps = Math.max(1, intParam(ctx.params, "max_steps", DEFAULT_MAX_STEPS));
    const stepTimeoutMs = intParam(
      ctx.params,
      "step_timeout_ms",
      this.default_step_timeout_ms,
    );
    const toolTimeoutMs = ctx.timeouts.tool_ms || this.default_tool_timeout_ms;

    let messages = ctx.input.map(messageCopy);
    let startStep = 1;
    let resume: CheckpointState | null = null;
    let permissionPending: PendingCallState | null = null;
    let answerRemaining: PendingToolCall[] = [];

    if (sessionRun && (!ctx.resume_from || ctx.resume_from.length === 0)) {
      const loaded = await this.loadSession(ctx);
      if (!loaded.ok) return "failed";
      if (loaded.messages.length > 0) {
        messages = [...loaded.messages, ...messages];
      }
    }

    if (ctx.resume_from && ctx.resume_from.length > 0) {
      try {
        resume = CheckpointState.decode(ctx.resume_from);
      } catch (error) {
        await this.emitError(
          ctx,
          "INVALID_CHECKPOINT",
          error instanceof Error ? error.message : String(error),
        );
        return "failed";
      }
      if (resume.runtime_name !== ctx.runtime_name) {
        await this.emitError(
          ctx,
          "CHECKPOINT_RUNTIME_MISMATCH",
          `checkpoint runtime '${resume.runtime_name}' does not match '${ctx.runtime_name}'`,
        );
        return "failed";
      }
      if ((resume.session_id ?? "") !== (ctx.session_id ?? "")) {
        await this.emitError(
          ctx,
          "CHECKPOINT_SESSION_MISMATCH",
          `checkpoint session '${resume.session_id}' does not match '${ctx.session_id ?? ""}'`,
        );
        return "failed";
      }
      if (sessionRun) {
        const loaded = await this.loadSession(ctx);
        if (!loaded.ok) return "failed";
        if (loaded.messages.length === 0) {
          await this.emitError(
            ctx,
            "SESSION_STATE_MISSING",
            "this run has a checkpoint but the session store is empty",
          );
          return "failed";
        }
        messages = [...loaded.messages];
        startStep = Math.max(1, resume.step + 1);
      } else if (resume.messages.length > 0) {
        if (resume.run_id === ctx.run_id) {
          messages = [...resume.messages];
          startStep = Math.max(1, resume.step + 1);
        } else {
          messages = [...resume.messages, ...messages];
        }
      }

      if (resume.pending_call) {
        const pending = resume.pending_call;
        if (pending.kind === "permission") {
          permissionPending = pending;
          startStep = Math.max(1, resume.step + 1);
        } else {
          if (!ctx.resume_value_set) {
            await this.emitError(
              ctx,
              "RESUME_VALUE_REQUIRED",
              "run is paused waiting for an answer; resume it with one",
            );
            return "failed";
          }
          const answer = JSON.stringify({ answer: ctx.resume_value });
          messages.push({
            role: "tool",
            name: pending.name,
            tool_call_id: pending.call_id,
            content: answer,
          });
          startStep = Math.max(1, resume.step + 1);
          if (pending.invocation_id) {
            const finish: Record<string, unknown> = {
              invocation_id: pending.invocation_id,
              tool_name: pending.name,
              ok: true,
              result_json: answer,
              duration_ms: 0,
              resumed: true,
            };
            const scope = ctx.toolScope(pending.name);
            if (scope) finish.tool_scope = scope;
            await ctx.emitToolEnd(finish);
          }
          answerRemaining = [...(pending.remaining_calls ?? [])];
        }
      }
    }

    if (ctx.model === null || ctx.model === undefined) {
      await this.emitError(ctx, "MODEL_REQUIRED", "run input has no model");
      return "failed";
    }
    const model = new ModelConfig({
      provider: ctx.model.provider,
      model: ctx.model.model,
      api_key: ctx.model.api_key,
      base_url: ctx.model.base_url,
      params: { ...ctx.model.params },
    });

    let tools: ToolSpec[];
    try {
      tools = ctx.tools.map(toolSpecCopy);
    } catch (error) {
      await this.emitError(
        ctx,
        "INVALID_RUN_INPUT",
        error instanceof Error ? error.message : String(error),
      );
      return "failed";
    }

    let status = "failed";
    let pendingCall: PendingCallState | null = null;
    let lastStep = startStep - 1;
    let opened = false;
    let sessionStoreFailed = false;

    try {
      opened = true;
      const extra = await this.tools.open(ctx);
      tools.push(...Array.from(extra, toolSpecCopy));

      let halted = false;
      const executeAndAppend = async (
        call: ToolCall,
        step: number,
        remainingAfter: PendingToolCall[],
      ): Promise<void> => {
        const execution = await this.executeToolCall(
          ctx,
          call,
          step,
          toolTimeoutMs,
        );
        if (execution.kind === "cancelled") {
          status = "cancelled";
          halted = true;
          return;
        }
        if (execution.kind === "suspended") {
          pendingCall = {
            ...execution.pending,
            ...(remainingAfter.length > 0
              ? {
                  remaining_calls: remainingAfter.map((entry) => ({ ...entry })),
                }
              : {}),
          };
          status = "waiting";
          halted = true;
          return;
        }
        messages.push(toolMessage(call, execution.result));
      };
      const runRemaining = async (
        remaining: PendingToolCall[],
        step: number,
      ): Promise<void> => {
        for (let index = 0; index < remaining.length; index += 1) {
          const entry = remaining[index]!;
          const call: ToolCall = {
            call_id: entry.call_id,
            name: entry.name,
            arguments_json: entry.arguments_json || "{}",
            invocation_id: entry.invocation_id || newUlid(),
          };
          await executeAndAppend(call, step, remaining.slice(index + 1));
          if (halted) break;
        }
      };

      if (permissionPending) {
        const pending = permissionPending;
        const pendingStep = Math.max(1, pending.step);
        lastStep = Math.max(lastStep, pendingStep);
        const call: ToolCall = {
          call_id: pending.call_id,
          name: pending.name,
          arguments_json: pending.arguments_json || "{}",
          invocation_id: pending.invocation_id || newUlid(),
        };
        const remaining = (pending.remaining_calls ?? []).map((entry) => ({
          ...entry,
        }));
        await executeAndAppend(call, pendingStep, remaining);
        if (!halted) await runRemaining(remaining, pendingStep);
      } else if (answerRemaining.length > 0 && resume) {
        const pendingStep = Math.max(1, resume.step);
        lastStep = Math.max(lastStep, pendingStep);
        await runRemaining(answerRemaining, pendingStep);
      }

      let exhausted = !halted;
      if (!halted) {
        for (let step = startStep; step <= maxSteps; step += 1) {
        lastStep = step;
        if (ctx.cancelled) {
          status = "cancelled";
          exhausted = false;
          break;
        }
        const messageId = newUlid();
        let streamed = false;
        const onDelta = async (text: string): Promise<void> => {
          streamed = true;
          await ctx.emit(
            "MESSAGE_DELTA",
            { message_id: messageId, delta: text, step },
            { ephemeral: true },
          );
        };
        let response: LLMResponse;
        try {
          const outcome = await raceOperation(
            Promise.resolve().then(() =>
              this.provider.complete(messages, tools, model, { on_delta: onDelta }),
            ),
            stepTimeoutMs,
            ctx,
          );
          if (outcome.kind === "cancelled") {
            status = "cancelled";
            exhausted = false;
            break;
          }
          if (outcome.kind === "timeout") {
            status = "failed";
            exhausted = false;
            await this.emitError(ctx, "STEP_TIMEOUT", `step ${step} timed out`);
            break;
          }
          response = outcome.value;
        } catch (error) {
          if (ctx.cancelled) {
            status = "cancelled";
            exhausted = false;
            break;
          }
          status = "failed";
          exhausted = false;
          if (error instanceof LLMError) {
            await this.emitError(ctx, error.code, error.message, error.retryable);
          } else {
            await this.emitError(
              ctx,
              "LLM_ERROR",
              error instanceof Error ? error.message : String(error),
            );
          }
          break;
        }

        const usage = normalizeUsage(response.usage);
        if (hasUsage(usage)) await ctx.emit("USAGE", usage);

        const content = typeof response.content === "string" ? response.content : "";
        const rawCalls = Array.isArray(response.tool_calls) ? response.tool_calls : [];
        const calls = rawCalls.map(normalizeCall);
        if (content || calls.length > 0 || streamed) {
          const data: Record<string, unknown> = {
            message_id: messageId,
            role: "assistant",
            content,
            step,
          };
          if (response.model) data.model = response.model;
          if (calls.length > 0) {
            data.tool_calls = calls.map((call) => ({
              call_id: call.call_id,
              tool_name: call.name,
              arguments_json: call.arguments_json ?? "",
            }));
          }
          await ctx.emit("MESSAGE_COMPLETED", data);
        }

        messages.push({
          role: "assistant",
          content,
          tool_calls: calls.map((call) => ({ ...call })),
        });

        if (calls.length === 0) {
          status = "completed";
          exhausted = false;
          break;
        }

        let suspended = false;
        for (let index = 0; index < calls.length; index += 1) {
          const call = calls[index]!;
          if (ctx.cancelled) {
            status = "cancelled";
            exhausted = false;
            suspended = true;
            break;
          }
          const remainingAfter: PendingToolCall[] = calls
            .slice(index + 1)
            .map((entry) => ({
              call_id: entry.call_id,
              name: entry.name,
              arguments_json: entry.arguments_json ?? "",
              invocation_id: entry.invocation_id ?? "",
            }));
          await executeAndAppend(call, step, remainingAfter);
          if (halted) {
            exhausted = false;
            suspended = true;
            break;
          }
        }
        if (suspended) break;
        if (ctx.session_id) {
          try {
            await this.saveCheckpoint(ctx, messages, step, null);
          } catch (error) {
            if (error instanceof SessionStoreError) {
              sessionStoreFailed = true;
              status = "failed";
              exhausted = false;
              await this.emitError(ctx, "SESSION_STORE_ERROR", error.message);
              break;
            }
            throw error;
          }
        }
      }
      }
      if (exhausted) {
        status = "failed";
        await this.emitError(
          ctx,
          "MAX_STEPS_EXCEEDED",
          `loop exceeded ${maxSteps} steps`,
        );
      }
    } finally {
      const outlives = status === "waiting" || status === "cancelled";
      if (
        !sessionStoreFailed &&
        (lastStep > 0 || pendingCall !== null) &&
        (ctx.session_id || outlives)
      ) {
        try {
          await this.saveCheckpoint(ctx, messages, lastStep, pendingCall);
        } catch (error) {
          if (error instanceof SessionStoreError) {
            sessionStoreFailed = true;
            status = "failed";
            try {
              await this.emitError(ctx, "SESSION_STORE_ERROR", error.message);
            } catch {
              // Event emission itself failed; the failed status still wins.
            }
          } else {
            ctx.logger.warn?.("checkpoint save failed", {
              run_id: ctx.run_id,
              error: error instanceof Error ? error.message : String(error),
            });
          }
        }
      }
      if (opened) {
        try {
          await this.tools.close(ctx);
        } catch {
          // Tool cleanup is best effort.
        }
      }
    }
    return status;
  }

  private async executeToolCall(
    ctx: RunContext,
    call: ToolCall,
    step: number,
    timeoutMs: number,
  ): Promise<
    | { kind: "result"; result: ToolResult }
    | { kind: "suspended"; pending: PendingCallState }
    | { kind: "cancelled" }
  > {
    const scope = ctx.toolScope(call.name);
    const invocationId = call.invocation_id ?? newUlid();
    const begin: Record<string, unknown> = {
      invocation_id: invocationId,
      tool_name: call.name,
      arguments_json: call.arguments_json ?? "",
    };
    if (scope) begin.tool_scope = scope;
    await ctx.emitToolBegin(begin);
    const started = Date.now();
    let result: ToolResult;
    let timedOut = false;
    try {
      const outcome = await raceOperation(
        Promise.resolve().then(() => this.tools.call(ctx, call, timeoutMs)),
        timeoutMs,
        ctx,
      );
      if (outcome.kind === "cancelled") return { kind: "cancelled" };
      if (outcome.kind === "timeout") {
        timedOut = true;
        result = new ToolResult({
          ok: false,
          error_code: "TOOL_TIMEOUT",
          error_message: `tool '${call.name}' timed out`,
          retryable: true,
        });
      } else {
        result = outcome.value;
      }
    } catch (error) {
      if (error instanceof SuspendRun) {
        const pending: PendingCallState = {
          call_id: call.call_id,
          name: call.name,
          arguments_json: call.arguments_json ?? "",
          step,
          invocation_id: invocationId,
          kind: error.kind,
        };
        if (error.kind === "permission") {
          const end: Record<string, unknown> = {
            invocation_id: invocationId,
            tool_name: call.name,
            ok: false,
            duration_ms: Math.max(0, Date.now() - started),
            error_code: APPROVAL_REQUIRED_CODE,
            error_message: "approval required",
            retryable: false,
          };
          if (scope) end.tool_scope = scope;
          await ctx.emitToolEnd(end);
        }
        return { kind: "suspended", pending };
      }
      if (ctx.cancelled) return { kind: "cancelled" };
      result = new ToolResult({
        ok: false,
        error_code: "TOOL_EXEC_ERROR",
        error_message: error instanceof Error ? error.message : String(error),
      });
    }

    if (!timedOut && result.error_code === APPROVAL_REQUIRED_CODE) {
      const end: Record<string, unknown> = {
        invocation_id: invocationId,
        tool_name: call.name,
        ok: false,
        duration_ms: Math.max(0, Date.now() - started),
        error_code: result.error_code,
        error_message: result.error_message,
        retryable: result.retryable,
      };
      if (scope) end.tool_scope = scope;
      await ctx.emitToolEnd(end);
      return {
        kind: "suspended",
        pending: {
          call_id: call.call_id,
          name: call.name,
          arguments_json: call.arguments_json ?? "",
          step,
          invocation_id: invocationId,
          kind: "permission",
        },
      };
    }

    const end: Record<string, unknown> = {
      invocation_id: invocationId,
      tool_name: call.name,
      ok: result.ok,
      duration_ms: Math.max(0, Date.now() - started),
    };
    if (scope) end.tool_scope = scope;
    if (result.ok) end.result_json = result.result_json;
    else {
      end.error_code = result.error_code || "TOOL_EXEC_ERROR";
      end.error_message = result.error_message || "";
      end.retryable = result.retryable;
    }
    await ctx.emitToolEnd(end);
    return { kind: "result", result };
  }

  private sessionEnabled(ctx: RunContext): boolean {
    if (!ctx.session_id) return false;
    if (ctx.session.available) return true;
    if (this.session_store === null) return false;
    if (ctx.capabilities === null) return true;
    return ctx.capabilities.has("session");
  }

  private explicitStore(ctx: RunContext): SessionStore | null {
    if (this.session_store === null) return null;
    if (ctx.capabilities === null || ctx.capabilities.has("session")) {
      return this.session_store;
    }
    return null;
  }

  private async loadSession(
    ctx: RunContext,
  ): Promise<{ messages: Message[]; ok: boolean }> {
    let raw: Uint8Array | null;
    try {
      if (ctx.session.available) {
        raw = await ctx.session.loadRaw();
      } else {
        const fallback = this.explicitStore(ctx);
        if (fallback === null) return { messages: [], ok: true };
        raw = await fallback.load(ctx.session_id ?? "");
      }
    } catch (error) {
      await this.emitError(
        ctx,
        "SESSION_STORE_ERROR",
        error instanceof Error ? error.message : String(error),
      );
      return { messages: [], ok: false };
    }
    if (!raw || raw.length === 0) return { messages: [], ok: true };
    let state: CheckpointState;
    try {
      state = CheckpointState.decode(raw);
    } catch (error) {
      await this.emitError(
        ctx,
        "INVALID_SESSION_STATE",
        error instanceof Error ? error.message : String(error),
      );
      return { messages: [], ok: false };
    }
    if ((state.session_id ?? "") !== (ctx.session_id ?? "")) {
      await this.emitError(
        ctx,
        "SESSION_STATE_MISMATCH",
        "stored conversation belongs to another session",
      );
      return { messages: [], ok: false };
    }
    return { messages: [...state.messages], ok: true };
  }

  private async saveCheckpoint(
    ctx: RunContext,
    messages: Message[],
    step: number,
    pendingCall: PendingCallState | null,
  ): Promise<void> {
    const sessionRun = this.sessionEnabled(ctx);
    const checkpoint = capture({
      session_id: ctx.session_id ?? "",
      run_id: ctx.run_id,
      attempt: ctx.attempt,
      runtime_name: ctx.runtime_name,
      step,
      messages: sessionRun ? [] : [...messages],
      pending_call: pendingCall,
      last_event_attempt: ctx.attempt,
      last_event_seq: 0,
    });
    await ctx.checkpoint(checkpoint.encode());
    if (sessionRun) {
      const sessionState = capture({
        session_id: ctx.session_id ?? "",
        run_id: ctx.run_id,
        attempt: ctx.attempt,
        runtime_name: ctx.runtime_name,
        step,
        messages: [...messages],
        pending_call: pendingCall,
        last_event_attempt: ctx.attempt,
        last_event_seq: 0,
      });
      const bytes = sessionState.encode();
      try {
        if (ctx.session.available) {
          await ctx.session.saveRaw(bytes);
        } else {
          const fallback = this.explicitStore(ctx);
          if (fallback !== null) {
            await fallback.save(ctx.session_id ?? "", bytes);
          }
        }
      } catch (error) {
        if (error instanceof SessionStoreError) throw error;
        throw new SessionStoreError(
          error instanceof Error ? error.message : String(error),
        );
      }
    }
  }

  private async emitError(
    ctx: RunContext,
    code: string,
    message: string,
    retryable = false,
  ): Promise<void> {
    await ctx.emit("ERROR", { code, message, retryable });
  }
}
