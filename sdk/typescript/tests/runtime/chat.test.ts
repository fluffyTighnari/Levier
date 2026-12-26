import { afterEach, describe, expect, it, vi } from "vitest";

import {
  EventType,
  LLMError,
  ModelConfig,
  ToolSpec,
  type Message,
} from "levier-runtime";
import { makeContext, waitFor } from "./helpers.js";

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("RunContext.chat", () => {
  it("requires a model and forwards messages/tools with streaming delta events", async () => {
    const noModel = makeContext({ model: null }).ctx;
    await expect(noModel.chat()).rejects.toMatchObject({ code: "RUNTIME_USAGE" });

    const requests: Array<{ url: string; headers: Record<string, string>; body: Record<string, unknown> }> = [];
    const sse = [
      { model: "gpt-chat", choices: [{ delta: { content: "Hel" } }] },
      { choices: [{ delta: { content: "lo" } }] },
      { usage: { input_tokens: 1, output_tokens: 2 } },
      "[DONE]",
    ]
      .map((event) =>
        typeof event === "string" ? `data: ${event}\n\n` : `data: ${JSON.stringify(event)}\n\n`,
      )
      .join("");
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string, init?: RequestInit) => {
        requests.push({
          url,
          headers: (init?.headers ?? {}) as Record<string, string>,
          body: JSON.parse(String(init?.body ?? "{}")) as Record<string, unknown>,
        });
        return new Response(sse, { status: 200, headers: { "content-type": "text/event-stream" } });
      }),
    );

    const channel = makeContext({
      model: new ModelConfig({
        provider: "openai",
        model: "gpt-chat",
        api_key: "secret",
        base_url: "http://llm/v1",
      }),
      tools: [
        new ToolSpec({
          name: "lookup",
          description: "Lookup",
          input_schema: { type: "object", properties: { q: { type: "string" } } },
        }),
      ],
      capabilities: new Set(["custom_events"]),
    });
    const { ctx, channel: sentChannel } = channel;
    const deltas: string[] = [];
    const response = await ctx.chat(
      [
        { role: "system", content: "be brief" },
        {
          role: "assistant",
          content: "calling",
          tool_calls: [{ call_id: "c1", name: "lookup", arguments_json: '{"q":"x"}' }],
        },
        { role: "tool", content: "result", tool_call_id: "c1" },
      ],
      { on_delta: (text) => { deltas.push(text); } },
    );
    expect(response).toMatchObject({
      content: "Hello",
      model: "gpt-chat",
      usage: { input_tokens: 1, output_tokens: 2 },
    });
    expect(deltas).toEqual(["Hel", "lo"]);
    expect(requests[0]!.url).toBe("http://llm/v1/chat/completions");
    expect(requests[0]!.headers.Authorization).toBe("Bearer secret");
    expect(requests[0]!.body.messages).toEqual([
      { role: "system", content: "be brief" },
      {
        role: "assistant",
        content: "calling",
        tool_calls: [{ id: "c1", type: "function", function: { name: "lookup", arguments: '{"q":"x"}' } }],
      },
      { role: "tool", content: "result", tool_call_id: "c1" },
    ]);
    expect((requests[0]!.body.tools as Array<Record<string, unknown>>)[0]).toMatchObject({
      type: "function",
      function: { name: "lookup" },
    });

    await ctx.events.flushDeltas();
    await waitFor(
      () => sentChannel.sent.some((e) => e.event?.type === EventType.MESSAGE_DELTA),
      500,
    );
    const deltasEvents = sentChannel.sent
      .filter((e) => e.event?.type === EventType.MESSAGE_DELTA)
      .map((e) => e.event!);
    expect(deltasEvents).toHaveLength(1);
    expect(deltasEvents[0]).toMatchObject({
      seq: "0",
      ephemeral: true,
      data: { delta: "Hello" },
    });
    expect(typeof (deltasEvents[0]!.data as Record<string, unknown>).message_id).toBe("string");
    expect(ctx.tools).toHaveLength(1);
  });

  it("maps provider failures to LLMError and supports explicit tools/message defaults", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        new Response(JSON.stringify({ error: { message: "bad key", type: "invalid_api_key" } }), {
          status: 401,
          headers: { "content-type": "application/json" },
        }),
      ),
    );
    const { ctx } = makeContext({
      model: new ModelConfig({
        provider: "anthropic",
        model: "claude",
        api_key: "bad",
        base_url: "http://anthropic/v1/messages",
      }),
      input: [{ role: "user", content: "hello" }],
    });
    await expect(ctx.chat()).rejects.toMatchObject({
      code: "AUTH_FAILED",
      retryable: false,
      status: 401,
    });
    await expect(ctx.chat()).rejects.toBeInstanceOf(LLMError);

    // Explicit empty tool list should still call provider and use default input messages.
    vi.stubGlobal(
      "fetch",
      vi.fn(async (_url: string, init?: RequestInit) => {
        const body = JSON.parse(String(init?.body ?? "{}"));
        expect(body.messages).toEqual([{ role: "user", content: "hello" }]);
        expect(body.tools).toBeUndefined();
        return new Response(
          JSON.stringify({ model: "claude", content: [{ type: "text", text: "ok" }], usage: {} }),
          { status: 200, headers: { "content-type": "application/json" } },
        );
      }),
    );
    const ok = await ctx.chat(undefined, { tools: [] });
    expect(ok.content).toBe("ok");
  });

  it("keeps one message_id across multiple delta flush batches and treats null args as defaults", async () => {
    const firstChunk = "a".repeat(256);
    const sse = [
      { model: "gpt-chat", choices: [{ delta: { content: firstChunk } }] },
      { choices: [{ delta: { content: "b" } }] },
      { choices: [{ delta: { content: "c" } }] },
      "[DONE]",
    ]
      .map((event) =>
        typeof event === "string" ? `data: ${event}\n\n` : `data: ${JSON.stringify(event)}\n\n`,
      )
      .join("");
    vi.stubGlobal(
      "fetch",
      vi.fn(async (_url: string, init?: RequestInit) => {
        const body = JSON.parse(String(init?.body ?? "{}"));
        expect(body.messages).toEqual([{ role: "user", content: "hello" }]);
        return new Response(sse, { status: 200, headers: { "content-type": "text/event-stream" } });
      }),
    );
    const { ctx, channel } = makeContext({
      model: new ModelConfig({ provider: "openai", model: "gpt-chat", api_key: "k", base_url: "http://llm" }),
      input: [{ role: "user", content: "hello" }],
      tools: [new ToolSpec({ name: "lookup", scope: "local" })],
    });
    const deltas: string[] = [];
    await ctx.chat(null, { tools: null, on_delta: (text) => { deltas.push(text); } });
    expect(deltas).toEqual([firstChunk, "b", "c"]);
    await ctx.events.flushDeltas();
    const events = channel.sent
      .filter((e) => e.event?.type === EventType.MESSAGE_DELTA)
      .map((e) => e.event!);
    expect(events).toHaveLength(2);
    expect(events[0]!.data).toMatchObject({ delta: firstChunk });
    expect(events[1]!.data).toMatchObject({ delta: "bc" });
    const ids = events.map((e) => (e.data as Record<string, unknown>).message_id);
    expect(ids[0]).toBe(ids[1]);
    expect(events.every((e) => e.seq === "0" && e.ephemeral)).toBe(true);
  });

  it("rejects invalid roles and tool fields instead of silently rewriting", async () => {
    const ctx = makeContext({
      model: new ModelConfig({ provider: "openai", model: "gpt", api_key: "k", base_url: "http://x" }),
    }).ctx;
    await expect(ctx.chat([{ role: "developer", content: "x" }])).rejects.toMatchObject({
      code: "RUNTIME_USAGE",
    });
    await expect(ctx.chat([{ role: "user", content: "x", tool_calls: null }])).rejects.toMatchObject({
      code: "RUNTIME_USAGE",
    });
    await expect(
      ctx.chat([{ role: "assistant", content: "", tool_calls: [{ call_id: "c1", name: "" }] }]),
    ).rejects.toMatchObject({ code: "RUNTIME_USAGE" });
    await expect(
      ctx.chat([{ role: "assistant", content: "", tool_calls: [{ call_id: "c1", name: "t", arguments_json: 1 }] }]),
    ).rejects.toMatchObject({ code: "RUNTIME_USAGE" });
  });

  it("preserves full message fields in provider requests", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (_url: string, init?: RequestInit) => {
        const body = JSON.parse(String(init?.body ?? "{}"));
        expect(body.messages).toEqual([
          {
            role: "assistant",
            content: "",
            tool_calls: [{ id: "c1", type: "function", function: { name: "t", arguments: "{}" } }],
          },
          { role: "tool", content: "r", tool_call_id: "c1" },
        ]);
        return new Response(
          JSON.stringify({ model: "gpt", choices: [{ message: { content: "ok" } }] }),
          { status: 200, headers: { "content-type": "application/json" } },
        );
      }),
    );
    const { ctx } = makeContext({
      model: new ModelConfig({ provider: "openai", model: "gpt", api_key: "k", base_url: "http://x" }),
    });
    const input: Message[] = [
      { role: "assistant", content: "", tool_calls: [{ call_id: "c1", name: "t", arguments_json: "{}" }] },
      { role: "tool", content: "r", tool_call_id: "c1" },
    ];
    const reply = await ctx.chat(input, { tools: [] });
    expect(reply.content).toBe("ok");
  });
});
