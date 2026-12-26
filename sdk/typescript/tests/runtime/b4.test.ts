import { inspect } from "node:util";

import { describe, expect, it } from "vitest";

import {
  EventType,
  EventWriter,
  InvalidArgumentError,
  LLMError,
  MemorySessionStore,
  ModelConfig,
  RunManager,
  Runtime,
  RuntimeCapabilities,
  SessionHandle,
  SessionStateError,
  SessionStoreError,
  Timeouts,
  ToolSpec,
  TransportError,
  driverCapabilities,
  loadRuntimeConfig,
} from "levier-runtime";
import { ProviderRouter } from "levier-runtime/llm";
import type { SessionStore } from "levier-runtime/session";
import { ToolWorkerPool } from "../../runtime/src/tool-worker.js";
import { FakeChannel, assignEnvelope, makeContext, waitFor } from "./helpers.js";

class RequestFailChannel extends FakeChannel {
  constructor(private readonly error: Error) {
    super();
  }

  override async request(
    envelope: Parameters<FakeChannel["request"]>[0],
  ): Promise<never> {
    this.sent.push(envelope);
    throw this.error;
  }
}

describe("Runtime B4 deviations", () => {
  it("keeps ModelConfig api_key non-enumerable and rejects empty/unknown providers", async () => {
    const model = new ModelConfig({
      provider: "openai",
      model: "gpt",
      api_key: "secret-key",
      base_url: "http://x",
    });
    expect(model.api_key).toBe("secret-key");
    expect(Object.keys(model)).not.toContain("api_key");
    expect(JSON.stringify(model)).not.toContain("secret-key");
    expect(inspect(model)).not.toContain("secret-key");
    await expect(
      new ProviderRouter().complete([], [], new ModelConfig({ provider: "", model: "gpt" })),
    ).rejects.toMatchObject({ code: "BAD_REQUEST", retryable: false });
    await expect(
      new ProviderRouter().complete([], [], new ModelConfig({ provider: "", model: "gpt" })),
    ).rejects.toBeInstanceOf(LLMError);
    await expect(
      new ProviderRouter().complete([], [], new ModelConfig({ provider: "unknown", model: "gpt" })),
    ).rejects.toMatchObject({ code: "BAD_REQUEST", retryable: false });
  });

  it("supports all driverCapabilities shapes and rejects unknown false keys", () => {
    expect(driverCapabilities(new RuntimeCapabilities({ waiting: true })).asLabels()).toEqual({
      checkpoint: "true",
      waiting: "true",
    });
    expect(
      driverCapabilities({ capabilities: () => ({ checkpoint: true, session: "true", waiting: false }) })
        .asLabels(),
    ).toEqual({ checkpoint: "true", session: "true" });
    expect(driverCapabilities({ checkpoint: true, custom_events: false }).asDict()).toMatchObject({
      checkpoint: true,
      custom_events: false,
    });
    expect(driverCapabilities(["checkpoint", "session"]).session).toBe(true);
    expect(driverCapabilities({ capabilities: ["runtime_tools"] }).runtime_tools).toBe(true);
    expect(() => driverCapabilities(["checkpoint", "nope"])).toThrow(InvalidArgumentError);
    expect(() => driverCapabilities({ checkpoint: true, nope: false })).toThrow(
      /unknown runtime capabilities/,
    );
    expect(() => driverCapabilities({ capabilities: { checkpoint: true, nope: false } })).toThrow(
      InvalidArgumentError,
    );
  });

  it("uses project runtime name defaults when no config file exists", async () => {
    const config = await loadRuntimeConfig(undefined, {
      environ: {
        LEVIER_MIDDLEWARE_ADDRESS: "127.0.0.1:3522",
        LEVIER_RUNTIME_TOKEN: "token",
      },
      project: { runtime: "project-rt" },
      profile: {},
    });
    expect(config.runtime_name).toBe("project-rt");
  });

  it("preserves Toolbox timeout/approval and maps session store failures", async () => {
    const { ctx } = makeContext({
      tools: [
        new ToolSpec({
          name: "local",
          description: "d",
          input_schema: {},
          scope: "local",
          timeout_ms: 1234,
          approval: "human",
        }),
        new ToolSpec({
          name: "rt",
          description: "d",
          input_schema: {},
          scope: "runtime",
          timeout_ms: 4321,
        }),
      ],
    });
    const toolbox = await ctx.toolbox();
    const specs = toolbox.specs();
    expect(specs.find((spec) => spec.name === "local")).toMatchObject({
      timeout_ms: 1234,
      approval: "human",
    });
    expect(specs.find((spec) => spec.name === "rt")).toMatchObject({ timeout_ms: 4321 });

    const failing: SessionStore = {
      async load() {
        throw new Error("disk failed");
      },
      async save() {
        throw new Error("disk failed");
      },
      async delete() {
        throw new Error("disk failed");
      },
    };
    const sessionCtx = makeContext({
      session_id: "s1",
      session_store: failing,
      capabilities: undefined,
    }).ctx;
    await expect(sessionCtx.session.loadRaw()).rejects.toBeInstanceOf(SessionStoreError);
    await expect(sessionCtx.session.saveRaw(new Uint8Array([1]))).rejects.toMatchObject({
      code: "SESSION_STORE_ERROR",
    });
    await expect(sessionCtx.session.delete()).rejects.toMatchObject({
      code: "SESSION_STORE_ERROR",
    });
    await expect(
      sessionCtx.session.edit({}, (state) => {
        state.x = 1;
      }),
    ).rejects.toMatchObject({ code: "SESSION_STORE_ERROR" });
    expect(new SessionStateError("bad").code).toBe("SESSION_STATE");
  });

  it("supports withSessionEdit disposable scope plus callback edit semantics", async () => {
    const handle = new SessionHandle(new MemorySessionStore(), "s1");
    const scope = await handle.withSessionEdit<{ messages: string[] }>({ messages: [] });
    scope.state.messages.push("a");
    await scope.commit();
    await scope[Symbol.asyncDispose]();
    expect(scope.committed).toBe(true);
    expect(scope.disposed).toBe(true);
    expect(await handle.load()).toEqual({ messages: ["a"] });

    const discarded = await handle.withSessionEdit<{ messages: string[] }>({ messages: [] });
    discarded.state.messages.push("b");
    await discarded[Symbol.asyncDispose]();
    expect(discarded.committed).toBe(false);
    expect(await handle.load()).toEqual({ messages: ["a"] });

    await handle.withSessionEdit({ messages: ["a"] }, (state) => {
      (state.messages as unknown[]).push("callback");
    });
    expect(await handle.load()).toEqual({ messages: ["a", "callback"] });
    await expect(
      handle.withSessionEdit({ messages: ["a", "callback"] }, () => {
        throw new Error("callback failed");
      }),
    ).rejects.toThrow("callback failed");
    expect(await handle.load()).toEqual({ messages: ["a", "callback"] });
  });

  it("runs blocking runtime-local tools in workers and keeps async/closure paths working", async () => {
    const { ctx } = makeContext({
      timeouts: new Timeouts({ tool_ms: 1000 }),
      capabilities: new Set(["runtime_tools"]),
    });
    ctx.registerTool(
      "slow",
      function slow() {
        const end = Date.now() + 120;
        while (Date.now() < end) {
          // busy wait outside the event loop
        }
        return { done: true };
      },
      { timeout_ms: 500 },
    );
    ctx.registerTool("quick", (args) => ({ value: args.value }), { timeout_ms: 500 });
    let ticks = 0;
    const timer = setInterval(() => {
      ticks += 1;
    }, 10);
    const slowPromise = ctx.callTool("slow", {});
    await new Promise((resolve) => setTimeout(resolve, 20));
    const quick = await ctx.callTool("quick", { value: 7 });
    expect(quick).toMatchObject({ ok: true, result_json: '{"value":7}' });
    expect(ticks).toBeGreaterThanOrEqual(1);
    expect(await slowPromise).toMatchObject({ ok: true, result_json: '{"done":true}' });
    clearInterval(timer);

    const multiplier = 3;
    ctx.registerTool("closure", (args) => ({ value: Number(args.x) * multiplier }));
    expect(await ctx.callTool("closure", { x: 2 })).toMatchObject({
      ok: true,
      result_json: '{"value":6}',
    });
    const methodHolder = {
      method(args: Record<string, unknown>) {
        return { value: Number(args.x) + 1 };
      },
    };
    ctx.registerTool("method", methodHolder.method);
    expect(await ctx.callTool("method", { x: 1 })).toMatchObject({
      ok: true,
      result_json: '{"value":2}',
    });

    ctx.registerTool("async_ok", async (args) => {
      await new Promise((resolve) => setTimeout(resolve, 5));
      return { ok: args.x };
    });
    expect(await ctx.callTool("async_ok", { x: 1 })).toMatchObject({
      ok: true,
      result_json: '{"ok":1}',
    });
    ctx.registerTool(
      "async_timeout",
      async () => {
        await new Promise((resolve) => setTimeout(resolve, 100));
        return {};
      },
      { timeout_ms: 10 },
    );
    expect(await ctx.callTool("async_timeout", {})).toMatchObject({
      ok: false,
      error_code: "TOOL_TIMEOUT",
      retryable: true,
    });

    const cancellable = makeContext({
      capabilities: new Set(["runtime_tools"]),
      timeouts: new Timeouts({ tool_ms: 1000 }),
    }).ctx;
    cancellable.registerTool(
      "block",
      function block() {
        const end = Date.now() + 800;
        while (Date.now() < end) {
          // busy wait until terminated
        }
        return { done: true };
      },
      { timeout_ms: 1000 },
    );
    const started = Date.now();
    const pending = cancellable.callTool("block", {});
    await new Promise((resolve) => setTimeout(resolve, 20));
    cancellable.cancel();
    expect(await pending).toMatchObject({
      ok: false,
      error_code: "TOOL_CANCELLED",
      retryable: false,
    });
    expect(Date.now() - started).toBeLessThan(500);

    const pool = new ToolWorkerPool(1);
    const first = pool.execute(function first(args) {
      const end = Date.now() + 60;
      while (Date.now() < end) {
        // busy wait
      }
      return { args, order: 1 };
    }, { id: 1 });
    const second = pool.execute(function second(args) {
      return { args, order: 2 };
    }, { id: 2 });
    expect(pool.active).toBe(1);
    expect(pool.queued).toBe(1);
    const results = await Promise.all([first.promise, second.promise]);
    expect(results).toEqual([
      { args: { id: 1 }, order: 1 },
      { args: { id: 2 }, order: 2 },
    ]);
    await waitFor(() => pool.active === 0);
    await pool.close();
  });

  it("enforces timeout priority and maps control-plane timeout/transport errors", async () => {
    const make = (toolMs: number) =>
      makeContext({
        timeouts: new Timeouts({ tool_ms: toolMs }),
        capabilities: new Set(["runtime_tools"]),
      }).ctx;
    const busy = function busy() {
      const end = Date.now() + 100;
      while (Date.now() < end) {
        // busy wait
      }
      return {};
    };

    const optionCtx = make(500);
    optionCtx.registerTool("option_wins", busy, { timeout_ms: 500 });
    expect(await optionCtx.callTool("option_wins", {}, { timeout_ms: 10 })).toMatchObject({
      ok: false,
      error_code: "TOOL_TIMEOUT",
    });

    const toolCtx = make(500);
    toolCtx.registerTool("tool_wins", busy, { timeout_ms: 10 });
    expect(await toolCtx.callTool("tool_wins", {})).toMatchObject({
      ok: false,
      error_code: "TOOL_TIMEOUT",
    });

    const ctxCtx = make(10);
    ctxCtx.registerTool("ctx_wins", busy);
    expect(await ctxCtx.callTool("ctx_wins", {})).toMatchObject({
      ok: false,
      error_code: "TOOL_TIMEOUT",
    });

    const defaultCtx = make(0);
    defaultCtx.registerTool("default_timeout", () => ({ ok: true }));
    expect(await defaultCtx.callTool("default_timeout", {})).toMatchObject({ ok: true });

    const timeoutChannel = new RequestFailChannel(
      new TransportError("channel request timed out after 1s"),
    );
    const timeoutCtx = makeContext({
      channel: timeoutChannel,
      tools: [new ToolSpec({ name: "remote", scope: "global", timeout_ms: 25 })],
      timeouts: new Timeouts({ tool_ms: 1000 }),
    }).ctx;
    expect(await timeoutCtx.callTool("remote", {})).toMatchObject({
      ok: false,
      error_code: "TOOL_TIMEOUT",
      retryable: true,
    });
    expect(
      timeoutChannel.sent.find((envelope) => envelope.tool_call_request)!.tool_call_request!
        .timeout_ms,
    ).toBe("25");

    const transportChannel = new RequestFailChannel(new TransportError("connection reset"));
    const transportCtx = makeContext({
      channel: transportChannel,
      tools: [new ToolSpec({ name: "remote", scope: "global" })],
    }).ctx;
    expect(await transportCtx.callTool("remote", {})).toMatchObject({
      ok: false,
      error_code: "TOOL_TRANSPORT_ERROR",
      retryable: true,
    });
  });

  it("keeps delta buckets separate and does not consume seq on failed sends", async () => {
    const sent: Array<Record<string, unknown>> = [];
    let failNext = false;
    const sender = {
      async send(envelope: Record<string, unknown>) {
        if (failNext) {
          failNext = false;
          throw new Error("send failed");
        }
        sent.push(envelope);
      },
    };
    const writer = new EventWriter(sender as never, "run-1", 1, "1");
    await writer.emit("MESSAGE_DELTA", { message_id: "m1", delta: "a" }, { ephemeral: true });
    await writer.emit("MESSAGE_DELTA", { message_id: "m2", delta: "b" }, { ephemeral: true });
    await writer.emit("MESSAGE_DELTA", { message_id: "m1", delta: "c" }, { ephemeral: true });
    await writer.flushDeltas();
    expect(sent).toHaveLength(2);
    expect((sent[0] as { event: { data: Record<string, unknown> } }).event.data).toMatchObject({
      message_id: "m1",
      delta: "ac",
    });
    expect((sent[1] as { event: { data: Record<string, unknown> } }).event.data).toMatchObject({
      message_id: "m2",
      delta: "b",
    });

    sent.length = 0;
    failNext = true;
    await expect(writer.emit("RUN_STATUS", { status: "running" })).rejects.toThrow("send failed");
    expect(writer.seq).toBe(0);
    await writer.emit("RUN_STATUS", { status: "running" });
    expect(writer.seq).toBe(1);
    expect((sent[0] as { event: { seq: string } }).event.seq).toBe("1");
  });

  it("serializes TaskAssign acks, rejects conflicting epochs and enforces capacity once", async () => {
    const sent: Array<Record<string, unknown>> = [];
    let releaseAck: (() => void) | undefined;
    let firstAck = true;
    const sender = {
      async send(envelope: Record<string, unknown>) {
        sent.push(envelope);
        if ((envelope as { task_ack?: unknown }).task_ack && firstAck) {
          firstAck = false;
          await new Promise<void>((resolve) => {
            releaseAck = resolve;
          });
        }
      },
    };
    let runs = 0;
    let releaseRunner: (() => void) | undefined;
    const manager = new RunManager(
      sender as never,
      { runtime_name: "rt", max_concurrent_runs: 1 },
      async () => {
        runs += 1;
        await new Promise<void>((resolve) => {
          releaseRunner = resolve;
        });
        return "completed";
      },
    );
    const acks = () =>
      sent
        .filter((envelope) => (envelope as { task_ack?: unknown }).task_ack)
        .map((envelope) => (envelope as { task_ack: Record<string, unknown> }).task_ack);

    const first = manager.handleTaskAssign(
      assignEnvelope({ run_id: "run-1", lease_epoch: "1", msg_id: "a1" }),
    );
    await waitFor(() => typeof releaseAck === "function");
    const conflicting = manager.handleTaskAssign(
      assignEnvelope({ run_id: "run-1", lease_epoch: "2", msg_id: "a2" }),
    );
    await new Promise((resolve) => setTimeout(resolve, 5));
    releaseAck!();
    await first;
    await conflicting;
    await waitFor(() => runs === 1);
    expect(acks()[0]).toMatchObject({ accepted: true, reason: "" });
    expect(acks()[1]).toMatchObject({
      accepted: false,
      reason: "run already active with different lease_epoch",
    });

    await manager.handleTaskAssign(
      assignEnvelope({ run_id: "run-1", lease_epoch: "1", msg_id: "a3" }),
    );
    expect(acks()[2]).toMatchObject({ accepted: true });
    expect(runs).toBe(1);

    await manager.handleTaskAssign(
      assignEnvelope({ run_id: "run-2", lease_epoch: "1", msg_id: "a4" }),
    );
    expect(acks()[3]).toMatchObject({ accepted: false, reason: "capacity" });
    expect(runs).toBe(1);

    const closing = manager.close();
    releaseRunner!();
    await closing;
    expect(manager.runningCount()).toBe(0);
  });

  it("keeps another run responsive while a runtime-local blocking tool runs in a worker", async () => {
    const channel = new FakeChannel();
    const manager = new RunManager(
      channel,
      {
        runtime_name: "rt",
        max_concurrent_runs: 2,
        capabilities: new Set(["runtime_tools"]),
      },
      async (ctx) => {
        if (ctx.run_id === "run-1") {
          ctx.registerTool(
            "block",
            function block() {
              const end = Date.now() + 120;
              while (Date.now() < end) {
                // busy wait in worker
              }
              return { done: true };
            },
            { timeout_ms: 1000 },
          );
          const result = await ctx.callTool("block", {});
          expect(result.ok).toBe(true);
        }
        return "completed";
      },
    );
    await manager.handleTaskAssign(assignEnvelope({ run_id: "run-1", msg_id: "m1" }));
    await manager.handleTaskAssign(assignEnvelope({ run_id: "run-2", msg_id: "m2" }));
    await waitFor(() =>
      channel.sent.some(
        (envelope) =>
          envelope.run_id === "run-2" &&
          envelope.event?.type === EventType.RUN_STATUS &&
          envelope.event.data?.status === "completed",
      ),
    );
    const run2Index = channel.sent.findIndex(
      (envelope) =>
        envelope.run_id === "run-2" &&
        envelope.event?.type === EventType.RUN_STATUS &&
        envelope.event.data?.status === "completed",
    );
    const run1Index = channel.sent.findIndex(
      (envelope) =>
        envelope.run_id === "run-1" &&
        envelope.event?.type === EventType.RUN_STATUS &&
        envelope.event.data?.status === "completed",
    );
    expect(run1Index === -1 || run2Index < run1Index).toBe(true);
    await waitFor(() => manager.runningCount() === 0);
  });

  it("returns TransportError from Runtime.serve when the initial channel connect fails", async () => {
    const runtime = new Runtime(
      {
        runtime_name: "rt",
        instance_id: "inst-1",
        middleware: {
          address: "127.0.0.1:1",
          auth_token: "token",
          auth_token_file: "",
          tls: false,
        },
        runtime_type: "normal",
        max_concurrent_runs: 1,
        labels: {},
        log_level: "info",
        capabilities: {},
        session_store: "none",
        session_path: "",
        health_address: "",
        sandbox_enabled: false,
      },
      {
        streamFactory: async () => {
          throw new Error("connect refused");
        },
      },
    );
    await expect(
      runtime.serve(async () => "completed", { handleSignals: false }),
    ).rejects.toMatchObject({ code: "TRANSPORT_ERROR", retryable: true });
  });

  it("close waits for a runner ignoring cancellation, drops late durable events and logs", async () => {
    const channel = new FakeChannel();
    const warnings: string[] = [];
    let releaseRunner: (() => void) | undefined;
    let runnerFinished = false;
    const manager = new RunManager(
      channel,
      { runtime_name: "rt", max_concurrent_runs: 1 },
      async (ctx) => {
        await ctx.cancelPromise;
        await new Promise<void>((resolve) => {
          releaseRunner = resolve;
        });
        try {
          await ctx.emit("MESSAGE_COMPLETED", {
            message_id: "late",
            role: "assistant",
            content: "late",
          });
        } catch {
          // late durable event is rejected by EventWriter
        }
        runnerFinished = true;
        return "completed";
      },
      { logger: { warn: (message: string) => warnings.push(message) } },
    );
    await manager.handleTaskAssign(assignEnvelope({ run_id: "run-1" }));
    await waitFor(() => manager.active.has("run-1"));
    let closed = false;
    const closing = manager.close().then(() => {
      closed = true;
    });
    await waitFor(() => typeof releaseRunner === "function");
    await new Promise((resolve) => setTimeout(resolve, 10));
    expect(closed).toBe(false);
    expect(runnerFinished).toBe(false);
    releaseRunner!();
    await closing;
    expect(closed).toBe(true);
    expect(runnerFinished).toBe(true);

    const terminalIndex = channel.sent.findIndex(
      (envelope) =>
        envelope.event?.type === EventType.RUN_STATUS &&
        envelope.event.data?.status === "cancelled",
    );
    expect(terminalIndex).toBeGreaterThanOrEqual(0);
    expect(
      channel.sent
        .slice(terminalIndex + 1)
        .some((envelope) => envelope.event?.type === EventType.MESSAGE_COMPLETED),
    ).toBe(false);
    expect(warnings.some((message) => message.includes("persistent event rejected after terminal"))).toBe(
      true,
    );
  });
});
