import { describe, expect, it } from "vitest";

import { ToolCancelledError } from "levier-app";
import { waitFor } from "../helpers/fakes.js";
import { createTestApp, startAndConnect } from "../helpers/app-harness.js";

describe("App G1 cancellation and call context isolation", () => {
  it("cancels an async handler cooperatively and maps the result to TOOL_CANCELLED", async () => {
    const { app, sockets } = createTestApp();
    let observedCancelled = false;
    let started: (() => void) | undefined;
    const startedPromise = new Promise<void>((resolve) => {
      started = resolve;
    });
    app.registerTool("long_running", async () => {
      const call = app.currentCall();
      started?.();
      await call!.wait(5);
      observedCancelled = call!.cancelled;
      if (call!.cancelled) throw new ToolCancelledError();
      return { done: true };
    });
    const { ws, servePromise } = await startAndConnect(app, sockets);
    ws.emit({
      type: "local_tool_call",
      msg_id: "m-long",
      invocation_id: "inv-long",
      run_id: "run-1",
      tool_name: "long_running",
      arguments_json: "{}",
      timeout_ms: 1000,
    });
    await startedPromise;
    ws.emit({ type: "cancel", invocation_id: "inv-long", reason: "user" });
    await waitFor(() => ws.sent.some((m) => m.invocation_id === "inv-long"));
    const result = ws.sent.find((m) => m.invocation_id === "inv-long")!;
    expect(observedCancelled).toBe(true);
    expect(result.ok).toBe(false);
    expect((result.error as Record<string, unknown>).code).toBe("TOOL_CANCELLED");
    expect((result.error as Record<string, unknown>).retryable).toBe(false);
    app.stop();
    await expect(servePromise).resolves.toBe(0);
  });

  it("maps a handler that returns normally after cancel to TOOL_CANCELLED immediately", async () => {
    const { app, sockets } = createTestApp();
    let release: ((value: unknown) => void) | undefined;
    app.registerTool("ignores_cancel", () => new Promise((resolve) => {
      release = resolve;
    }));
    const { ws, servePromise } = await startAndConnect(app, sockets);
    ws.emit({
      type: "local_tool_call",
      msg_id: "m-ignore",
      invocation_id: "inv-ignore",
      run_id: "run-1",
      tool_name: "ignores_cancel",
      arguments_json: "{}",
      timeout_ms: 1000,
    });
    await waitFor(() => release !== undefined);
    ws.emit({ type: "cancel", invocation_id: "inv-ignore", reason: "stop" });
    await waitFor(() => ws.sent.some((m) => m.invocation_id === "inv-ignore"));
    const result = ws.sent.find((m) => m.invocation_id === "inv-ignore")!;
    expect(result.ok).toBe(false);
    expect((result.error as Record<string, unknown>).code).toBe("TOOL_CANCELLED");
    release?.({ late: true });
    await new Promise((resolve) => setTimeout(resolve, 10));
    expect(ws.sent.filter((m) => m.invocation_id === "inv-ignore")).toHaveLength(1);
    // Unknown cancel is ignored.
    ws.emit({ type: "cancel", invocation_id: "does-not-exist" });
    app.stop();
    await expect(servePromise).resolves.toBe(0);
  });

  it("keeps concurrent AsyncLocalStorage call contexts isolated", async () => {
    const { app, sockets } = createTestApp();
    app.registerTool("concurrent", async () => {
      const first = app.currentCall();
      await new Promise((resolve) => setTimeout(resolve, 8));
      const second = app.currentCall();
      return {
        invocation_id: first?.invocation_id,
        stable: first?.invocation_id === second?.invocation_id,
        correlation_id: second?.correlation_id,
        run_id: second?.run_id,
      };
    });
    const { ws, servePromise } = await startAndConnect(app, sockets);
    for (const index of [1, 2]) {
      ws.emit({
        type: "local_tool_call",
        msg_id: `m-con-${index}`,
        invocation_id: `inv-con-${index}`,
        run_id: `run-con-${index}`,
        tool_name: "concurrent",
        arguments_json: "{}",
        timeout_ms: 1000,
      });
    }
    await waitFor(
      () => ws.sent.filter((m) => m.type === "local_tool_result" && String(m.invocation_id).startsWith("inv-con-")).length === 2,
    );
    for (const index of [1, 2]) {
      const result = ws.sent.find((m) => m.invocation_id === `inv-con-${index}`)!;
      expect(result.ok).toBe(true);
      expect(JSON.parse(String(result.result_json))).toEqual({
        invocation_id: `inv-con-${index}`,
        stable: true,
        correlation_id: `m-con-${index}`,
        run_id: `run-con-${index}`,
      });
    }
    app.stop();
    await expect(servePromise).resolves.toBe(0);
  });

  it("cancels in-flight invocations on disconnect and stop", async () => {
    const { app, sockets } = createTestApp();
    let cancelled = false;
    let started: (() => void) | undefined;
    const startedPromise = new Promise<void>((resolve) => {
      started = resolve;
    });
    app.registerTool("waiting", async () => {
      const call = app.currentCall();
      started?.();
      await call!.wait(5);
      cancelled = call!.cancelled;
      return { done: true };
    });
    const { ws, servePromise } = await startAndConnect(app, sockets);
    ws.emit({
      type: "local_tool_call",
      msg_id: "m-wait",
      invocation_id: "inv-wait",
      run_id: "run-1",
      tool_name: "waiting",
      arguments_json: "{}",
      timeout_ms: 1000,
    });
    await startedPromise;
    ws.serverClose();
    await waitFor(() => cancelled);
    app.stop();
    await expect(servePromise).resolves.toBe(0);
  });
});
