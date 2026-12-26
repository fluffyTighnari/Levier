import { describe, expect, it } from "vitest";

import {
  AppInactiveError,
  Credentials,
  CredentialsError,
  InvalidArgumentError,
  LevierApp,
  Secret,
  ToolExecutionError,
  TransportError,
  helloMessage,
  type HttpResponse,
  type HttpRequest,
  type HttpTransport,
} from "levier-app";
import { FakeAppHttp, FakeWebSocket, waitFor } from "../helpers/fakes.js";

function makeCredentials(): Credentials {
  return new Credentials({
    app_id: "app-1",
    app_name: "demo",
    api_key: new Secret("mw_secret"),
    server: "http://levier:3520",
  });
}

function makeFactory(): { sockets: FakeWebSocket[]; factory: (url: string) => FakeWebSocket } {
  const sockets: FakeWebSocket[] = [];
  return {
    sockets,
    factory: (url: string) => {
      const ws = new FakeWebSocket(url);
      sockets.push(ws);
      return ws;
    },
  };
}

function makeApp(
  options: {
    http?: FakeAppHttp;
    sockets?: FakeWebSocket[];
    onEvent?: (message: Record<string, unknown>) => void;
  } = {},
) {
  const http = options.http ?? new FakeAppHttp();
  const { sockets, factory } = options.sockets
    ? { sockets: options.sockets, factory: (url: string) => new FakeWebSocket(url) }
    : makeFactory();
  const app = new LevierApp(makeCredentials(), {
    environ: {},
    transport: http,
    webSocketFactory: options.sockets
      ? (url: string) => {
          const ws = new FakeWebSocket(url);
          sockets.push(ws);
          return ws;
        }
      : factory,
    onEvent: options.onEvent,
    logger: {},
  });
  return { app, http, sockets };
}

describe("LevierApp construction and tools", () => {
  it("checks LEVIER_APP_ID against credentials app_id and parses mcp refs", () => {
    expect(
      () =>
        new LevierApp(makeCredentials(), {
          environ: { LEVIER_APP_ID: "other-app" },
        }),
    ).toThrow(CredentialsError);

    const http = new FakeAppHttp();
    const app = new LevierApp(makeCredentials(), {
      environ: {},
      transport: http,
      mcpRefs: [" github ", "e2e", "github", ""],
      logger: {},
    });
    app.registerTool("echo", (args) => args, { description: "Echo" });
    expect(app.toolsManifest()).toEqual([
      {
        name: "echo",
        description: "Echo",
        schema: { type: "object", properties: {}, additionalProperties: false },
        timeout_ms: 10000,
      },
    ]);
  });

  it("validates tool declarations", () => {
    const { app } = makeApp();
    expect(() => app.tool("   ")).toThrow(InvalidArgumentError);
    expect(() => app.tool("bad", { timeout_ms: 0 })).toThrow(InvalidArgumentError);
    expect(() => app.tool("bad", { timeout_ms: 1.5 })).toThrow(InvalidArgumentError);
    expect(() => app.tool("bad", { schema: { x: Number.NaN } })).toThrow(InvalidArgumentError);
    expect(() => app.tool("bad", { schema: null as unknown as Record<string, unknown> })).toThrow(
      InvalidArgumentError,
    );
    app.tool("unique", { description: "first" })(() => ({}));
    expect(() => app.tool("unique")).toThrow(/already registered/);
  });

  it("builds hello messages with runner/spec/resume cursor", () => {
    const hello = helloMessage(
      { run_id: "run-1", last_attempt: 2, last_seq: 9 },
      [{ name: "echo" }],
      { LEVIER_RUNNER_ID: "runner-1", LEVIER_SPEC_NAME: "spec-1" },
    );
    expect(hello).toMatchObject({
      type: "hello",
      protocol: 2,
      protocol_version: 2,
      client: "levier-app-typescript",
      version: "1.0.0",
      runner_id: "runner-1",
      spec_name: "spec-1",
      resume_cursor: { run_id: "run-1", last_attempt: 2, last_seq: 9 },
      tools: [{ name: "echo" }],
    });
    expect(hello.capabilities).toEqual([
      "tool_call_v2",
      "tool_progress",
      "tool_cancel",
      "idempotent_result",
      "resume_cursor",
    ]);
  });
});

describe("LevierApp serve lifecycle", () => {
  it("connects, serves tool calls, handles errors/progress and stops", async () => {
    const http = new FakeAppHttp();
    const sockets: FakeWebSocket[] = [];
    const events: Array<Record<string, unknown>> = [];
    const app = new LevierApp(makeCredentials(), {
      environ: {},
      transport: http,
      mcpRefs: ["github"],
      webSocketFactory: (url) => {
        const ws = new FakeWebSocket(url);
        sockets.push(ws);
        return ws;
      },
      onEvent: (message) => events.push(message),
      logger: {},
    });

    app.registerTool("echo", (args) => ({ echo: args }), { description: "Echo" });
    app.registerTool("async_echo", async (args) => ({ async: args }));
    app.registerTool("fail", () => {
      throw new Error("boom");
    });
    app.registerTool("custom_error", () => {
      throw new ToolExecutionError("CUSTOM_ERROR", "bad", true);
    });
    app.registerTool("not_json", () => Number.NaN);
    app.registerTool("progress_tool", () => {
      const call = app.currentCall();
      const sent = app.progress({ phase: "working" });
      return {
        invocation_id: call?.invocation_id ?? "",
        run_id: call?.run_id ?? "",
        correlation_id: call?.correlation_id ?? "",
        sent,
        cancelled: app.cancelled,
      };
    });
    let resolveSlow: ((value: unknown) => void) | undefined;
    app.registerTool("slow", () => new Promise((resolve) => {
      resolveSlow = resolve;
    }));

    const servePromise = app.serve({
      handleSignals: false,
      pingInterval: 5,
      reconnectInitial: 0.001,
      reconnectMax: 0.002,
    });
    await waitFor(() => sockets.length === 1 && sockets[0]!.sent.some((m) => m.type === "hello"));
    const ws = sockets[0]!;
    expect(ws.url).toContain("ws://levier:3520/api/v1/ws?app_id=app-1&token=ws-secret-token");
    const hello = ws.sent.find((m) => m.type === "hello")!;
    expect(hello).toMatchObject({
      protocol: 2,
      protocol_version: 2,
      client: "levier-app-typescript",
      capabilities: ["tool_call_v2", "tool_progress", "tool_cancel", "idempotent_result", "resume_cursor"],
    });
    expect((hello.tools as Array<Record<string, unknown>>).map((t) => t.name)).toEqual([
      "echo",
      "async_echo",
      "fail",
      "custom_error",
      "not_json",
      "progress_tool",
      "slow",
    ]);
    expect(http.requests.map((r) => `${r.method} ${new URL(r.url).pathname}`)).toEqual([
      "GET /api/v1/apps/app-1",
      "POST /api/v1/apps",
      "POST /api/v1/ws-token",
    ]);
    const registerBody = JSON.parse(http.requests[1]!.body!) as Record<string, unknown>;
    expect(registerBody.mcp_refs).toEqual(["github"]);
    expect((registerBody.tools as unknown[]).length).toBe(7);

    ws.emit({
      type: "hello_ack",
      protocol: 2,
      connection_id: "conn-1",
      capabilities: ["tool_call_v2"],
      heartbeat_interval_ms: "20000",
    });
    await expect(app.waitConnected(1)).resolves.toBe(true);
    expect(app.protocolVersion).toBe(2);
    expect(app.connectionId).toBe("conn-1");
    expect([...app.serverCapabilities]).toEqual(["tool_call_v2"]);
    expect(app.heartbeatIntervalMs).toBe(20000);
    ws.emit({ type: "ping" });
    await waitFor(() => ws.sent.some((m) => m.type === "pong"));
    expect(ws.sent.find((m) => m.type === "pong")).toEqual({ type: "pong" });

    ws.emit({
      type: "local_tool_call",
      msg_id: "m-1",
      invocation_id: "inv-1",
      run_id: "run-1",
      tool_name: "echo",
      arguments_json: '{"x":1}',
      timeout_ms: 1000,
    });
    await waitFor(() => ws.sent.some((m) => m.invocation_id === "inv-1"));
    expect(ws.sent.find((m) => m.invocation_id === "inv-1")).toEqual({
      type: "local_tool_result",
      correlation_id: "m-1",
      invocation_id: "inv-1",
      run_id: "run-1",
      ok: true,
      result_json: '{"echo":{"x":1}}',
      idempotent: true,
    });

    ws.emit({
      type: "local_tool_call",
      msg_id: "m-2",
      invocation_id: "inv-2",
      run_id: "run-1",
      tool_name: "async_echo",
      arguments_json: '{"y":2}',
      timeout_ms: 1000,
    });
    await waitFor(() => ws.sent.some((m) => m.invocation_id === "inv-2"));
    expect(ws.sent.find((m) => m.invocation_id === "inv-2")).toMatchObject({
      ok: true,
      result_json: '{"async":{"y":2}}',
    });

    const callCases: Array<[string, string, string]> = [
      ["unknown", '{}', "TOOL_NOT_FOUND"],
      ["echo", "{bad", "TOOL_EXEC_ERROR"],
      ["fail", "{}", "TOOL_EXEC_ERROR"],
      ["custom_error", "{}", "CUSTOM_ERROR"],
      ["not_json", "{}", "TOOL_EXEC_ERROR"],
    ];
    for (const [index, [name, args, expectedCode]] of callCases.entries()) {
      const invocationId = `inv-err-${index}`;
      ws.emit({
        type: "local_tool_call",
        msg_id: `m-err-${index}`,
        invocation_id: invocationId,
        run_id: "run-1",
        tool_name: name,
        arguments_json: args,
        timeout_ms: 1000,
      });
      await waitFor(() => ws.sent.some((m) => m.invocation_id === invocationId));
      const result = ws.sent.find((m) => m.invocation_id === invocationId)!;
      expect(result.ok).toBe(false);
      expect(result.idempotent).toBe(true);
      expect((result.error as Record<string, unknown>).code).toBe(expectedCode);
      if (name === "custom_error") {
        expect((result.error as Record<string, unknown>).retryable).toBe(true);
      }
    }

    ws.emit({
      type: "local_tool_call",
      msg_id: "m-progress",
      invocation_id: "inv-progress",
      run_id: "run-1",
      tool_name: "progress_tool",
      arguments_json: "{}",
      timeout_ms: 1000,
    });
    await waitFor(() => ws.sent.some((m) => m.invocation_id === "inv-progress" && m.type === "local_tool_result"));
    expect(ws.sent.find((m) => m.type === "local_tool_progress")).toEqual({
      type: "local_tool_progress",
      correlation_id: "m-progress",
      invocation_id: "inv-progress",
      run_id: "run-1",
      progress_json: '{"phase":"working"}',
    });
    const progressResult = ws.sent.find(
      (m) => m.invocation_id === "inv-progress" && m.type === "local_tool_result",
    )!;
    expect(JSON.parse(String(progressResult.result_json))).toEqual({
      invocation_id: "inv-progress",
      run_id: "run-1",
      correlation_id: "m-progress",
      sent: true,
      cancelled: false,
    });

    ws.emit({
      type: "local_tool_call",
      msg_id: "m-slow",
      invocation_id: "inv-slow",
      run_id: "run-1",
      tool_name: "slow",
      arguments_json: "{}",
      timeout_ms: 1000,
    });
    ws.emit({
      type: "local_tool_call",
      msg_id: "m-slow-dup",
      invocation_id: "inv-slow",
      run_id: "run-1",
      tool_name: "slow",
      arguments_json: "{}",
      timeout_ms: 1000,
    });
    await new Promise((resolve) => setTimeout(resolve, 10));
    expect(ws.sent.filter((m) => m.invocation_id === "inv-slow" && m.type === "local_tool_result")).toHaveLength(0);
    resolveSlow?.({ done: true });
    await waitFor(() => ws.sent.some((m) => m.invocation_id === "inv-slow" && m.type === "local_tool_result"));
    expect(
      ws.sent.filter((m) => m.invocation_id === "inv-slow" && m.type === "local_tool_result"),
    ).toHaveLength(1);

    // Event callback receives event/run_completed but not hello_ack/ping.
    ws.emit({
      type: "event",
      run_id: "run-1",
      attempt: 1,
      seq: 1,
      source: "daemon",
      event_type: "RUN_STARTED",
      data: {},
      ts_ms: 1,
    });
    ws.emit({ type: "run_completed", run_id: "run-1", status: "completed", attempt: 1 });
    await waitFor(() => events.length === 2);
    expect(events.map((e) => e.type)).toEqual(["event", "run_completed"]);

    app.stop();
    await expect(servePromise).resolves.toBe(0);
    expect(ws.closed).toBe(true);
  });

  it("does not block the read loop while a slow async handler is in flight", async () => {
    const { app, sockets } = makeApp();
    let releaseSlow: ((value: unknown) => void) | undefined;
    app.registerTool("slow", () => new Promise((resolve) => {
      releaseSlow = resolve;
    }));
    app.registerTool("quick", () => ({ ok: true }));
    const servePromise = app.serve({ handleSignals: false, pingInterval: 5 });
    await waitFor(() => sockets.length === 1 && sockets[0]!.sent.some((m) => m.type === "hello"));
    const ws = sockets[0]!;
    ws.emit({ type: "hello_ack", protocol: 2 });
    ws.emit({
      type: "local_tool_call",
      msg_id: "slow-msg",
      invocation_id: "slow-inv",
      tool_name: "slow",
      arguments_json: "{}",
      timeout_ms: 1000,
    });
    ws.emit({
      type: "local_tool_call",
      msg_id: "quick-msg",
      invocation_id: "quick-inv",
      tool_name: "quick",
      arguments_json: "{}",
      timeout_ms: 1000,
    });
    await waitFor(() => ws.sent.some((m) => m.invocation_id === "quick-inv"));
    expect(ws.sent.some((m) => m.invocation_id === "slow-inv")).toBe(false);
    ws.emit({ type: "ping" });
    await waitFor(() => ws.sent.some((m) => m.type === "pong"));
    releaseSlow?.({ done: true });
    await waitFor(() => ws.sent.some((m) => m.invocation_id === "slow-inv"));
    app.stop();
    await expect(servePromise).resolves.toBe(0);
  });

  it("stops after maxCalls and waits for in-flight results", async () => {
    const { app, sockets } = makeApp();
    app.registerTool("quick", async () => ({ ok: true }));
    const servePromise = app.serve({ handleSignals: false, maxCalls: 2, pingInterval: 5 });
    await waitFor(() => sockets.length === 1 && sockets[0]!.sent.some((m) => m.type === "hello"));
    const ws = sockets[0]!;
    ws.emit({ type: "hello_ack", protocol: 2 });
    for (const index of [1, 2]) {
      ws.emit({
        type: "local_tool_call",
        msg_id: `max-${index}`,
        invocation_id: `inv-max-${index}`,
        run_id: "run-1",
        tool_name: "quick",
        arguments_json: "{}",
        timeout_ms: 1000,
      });
    }
    await expect(servePromise).resolves.toBe(0);
    expect(ws.sent.filter((m) => m.type === "local_tool_result")).toHaveLength(2);
  });

  it("supports start/close/restart with background hello_ack", async () => {
    const http = new FakeAppHttp();
    const sockets: FakeWebSocket[] = [];
    const app = new LevierApp(makeCredentials(), {
      environ: {},
      transport: http,
      webSocketFactory: (url) => {
        const ws = new FakeWebSocket(url, { autoAck: true });
        sockets.push(ws);
        return ws;
      },
      logger: {},
    });
    await app.start(1);
    await expect(app.waitConnected(1)).resolves.toBe(true);
    expect(sockets).toHaveLength(1);
    await app.close();
    expect(sockets[0]!.closed).toBe(true);
    await expect(app.waitConnected(0.01)).resolves.toBe(false);

    await app.start(1);
    expect(sockets).toHaveLength(2);
    await app.close();
    expect(sockets[1]!.closed).toBe(true);
  });

  it("reconnects with resume cursor and re-subscribes after hello_ack", async () => {
    const { app, sockets } = makeApp();
    app.registerTool("echo", (args) => args);
    const events: Array<Record<string, unknown>> = [];
    (app as unknown as { onEvent?: (m: Record<string, unknown>) => void }).onEvent = (m) => events.push(m);
    const servePromise = app.serve({
      handleSignals: false,
      pingInterval: 5,
      reconnectInitial: 0.001,
      reconnectMax: 0.002,
    });
    await waitFor(() => sockets.length === 1 && sockets[0]!.sent.some((m) => m.type === "hello"));
    const ws1 = sockets[0]!;
    ws1.emit({ type: "hello_ack", protocol: 2 });
    await app.waitConnected(1);
    expect(app.subscribeRun("run-1")).toBe(true);
    expect(ws1.sent.at(-1)).toMatchObject({ type: "subscribe", run_id: "run-1", last_attempt: 0, last_seq: 0 });
    ws1.emit({
      type: "event",
      run_id: "run-1",
      attempt: 2,
      seq: 7,
      source: "daemon",
      event_type: "MESSAGE_COMPLETED",
      data: {},
      ts_ms: 1,
    });
    ws1.serverClose();
    await waitFor(() => sockets.length === 2 && sockets[1]!.sent.some((m) => m.type === "hello"));
    const ws2 = sockets[1]!;
    expect(ws2.sent.find((m) => m.type === "hello")).toMatchObject({
      resume_cursor: { run_id: "run-1", last_attempt: 2, last_seq: 7 },
    });
    ws2.emit({ type: "hello_ack", protocol: 2 });
    await waitFor(() => ws2.sent.some((m) => m.type === "subscribe"));
    expect(ws2.sent.find((m) => m.type === "subscribe")).toMatchObject({
      type: "subscribe",
      run_id: "run-1",
      last_attempt: 2,
      last_seq: 7,
    });
    ws2.emit({ type: "run_completed", run_id: "run-1", status: "completed", attempt: 2 });
    ws2.serverClose();
    await waitFor(() => sockets.length === 3 && sockets[2]!.sent.some((m) => m.type === "hello"));
    expect(sockets[2]!.sent.find((m) => m.type === "hello")).not.toHaveProperty("resume_cursor");
    app.stop();
    await expect(servePromise).resolves.toBe(0);
  });

  it("returns fatal setup exit codes without retrying", async () => {
    const inactiveHttp = new FakeAppHttp();
    inactiveHttp.route("GET", "/api/v1/apps/app-1", () => ({
      status: 200,
      body: { app_id: "app-1", status: "inactive" },
    }));
    const inactive = new LevierApp(makeCredentials(), {
      environ: {},
      transport: inactiveHttp,
      webSocketFactory: (url) => new FakeWebSocket(url),
      logger: {},
    });
    await expect(inactive.serve({ handleSignals: false })).resolves.toBe(5);

    const unauthorizedHttp = new FakeAppHttp();
    unauthorizedHttp.route("GET", "/api/v1/apps/app-1", () => ({
      status: 401,
      body: { error: { code: "UNAUTHORIZED", message: "bad key", retryable: false } },
    }));
    const unauthorized = new LevierApp(makeCredentials(), {
      environ: {},
      transport: unauthorizedHttp,
      webSocketFactory: (url) => new FakeWebSocket(url),
      logger: {},
    });
    await expect(unauthorized.serve({ handleSignals: false })).resolves.toBe(3);

    const brokenTransport: HttpTransport = {
      async send(_request: HttpRequest): Promise<HttpResponse> {
        throw new TransportError("offline");
      },
    };
    const unreachable = new LevierApp(makeCredentials(), {
      environ: {},
      transport: brokenTransport,
      webSocketFactory: (url) => new FakeWebSocket(url),
      logger: {},
    });
    await expect(unreachable.serve({ handleSignals: false })).resolves.toBe(4);
  });

  it("exits after idle timeout when no tool calls are active", async () => {
    const { app, sockets } = makeApp();
    app.registerTool("echo", (args) => args);
    const servePromise = app.serve({
      handleSignals: false,
      idleTimeout: 0.03,
      pingInterval: 0,
    });
    await waitFor(() => sockets.length === 1 && sockets[0]!.sent.some((m) => m.type === "hello"));
    sockets[0]!.emit({ type: "hello_ack", protocol: 2 });
    await expect(servePromise).resolves.toBe(0);
  });

  it("maps 400/403/404/409 HTTP setup failures to fatal exit codes", async () => {
    const cases: Array<[number, number]> = [
      [400, 2],
      [403, 3],
      [404, 2],
      [409, 5],
    ];
    for (const [status, expectedExit] of cases) {
      const http = new FakeAppHttp();
      http.route("GET", "/api/v1/apps/app-1", () => ({
        status,
        body: { error: { code: "DENIED", message: "no", retryable: false } },
      }));
      let sockets = 0;
      const app = new LevierApp(makeCredentials(), {
        environ: {},
        transport: http,
        webSocketFactory: (url) => {
          sockets += 1;
          return new FakeWebSocket(url);
        },
        logger: {},
      });
      await expect(app.serve({ handleSignals: false }), `status ${status}`).resolves.toBe(expectedExit);
      expect(sockets).toBe(0);
    }
  });

  it("rejects start on AppInactiveError and leaves no running loop", async () => {
    const http = new FakeAppHttp();
    http.route("GET", "/api/v1/apps/app-1", () => ({
      status: 200,
      body: { app_id: "app-1", status: "suspended" },
    }));
    const app = new LevierApp(makeCredentials(), {
      environ: {},
      transport: http,
      webSocketFactory: (url) => new FakeWebSocket(url),
      logger: {},
    });
    await expect(app.start(1)).rejects.toBeInstanceOf(AppInactiveError);
  });
});
