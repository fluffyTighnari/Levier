import { describe, expect, it } from "vitest";

import {
  Credentials,
  LevierApp,
  Secret,
  ToolExecutionError,
} from "levier-app";
import { FakeAppHttp, FakeWebSocket, waitFor } from "../helpers/fakes.js";

class ToggleFailWebSocket extends FakeWebSocket {
  failSends = false;

  override send(data: string): void {
    if (this.failSends) throw new Error("simulated socket failure");
    super.send(data);
  }
}

function makeCredentials(): Credentials {
  return new Credentials({
    app_id: "app-1",
    app_name: "demo",
    api_key: new Secret("mw_secret"),
    server: "http://levier:3520",
  });
}

function makeApp(
  options: {
    workerPoolSize?: number;
    idempotencyTtlMs?: number;
    idempotencyMaxEntries?: number;
    failSocket?: boolean;
  } = {},
) {
  const http = new FakeAppHttp();
  const sockets: FakeWebSocket[] = [];
  const app = new LevierApp(makeCredentials(), {
    environ: {},
    transport: http,
    webSocketFactory: (url: string) => {
      const ws = options.failSocket ? new ToggleFailWebSocket(url) : new FakeWebSocket(url);
      sockets.push(ws);
      return ws;
    },
    logger: {},
    workerPoolSize: options.workerPoolSize,
    idempotencyTtlMs: options.idempotencyTtlMs,
    idempotencyMaxEntries: options.idempotencyMaxEntries,
  });
  return { app, http, sockets };
}

function helloAck(ws: FakeWebSocket): void {
  ws.emit({
    type: "hello_ack",
    protocol: 2,
    connection_id: "conn-1",
    capabilities: ["tool_call_v2"],
    heartbeat_interval_ms: 20000,
  });
}

function results(ws: FakeWebSocket, invocationId?: string): Array<Record<string, unknown>> {
  return ws.sent.filter(
    (message) =>
      message.type === "local_tool_result" &&
      (invocationId === undefined || message.invocation_id === invocationId),
  );
}

describe("App B2 worker execution, deadlines and idempotency", () => {
  it("runs worker sync tools without blocking ping, quick tools or progress", async () => {
    const { app, sockets } = makeApp({ workerPoolSize: 2 });
    app.registerTool(
      "block",
      (_args, ctx) => {
        ctx?.progress({ phase: "start" });
        const end = Date.now() + 180;
        while (Date.now() < end) {
          // busy wait in worker
        }
        return { done: true };
      },
      { execution: "worker" },
    );
    app.registerTool("quick", () => ({ ok: true }));
    const serve = app.serve({ handleSignals: false, pingInterval: 5 });
    await waitFor(() => sockets.length === 1 && sockets[0]!.sent.some((m) => m.type === "hello"));
    const ws = sockets[0]!;
    helloAck(ws);
    ws.emit({
      type: "local_tool_call",
      msg_id: "m-block",
      invocation_id: "inv-block",
      run_id: "run-1",
      tool_name: "block",
      arguments_json: "{}",
    });
    await waitFor(() =>
      ws.sent.some((m) => m.type === "local_tool_progress" && m.invocation_id === "inv-block"),
    );
    ws.emit({ type: "ping" });
    ws.emit({
      type: "local_tool_call",
      msg_id: "m-quick",
      invocation_id: "inv-quick",
      run_id: "run-1",
      tool_name: "quick",
      arguments_json: "{}",
    });
    await waitFor(() => ws.sent.some((m) => m.type === "pong"));
    await waitFor(() => results(ws, "inv-quick").length === 1);
    const quickIndex = ws.sent.findIndex((m) => m.invocation_id === "inv-quick" && m.type === "local_tool_result");
    const blockResultIndex = ws.sent.findIndex(
      (m) => m.invocation_id === "inv-block" && m.type === "local_tool_result",
    );
    expect(blockResultIndex).toBe(-1);
    expect(quickIndex).toBeGreaterThan(-1);
    await waitFor(() => results(ws, "inv-block").length === 1);
    expect(JSON.parse(String(results(ws, "inv-block")[0]!.result_json))).toEqual({ done: true });
    expect(ws.sent.some((m) => m.type === "local_tool_progress" && m.invocation_id === "inv-block")).toBe(true);
    await app.close();
    await serve;
  });

  it("cancels a blocked worker and emits a single TOOL_CANCELLED", async () => {
    const { app, sockets } = makeApp({ workerPoolSize: 1 });
    app.registerTool(
      "forever",
      () => {
        const end = Date.now() + 2000;
        while (Date.now() < end) {
          // block worker
        }
        return { late: true };
      },
      { execution: "worker" },
    );
    const serve = app.serve({ handleSignals: false });
    await waitFor(() => sockets.length === 1 && sockets[0]!.sent.some((m) => m.type === "hello"));
    const ws = sockets[0]!;
    helloAck(ws);
    ws.emit({
      type: "local_tool_call",
      msg_id: "m-forever",
      invocation_id: "inv-forever",
      run_id: "run-1",
      tool_name: "forever",
      arguments_json: "{}",
    });
    await new Promise((resolve) => setTimeout(resolve, 30));
    const started = Date.now();
    ws.emit({ type: "cancel", invocation_id: "inv-forever", reason: "test" });
    await waitFor(() => results(ws, "inv-forever").length === 1);
    expect(Date.now() - started).toBeLessThan(1000);
    expect(results(ws, "inv-forever")[0]).toMatchObject({
      ok: false,
      error: { code: "TOOL_CANCELLED", retryable: false },
    });
    await new Promise((resolve) => setTimeout(resolve, 100));
    expect(results(ws, "inv-forever")).toHaveLength(1);
    await app.close();
    await serve;
  });

  it("enforces deadline_ms as TOOL_TIMEOUT and ignores late results", async () => {
    const { app, sockets } = makeApp();
    let releases = 0;
    app.registerTool("slow", () => {
      releases += 1;
      return new Promise((resolve) => setTimeout(() => resolve({ late: true }), 120));
    });
    const serve = app.serve({ handleSignals: false });
    await waitFor(() => sockets.length === 1 && sockets[0]!.sent.some((m) => m.type === "hello"));
    const ws = sockets[0]!;
    helloAck(ws);
    ws.emit({
      type: "local_tool_call",
      msg_id: "m-slow",
      invocation_id: "inv-slow",
      run_id: "run-1",
      tool_name: "slow",
      arguments_json: "{}",
      deadline_ms: 20,
    });
    await waitFor(() => results(ws, "inv-slow").length === 1);
    expect(results(ws, "inv-slow")[0]).toMatchObject({
      ok: false,
      error: { code: "TOOL_TIMEOUT", retryable: true },
    });
    await new Promise((resolve) => setTimeout(resolve, 180));
    expect(releases).toBe(1);
    expect(results(ws, "inv-slow")).toHaveLength(1);
    await app.close();
    await serve;
  });

  it("replays completed invocation results across reconnect and does not re-run the handler", async () => {
    const { app, sockets } = makeApp();
    let calls = 0;
    app.registerTool("count", () => {
      calls += 1;
      return { calls };
    });
    const serve = app.serve({ handleSignals: false, reconnectInitial: 0.01, reconnectMax: 0.05 });
    await waitFor(() => sockets.length === 1 && sockets[0]!.sent.some((m) => m.type === "hello"));
    const first = sockets[0]!;
    helloAck(first);
    first.emit({
      type: "local_tool_call",
      msg_id: "m1",
      invocation_id: "inv-count",
      run_id: "run-1",
      tool_name: "count",
      arguments_json: "{}",
    });
    await waitFor(() => results(first, "inv-count").length === 1);
    expect(JSON.parse(String(results(first, "inv-count")[0]!.result_json))).toEqual({ calls: 1 });
    first.serverClose();
    await waitFor(() => sockets.length === 2 && sockets[1]!.sent.some((m) => m.type === "hello"));
    const second = sockets[1]!;
    helloAck(second);
    second.emit({
      type: "local_tool_call",
      msg_id: "m2",
      invocation_id: "inv-count",
      run_id: "run-2",
      tool_name: "count",
      arguments_json: "{}",
    });
    await waitFor(() => results(second, "inv-count").length === 1);
    expect(results(second, "inv-count")[0]).toMatchObject({
      correlation_id: "m2",
      invocation_id: "inv-count",
      run_id: "run-2",
    });
    expect(JSON.parse(String(results(second, "inv-count")[0]!.result_json))).toEqual({ calls: 1 });
    expect(calls).toBe(1);
    await app.close();
    await serve;
  });

  it("releases the worker slot after cancel, deadline and queued cancellation", async () => {
    const { app, sockets } = makeApp({ workerPoolSize: 1 });
    app.registerTool(
      "block",
      (_args, ctx) => {
        ctx?.progress({ started: true });
        const end = Date.now() + 1000;
        while (Date.now() < end) {
          // busy
        }
        return { late: true };
      },
      { execution: "worker" },
    );
    app.registerTool("echo", (args) => ({ value: args.value }), { execution: "worker" });
    const serve = app.serve({ handleSignals: false });
    await waitFor(() => sockets.length === 1 && sockets[0]!.sent.some((m) => m.type === "hello"));
    const ws = sockets[0]!;
    helloAck(ws);
    ws.emit({
      type: "local_tool_call",
      msg_id: "m-block",
      invocation_id: "inv-block",
      run_id: "run-1",
      tool_name: "block",
      arguments_json: "{}",
    });
    await waitFor(() =>
      ws.sent.some((m) => m.type === "local_tool_progress" && m.invocation_id === "inv-block"),
    );
    // Queue a second task and cancel it while queued.
    ws.emit({
      type: "local_tool_call",
      msg_id: "m-queued",
      invocation_id: "inv-queued",
      run_id: "run-1",
      tool_name: "echo",
      arguments_json: '{"value":2}',
    });
    ws.emit({ type: "cancel", invocation_id: "inv-queued", reason: "test" });
    // Queue a third task that must run after inv-block is cancelled.
    ws.emit({
      type: "local_tool_call",
      msg_id: "m-third",
      invocation_id: "inv-third",
      run_id: "run-1",
      tool_name: "echo",
      arguments_json: '{"value":3}',
    });
    ws.emit({ type: "cancel", invocation_id: "inv-block", reason: "test" });
    await waitFor(
      () =>
        results(ws, "inv-block").length === 1 &&
        results(ws, "inv-queued").length === 1 &&
        results(ws, "inv-third").length === 1,
    );
    expect(results(ws, "inv-block")[0]).toMatchObject({
      ok: false,
      error: { code: "TOOL_CANCELLED" },
    });
    expect(results(ws, "inv-queued")[0]).toMatchObject({
      ok: false,
      error: { code: "TOOL_CANCELLED" },
    });
    expect(JSON.parse(String(results(ws, "inv-third")[0]!.result_json))).toEqual({ value: 3 });
    await app.close();
    await serve;

    const deadlineApp = makeApp({ workerPoolSize: 1 });
    deadlineApp.app.registerTool(
      "workerSlow",
      (_args, ctx) => {
        ctx?.progress({ started: true });
        const end = Date.now() + 1000;
        while (Date.now() < end) {
          // busy
        }
        return { late: true };
      },
      { execution: "worker" },
    );
    deadlineApp.app.registerTool("quickWorker", () => ({ ok: true }), { execution: "worker" });
    const deadlineServe = deadlineApp.app.serve({ handleSignals: false });
    await waitFor(
      () => deadlineApp.sockets.length === 1 && deadlineApp.sockets[0]!.sent.some((m) => m.type === "hello"),
    );
    const deadlineWs = deadlineApp.sockets[0]!;
    helloAck(deadlineWs);
    deadlineWs.emit({
      type: "local_tool_call",
      msg_id: "m-deadline",
      invocation_id: "inv-deadline",
      run_id: "run-1",
      tool_name: "workerSlow",
      arguments_json: "{}",
      deadline_ms: 20,
    });
    await waitFor(() => results(deadlineWs, "inv-deadline").length === 1);
    expect(results(deadlineWs, "inv-deadline")[0]).toMatchObject({
      ok: false,
      error: { code: "TOOL_TIMEOUT", retryable: true },
    });
    deadlineWs.emit({
      type: "local_tool_call",
      msg_id: "m-after-deadline",
      invocation_id: "inv-after-deadline",
      run_id: "run-1",
      tool_name: "quickWorker",
      arguments_json: "{}",
    });
    await waitFor(() => results(deadlineWs, "inv-after-deadline").length === 1);
    expect(JSON.parse(String(results(deadlineWs, "inv-after-deadline")[0]!.result_json))).toEqual({
      ok: true,
    });
    await deadlineApp.app.close();
    await deadlineServe;
  });

  it("terminates worker work on close and maps worker closure errors", async () => {
    const outside = 42;
    const { app, sockets } = makeApp({ workerPoolSize: 1 });
    app.registerTool(
      "forever",
      (_args, ctx) => {
        ctx?.progress({ started: true });
        const end = Date.now() + 5000;
        while (Date.now() < end) {
          // busy
        }
        return { late: true };
      },
      { execution: "worker" },
    );
    app.registerTool("captured", () => ({ value: outside }), { execution: "worker" });
    app.registerTool("quickWorker", () => ({ ok: true }), { execution: "worker" });
    const serve = app.serve({ handleSignals: false });
    await waitFor(() => sockets.length === 1 && sockets[0]!.sent.some((m) => m.type === "hello"));
    const ws = sockets[0]!;
    helloAck(ws);
    ws.emit({
      type: "local_tool_call",
      msg_id: "m-forever",
      invocation_id: "inv-forever",
      run_id: "run-1",
      tool_name: "forever",
      arguments_json: "{}",
    });
    await waitFor(() =>
      ws.sent.some((m) => m.type === "local_tool_progress" && m.invocation_id === "inv-forever"),
    );
    const started = Date.now();
    await app.close();
    await serve;
    expect(Date.now() - started).toBeLessThan(1500);

    // After close the pool can be rebuilt and worker tools still execute.
    const restarted = app.serve({ handleSignals: false });
    await waitFor(
      () => sockets.length === 2 && sockets[1]!.sent.some((m) => m.type === "hello"),
    );
    const ws2 = sockets[1]!;
    helloAck(ws2);
    ws2.emit({
      type: "local_tool_call",
      msg_id: "m-rebuilt",
      invocation_id: "inv-rebuilt",
      run_id: "run-1",
      tool_name: "quickWorker",
      arguments_json: "{}",
    });
    await waitFor(() => results(ws2, "inv-rebuilt").length === 1);
    expect(JSON.parse(String(results(ws2, "inv-rebuilt")[0]!.result_json))).toEqual({ ok: true });
    await app.close();
    await restarted;

    const errorApp = makeApp({ workerPoolSize: 1 });
    errorApp.app.registerTool("captured", () => ({ value: outside }), { execution: "worker" });
    const errorServe = errorApp.app.serve({ handleSignals: false });
    await waitFor(
      () => errorApp.sockets.length === 1 && errorApp.sockets[0]!.sent.some((m) => m.type === "hello"),
    );
    const errorWs = errorApp.sockets[0]!;
    helloAck(errorWs);
    errorWs.emit({
      type: "local_tool_call",
      msg_id: "m-captured",
      invocation_id: "inv-captured",
      run_id: "run-1",
      tool_name: "captured",
      arguments_json: "{}",
    });
    await waitFor(() => results(errorWs, "inv-captured").length === 1);
    expect(results(errorWs, "inv-captured")[0]).toMatchObject({
      ok: false,
      error: { code: "TOOL_EXEC_ERROR" },
    });
    await errorApp.app.close();
    await errorServe;
  });

  it("enforces idempotency TTL, capacity, failure caching and cache clearing", async () => {
    const { app, sockets } = makeApp({ idempotencyTtlMs: 60, idempotencyMaxEntries: 2 });
    let calls = 0;
    let failures = 0;
    app.registerTool("count", () => ({ calls: ++calls }));
    app.registerTool("fail", () => {
      failures += 1;
      throw new ToolExecutionError("CUSTOM_ERROR", "boom", false);
    });
    const serve = app.serve({ handleSignals: false });
    await waitFor(() => sockets.length === 1 && sockets[0]!.sent.some((m) => m.type === "hello"));
    const ws = sockets[0]!;
    helloAck(ws);
    const send = (id: string, tool = "count") => {
      ws.emit({
        type: "local_tool_call",
        msg_id: `m-${id}`,
        invocation_id: id,
        run_id: "run-1",
        tool_name: tool,
        arguments_json: "{}",
      });
    };
    send("inv-1");
    send("inv-2");
    await waitFor(() => results(ws, "inv-1").length === 1 && results(ws, "inv-2").length === 1);
    expect(calls).toBe(2);
    send("inv-1");
    await waitFor(() => results(ws, "inv-1").length === 2);
    expect(calls).toBe(2);
    expect(JSON.parse(String(results(ws, "inv-1")[1]!.result_json))).toEqual({ calls: 1 });

    // TTL expiry causes a fresh execution.
    await new Promise((resolve) => setTimeout(resolve, 90));
    send("inv-1");
    await waitFor(() => results(ws, "inv-1").length === 3);
    expect(calls).toBe(3);
    // Capacity 2: after inv-1 and inv-3, inv-2 is evicted.
    send("inv-3");
    await waitFor(() => results(ws, "inv-3").length === 1);
    expect(calls).toBe(4);
    send("inv-2");
    await waitFor(() => results(ws, "inv-2").length === 2);
    expect(calls).toBe(5);

    // Errors (non-cancelled/timeout) are cached.
    send("inv-fail", "fail");
    await waitFor(() => results(ws, "inv-fail").length === 1);
    send("inv-fail", "fail");
    await waitFor(() => results(ws, "inv-fail").length === 2);
    expect(failures).toBe(1);

    // stop/close clears the cache; a restarted app runs the handler again.
    await app.close();
    await serve;
    const restarted = app.serve({ handleSignals: false });
    await waitFor(
      () => sockets.length === 2 && sockets[1]!.sent.some((m) => m.type === "hello"),
    );
    const ws2 = sockets[1]!;
    helloAck(ws2);
    ws2.emit({
      type: "local_tool_call",
      msg_id: "m-again",
      invocation_id: "inv-3",
      run_id: "run-1",
      tool_name: "count",
      arguments_json: "{}",
    });
    await waitFor(() => results(ws2, "inv-3").length === 1);
    expect(calls).toBe(6);
    await app.close();
    await restarted;
  });

  it("does not cache cancelled or timed-out invocations and survives send failures", async () => {
    const { app, sockets } = makeApp({ failSocket: true });
    let calls = 0;
    app.registerTool("slow", () => {
      calls += 1;
      return new Promise((resolve) => setTimeout(() => resolve({ calls }), 120));
    });
    app.registerTool("quick", () => ({ ok: true }));
    const serve = app.serve({ handleSignals: false });
    await waitFor(() => sockets.length === 1 && sockets[0]!.sent.some((m) => m.type === "hello"));
    const ws = sockets[0] as ToggleFailWebSocket;
    helloAck(ws);
    ws.emit({
      type: "local_tool_call",
      msg_id: "m-slow",
      invocation_id: "inv-slow",
      run_id: "run-1",
      tool_name: "slow",
      arguments_json: "{}",
      deadline_ms: 20,
    });
    await waitFor(() => results(ws, "inv-slow").length === 1);
    expect(results(ws, "inv-slow")[0]).toMatchObject({
      ok: false,
      error: { code: "TOOL_TIMEOUT" },
    });
    // Timed-out invocation was not cached: retry executes the handler again.
    ws.emit({
      type: "local_tool_call",
      msg_id: "m-slow2",
      invocation_id: "inv-slow",
      run_id: "run-1",
      tool_name: "slow",
      arguments_json: "{}",
    });
    await new Promise((resolve) => setTimeout(resolve, 30));
    ws.emit({ type: "cancel", invocation_id: "inv-slow", reason: "test" });
    await waitFor(() => results(ws, "inv-slow").length === 2);
    expect(results(ws, "inv-slow")[1]).toMatchObject({
      ok: false,
      error: { code: "TOOL_CANCELLED" },
    });
    expect(calls).toBe(2);
    // Cancelled invocation was not cached: retry executes again.
    ws.emit({
      type: "local_tool_call",
      msg_id: "m-slow3",
      invocation_id: "inv-slow",
      run_id: "run-1",
      tool_name: "slow",
      arguments_json: "{}",
    });
    await new Promise((resolve) => setTimeout(resolve, 140));
    expect(calls).toBe(3);

    // A send failure must not wedge subsequent sends.
    ws.failSends = true;
    ws.emit({
      type: "local_tool_call",
      msg_id: "m-drop",
      invocation_id: "inv-drop",
      run_id: "run-1",
      tool_name: "quick",
      arguments_json: "{}",
    });
    await waitFor(() => results(ws, "inv-drop").length === 0);
    ws.failSends = false;
    ws.emit({
      type: "local_tool_call",
      msg_id: "m-after",
      invocation_id: "inv-after",
      run_id: "run-1",
      tool_name: "quick",
      arguments_json: "{}",
    });
    await waitFor(() => results(ws, "inv-after").length === 1);
    expect(JSON.parse(String(results(ws, "inv-after")[0]!.result_json))).toEqual({ ok: true });
    await app.close();
    await serve;
  });

  it("restarts immediately after stop while an old worker is still running", async () => {
    const { app, sockets } = makeApp({ workerPoolSize: 1 });
    app.registerTool(
      "forever",
      (_args, ctx) => {
        ctx?.progress({ started: true });
        const end = Date.now() + 2000;
        while (Date.now() < end) {
          // busy
        }
        return { late: true };
      },
      { execution: "worker" },
    );
    app.registerTool("echo", (args) => ({ value: args.value }), { execution: "worker" });
    const firstServe = app.serve({ handleSignals: false });
    await waitFor(() => sockets.length === 1 && sockets[0]!.sent.some((m) => m.type === "hello"));
    const first = sockets[0]!;
    helloAck(first);
    first.emit({
      type: "local_tool_call",
      msg_id: "m-forever",
      invocation_id: "inv-forever",
      run_id: "run-1",
      tool_name: "forever",
      arguments_json: "{}",
    });
    await waitFor(() =>
      first.sent.some((m) => m.type === "local_tool_progress" && m.invocation_id === "inv-forever"),
    );
    app.stop();
    const secondServe = app.serve({ handleSignals: false });
    await waitFor(() => sockets.length === 2 && sockets[1]!.sent.some((m) => m.type === "hello"));
    const second = sockets[1]!;
    helloAck(second);
    second.emit({
      type: "local_tool_call",
      msg_id: "m-new",
      invocation_id: "inv-new",
      run_id: "run-2",
      tool_name: "echo",
      arguments_json: '{"value":7}',
    });
    await waitFor(() => results(second, "inv-new").length === 1);
    expect(JSON.parse(String(results(second, "inv-new")[0]!.result_json))).toEqual({ value: 7 });
    await firstServe;
    app.stop();
    await secondServe;
  });

  it("bounds worker concurrency to workerPoolSize", async () => {
    const { app, sockets } = makeApp({ workerPoolSize: 1 });
    app.registerTool(
      "busy",
      () => {
        const end = Date.now() + 70;
        while (Date.now() < end) {
          // busy wait
        }
        return { ok: true };
      },
      { execution: "worker" },
    );
    const serve = app.serve({ handleSignals: false });
    await waitFor(() => sockets.length === 1 && sockets[0]!.sent.some((m) => m.type === "hello"));
    const ws = sockets[0]!;
    helloAck(ws);
    const started = Date.now();
    for (const id of ["one", "two"]) {
      ws.emit({
        type: "local_tool_call",
        msg_id: `m-${id}`,
        invocation_id: `inv-${id}`,
        run_id: "run-1",
        tool_name: "busy",
        arguments_json: "{}",
      });
    }
    await waitFor(() => results(ws, "inv-one").length === 1 && results(ws, "inv-two").length === 1);
    expect(Date.now() - started).toBeGreaterThanOrEqual(120);
    await app.close();
    await serve;
  });
});
