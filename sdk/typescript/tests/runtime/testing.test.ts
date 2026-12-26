import { describe, expect, it } from "vitest";

import { MemorySessionStore } from "levier-runtime";
import { LLMResponse } from "levier-runtime/llm";
import {
  FakeTool,
  HarnessResult,
  RuntimeHarness,
  ScriptedModel,
} from "levier-runtime/testing";

describe("RuntimeHarness offline testing helpers", () => {
  it("runs a runtime with fake tools, scripted model, events and session state", async () => {
    const model = new ScriptedModel([
      new LLMResponse({
        content: "calling tool",
        tool_calls: [{ call_id: "c1", name: "lookup", arguments_json: '{"q":"x"}' }],
        model: "scripted",
      }),
      "final answer",
    ]);
    const harness = new RuntimeHarness(
      async (ctx) => {
        expect(ctx.model).toMatchObject({ provider: "scripted", model: "scripted" });
        expect(ctx.tools.map((t) => t.name)).toEqual(["lookup"]);
        const first = await ctx.chat();
        expect(first.content).toBe("calling tool");
        const results = await ctx.invokeAll(first);
        expect(results[0]).toMatchObject({ ok: true, result_json: '{"value":42}' });
        const second = await ctx.chat([{ role: "user", content: "thanks" }]);
        await ctx.finish(second.content, {
          events: [["intent", { ended: true }]],
        });
        await ctx.session.save({ messages: ["hello"], count: 1 });
        return "completed";
      },
      {
        tools: {
          lookup: new FakeTool(null, {
            description: "Lookup",
            schema: { type: "object", properties: { q: { type: "string" } } },
            handler: (args) => ({ value: args.q === "x" ? 42 : 0 }),
          }),
        },
        model,
        session: new MemorySessionStore(),
      },
    );
    const result = await harness.run("hi", "session-1", { mode: "test" });
    expect(result).toBeInstanceOf(HarnessResult);
    expect(result.status).toBe("completed");
    expect(result.replies).toEqual(["final answer"]);
    expect(result.messages_completed.map((m) => m.content)).toEqual(["final answer"]);
    expect(result.custom_events).toEqual([{ name: "intent", data: { ended: true } }]);
    expect(result.tool_calls).toEqual(["lookup"]);
    expect(result.tool_results).toEqual([
      {
        tool_name: "lookup",
        ok: true,
        result_json: '{"value":42}',
        error_code: "",
        error_message: "",
      },
    ]);
    expect(result.model_calls).toHaveLength(2);
    expect(result.session_state).toEqual({ messages: ["hello"], count: 1 });
    expect(result.error).toBeNull();
    expect(result.events.some((event) => event.event_type === "MESSAGE_COMPLETED")).toBe(true);
    expect(result.events.every((event) => typeof event.seq === "number")).toBe(true);
  });

  it("supports options form, scripted callbacks/errors, and records run failures", async () => {
    const model = new ScriptedModel([
      (_messages, _tools) => "from callback",
    ]);
    const harness = new RuntimeHarness(
      async (ctx) => {
        expect(ctx.params).toEqual({ mode: "options" });
        expect(ctx.tools.map((tool) => tool.name)).toEqual(["extra"]);
        expect(ctx.input).toEqual([
          {
            role: "assistant",
            content: "",
            tool_calls: [{ call_id: "call-1", name: "extra", arguments_json: "{}" }],
          },
          { role: "tool", content: "result", tool_call_id: "call-1" },
        ]);
        const response = await ctx.chat();
        await ctx.reply(response.content);
        return "completed";
      },
      { model },
    );
    const extra = new FakeTool({ extra: true });
    const ok = await harness.runOnce(
      [
        {
          role: "assistant",
          content: "",
          tool_calls: [{ call_id: "call-1", name: "extra", arguments_json: "{}" }],
        },
        { role: "tool", content: "result", tool_call_id: "call-1" },
      ],
      {
        session_id: "",
        params: { mode: "options" },
        tools: { extra },
      },
    );
    expect(ok.replies).toEqual(["from callback"]);
    expect(ok.model_calls).toHaveLength(1);

    const toolCallModel = new ScriptedModel([
      { tool_calls: [{ call_id: "c1", name: "extra", arguments_json: "{}" }] },
    ]);
    const toolCallHarness = new RuntimeHarness(
      async (ctx) => {
        const response = await ctx.chat();
        expect(response.tool_calls).toHaveLength(1);
        return "completed";
      },
      { model: toolCallModel, tools: { extra } },
    );
    expect((await toolCallHarness.run("hello")).status).toBe("completed");

    await expect(
      harness.runOnce([{ role: "developer", content: "x" }]),
    ).rejects.toMatchObject({ code: "RUNTIME_USAGE" });
    await expect(
      harness.runOnce([{ role: "user", content: "x", tool_calls: null }]),
    ).rejects.toMatchObject({ code: "RUNTIME_USAGE" });
    await expect(
      harness.runOnce([{ role: "user", content: "x", tool_calls: [{ call_id: "c", name: "" }] }]),
    ).rejects.toMatchObject({ code: "RUNTIME_USAGE" });

    const failingModel = new ScriptedModel([new Error("model failed")]);
    const failing = new RuntimeHarness(
      async (ctx) => {
        await ctx.chat();
        return "completed";
      },
      { model: failingModel },
    );
    const failedResult = await failing.runOnce("hello");
    expect(failedResult.status).toBe("failed");
    expect(failedResult.error).toBe("model failed");

    const throwing = new RuntimeHarness(async () => {
      throw new Error("runner boom");
    });
    const thrown = await throwing.run("hello");
    expect(thrown.status).toBe("failed");
    expect(thrown.error).toBe("runner boom");

    const exhausted = new ScriptedModel([]);
    await expect(exhausted.complete([], [])).rejects.toThrow(/no scripted response/);
    const plain = new ScriptedModel([{ content: "plain", model: "m" }]);
    expect((await plain.chat([])).content).toBe("plain");
  });

  it("maps FakeTool errors/handlers and unknown tools, and persists sessions across runs", async () => {
    const failingTool = new FakeTool(null, {
      error_code: "TOOL_BOOM",
      error_message: "failed",
      retryable: true,
    });
    const session = new MemorySessionStore();
    const first = new RuntimeHarness(
      async (ctx) => {
        const failed = await ctx.callJson("bad", {}, { default: "fallback" });
        expect(failed).toBe("fallback");
        const unknown = await ctx.callTool("missing", {});
        expect(unknown).toMatchObject({ ok: false, error_code: "TOOL_NOT_FOUND" });
        const result = await ctx.callJson("direct", {});
        expect(result).toEqual({ direct: true });
        await ctx.session.save({ count: 1 });
        return "completed";
      },
      {
        tools: {
          bad: failingTool,
          direct: new FakeTool({ direct: true }),
        },
        session,
        runtime_name: "custom",
        app_id: "app-custom",
      },
    );
    const result = await first.run("hello", "s1");
    expect(result.status).toBe("completed");
    expect(result.tool_calls).toEqual(["bad", "missing", "direct"]);
    expect(result.tool_results[0]).toMatchObject({ ok: false, error_code: "TOOL_BOOM" });
    expect(result.session_state).toEqual({ count: 1 });

    const second = new RuntimeHarness(
      async (ctx) => {
        const state = await ctx.session.load({});
        expect(state).toEqual({ count: 1 });
        await ctx.session.save({ count: 2 });
        return "completed";
      },
      { session },
    );
    const secondResult = await second.run("again", "s1");
    expect(secondResult.session_state).toEqual({ count: 2 });

    const noSessionHarness = new RuntimeHarness(async () => "completed");
    const noSession = await noSessionHarness.run("x");
    expect(noSession.status).toBe("completed");
    expect(noSession.session_state).toBeNull();

    const built = new RuntimeHarness(async () => "completed", { session: null });
    const nullSession = await built.run("x", "s1");
    expect(nullSession.session_state).toBeNull();

    const unavailable = new RuntimeHarness(async (ctx) => {
      await ctx.session.save({ ignored: true });
      return "completed";
    });
    const unavailableResult = await unavailable.run("x");
    expect(unavailableResult.status).toBe("failed");
    expect(unavailableResult.error).toContain("session_id");
  });

  it("preserves fake tool fields and wraps fake-chat deltas through EventWriter", async () => {
    const callbacks: string[] = [];
    let seenTools: unknown;
    const model = {
      async complete(
        _messages: unknown,
        tools: unknown,
        _model: unknown,
        options?: { on_delta?: (text: string) => void | Promise<void> },
      ) {
        seenTools = tools;
        await options?.on_delta?.("a");
        await options?.on_delta?.("b");
        return new LLMResponse({ content: "ab", model: "scripted" });
      },
    };
    const harness = new RuntimeHarness(
      async (ctx) => {
        await ctx.chat(undefined, {
          on_delta: (text) => {
            callbacks.push(text);
          },
        });
        return "completed";
      },
      {
        tools: {
          lookup: new FakeTool({ ok: true }, { timeout_ms: 2500 }),
        },
        model,
      },
    );
    const result = await harness.run("hello");
    expect(result.status).toBe("completed");
    expect(callbacks).toEqual(["a", "b"]);
    const deltas = result.events.filter((event) => event.event_type === "MESSAGE_DELTA");
    expect(deltas).toHaveLength(1);
    expect(deltas[0]!.seq).toBe(0);
    expect(deltas[0]!.ephemeral).toBe(true);
    expect(deltas[0]!.data).toMatchObject({ delta: "ab" });
    expect(typeof (deltas[0]!.data as Record<string, unknown>).message_id).toBe("string");
    expect(
      (seenTools as { tools: Array<{ name?: string; timeout_ms?: number }> }).tools[0],
    ).toMatchObject({ name: "lookup", timeout_ms: 2500 });
  });
});
