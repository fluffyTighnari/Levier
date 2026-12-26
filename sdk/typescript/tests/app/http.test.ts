import { afterEach, describe, expect, it, vi } from "vitest";

import {
  FetchTransport,
  HTTPError,
  InvalidArgumentError,
  LevierClient,
  TransportError,
  WaitTimeoutError,
  normalizeRunInput,
  type HttpRequest,
  type HttpResponse,
  type HttpTransport,
} from "levier-app";

class RecordingTransport implements HttpTransport {
  readonly requests: HttpRequest[] = [];
  responses: HttpResponse[] = [];
  fallback: HttpResponse = { status: 200, headers: {}, body: "{}" };

  push(status: number, body: unknown, headers: Record<string, string> = {}): this {
    this.responses.push({ status, headers, body: JSON.stringify(body) });
    return this;
  }

  async send(request: HttpRequest): Promise<HttpResponse> {
    this.requests.push(request);
    return this.responses.shift() ?? this.fallback;
  }
}

function makeClient(transport: RecordingTransport): LevierClient {
  return new LevierClient("http://levier:3520/", "app-1", "mw_secret", transport);
}

describe("App HTTP client", () => {
  it("authenticates, validates app status and updates tools", async () => {
    const transport = new RecordingTransport();
    transport.push(200, { app_id: "app-1", status: "active" });
    transport.push(200, { app_id: "app-1", tools: [] });
    const client = makeClient(transport);
    expect((await client.getApp()).status).toBe("active");
    expect(transport.requests[0]?.headers.Authorization).toBe("Bearer mw_secret");
    expect(transport.requests[0]?.url).toBe("http://levier:3520/api/v1/apps/app-1");

    await client.updateTools("demo", [], { mcpRefs: ["github"] });
    expect(JSON.parse(transport.requests[1]!.body!)).toEqual({
      name: "demo",
      multiagent: false,
      mcp_refs: ["github"],
    });
    await client.updateTools("demo", [{ name: "t1" }]);
    expect(JSON.parse(transport.requests[2]!.body!)).toEqual({
      name: "demo",
      multiagent: false,
      tools: [{ name: "t1" }],
    });
  });

  it("validates ws-token responses and redacts the token", async () => {
    const transport = new RecordingTransport();
    transport.push(200, { ws_url: "/api/v1/ws", ws_token: "secret-token-value", expires_in: 60 });
    const token = await makeClient(transport).createWsToken();
    expect(token.ws_url).toBe("/api/v1/ws");
    expect(token.token.reveal()).toBe("secret-token-value");
    expect(String(token.token)).toBe("***");
    expect(JSON.stringify(token)).not.toContain("secret-token-value");
    expect(token.expires_in).toBe(60);

    for (const bad of [
      { ws_token: "tok", expires_in: 60 },
      { ws_url: "/ws", expires_in: 60 },
      { ws_url: "/ws", ws_token: "tok", expires_in: 0 },
      { ws_url: "/ws", ws_token: "tok", expires_in: "60" },
    ]) {
      const t = new RecordingTransport();
      t.push(200, bad);
      await expect(makeClient(t).createWsToken()).rejects.toMatchObject({ code: "BAD_RESPONSE" });
    }
  });

  it("normalizes and submits runs with idempotency and optional fields", async () => {
    const transport = new RecordingTransport();
    transport.push(202, { run_id: "run-1", status: "queued", session_id: "session-1" });
    const client = makeClient(transport);
    const result = await client.submitRun("hello", {
      runtime: "react1",
      runtimeType: "longterm",
      sessionId: " session-1 ",
      provider: "deepseek",
      model: "deepseek-chat",
      maxSteps: 8,
      runMs: 60000,
      toolMs: 10000,
      idempotencyKey: "idem-1",
      params: { temperature: 0.2 },
    });
    expect(result).toEqual({
      run_id: "run-1",
      status: "queued",
      session_id: "session-1",
    });
    const request = transport.requests[0]!;
    expect(request.headers["Idempotency-Key"]).toBe("idem-1");
    expect(JSON.parse(request.body!)).toEqual({
      params: { max_steps: 8, temperature: 0.2 },
      input: [{ role: "user", content: "hello" }],
      timeouts: { run_ms: 60000, tool_ms: 10000 },
      runtime_name: "react1",
      runtime: "longterm",
      session_id: "session-1",
      model: { provider: "deepseek", model: "deepseek-chat" },
    });

    const emptySession = new RecordingTransport();
    emptySession.push(202, { run_id: "run-2", status: "queued" });
    await makeClient(emptySession).submitRun("hi", { sessionId: "  " });
    expect(JSON.parse(emptySession.requests[0]!.body!)).not.toHaveProperty("session_id");
    expect(emptySession.requests[0]!.headers["Idempotency-Key"]).toBeUndefined();
  });

  it("rejects invalid inputs and non-finite JSON", async () => {
    const client = makeClient(new RecordingTransport());
    await expect(client.submitRun(null, { messages: { role: "user", content: "x" } })).rejects.toBeInstanceOf(
      InvalidArgumentError,
    );
    await expect(client.submitRun("x", { messages: [] })).rejects.toMatchObject({ code: "INVALID_ARGUMENT" });
    await expect(
      client.submitRun("x", { sessionId: 42 as unknown as string }),
    ).rejects.toMatchObject({ code: "INVALID_ARGUMENT" });
    await expect(client.submitRun("x", { params: { bad: Number.NaN } })).rejects.toMatchObject({
      code: "INVALID_ARGUMENT",
    });
    expect(() => normalizeRunInput(null, [])).toThrow(InvalidArgumentError);
    await expect(
      client.submitRun(null, { messages: [{ role: "developer", content: "x" }] }),
    ).rejects.toMatchObject({ code: "INVALID_ARGUMENT" });
    await expect(
      client.submitRun(null, { messages: [{ role: "user", content: "x", tool_call_id: 1 }] }),
    ).rejects.toMatchObject({ code: "INVALID_ARGUMENT" });
    await expect(
      client.submitRun(null, { messages: [{ role: "user", content: "x", tool_calls: "bad" }] }),
    ).rejects.toMatchObject({ code: "INVALID_ARGUMENT" });
    await expect(
      client.submitRun(null, {
        messages: [{ role: "user", content: "x", tool_calls: [{ call_id: "c1" }] }],
      }),
    ).rejects.toMatchObject({ code: "INVALID_ARGUMENT" });
    await expect(
      client.submitRun(null, { messages: [{ role: "user", content: "x", tool_calls: null }] }),
    ).rejects.toMatchObject({ code: "INVALID_ARGUMENT" });
    await expect(
      client.submitRun(null, {
        messages: [{ role: "assistant", content: "", tool_calls: [{ call_id: "c1", name: "" }] }],
      }),
    ).rejects.toMatchObject({ code: "INVALID_ARGUMENT" });
    await expect(
      client.submitRun(null, { messages: [{ role: "tool", content: "x", tool_call_id: null }] }),
    ).rejects.toMatchObject({ code: "INVALID_ARGUMENT" });
  });

  it("preserves structured tool-call history in run input", async () => {
    const transport = new RecordingTransport();
    transport.push(202, { run_id: "run-tool", status: "queued" });
    const client = makeClient(transport);
    await client.submitRun(null, {
      messages: [
        {
          role: "assistant",
          content: "",
          tool_calls: [
            {
              call_id: "call-1",
              name: "lookup",
              arguments_json: '{"q":"x"}',
              invocation_id: "inv-1",
            },
          ],
        },
        { role: "tool", content: "result", tool_call_id: "call-1" },
      ],
    });
    const payload = JSON.parse(transport.requests[0]!.body!);
    expect(payload.input).toEqual([
      {
        role: "assistant",
        content: "",
        tool_calls: [
          {
            call_id: "call-1",
            name: "lookup",
            arguments_json: '{"q":"x"}',
            invocation_id: "inv-1",
          },
        ],
      },
      { role: "tool", content: "result", tool_call_id: "call-1" },
    ]);
  });

  it("maps HTTP error responses and malformed payloads", async () => {
    const transport = new RecordingTransport();
    transport.push(409, {
      error: {
        code: "SESSION_ACTIVE",
        message: "session has active runs",
        retryable: false,
        request_id: "req-9",
        details: { active: 1 },
      },
    });
    await expect(makeClient(transport).closeSession("session-1")).rejects.toMatchObject({
      status: 409,
      code: "SESSION_ACTIVE",
      message: "session has active runs",
      retryable: false,
      request_id: "req-9",
      details: { active: 1 },
    });

    const badJson = new RecordingTransport();
    badJson.fallback = { status: 200, headers: {}, body: "not json" };
    await expect(makeClient(badJson).getApp()).rejects.toMatchObject({ code: "BAD_RESPONSE" });

    const badError = new RecordingTransport();
    badError.fallback = { status: 500, headers: {}, body: "oops" };
    await expect(makeClient(badError).getApp()).rejects.toMatchObject({
      status: 500,
      code: "HTTP_ERROR",
      retryable: false,
    });
  });

  it("polls waitRun and raises WaitTimeoutError with canonical fields", async () => {
    const transport = new RecordingTransport();
    transport.fallback = {
      status: 200,
      headers: {},
      body: JSON.stringify({ run_id: "run-1", status: "running" }),
    };
    await expect(
      makeClient(transport).waitRun("run-1", { timeout: 0.02, interval: 0.001 }),
    ).rejects.toMatchObject({
      name: "WaitTimeoutError",
      code: "TRANSPORT_ERROR",
      retryable: true,
      run_id: "run-1",
    });
    try {
      await makeClient(transport).waitRun("run-1", { timeout: 0.005, interval: 0.001 });
    } catch (error) {
      expect(error).toBeInstanceOf(WaitTimeoutError);
    }
    await expect(makeClient(transport).waitRun("run-1", { timeout: 0 })).rejects.toMatchObject({
      code: "INVALID_ARGUMENT",
    });
  });

  it("validates and builds event/session query parameters", async () => {
    const transport = new RecordingTransport();
    transport.push(200, { events: [{ event_type: "RUN_STATUS" }, "bad"], caught_up: true });
    const client = makeClient(transport);
    const events = await client.getEvents("run-1", { afterAttempt: 0, afterSeq: 10, limit: 50 });
    expect(events).toEqual([{ event_type: "RUN_STATUS" }]);
    expect(transport.requests[0]?.url).toBe(
      "http://levier:3520/api/v1/runs/run-1/events?after_attempt=0&after_seq=10&limit=50",
    );

    await expect(client.listEvents("run-1", { afterSeq: -1 })).rejects.toMatchObject({
      code: "INVALID_ARGUMENT",
    });
    await expect(client.listEvents("run-1", { limit: 0 })).rejects.toMatchObject({
      code: "INVALID_ARGUMENT",
    });
    await expect(client.listEvents("run-1", { limit: 1001 })).rejects.toMatchObject({
      code: "INVALID_ARGUMENT",
    });
    await expect(client.listEvents("run-1", { afterAttempt: 1.5 })).rejects.toMatchObject({
      code: "INVALID_ARGUMENT",
    });

    transport.push(200, { sessions: [{ session_id: "s1" }, 7] });
    expect(await client.listSessions({ limit: 10 })).toEqual([{ session_id: "s1" }]);
    expect(transport.requests.at(-1)?.url).toBe("http://levier:3520/api/v1/sessions?limit=10");
  });

  it("supports cancel and resume request semantics", async () => {
    const transport = new RecordingTransport();
    transport.push(200, { status: "cancelled" });
    transport.push(200, { status: "queued" });
    transport.push(200, { status: "queued" });
    const client = makeClient(transport);
    await client.cancelRun("run-1");
    expect(transport.requests[0]?.method).toBe("POST");
    expect(transport.requests[0]?.url).toBe("http://levier:3520/api/v1/runs/run-1/cancel");
    await client.resumeRun("run-1", { answer: "yes" });
    expect(JSON.parse(transport.requests[1]!.body!)).toEqual({ resume: { answer: "yes" } });
    await client.resumeRun("run-1");
    expect(transport.requests[2]?.body).toBeUndefined();
  });

  it("validates 202 responses and model provider payloads", async () => {
    const badStatus = new RecordingTransport();
    badStatus.push(200, { run_id: "run-1", status: "queued" });
    await expect(makeClient(badStatus).submitRun("hi")).rejects.toMatchObject({
      status: 200,
      code: "HTTP_ERROR",
    });
    for (const body of [
      { status: "queued" },
      { run_id: "   ", status: "queued" },
      { run_id: "run-1" },
      { run_id: "run-1", status: "  " },
    ]) {
      const transport = new RecordingTransport();
      transport.push(202, body);
      await expect(makeClient(transport).submitRun("hi")).rejects.toMatchObject({
        code: "BAD_RESPONSE",
      });
    }

    const providers = new RecordingTransport();
    providers.push(200, { providers: [{ name: "deepseek" }, null, ["x"]] });
    expect(await makeClient(providers).listModelProviders()).toEqual([{ name: "deepseek" }]);
    const invalidProviders = new RecordingTransport();
    invalidProviders.push(200, { providers: {} });
    await expect(makeClient(invalidProviders).listModelProviders()).rejects.toMatchObject({
      code: "BAD_RESPONSE",
    });
  });

  it("implements session client methods and rotate close semantics", async () => {
    const transport = new RecordingTransport();
    transport.push(200, { session_id: "s1", status: "active" });
    transport.push(200, { events: [{ event_type: "RUN_STATUS" }, 3], caught_up: true });
    transport.push(200, { session_id: "s1", status: "expired" });
    const client = makeClient(transport);
    expect(await client.getSession(" s1 ")).toEqual({ session_id: "s1", status: "active" });
    expect(await client.getSessionEvents("s1", { afterAttempt: 1, afterSeq: 2, limit: 50 })).toEqual([
      { event_type: "RUN_STATUS" },
    ]);
    expect(transport.requests[1]?.url).toBe(
      "http://levier:3520/api/v1/sessions/s1/events?after_attempt=1&after_seq=2&limit=50",
    );
    await expect(client.getSession("  ")).rejects.toMatchObject({ code: "INVALID_ARGUMENT" });
    await expect(client.getSession(7 as unknown as string)).rejects.toMatchObject({ code: "INVALID_ARGUMENT" });

    const fresh = await client.rotateSession(" s1 ");
    expect(fresh).toMatch(/^[0-9a-f]{32}$/);
    expect(fresh).not.toBe("s1");
    expect(transport.requests.at(-1)?.url).toBe("http://levier:3520/api/v1/sessions/s1/close");

    const before = transport.requests.length;
    const fresh2 = await client.rotateSession("s1", false);
    expect(fresh2).toMatch(/^[0-9a-f]{32}$/);
    expect(transport.requests.length).toBe(before);

    transport.push(409, {
      error: { code: "SESSION_ACTIVE", message: "active", retryable: false },
    });
    await expect(client.rotateSession("s1", true)).rejects.toMatchObject({ code: "SESSION_ACTIVE" });
  });
});

describe("FetchTransport error mapping", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("maps network failures to canonical TransportError", async () => {
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new Error("network down")));
    const transport = new FetchTransport(1);
    await expect(transport.send({ method: "GET", url: "http://x", headers: {} })).rejects.toMatchObject({
      name: "TransportError",
      code: "TRANSPORT_ERROR",
      retryable: true,
      message: "network down",
    });
    try {
      await transport.send({ method: "GET", url: "http://x", headers: {} });
    } catch (error) {
      expect(error).toBeInstanceOf(TransportError);
    }
  });

  it("maps aborted timeout to canonical TransportError", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn((_input: unknown, init?: { signal?: AbortSignal }) => {
        return new Promise((_resolve, reject) => {
          init?.signal?.addEventListener("abort", () => reject(new Error("aborted")));
        });
      }),
    );
    const transport = new FetchTransport(0.01);
    await expect(transport.send({ method: "GET", url: "http://x", headers: {} })).rejects.toMatchObject({
      code: "TRANSPORT_ERROR",
      retryable: true,
      message: "request timed out after 0.01s",
    });
  });
});
