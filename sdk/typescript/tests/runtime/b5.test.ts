import { describe, expect, it } from "vitest";

import {
  EventType,
  LLMError,
  MemorySessionStore,
  ModelConfig,
  RunManager,
  RuntimeCapabilities,
  Timeouts,
  ToolResult,
  ToolSpec,
  type Message,
  type ToolCall,
} from "levier-runtime";
import { LLMResponse, type LLMProvider, type LLMResponse as LLMResponseType } from "levier-runtime/llm";
import {
  ASK_HUMAN_DESCRIPTION,
  SuspendRun,
  askHuman,
  registerAskHuman,
} from "levier-runtime/human";
import {
  CheckpointError,
  CheckpointState,
  ReactAgent,
  capture,
} from "levier-runtime/react";
import {
  ExecutorToolProvider,
  UnavailableToolExecutor,
  UnavailableToolProvider,
  asToolProvider,
  type ToolProvider,
} from "levier-runtime/tools";
import { Envelope } from "../../runtime/src/gen/messages/middleware/runtime/v1/runtime.js";
import { FakeChannel, assignEnvelope, makeContext, waitFor } from "./helpers.js";

class ScriptedProvider implements LLMProvider {
  readonly responses: Array<
    | LLMResponseType
    | Error
    | ((
        messages: Message[],
        tools: ToolSpec[],
        model: ModelConfig,
        options?: { on_delta?: (text: string) => void | Promise<void> },
      ) => LLMResponseType | Promise<LLMResponseType>)
  >;
  readonly calls: Array<{
    messages: Message[];
    tools: ToolSpec[];
    model: ModelConfig;
  }> = [];

  constructor(responses: Array<LLMResponseType | Error | ((
    messages: Message[],
    tools: ToolSpec[],
    model: ModelConfig,
    options?: { on_delta?: (text: string) => void | Promise<void> },
  ) => LLMResponseType | Promise<LLMResponseType>)> = []) {
    this.responses = [...responses];
  }

  async complete(
    messages: Message[],
    tools: ToolSpec[],
    model: ModelConfig,
    options?: { on_delta?: (text: string) => void | Promise<void> },
  ): Promise<LLMResponseType> {
    this.calls.push({ messages: [...messages], tools: [...tools], model });
    const next = this.responses.shift();
    if (next === undefined) throw new Error("no scripted response");
    if (next instanceof Error) throw next;
    if (typeof next === "function") {
      return await next(messages, tools, model, options);
    }
    return next;
  }
}

class StreamingProvider implements LLMProvider {
  async complete(
    _messages: Message[],
    _tools: ToolSpec[],
    model: ModelConfig,
    options?: { on_delta?: (text: string) => void | Promise<void> },
  ): Promise<LLMResponseType> {
    await options?.on_delta?.("Hel");
    await options?.on_delta?.("lo");
    return new LLMResponse({
      content: "Hello",
      usage: { input_tokens: 4, output_tokens: 2 },
      model: model.model,
    });
  }
}

class BlockingProvider implements LLMProvider {
  readonly started: Promise<void>;
  private resolveStarted!: () => void;

  constructor() {
    this.started = new Promise<void>((resolve) => {
      this.resolveStarted = resolve;
    });
  }

  async complete(): Promise<LLMResponseType> {
    this.resolveStarted();
    await new Promise<void>(() => {});
    return new LLMResponse({ content: "never" });
  }
}

class SlowProvider implements LLMProvider {
  async complete(): Promise<LLMResponseType> {
    await new Promise((resolve) => setTimeout(resolve, 100));
    return new LLMResponse({ content: "late" });
  }
}

class FailingSaveStore {
  saves = 0;

  async load(): Promise<Uint8Array | null> {
    return null;
  }

  async save(): Promise<void> {
    this.saves += 1;
    throw new Error("disk full");
  }

  async delete(): Promise<void> {}
}

function model(): ModelConfig {
  return new ModelConfig({ provider: "scripted", model: "m", api_key: "k" });
}

function reactContext(
  overrides: Record<string, unknown> = {},
) {
  return makeContext({
    model: model(),
    capabilities: undefined,
    ...overrides,
  });
}

function providerToolCall(
  name: string,
  callId = "c1",
  argumentsJson = "{}",
): LLMResponseType {
  return new LLMResponse({
    tool_calls: [{ call_id: callId, name, arguments_json: argumentsJson }],
  });
}

function reactAssignment(options: {
  runId?: string;
  attempt?: number;
  leaseEpoch?: string;
  msgId?: string;
  params?: Record<string, unknown>;
  resume?: Uint8Array;
  resumeValue?: unknown;
} = {}): Envelope {
  const envelope = assignEnvelope({
    run_id: options.runId ?? "run-1",
    attempt: options.attempt ?? 1,
    lease_epoch: options.leaseEpoch ?? "1",
    msg_id: options.msgId ?? "assign-1",
    params: options.params ?? { max_steps: 8 },
    ...(options.resumeValue !== undefined
      ? {
          resume_value_json: new TextEncoder().encode(
            JSON.stringify(options.resumeValue),
          ),
        }
      : {}),
  });
  envelope.task_assign!.model = {
    provider: "scripted",
    model: "m",
    api_key: "k",
    base_url: "",
    params: {},
  };
  if (options.resume) {
    envelope.task_assign!.resume_from = {
      session_id: "",
      event_seq_watermark: "0",
      state: options.resume,
    };
  }
  return envelope;
}

describe("Runtime B5 human and subagents", () => {
  it("registers ask_human idempotently, validates arguments and suspends runs", async () => {
    const { ctx, channel } = makeContext({
      capabilities: new Set(["runtime_tools"]),
    });
    registerAskHuman(ctx);
    registerAskHuman(ctx);
    expect(ctx.tools.filter((tool) => tool.name === "ask_human")).toHaveLength(1);
    const spec = ctx.tools.find((tool) => tool.name === "ask_human")!;
    expect(spec).toMatchObject({
      name: "ask_human",
      scope: "runtime",
      description: ASK_HUMAN_DESCRIPTION,
    });
    expect(spec.input_schema).toMatchObject({ required: ["question"] });

    expect(() => askHuman({})).toThrow(TypeError);
    expect(() => askHuman({ question: "   " })).toThrow(TypeError);
    expect(() => askHuman({ question: "ok", options: "bad" })).toThrow(TypeError);
    expect(() => askHuman({ question: "ok", options: [1] })).toThrow(TypeError);
    try {
      askHuman({ question: "proceed?" });
      throw new Error("expected suspend");
    } catch (error) {
      expect(error).toBeInstanceOf(SuspendRun);
      expect((error as SuspendRun).kind).toBe("answer");
    }

    const invalid = await ctx.callTool("ask_human", {});
    expect(invalid).toMatchObject({ ok: false, error_code: "TOOL_EXEC_ERROR" });
    await expect(
      ctx.callTool("ask_human", { question: "proceed?" }),
    ).rejects.toBeInstanceOf(SuspendRun);
    const events = channel.sent
      .filter((envelope) => envelope.event)
      .map((envelope) => envelope.event!);
    expect(events.filter((event) => event.type === EventType.TOOL_CALL_BEGIN)).toHaveLength(2);
    expect(events.filter((event) => event.type === EventType.TOOL_CALL_END)).toHaveLength(1);
  });

  it("delegates parent methods from a subagent and records full lifecycle payloads", async () => {
    const { ctx, channel } = makeContext({
      capabilities: new Set(["runtime_tools", "custom_events"]),
      model: model(),
      session_id: "session-1",
    });
    ctx.registerTool("echo", (args) => ({ x: args.x }));
    const sub = await ctx.agent("helper", { agent_id: "agent-1" });
    expect(sub.run_id).toBe(ctx.run_id);
    expect(sub.session_id).toBe("session-1");
    expect(sub.model).toBe(ctx.model);
    expect((await sub.callTool("echo", { x: 2 })).ok).toBe(true);

    const inner = await sub.agent("inner");
    expect(inner.agent_id).not.toBe(sub.agent_id);
    await inner.reply("inner done");
    await inner.close("completed");
    await sub.reply("sub done");
    const finished = await sub.close("completed");
    expect(finished).toMatchObject({ agent_id: "agent-1", status: "completed" });

    const customs = channel.sent
      .filter((envelope) => envelope.event?.type === EventType.CUSTOM)
      .map((envelope) => envelope.event!);
    const started = customs.find(
      (event) => event.name === "AGENT_STARTED" && event.data?.agent === "helper",
    )!;
    expect(started.data).toMatchObject({
      agent: "helper",
      agent_id: "agent-1",
      status: "running",
      finished_at: "",
      error: "",
    });
    expect(typeof started.data!.started_at).toBe("string");
    const finishedEvent = customs.find(
      (event) => event.name === "AGENT_FINISHED" && event.data?.agent === "helper",
    )!;
    expect(finishedEvent.data).toMatchObject({
      agent: "helper",
      agent_id: "agent-1",
      status: "completed",
      error: "",
    });
    expect(typeof finishedEvent.data!.finished_at).toBe("string");
    expect(ctx.subagents.length).toBe(2);
    expect(ctx.subagents.all().every((info) => info.status === "completed")).toBe(true);
    expect(ctx.subagents.running()).toEqual([]);
  });

  it("auto-finalizes runAgent on return/error and emits AGENT_FINISHED before terminal cancel", async () => {
    const normal = makeContext({ capabilities: new Set(["custom_events"]) });
    const value = await normal.ctx.runAgent("helper", async (sub) => {
      await sub.reply("working");
      return 42;
    });
    expect(value).toBe(42);
    expect(normal.ctx.subagents.all()[0]).toMatchObject({ status: "completed" });

    const failed = makeContext({ capabilities: new Set(["custom_events"]) });
    await expect(
      failed.ctx.runAgent("flaky", async () => {
        throw new Error("boom");
      }),
    ).rejects.toThrow("boom");
    expect(failed.ctx.subagents.all()[0]).toMatchObject({
      status: "failed",
      error: "boom",
    });

    const channel = new FakeChannel();
    const manager = new RunManager(
      channel,
      {
        runtime_name: "rt1",
        max_concurrent_runs: 1,
        capabilities: new Set(["custom_events"]),
      },
      async (ctx) => {
        const sub = await ctx.agent("worker");
        await sub.reply("working");
        await ctx.cancelPromise;
        return "cancelled";
      },
    );
    await manager.handle(assignEnvelope({ run_id: "run-1" }));
    await waitFor(
      () =>
        channel.sent.some(
          (envelope) =>
            envelope.event?.type === EventType.CUSTOM &&
            envelope.event.name === "AGENT_STARTED",
        ) &&
        channel.sent.some(
          (envelope) =>
            envelope.event?.type === EventType.MESSAGE_COMPLETED &&
            envelope.event.data?.agent === "worker",
        ),
    );
    await manager.handle(
      Envelope.fromJSON({
        msg_id: "cancel-1",
        ts_ms: "1",
        run_id: "run-1",
        cancel: { reason: "user" },
      }),
    );
    await waitFor(() => manager.runningCount() === 0);
    const events = channel.sent
      .filter((envelope) => envelope.event)
      .map((envelope) => envelope.event!);
    const startedIndex = events.findIndex(
      (event) => event.type === EventType.CUSTOM && event.name === "AGENT_STARTED",
    );
    const messageIndex = events.findIndex(
      (event) =>
        event.type === EventType.MESSAGE_COMPLETED &&
        event.data?.agent === "worker",
    );
    const finishedIndex = events.findIndex(
      (event) => event.type === EventType.CUSTOM && event.name === "AGENT_FINISHED",
    );
    const terminalIndex = events.findIndex(
      (event) =>
        event.type === EventType.RUN_STATUS &&
        event.data?.status === "cancelled",
    );
    expect(startedIndex).toBeGreaterThanOrEqual(0);
    expect(messageIndex).toBeGreaterThan(startedIndex);
    expect(finishedIndex).toBeGreaterThan(messageIndex);
    expect(terminalIndex).toBeGreaterThan(finishedIndex);
    expect(events[finishedIndex]!.data).toMatchObject({
      agent: "worker",
      status: "cancelled",
      error: "",
    });
    expect(typeof events[finishedIndex]!.data!.agent_id).toBe("string");
    expect(typeof events[finishedIndex]!.data!.started_at).toBe("string");
    expect(typeof events[finishedIndex]!.data!.finished_at).toBe("string");
  });
});

describe("Runtime B5 tool providers", () => {
  const call: ToolCall = {
    call_id: "c1",
    name: "echo",
    arguments_json: "{}",
  };

  it("provides unavailable defaults, executor adapter and object provider pass-through", async () => {
    const ctx = makeContext().ctx;
    const unavailable = new UnavailableToolProvider();
    expect(await unavailable.open(ctx)).toEqual([]);
    expect(await unavailable.call(ctx, call, 100)).toMatchObject({
      ok: false,
      error_code: "TOOL_NOT_AVAILABLE",
    });
    await expect(unavailable.close(ctx)).resolves.toBeUndefined();

    const unavailableExecutor = new UnavailableToolExecutor();
    expect(await unavailableExecutor.call()).toMatchObject({
      ok: false,
      error_code: "TOOL_NOT_AVAILABLE",
    });
    expect(await unavailableExecutor.execute()).toMatchObject({
      error_code: "TOOL_NOT_AVAILABLE",
    });

    const seen: Array<{ call: ToolCall; timeout: number }> = [];
    const adapter = asToolProvider(
      async (_ctx: unknown, executorCall: ToolCall, timeout: number) => {
        seen.push({ call: executorCall, timeout });
        return new ToolResult({ ok: true, result_json: "1" });
      },
    );
    expect(adapter).toBeInstanceOf(ExecutorToolProvider);
    expect(await adapter.open(ctx)).toEqual([]);
    expect(await adapter.call(ctx, call, 123)).toMatchObject({
      ok: true,
      result_json: "1",
    });
    expect(seen).toEqual([{ call, timeout: 123 }]);
    await adapter.close(ctx);

    expect(asToolProvider(null)).toBeInstanceOf(UnavailableToolProvider);
    expect(asToolProvider(new UnavailableToolExecutor())).toBeInstanceOf(
      ExecutorToolProvider,
    );
    let closed = 0;
    const custom: ToolProvider = {
      async open() {
        return [new ToolSpec({ name: "extra", scope: "local" })];
      },
      async call() {
        return new ToolResult({ ok: true, result_json: "custom" });
      },
      async close() {
        closed += 1;
      },
    };
    expect(asToolProvider(custom)).toBe(custom);
    expect((await asToolProvider(custom).call(ctx, call, 1)).result_json).toBe(
      "custom",
    );
    await asToolProvider(custom).close(ctx);
    expect(closed).toBe(1);
  });

  it("opens, calls and closes a custom ToolProvider from ReactAgent", async () => {
    let opens = 0;
    let closes = 0;
    const calls: ToolCall[] = [];
    const provider: ToolProvider = {
      async open() {
        opens += 1;
        return [new ToolSpec({ name: "extra", scope: "local" })];
      },
      async call(_ctx, toolCall) {
        calls.push(toolCall);
        return new ToolResult({ ok: true, result_json: '"x"' });
      },
      async close() {
        closes += 1;
      },
    };
    const llm = new ScriptedProvider([
      providerToolCall("extra"),
      new LLMResponse({ content: "done" }),
    ]);
    const { ctx } = reactContext();
    const status = await new ReactAgent(llm, provider).run(ctx);
    expect(status).toBe("completed");
    expect(opens).toBe(1);
    expect(closes).toBe(1);
    expect(calls).toHaveLength(1);
    expect(llm.calls[0]!.tools.map((tool) => tool.name)).toContain("extra");
  });
});

describe("Runtime B5 ReactAgent", () => {
  it("derives capabilities from wiring and completes/streams without tools", async () => {
    const defaults = new ReactAgent(new ScriptedProvider());
    expect(defaults.capabilities().asLabels()).toEqual({
      checkpoint: "true",
      waiting: "true",
      runtime_tools: "true",
    });
    const configured = new ReactAgent(new ScriptedProvider(), {
      session_store: new MemorySessionStore(),
      human_tools: false,
      sandbox: true,
    });
    expect(configured.capabilities().asLabels()).toEqual({
      checkpoint: "true",
      waiting: "true",
      session: "true",
      sandbox: "true",
    });

    const provider = new StreamingProvider();
    const { ctx, channel } = reactContext();
    const status = await new ReactAgent(provider).run(ctx);
    expect(status).toBe("completed");
    await ctx.events.flushDeltas();
    const events = channel.sent
      .filter((envelope) => envelope.event)
      .map((envelope) => envelope.event!);
    const usage = events.find((event) => event.type === EventType.USAGE)!;
    expect(usage.data).toMatchObject({ input_tokens: 4, output_tokens: 2 });
    const message = events.find(
      (event) => event.type === EventType.MESSAGE_COMPLETED,
    )!;
    expect(message.data).toMatchObject({
      role: "assistant",
      content: "Hello",
      step: 1,
      model: "m",
    });
    const delta = events.find(
      (event) => event.type === EventType.MESSAGE_DELTA,
    )!;
    expect(delta).toMatchObject({
      seq: "0",
      ephemeral: true,
      data: { delta: "Hello" },
    });
    expect(delta.data!.message_id).toBe(message.data!.message_id);
  });

  it("requires a model and maps provider/step-timeout/cancel failures", async () => {
    const noModel = makeContext({ capabilities: undefined });
    const noModelStatus = await new ReactAgent(new ScriptedProvider()).run(
      noModel.ctx,
    );
    expect(noModelStatus).toBe("failed");
    expect(
      noModel.channel.sent.find(
        (envelope) => envelope.event?.type === EventType.ERROR,
      )!.event!.data,
    ).toMatchObject({ code: "MODEL_REQUIRED" });

    const llmErrorChannel = reactContext();
    const llmErrorAgent = new ReactAgent(
      new ScriptedProvider([new LLMError("AUTH_FAILED", "bad key", false, 401)]),
    );
    expect(await llmErrorAgent.run(llmErrorChannel.ctx)).toBe("failed");
    const authError = llmErrorChannel.channel.sent.find(
      (envelope) => envelope.event?.type === EventType.ERROR,
    )!.event!;
    expect(authError.data).toMatchObject({
      code: "AUTH_FAILED",
      message: "bad key",
      retryable: false,
    });

    const genericChannel = reactContext();
    expect(
      await new ReactAgent(
        new ScriptedProvider([new Error("boom")]),
      ).run(genericChannel.ctx),
    ).toBe("failed");
    expect(
      genericChannel.channel.sent.find(
        (envelope) => envelope.event?.type === EventType.ERROR,
      )!.event!.data,
    ).toMatchObject({ code: "LLM_ERROR", message: "boom", retryable: false });

    const timeoutChannel = reactContext({
      params: { step_timeout_ms: 10 },
    });
    expect(
      await new ReactAgent(new SlowProvider()).run(timeoutChannel.ctx),
    ).toBe("failed");
    expect(
      timeoutChannel.channel.sent.find(
        (envelope) => envelope.event?.type === EventType.ERROR,
      )!.event!.data,
    ).toMatchObject({ code: "STEP_TIMEOUT", message: "step 1 timed out" });

    const blocking = new BlockingProvider();
    const cancelChannel = reactContext();
    const running = new ReactAgent(blocking).run(cancelChannel.ctx);
    await blocking.started;
    cancelChannel.ctx.cancel();
    expect(await running).toBe("cancelled");
  });

  it("runs tools, feeds errors back, and emits one tool event pair", async () => {
    const provider = new ScriptedProvider([
      providerToolCall("add", "call-1", '{"a":1,"b":2}'),
      new LLMResponse({ content: "the answer is 3" }),
    ]);
    const providerCalls: Array<{ call: ToolCall; timeout: number }> = [];
    const agent = new ReactAgent(provider, async (_ctx, call, timeout) => {
      providerCalls.push({ call, timeout });
      return new ToolResult({ ok: true, result_json: "3" });
    });
    const { ctx, channel } = reactContext({
      tools: [new ToolSpec({ name: "add", scope: "local" })],
      timeouts: new Timeouts({ tool_ms: 500 }),
    });
    expect(await agent.run(ctx)).toBe("completed");
    expect(provider.calls).toHaveLength(2);
    const events = channel.sent
      .filter((envelope) => envelope.event)
      .map((envelope) => envelope.event!);
    expect(events.map((event) => event.type)).toEqual([
      EventType.MESSAGE_COMPLETED,
      EventType.TOOL_CALL_BEGIN,
      EventType.TOOL_CALL_END,
      EventType.MESSAGE_COMPLETED,
    ]);
    const begin = events[1]!;
    const end = events[2]!;
    expect(begin.data).toMatchObject({
      tool_name: "add",
      tool_scope: "local",
    });
    expect(end.data).toMatchObject({
      invocation_id: begin.data!.invocation_id,
      tool_name: "add",
      ok: true,
      result_json: "3",
      tool_scope: "local",
    });
    expect(providerCalls).toHaveLength(1);
    expect(providerCalls[0]!.call.invocation_id).toBe(begin.data!.invocation_id);
    expect(providerCalls[0]!.timeout).toBe(500);
    const secondMessages = provider.calls[1]!.messages;
    const toolMessage = secondMessages.at(-1)!;
    expect(toolMessage).toMatchObject({
      role: "tool",
      name: "add",
      tool_call_id: "call-1",
      content: "3",
    });

    const errorProvider = new ScriptedProvider([
      providerToolCall("add"),
      new LLMResponse({ content: "recovered" }),
    ]);
    const errorChannel = reactContext({
      tools: [new ToolSpec({ name: "add", scope: "local" })],
    });
    const errorAgent = new ReactAgent(errorProvider, async () =>
      new ToolResult({
        ok: false,
        error_code: "TOOL_TIMEOUT",
        error_message: "too slow",
        retryable: true,
      }),
    );
    expect(await errorAgent.run(errorChannel.ctx)).toBe("completed");
    const errorEnd = errorChannel.channel.sent.find(
      (envelope) => envelope.event?.type === EventType.TOOL_CALL_END,
    )!.event!;
    expect(errorEnd.data).toMatchObject({
      ok: false,
      error_code: "TOOL_TIMEOUT",
      retryable: true,
    });
    const feedback = errorProvider.calls[1]!.messages.at(-1)!;
    expect(JSON.parse(feedback.content)).toEqual({
      code: "TOOL_TIMEOUT",
      message: "too slow",
    });
  });

  it("uses runtime-local tools through the single event bridge", async () => {
    const provider = new ScriptedProvider([
      providerToolCall("runtime_add", "call-runtime", '{"a":2,"b":3}'),
      new LLMResponse({ content: "5" }),
    ]);
    const { ctx, channel } = reactContext();
    ctx.registerTool("runtime_add", (args) => ({
      sum: Number(args.a) + Number(args.b),
    }));
    expect(await new ReactAgent(provider).run(ctx)).toBe("completed");
    const events = channel.sent
      .filter((envelope) => envelope.event)
      .map((envelope) => envelope.event!);
    expect(
      events.filter((event) => event.type === EventType.TOOL_CALL_BEGIN),
    ).toHaveLength(1);
    expect(
      events.filter((event) => event.type === EventType.TOOL_CALL_END),
    ).toHaveLength(1);
    const begin = events.find(
      (event) => event.type === EventType.TOOL_CALL_BEGIN,
    )!;
    const end = events.find((event) => event.type === EventType.TOOL_CALL_END)!;
    expect(begin.data).toMatchObject({
      tool_name: "runtime_add",
      tool_scope: "runtime",
    });
    expect(end.data).toMatchObject({
      tool_name: "runtime_add",
      tool_scope: "runtime",
      ok: true,
      result_json: '{"sum":5}',
    });
    const toolMessage = provider.calls[1]!.messages.at(-1)!;
    expect(toolMessage).toMatchObject({
      role: "tool",
      tool_call_id: "call-runtime",
      content: '{"sum":5}',
    });
  });

  it("enforces max_steps and tool timeout defaults", async () => {
    const loopProvider = new ScriptedProvider(
      Array.from({ length: 2 }, (_, index) =>
        providerToolCall("loop", `call-${index}`),
      ),
    );
    const loopChannel = reactContext({ params: { max_steps: 2 } });
    const loopAgent = new ReactAgent(loopProvider, async () =>
      new ToolResult({ ok: true, result_json: "ok" }),
    );
    expect(await loopAgent.run(loopChannel.ctx)).toBe("failed");
    expect(loopProvider.calls).toHaveLength(2);
    expect(
      loopChannel.channel.sent.find(
        (envelope) => envelope.event?.type === EventType.ERROR,
      )!.event!.data,
    ).toMatchObject({
      code: "MAX_STEPS_EXCEEDED",
      message: "loop exceeded 2 steps",
    });

    const timeoutProvider = new ScriptedProvider([
      providerToolCall("slow"),
      new LLMResponse({ content: "recovered" }),
    ]);
    const timeoutChannel = reactContext({
      timeouts: new Timeouts({ tool_ms: 0 }),
    });
    const timeoutAgent = new ReactAgent(
      timeoutProvider,
      async () => new Promise<ToolResult>(() => {}),
      { default_tool_timeout_ms: 10 },
    );
    expect(await timeoutAgent.run(timeoutChannel.ctx)).toBe("completed");
    const end = timeoutChannel.channel.sent.find(
      (envelope) => envelope.event?.type === EventType.TOOL_CALL_END,
    )!.event!;
    expect(end.data).toMatchObject({
      ok: false,
      error_code: "TOOL_TIMEOUT",
      retryable: true,
    });
    expect(
      JSON.parse(timeoutProvider.calls[1]!.messages.at(-1)!.content),
    ).toMatchObject({ code: "TOOL_TIMEOUT" });
  });

  it("pauses ask_human into waiting with a checkpoint and resumes its answer", async () => {
    const channel = new FakeChannel();
    const { ctx } = makeContext({
      channel,
      model: model(),
      capabilities: new Set(["checkpoint", "waiting", "runtime_tools"]),
    });
    const provider = new ScriptedProvider([
      providerToolCall("ask_human", "c1", '{"question":"delete the records?"}'),
    ]);
    expect(await new ReactAgent(provider).run(ctx)).toBe("waiting");
    expect(ctx.checkpoint_saved).toBe(true);
    const checkpointEnvelope = channel.sent.find(
      (envelope) => envelope.checkpoint,
    );
    expect(checkpointEnvelope).toBeDefined();
    const checkpoint = CheckpointState.decode(
      checkpointEnvelope!.checkpoint!.state,
    );
    expect(checkpoint.pending_call).toMatchObject({
      call_id: "c1",
      name: "ask_human",
      kind: "answer",
    });
    expect(checkpoint.pending_call!.invocation_id).toBeTruthy();
    expect(
      channel.sent.some(
        (envelope) =>
          envelope.event?.type === EventType.TOOL_CALL_BEGIN &&
          envelope.event.data?.tool_name === "ask_human",
      ),
    ).toBe(true);
    expect(
      channel.sent.some(
        (envelope) => envelope.event?.type === EventType.TOOL_CALL_END,
      ),
    ).toBe(false);

    const resumedProvider = new ScriptedProvider([
      new LLMResponse({ content: "noted" }),
    ]);
    const resumedChannel = new FakeChannel();
    const { ctx: resumedCtx } = makeContext({
      channel: resumedChannel,
      model: model(),
      capabilities: new Set(["checkpoint", "waiting", "runtime_tools"]),
      resume_from: checkpointEnvelope!.checkpoint!.state,
      resume_value: "no, keep them",
      resume_value_set: true,
    });
    expect(await new ReactAgent(resumedProvider).run(resumedCtx)).toBe(
      "completed",
    );
    const answer = resumedProvider.calls[0]!.messages.at(-1)!;
    expect(answer).toMatchObject({
      role: "tool",
      name: "ask_human",
      tool_call_id: "c1",
    });
    expect(JSON.parse(answer.content)).toEqual({ answer: "no, keep them" });
    const closedEnd = resumedChannel.sent.find(
      (envelope) => envelope.event?.type === EventType.TOOL_CALL_END,
    )!.event!;
    expect(closedEnd.data).toMatchObject({
      tool_name: "ask_human",
      invocation_id: checkpoint.pending_call!.invocation_id,
      ok: true,
      resumed: true,
    });

    const missingChannel = new FakeChannel();
    const { ctx: missingCtx } = makeContext({
      channel: missingChannel,
      model: model(),
      capabilities: new Set(["checkpoint", "waiting", "runtime_tools"]),
      resume_from: checkpointEnvelope!.checkpoint!.state,
    });
    expect(
      await new ReactAgent(new ScriptedProvider([])).run(missingCtx),
    ).toBe("failed");
    expect(
      missingChannel.sent.find(
        (envelope) => envelope.event?.type === EventType.ERROR,
      )!.event!.data,
    ).toMatchObject({ code: "RESUME_VALUE_REQUIRED" });
  });

  it("pauses for approval, emits TOOL_APPROVAL_REQUIRED and resumes the call once", async () => {
    const firstChannel = new FakeChannel();
    firstChannel.results.push(
      new ToolResult({
        ok: false,
        error_code: "TOOL_APPROVAL_REQUIRED",
        error_message: "needs approval",
        retryable: false,
      }),
    );
    const { ctx } = makeContext({
      channel: firstChannel,
      model: model(),
      tools: [new ToolSpec({ name: "danger", scope: "local" })],
      capabilities: new Set(["checkpoint", "waiting"]),
    });
    const provider = new ScriptedProvider([
      providerToolCall("danger", "c1", "{}"),
    ]);
    expect(await new ReactAgent(provider, { human_tools: false }).run(ctx)).toBe(
      "waiting",
    );
    const begin = firstChannel.sent.find(
      (envelope) => envelope.event?.type === EventType.TOOL_CALL_BEGIN,
    )!.event!;
    const approvalEnd = firstChannel.sent.find(
      (envelope) => envelope.event?.type === EventType.TOOL_CALL_END,
    )!.event!;
    expect(approvalEnd.data).toMatchObject({
      invocation_id: begin.data!.invocation_id,
      tool_name: "danger",
      ok: false,
      error_code: "TOOL_APPROVAL_REQUIRED",
      retryable: false,
    });
    const checkpointBytes = firstChannel.sent.find(
      (envelope) => envelope.checkpoint,
    )!.checkpoint!.state;
    const checkpoint = CheckpointState.decode(checkpointBytes);
    expect(checkpoint.pending_call).toMatchObject({
      call_id: "c1",
      name: "danger",
      kind: "permission",
      invocation_id: begin.data!.invocation_id,
    });

    const secondChannel = new FakeChannel();
    secondChannel.results.push(
      new ToolResult({ ok: true, result_json: '{"ran":true}' }),
    );
    const resumedProvider = new ScriptedProvider([
      new LLMResponse({ content: "done" }),
    ]);
    const { ctx: resumedCtx } = makeContext({
      channel: secondChannel,
      model: model(),
      tools: [new ToolSpec({ name: "danger", scope: "local" })],
      capabilities: new Set(["checkpoint", "waiting"]),
      resume_from: checkpointBytes,
      resume_value: { approve: true },
      resume_value_set: true,
    });
    expect(
      await new ReactAgent(resumedProvider, { human_tools: false }).run(
        resumedCtx,
      ),
    ).toBe("completed");
    const toolRequests = secondChannel.sent.filter(
      (envelope) => envelope.tool_call_request,
    );
    expect(toolRequests).toHaveLength(1);
    expect(toolRequests[0]!.tool_call_request!.invocation_id).toBe(
      begin.data!.invocation_id,
    );
    const resumedEnd = secondChannel.sent.find(
      (envelope) => envelope.event?.type === EventType.TOOL_CALL_END,
    )!.event!;
    expect(resumedEnd.data).toMatchObject({
      invocation_id: begin.data!.invocation_id,
      tool_name: "danger",
      ok: true,
      result_json: '{"ran":true}',
    });
    expect(resumedProvider.calls[0]!.messages.at(-1)).toMatchObject({
      role: "tool",
      tool_call_id: "c1",
      content: '{"ran":true}',
    });
  });

  it("validates checkpoint/session errors explicitly", async () => {
    const invalidChannel = reactContext();
    const { ctx: invalidCtx } = makeContext({
      channel: invalidChannel.channel,
      model: model(),
      capabilities: undefined,
      resume_from: new TextEncoder().encode("{bad"),
    });
    expect(await new ReactAgent(new ScriptedProvider([])).run(invalidCtx)).toBe(
      "failed",
    );
    expect(
      invalidChannel.channel.sent.find(
        (envelope) => envelope.event?.type === EventType.ERROR,
      )!.event!.data,
    ).toMatchObject({ code: "INVALID_CHECKPOINT" });

    const mismatchHistory = capture({
      session_id: "",
      run_id: "run-1",
      attempt: 1,
      runtime_name: "other-runtime",
      step: 1,
      messages: [],
      last_event_seq: 0,
    });
    const mismatchChannel = reactContext();
    const { ctx: mismatchCtx } = makeContext({
      channel: mismatchChannel.channel,
      model: model(),
      capabilities: undefined,
      resume_from: mismatchHistory.encode(),
    });
    expect(
      await new ReactAgent(new ScriptedProvider([])).run(mismatchCtx),
    ).toBe("failed");
    expect(
      mismatchChannel.channel.sent.find(
        (envelope) => envelope.event?.type === EventType.ERROR,
      )!.event!.data,
    ).toMatchObject({ code: "CHECKPOINT_RUNTIME_MISMATCH" });

    const badStore = new MemorySessionStore();
    await badStore.save("session-1", new TextEncoder().encode("not json"));
    const badChannel = reactContext();
    const { ctx: badCtx } = makeContext({
      channel: badChannel.channel,
      model: model(),
      capabilities: undefined,
      session_id: "session-1",
      session_store: badStore,
    });
    expect(
      await new ReactAgent(new ScriptedProvider([]), {
        session_store: badStore,
      }).run(badCtx),
    ).toBe("failed");
    expect(
      badChannel.channel.sent.find(
        (envelope) => envelope.event?.type === EventType.ERROR,
      )!.event!.data,
    ).toMatchObject({ code: "INVALID_SESSION_STATE" });

    expect(() => CheckpointState.decode(new Uint8Array())).toThrow(
      CheckpointError,
    );
  });

  it("continues sessions through the same store and separates C3 conversation from C4 checkpoints", async () => {
    const store = new MemorySessionStore();
    const firstChannel = new FakeChannel();
    const firstProvider = new ScriptedProvider([
      new LLMResponse({ content: "OK" }),
    ]);
    const { ctx: firstCtx } = makeContext({
      channel: firstChannel,
      model: model(),
      capabilities: undefined,
      session_id: "session-1",
      session_store: store,
      input: [{ role: "user", content: "remember 42" }],
      run_id: "run-1",
    });
    expect(
      await new ReactAgent(firstProvider, { session_store: store }).run(firstCtx),
    ).toBe("completed");
    const checkpointBytes = firstChannel.sent.find(
      (envelope) => envelope.checkpoint,
    )!.checkpoint!.state;
    const checkpoint = CheckpointState.decode(checkpointBytes);
    expect(checkpoint.session_id).toBe("session-1");
    expect(checkpoint.step).toBe(1);
    expect(checkpoint.messages).toEqual([]);
    const storedRaw = await store.load("session-1");
    expect(storedRaw).not.toBeNull();
    expect(await firstCtx.session.loadRaw()).toEqual(storedRaw);
    const stored = CheckpointState.decode(storedRaw!);
    expect(stored.messages).toEqual([
      { role: "user", content: "remember 42" },
      { role: "assistant", content: "OK" },
    ]);

    const secondProvider = new ScriptedProvider([
      new LLMResponse({ content: "42" }),
    ]);
    const { ctx: secondCtx } = makeContext({
      model: model(),
      capabilities: undefined,
      session_id: "session-1",
      session_store: store,
      input: [{ role: "user", content: "what number?" }],
      run_id: "run-2",
    });
    expect(
      await new ReactAgent(secondProvider, { session_store: store }).run(
        secondCtx,
      ),
    ).toBe("completed");
    const contents = secondProvider.calls[0]!.messages.map(
      (message) => `${message.role}:${message.content}`,
    );
    expect(contents).toContain("user:remember 42");
    expect(contents).toContain("assistant:OK");
    expect(contents.at(-1)).toBe("user:what number?");
  });

  it("resumes a session retry from the store and supports explicit store fallback", async () => {
    const store = new MemorySessionStore();
    const history = capture({
      session_id: "session-1",
      run_id: "run-1",
      attempt: 1,
      runtime_name: "rt1",
      step: 1,
      messages: [
        { role: "user", content: "hello" },
        { role: "assistant", content: "working" },
      ],
      last_event_seq: 2,
    });
    await store.save("session-1", history.encode());
    const provider = new ScriptedProvider([new LLMResponse({ content: "done" })]);
    const { ctx } = makeContext({
      model: model(),
      capabilities: undefined,
      session_id: "session-1",
      session_store: store,
      resume_from: history.encode(),
      run_id: "run-1",
    });
    expect(
      await new ReactAgent(provider, { session_store: store }).run(ctx),
    ).toBe("completed");
    const contents = provider.calls[0]!.messages.map(
      (message) => `${message.role}:${message.content}`,
    );
    expect(contents.filter((item) => item === "user:hello")).toHaveLength(1);
    expect(contents.at(-1)).toBe("assistant:working");

    const fallbackStore = new MemorySessionStore();
    const fallbackChannel = new FakeChannel();
    const { ctx: fallbackCtx } = makeContext({
      channel: fallbackChannel,
      model: model(),
      capabilities: undefined,
      session_id: "session-2",
      session_store: null,
      run_id: "run-9",
    });
    expect(
      await new ReactAgent(new ScriptedProvider([new LLMResponse({ content: "ok" })]), {
        session_store: fallbackStore,
      }).run(fallbackCtx),
    ).toBe("completed");
    expect(await fallbackStore.load("session-2")).not.toBeNull();
  });

  it("pauses and resumes ask_human through RunManager waiting gates", async () => {
    const channel = new FakeChannel();
    let runnerAgent = new ReactAgent(
      new ScriptedProvider([
        providerToolCall("ask_human", "c1", '{"question":"proceed?"}'),
      ]),
    );
    const manager = new RunManager(
      channel,
      {
        runtime_name: "rt1",
        max_concurrent_runs: 1,
        capabilities: new Set(["checkpoint", "waiting", "runtime_tools"]),
      },
      async (ctx) => runnerAgent.run(ctx),
    );
    await manager.handle(reactAssignment({ msgId: "assign-1" }));
    await waitFor(() => manager.runningCount() === 0);
    const waiting = channel.sent
      .filter(
        (envelope) =>
          envelope.event?.type === EventType.RUN_STATUS &&
          envelope.event.data?.status === "waiting",
      )
      .at(-1);
    expect(waiting).toBeDefined();
    const checkpoint = channel.sent
      .filter((envelope) => envelope.checkpoint)
      .at(-1)!.checkpoint!;
    expect(checkpoint.state.length).toBeGreaterThan(0);

    const resumedProvider = new ScriptedProvider([
      new LLMResponse({ content: "noted" }),
    ]);
    runnerAgent = new ReactAgent(resumedProvider);
    await manager.handle(
      reactAssignment({
        attempt: 2,
        leaseEpoch: "2",
        msgId: "resume-1",
        resume: checkpoint.state,
        resumeValue: "yes",
      }),
    );
    await waitFor(() => manager.runningCount() === 0);
    expect(
      channel.sent
        .filter(
          (envelope) =>
            envelope.event?.type === EventType.RUN_STATUS &&
            envelope.event.data?.status === "completed",
        )
        .length,
    ).toBeGreaterThan(0);
    expect(resumedProvider.calls[0]!.messages.at(-1)).toMatchObject({
      role: "tool",
      tool_call_id: "c1",
      content: '{"answer":"yes"}',
    });
    await manager.close();
  });

  it("routes permission resume through the configured ToolProvider, timeout and re-approval", async () => {
    const toolCalls: ToolCall[] = [];
    const timeouts: number[] = [];
    const results = [
      new ToolResult({
        ok: false,
        error_code: "TOOL_APPROVAL_REQUIRED",
        error_message: "needs approval",
        retryable: false,
      }),
      new ToolResult({
        ok: false,
        error_code: "TOOL_APPROVAL_REQUIRED",
        error_message: "still needed",
        retryable: false,
      }),
      new ToolResult({ ok: true, result_json: '{"ran":true}' }),
    ];
    const toolProvider: ToolProvider = {
      async open() {
        return [];
      },
      async call(_ctx, call, timeout) {
        toolCalls.push(call);
        timeouts.push(timeout);
        return results.shift()!;
      },
      async close() {},
    };
    const firstChannel = new FakeChannel();
    const { ctx: firstCtx } = makeContext({
      channel: firstChannel,
      model: model(),
      capabilities: new Set(["checkpoint", "waiting"]),
      timeouts: new Timeouts({ tool_ms: 0 }),
    });
    const firstLlm = new ScriptedProvider([
      providerToolCall("danger", "c1", "{}"),
    ]);
    expect(
      await new ReactAgent(firstLlm, toolProvider, {
        default_tool_timeout_ms: 42,
        human_tools: false,
      }).run(firstCtx),
    ).toBe("waiting");
    const firstCheckpoint = CheckpointState.decode(
      firstChannel.sent.find((envelope) => envelope.checkpoint)!.checkpoint!
        .state,
    );
    expect(firstCheckpoint.pending_call).toMatchObject({
      call_id: "c1",
      name: "danger",
      kind: "permission",
    });
    expect(toolCalls).toHaveLength(1);
    expect(toolCalls[0]!.invocation_id).toBeTruthy();
    expect(timeouts).toEqual([42]);

    const retryChannel = new FakeChannel();
    const { ctx: retryCtx } = makeContext({
      channel: retryChannel,
      model: model(),
      capabilities: new Set(["checkpoint", "waiting"]),
      timeouts: new Timeouts({ tool_ms: 0 }),
      resume_from: firstCheckpoint.encode(),
      resume_value: { approve: true },
      resume_value_set: true,
    });
    const unusedLlm = new ScriptedProvider([]);
    expect(
      await new ReactAgent(unusedLlm, toolProvider, {
        default_tool_timeout_ms: 42,
        human_tools: false,
      }).run(retryCtx),
    ).toBe("waiting");
    expect(unusedLlm.calls).toHaveLength(0);
    expect(toolCalls).toHaveLength(2);
    expect(toolCalls[1]!.invocation_id).toBe(toolCalls[0]!.invocation_id);
    expect(timeouts).toEqual([42, 42]);
    const retryCheckpoint = CheckpointState.decode(
      retryChannel.sent.find((envelope) => envelope.checkpoint)!.checkpoint!
        .state,
    );
    expect(retryCheckpoint.pending_call).toMatchObject({
      call_id: "c1",
      name: "danger",
      kind: "permission",
      invocation_id: toolCalls[0]!.invocation_id,
    });
    const retryEnd = retryChannel.sent.find(
      (envelope) => envelope.event?.type === EventType.TOOL_CALL_END,
    )!.event!;
    expect(retryEnd.data).toMatchObject({
      ok: false,
      error_code: "TOOL_APPROVAL_REQUIRED",
    });

    const finalChannel = new FakeChannel();
    const { ctx: finalCtx } = makeContext({
      channel: finalChannel,
      model: model(),
      capabilities: new Set(["checkpoint", "waiting"]),
      timeouts: new Timeouts({ tool_ms: 0 }),
      resume_from: retryCheckpoint.encode(),
      resume_value: { approve: true },
      resume_value_set: true,
    });
    const finalLlm = new ScriptedProvider([new LLMResponse({ content: "done" })]);
    expect(
      await new ReactAgent(finalLlm, toolProvider, {
        default_tool_timeout_ms: 42,
        human_tools: false,
      }).run(finalCtx),
    ).toBe("completed");
    expect(toolCalls).toHaveLength(3);
    expect(toolCalls[2]!.invocation_id).toBe(toolCalls[0]!.invocation_id);
    expect(timeouts).toEqual([42, 42, 42]);
    expect(finalLlm.calls[0]!.messages.at(-1)).toMatchObject({
      role: "tool",
      tool_call_id: "c1",
      content: '{"ran":true}',
    });
    const finalEnd = finalChannel.sent.find(
      (envelope) => envelope.event?.type === EventType.TOOL_CALL_END,
    )!.event!;
    expect(finalEnd.data).toMatchObject({ ok: true, result_json: '{"ran":true}' });
  });

  it("keeps remaining tool calls across ask_human pause and executes them on resume", async () => {
    const firstChannel = new FakeChannel();
    firstChannel.results.push(new ToolResult({ ok: true, result_json: '{"step":1}' }));
    const toolSpecs = [
      new ToolSpec({ name: "first", scope: "local" }),
      new ToolSpec({ name: "last", scope: "local" }),
    ];
    const { ctx: firstCtx } = makeContext({
      channel: firstChannel,
      model: model(),
      capabilities: undefined,
      tools: toolSpecs,
    });
    const firstLlm = new ScriptedProvider([
      new LLMResponse({
        tool_calls: [
          { call_id: "c1", name: "first", arguments_json: "{}" },
          {
            call_id: "c2",
            name: "ask_human",
            arguments_json: '{"question":"more?"}',
          },
          { call_id: "c3", name: "last", arguments_json: "{}" },
        ],
      }),
    ]);
    expect(await new ReactAgent(firstLlm).run(firstCtx)).toBe("waiting");
    const firstEvents = firstChannel.sent
      .filter((envelope) => envelope.event)
      .map((envelope) => envelope.event!);
    expect(
      firstEvents.some(
        (event) =>
          event.type === EventType.TOOL_CALL_BEGIN &&
          event.data?.tool_name === "first",
      ),
    ).toBe(true);
    expect(
      firstEvents.some(
        (event) =>
          event.type === EventType.TOOL_CALL_BEGIN &&
          event.data?.tool_name === "ask_human",
      ),
    ).toBe(true);
    expect(
      firstEvents.some((event) => event.data?.tool_name === "last"),
    ).toBe(false);
    const checkpoint = CheckpointState.decode(
      firstChannel.sent.find((envelope) => envelope.checkpoint)!.checkpoint!
        .state,
    );
    expect(checkpoint.pending_call).toMatchObject({
      call_id: "c2",
      name: "ask_human",
      kind: "answer",
    });
    expect(checkpoint.pending_call!.remaining_calls).toHaveLength(1);
    const remaining = checkpoint.pending_call!.remaining_calls![0]!;
    expect(remaining).toMatchObject({ call_id: "c3", name: "last" });
    expect(remaining.invocation_id).toBeTruthy();

    const resumedChannel = new FakeChannel();
    resumedChannel.results.push(new ToolResult({ ok: true, result_json: '{"step":3}' }));
    const { ctx: resumedCtx } = makeContext({
      channel: resumedChannel,
      model: model(),
      capabilities: undefined,
      tools: toolSpecs,
      resume_from: checkpoint.encode(),
      resume_value: "yes",
      resume_value_set: true,
    });
    const resumedLlm = new ScriptedProvider([new LLMResponse({ content: "done" })]);
    expect(await new ReactAgent(resumedLlm).run(resumedCtx)).toBe("completed");
    const toolMessages = resumedLlm.calls[0]!.messages.filter(
      (message) => message.role === "tool",
    );
    expect(toolMessages.map((message) => message.tool_call_id)).toEqual([
      "c1",
      "c2",
      "c3",
    ]);
    expect(JSON.parse(toolMessages[1]!.content)).toEqual({ answer: "yes" });
    expect(toolMessages[2]!.content).toBe('{"step":3}');
    const requests = resumedChannel.sent.filter(
      (envelope) => envelope.tool_call_request,
    );
    expect(requests).toHaveLength(1);
    expect(requests[0]!.tool_call_request!.tool_name).toBe("last");
    expect(requests[0]!.tool_call_request!.invocation_id).toBe(
      remaining.invocation_id,
    );
  });

  it("executes remaining calls after a permission pause before continuing the loop", async () => {
    const firstChannel = new FakeChannel();
    firstChannel.results.push(
      new ToolResult({
        ok: false,
        error_code: "TOOL_APPROVAL_REQUIRED",
        error_message: "needs approval",
        retryable: false,
      }),
    );
    const toolSpecs = [
      new ToolSpec({ name: "danger", scope: "local" }),
      new ToolSpec({ name: "after", scope: "local" }),
    ];
    const { ctx: firstCtx } = makeContext({
      channel: firstChannel,
      model: model(),
      capabilities: new Set(["checkpoint", "waiting"]),
      tools: toolSpecs,
    });
    const firstLlm = new ScriptedProvider([
      new LLMResponse({
        tool_calls: [
          { call_id: "c1", name: "danger", arguments_json: "{}" },
          { call_id: "c2", name: "after", arguments_json: "{}" },
        ],
      }),
    ]);
    expect(
      await new ReactAgent(firstLlm, { human_tools: false }).run(firstCtx),
    ).toBe("waiting");
    const checkpoint = CheckpointState.decode(
      firstChannel.sent.find((envelope) => envelope.checkpoint)!.checkpoint!
        .state,
    );
    expect(checkpoint.pending_call).toMatchObject({
      call_id: "c1",
      name: "danger",
      kind: "permission",
    });
    const dangerInvocation = checkpoint.pending_call!.invocation_id;
    const remaining = checkpoint.pending_call!.remaining_calls![0]!;
    expect(remaining).toMatchObject({ call_id: "c2", name: "after" });

    const resumedChannel = new FakeChannel();
    resumedChannel.results.push(
      new ToolResult({ ok: true, result_json: '{"danger":true}' }),
      new ToolResult({ ok: true, result_json: '{"after":true}' }),
    );
    const { ctx: resumedCtx } = makeContext({
      channel: resumedChannel,
      model: model(),
      capabilities: new Set(["checkpoint", "waiting"]),
      tools: toolSpecs,
      resume_from: checkpoint.encode(),
      resume_value: { approve: true },
      resume_value_set: true,
    });
    const resumedLlm = new ScriptedProvider([
      new LLMResponse({ content: "finished" }),
    ]);
    expect(
      await new ReactAgent(resumedLlm, { human_tools: false }).run(resumedCtx),
    ).toBe("completed");
    const requests = resumedChannel.sent.filter(
      (envelope) => envelope.tool_call_request,
    );
    expect(requests.map((envelope) => envelope.tool_call_request!.tool_name)).toEqual([
      "danger",
      "after",
    ]);
    expect(requests[0]!.tool_call_request!.invocation_id).toBe(dangerInvocation);
    expect(requests[1]!.tool_call_request!.invocation_id).toBe(
      remaining.invocation_id,
    );
    const toolMessages = resumedLlm.calls[0]!.messages.filter(
      (message) => message.role === "tool",
    );
    expect(toolMessages.map((message) => message.tool_call_id)).toEqual([
      "c1",
      "c2",
    ]);
    expect(toolMessages[0]!.content).toBe('{"danger":true}');
    expect(toolMessages[1]!.content).toBe('{"after":true}');
  });

  it("reports SESSION_STORE_ERROR and fails on session save failures", async () => {
    const fallbackStore = new FailingSaveStore();
    const completedChannel = new FakeChannel();
    const { ctx: completedCtx } = makeContext({
      channel: completedChannel,
      model: model(),
      capabilities: undefined,
      session_id: "s1",
      session_store: null,
    });
    expect(
      await new ReactAgent(
        new ScriptedProvider([new LLMResponse({ content: "OK" })]),
        { session_store: fallbackStore },
      ).run(completedCtx),
    ).toBe("failed");
    expect(fallbackStore.saves).toBe(1);
    expect(
      completedChannel.sent.some(
        (envelope) =>
          envelope.event?.type === EventType.ERROR &&
          envelope.event.data?.code === "SESSION_STORE_ERROR",
      ),
    ).toBe(true);

    const stepStore = new FailingSaveStore();
    const stepChannel = new FakeChannel();
    const { ctx: stepCtx } = makeContext({
      channel: stepChannel,
      model: model(),
      capabilities: undefined,
      session_id: "s2",
      session_store: stepStore,
      tools: [new ToolSpec({ name: "tool", scope: "local" })],
    });
    const stepProvider = new ScriptedProvider([
      providerToolCall("tool", "c1"),
      new LLMResponse({ content: "never" }),
    ]);
    expect(
      await new ReactAgent(stepProvider, { human_tools: false }).run(stepCtx),
    ).toBe("failed");
    expect(stepProvider.calls).toHaveLength(1);
    expect(stepStore.saves).toBe(1);
    expect(
      stepChannel.sent.some(
        (envelope) =>
          envelope.event?.type === EventType.ERROR &&
          envelope.event.data?.code === "SESSION_STORE_ERROR",
      ),
    ).toBe(true);

    const waitingStore = new FailingSaveStore();
    const waitingChannel = new FakeChannel();
    const { ctx: waitingCtx } = makeContext({
      channel: waitingChannel,
      model: model(),
      capabilities: undefined,
      session_id: "s3",
      session_store: waitingStore,
    });
    const waitingProvider = new ScriptedProvider([
      providerToolCall("ask_human", "c1", '{"question":"q"}'),
    ]);
    expect(
      await new ReactAgent(waitingProvider, { session_store: waitingStore }).run(
        waitingCtx,
      ),
    ).toBe("failed");
    expect(waitingStore.saves).toBe(1);
    expect(
      waitingChannel.sent.some(
        (envelope) =>
          envelope.event?.type === EventType.ERROR &&
          envelope.event.data?.code === "SESSION_STORE_ERROR",
      ),
    ).toBe(true);
  });

  it("preserves tool call invocation_id and remaining calls in checkpoint round trips", () => {
    const state = capture({
      session_id: "session-1",
      run_id: "run-1",
      attempt: 1,
      runtime_name: "rt1",
      step: 2,
      messages: [
        {
          role: "assistant",
          content: "",
          tool_calls: [
            {
              call_id: "c1",
              name: "add",
              arguments_json: "{}",
              invocation_id: "inv-1",
            },
          ],
        },
      ],
      pending_call: {
        call_id: "c2",
        name: "slow",
        arguments_json: "{}",
        step: 2,
        invocation_id: "inv-2",
        kind: "permission",
        remaining_calls: [
          {
            call_id: "c3",
            name: "after",
            arguments_json: "{}",
            invocation_id: "inv-3",
          },
        ],
      },
      last_event_seq: 1,
    });
    const decoded = CheckpointState.decode(state.encode());
    expect(decoded.messages[0]!.tool_calls![0]).toMatchObject({
      call_id: "c1",
      name: "add",
      arguments_json: "{}",
      invocation_id: "inv-1",
    });
    expect(decoded.pending_call).toMatchObject({
      call_id: "c2",
      kind: "permission",
      invocation_id: "inv-2",
    });
    expect(decoded.pending_call!.remaining_calls).toEqual([
      {
        call_id: "c3",
        name: "after",
        arguments_json: "{}",
        invocation_id: "inv-3",
      },
    ]);
  });
});
