import { describe, expect, it } from "vitest";

import {
  LLMError,
  ModelConfig,
  ToolSpec,
  type Message,
} from "levier-runtime";
import {
  AnthropicProvider,
  HTTPTransportError,
  LLMResponse,
  OpenAICompatibleProvider,
  ProviderRouter,
  type LLMHttpRequest,
  type LLMHttpResponse,
  type LLMHttpTransport,
} from "levier-runtime/llm";

class ScriptedTransport implements LLMHttpTransport {
  requests: LLMHttpRequest[] = [];
  responses: Array<LLMHttpResponse | Error> = [];

  push(status: number, headers: Record<string, string>, ...chunks: string[]): this {
    this.responses.push({
      status,
      headers,
      body: (async function* () {
        for (const chunk of chunks) yield chunk;
      })(),
    });
    return this;
  }

  async open(request: LLMHttpRequest): Promise<LLMHttpResponse> {
    this.requests.push(request);
    const next = this.responses.shift();
    if (!next) throw new Error("no scripted response");
    if (next instanceof Error) throw next;
    return next;
  }
}

function sse(...events: unknown[]): string {
  return events.map((event) => `data: ${JSON.stringify(event)}\n\n`).join("");
}

const messages: Message[] = [
  { role: "system", content: "be brief" },
  { role: "user", content: "hi", name: "alice" },
  {
    role: "assistant",
    content: "calling",
    tool_calls: [{ call_id: "call-1", name: "lookup", arguments_json: '{"q":"x"}' }],
  },
  { role: "tool", content: "result", tool_call_id: "call-1" },
];

const tools = [
  new ToolSpec({
    name: "lookup",
    description: "Lookup",
    input_schema: { type: "object", properties: { q: { type: "string" } } },
  }),
];

describe("OpenAI-compatible provider", () => {
  it("builds requests preserving message and tool fields and resolves defaults", () => {
    const transport = new ScriptedTransport();
    const provider = new OpenAICompatibleProvider({ transport, env: {} });
    const model = new ModelConfig({
      provider: "deepseek",
      model: "",
      api_key: "key",
      base_url: "http://llm/v1/",
      params: { temperature: "0.2", max_tokens: "50" },
    });
    const request = provider.buildRequest(messages, tools, model);
    expect(request.url).toBe("http://llm/v1/chat/completions");
    expect(request.headers.Authorization).toBe("Bearer key");
    const body = JSON.parse(request.body);
    expect(body.model).toBe("deepseek-flash");
    expect(body.stream).toBe(true);
    expect(body.temperature).toBe(0.2);
    expect(body.max_tokens).toBe(50);
    expect(body.tool_choice).toBe("auto");
    expect(body.messages).toEqual([
      { role: "system", content: "be brief" },
      { role: "user", content: "hi", name: "alice" },
      {
        role: "assistant",
        content: "calling",
        tool_calls: [
          { id: "call-1", type: "function", function: { name: "lookup", arguments: '{"q":"x"}' } },
        ],
      },
      { role: "tool", content: "result", tool_call_id: "call-1" },
    ]);
    expect(body.tools).toEqual([
      {
        type: "function",
        function: {
          name: "lookup",
          description: "Lookup",
          parameters: { type: "object", properties: { q: { type: "string" } } },
        },
      },
    ]);

    expect(() =>
      provider.buildRequest(messages, [], new ModelConfig({ provider: "deepseek", api_key: "", model: "m" })),
    ).toThrow(LLMError);
    const invalidOpenAiParams: Array<Record<string, string>> = [
      { temperature: "hot" },
      { temperature: "" },
      { max_tokens: "abc" },
      { max_tokens: "10x" },
      { max_tokens: "-5" },
      { max_tokens: "0" },
      { top_p: "bad" },
      { top_k: "3" },
    ];
    for (const params of invalidOpenAiParams) {
      expect(() =>
        provider.buildRequest(
          messages,
          [],
          new ModelConfig({
            provider: "openai",
            api_key: "k",
            model: "gpt",
            base_url: "http://x",
            params,
          }),
        ),
        JSON.stringify(params),
      ).toThrow(LLMError);
    }
    const validParams = JSON.parse(
      provider.buildRequest(
        messages,
        [],
        new ModelConfig({
          provider: "openai",
          api_key: "k",
          model: "gpt",
          base_url: "http://x",
          params: { top_p: "0.9" },
        }),
      ).body,
    );
    expect(validParams.top_p).toBe(0.9);
    expect(validParams.name).toBeUndefined();
  });

  it("parses non-streaming JSON responses and maps HTTP/transport errors", async () => {
    const transport = new ScriptedTransport();
    transport.push(
      200,
      { "content-type": "application/json" },
      JSON.stringify({
        model: "gpt-returned",
        choices: [
          {
            message: {
              content: "hello",
              tool_calls: [
                { id: "c1", function: { name: "lookup", arguments: '{"q":1}' } },
              ],
            },
          },
        ],
        usage: { input_tokens: 3, output_tokens: 4, total_tokens: 7, ignored: "x" },
      }),
    );
    transport.push(401, { "content-type": "application/json" }, JSON.stringify({ error: { message: "bad key", type: "invalid_api_key" } }));
    transport.push(429, { "content-type": "application/json" }, JSON.stringify({ error: { message: "slow", type: "rate_limit_error" } }));
    transport.push(500, { "content-type": "application/json" }, JSON.stringify({ error: { message: "down", type: "server_error" } }));
    transport.push(200, { "content-type": "application/json" }, "{bad");
    const provider = new OpenAICompatibleProvider({ transport, env: {} });
    const model = new ModelConfig({ provider: "openai", model: "gpt", api_key: "k" });
    const response = await provider.complete(messages, tools, model);
    expect(response).toMatchObject({
      content: "hello",
      model: "gpt-returned",
      usage: { input_tokens: 3, output_tokens: 4, total_tokens: 7 },
      tool_calls: [{ call_id: "c1", name: "lookup", arguments_json: '{"q":1}' }],
    });
    expect(response.hasOutput).toBe(true);

    await expect(provider.complete([], [], model)).rejects.toMatchObject({
      code: "AUTH_FAILED",
      retryable: false,
      status: 401,
    });
    await expect(provider.complete([], [], model)).rejects.toMatchObject({
      code: "RATE_LIMITED",
      retryable: true,
    });
    await expect(provider.complete([], [], model)).rejects.toMatchObject({
      code: "PROVIDER_UNAVAILABLE",
      retryable: true,
    });
    await expect(provider.complete([], [], model)).rejects.toMatchObject({
      code: "BAD_RESPONSE",
      retryable: false,
    });
    transport.responses.push(new HTTPTransportError("timed out", { timeout: true }));
    await expect(provider.complete([], [], model)).rejects.toMatchObject({
      code: "TIMEOUT",
      retryable: true,
    });
    transport.responses.push(new HTTPTransportError("offline"));
    await expect(provider.complete([], [], model)).rejects.toMatchObject({
      code: "PROVIDER_UNAVAILABLE",
      retryable: true,
    });
  });

  it("parses SSE streaming deltas and assembled tool calls", async () => {
    const transport = new ScriptedTransport();
    transport.push(
      200,
      { "content-type": "text/event-stream" },
      sse(
        { model: "m-stream", choices: [{ delta: { content: "Hel" } }] },
        { choices: [{ delta: { content: "lo" } }] },
        {
          choices: [
            {
              delta: {
                tool_calls: [
                  { index: 0, id: "c1", function: { name: "lookup", arguments: '{"q":' } },
                ],
              },
            },
          ],
        },
        { choices: [{ delta: { tool_calls: [{ index: 0, function: { arguments: '"x"}' } }] } }] },
        { usage: { input_tokens: 1, output_tokens: 2 } },
      ),
      "data: [DONE]\n\n",
    );
    const provider = new OpenAICompatibleProvider({ transport, env: {} });
    const deltas: string[] = [];
    const response = await provider.complete(
      [{ role: "user", content: "hi" }],
      [],
      new ModelConfig({ provider: "openai", api_key: "k", model: "gpt" }),
      { on_delta: (text) => { deltas.push(text); } },
    );
    expect(deltas).toEqual(["Hel", "lo"]);
    expect(response).toMatchObject({
      content: "Hello",
      model: "m-stream",
      usage: { input_tokens: 1, output_tokens: 2 },
      tool_calls: [{ call_id: "c1", name: "lookup", arguments_json: '{"q":"x"}' }],
    });

    const errorTransport = new ScriptedTransport();
    errorTransport.push(
      200,
      { "content-type": "text/event-stream" },
      sse({ error: { type: "rate_limit_error", message: "slow down" } }),
    );
    const errorProvider = new OpenAICompatibleProvider({ transport: errorTransport, env: {} });
    await expect(
      errorProvider.complete([], [], new ModelConfig({ provider: "openai", api_key: "k", model: "gpt" })),
    ).rejects.toMatchObject({ code: "RATE_LIMITED", retryable: true });
  });
});

describe("Anthropic provider", () => {
  it("converts system/tool messages and parses JSON and streaming responses", async () => {
    const transport = new ScriptedTransport();
    transport.push(
      200,
      { "content-type": "application/json" },
      JSON.stringify({
        model: "claude",
        content: [
          { type: "text", text: "hi" },
          { type: "tool_use", id: "tu1", name: "lookup", input: { q: "x" } },
        ],
        usage: { input_tokens: 5, output_tokens: 6 },
      }),
    );
    const provider = new AnthropicProvider({ transport, env: {} });
    const model = new ModelConfig({
      provider: "anthropic",
      model: "claude",
      api_key: "ak",
      base_url: "http://anthropic/v1/messages",
    });
    const request = provider.buildRequest(messages, tools, model);
    expect(request.url).toBe("http://anthropic/v1/messages");
    expect(request.headers["x-api-key"]).toBe("ak");
    expect(request.headers["anthropic-version"]).toBe("2023-06-01");
    const body = JSON.parse(request.body);
    expect(body).toMatchObject({ model: "claude", max_tokens: 4096, stream: true });
    expect(body.system).toBe("be brief");
    expect(body.messages).toEqual([
      { role: "user", content: "hi" },
      {
        role: "assistant",
        content: [
          { type: "text", text: "calling" },
          { type: "tool_use", id: "call-1", name: "lookup", input: { q: "x" } },
        ],
      },
      {
        role: "user",
        content: [{ type: "tool_result", tool_use_id: "call-1", content: "result" }],
      },
    ]);
    expect(body.tools).toEqual([
      {
        name: "lookup",
        description: "Lookup",
        input_schema: { type: "object", properties: { q: { type: "string" } } },
      },
    ]);
    const invalidAnthropicParams: Array<Record<string, string>> = [
      { max_tokens: "abc" },
      { max_tokens: "10x" },
      { max_tokens: "-5" },
      { max_tokens: "0" },
      { temperature: "" },
      { top_p: "bad" },
      { top_k: "1.5" },
      { top_k: "0" },
    ];
    for (const params of invalidAnthropicParams) {
      expect(() =>
        provider.buildRequest(
          messages,
          tools,
          new ModelConfig({
            provider: "anthropic",
            model: "claude",
            api_key: "ak",
            params,
          }),
        ),
        JSON.stringify(params),
      ).toThrow(LLMError);
    }

    const response = await provider.complete(messages, tools, model);
    expect(response).toMatchObject({
      content: "hi",
      model: "claude",
      usage: { input_tokens: 5, output_tokens: 6 },
      tool_calls: [{ call_id: "tu1", name: "lookup", arguments_json: '{"q":"x"}' }],
    });

    const streamTransport = new ScriptedTransport();
    streamTransport.push(
      200,
      { "content-type": "text/event-stream" },
      `event: message_start\ndata: ${JSON.stringify({ type: "message_start", message: { model: "claude-s", usage: { input_tokens: 2 } } })}\n\n`,
      `event: content_block_delta\ndata: ${JSON.stringify({ type: "content_block_delta", index: 0, delta: { type: "text_delta", text: "A" } })}\n\n`,
      `event: content_block_start\ndata: ${JSON.stringify({ type: "content_block_start", index: 1, content_block: { type: "tool_use", id: "tu2", name: "lookup" } })}\n\n`,
      `event: content_block_delta\ndata: ${JSON.stringify({ type: "content_block_delta", index: 1, delta: { type: "input_json_delta", partial_json: '{"q":2}' } })}\n\n`,
      `event: message_delta\ndata: ${JSON.stringify({ type: "message_delta", usage: { output_tokens: 3 } })}\n\n`,
      `event: message_stop\ndata: ${JSON.stringify({ type: "message_stop" })}\n\n`,
    );
    const streamedProvider = new AnthropicProvider({ transport: streamTransport, env: {} });
    const deltas: string[] = [];
    const streamed = await streamedProvider.complete([{ role: "user", content: "hi" }], [], model, {
      on_delta: (text) => { deltas.push(text); },
    });
    expect(deltas).toEqual(["A"]);
    expect(streamed).toMatchObject({
      content: "A",
      model: "claude-s",
      usage: { input_tokens: 2, output_tokens: 3 },
      tool_calls: [{ call_id: "tu2", name: "lookup", arguments_json: '{"q":2}' }],
    });
  });

  it("maps HTTP/stream errors", async () => {
    const transport = new ScriptedTransport();
    transport.push(403, { "content-type": "application/json" }, JSON.stringify({ error: { message: "denied", type: "authentication_error" } }));
    const provider = new AnthropicProvider({ transport, env: {} });
    const model = new ModelConfig({ provider: "anthropic", model: "claude", api_key: "ak" });
    await expect(provider.complete([], [], model)).rejects.toMatchObject({
      code: "AUTH_FAILED",
      retryable: false,
      status: 403,
    });
    transport.push(
      200,
      { "content-type": "text/event-stream" },
      `data: ${JSON.stringify({ type: "error", error: { type: "overloaded_error", message: "busy" } })}\n\n`,
    );
    await expect(provider.complete([], [], model)).rejects.toMatchObject({
      code: "PROVIDER_UNAVAILABLE",
      retryable: true,
    });

    const statusCases: Array<[number, string, boolean, unknown?]> = [
      [401, "AUTH_FAILED", false],
      [400, "BAD_REQUEST", false],
      [408, "TIMEOUT", true],
      [429, "RATE_LIMITED", true],
      [500, "BAD_REQUEST", false, { type: "invalid_request_error", message: "bad" }],
    ];
    for (const [status, code, retryable, error] of statusCases) {
      const t = new ScriptedTransport();
      t.push(
        status,
        { "content-type": "application/json" },
        JSON.stringify(error ? { error } : {}),
      );
      const p = new AnthropicProvider({ transport: t, env: {} });
      await expect(p.complete([], [], model), `status ${status}`).rejects.toMatchObject({
        code,
        retryable,
        status,
      });
    }
  });
});

describe("ProviderRouter", () => {
  it("routes anthropic/deepseek/openai and rejects unknown providers", async () => {
    const seen: string[] = [];
    const fake = (name: string) => ({
      async complete() {
        seen.push(name);
        return new LLMResponse({ content: name, model: name });
      },
    });
    const router = new ProviderRouter({ anthropic: fake("a"), openai: fake("o") });
    expect((await router.complete([], [], new ModelConfig({ provider: "anthropic", model: "x" }))).content).toBe("a");
    expect((await router.complete([], [], new ModelConfig({ provider: "deepseek", model: "x" }))).content).toBe("o");
    expect((await router.complete([], [], new ModelConfig({ provider: "openai", model: "x" }))).content).toBe("o");
    await expect(
      router.complete([], [], new ModelConfig({ provider: "unknown", model: "x" })),
    ).rejects.toMatchObject({ code: "BAD_REQUEST", retryable: false });
    expect(seen).toEqual(["a", "o", "o"]);
  });
});
