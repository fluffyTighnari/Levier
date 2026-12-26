import { describe, expect, it } from "vitest";

import { waitFor } from "../helpers/fakes.js";
import { createTestApp, startAndConnect } from "../helpers/app-harness.js";

describe("App G1 tool progress", () => {
  it("sends local_tool_progress and ignores invalid or out-of-call progress", async () => {
    const { app, sockets } = createTestApp();
    expect(app.progress({ outside: true })).toBe(false);
    expect(app.currentCall()).toBeNull();
    expect(app.cancelled).toBe(false);

    app.registerTool("with_progress", () => {
      const first = app.progress({ phase: "working", step: 1 });
      const invalid = app.progress(Number.NaN);
      const circular: Record<string, unknown> = {};
      circular.self = circular;
      const cyclic = app.progress(circular);
      return { first, invalid, cyclic };
    });
    const { ws, servePromise } = await startAndConnect(app, sockets);
    ws.emit({
      type: "local_tool_call",
      msg_id: "m-prog",
      invocation_id: "inv-prog",
      run_id: "run-prog",
      tool_name: "with_progress",
      arguments_json: "{}",
      timeout_ms: 1000,
    });
    await waitFor(() => ws.sent.some((m) => m.invocation_id === "inv-prog" && m.type === "local_tool_result"));
    expect(ws.sent.filter((m) => m.type === "local_tool_progress")).toEqual([
      {
        type: "local_tool_progress",
        correlation_id: "m-prog",
        invocation_id: "inv-prog",
        run_id: "run-prog",
        progress_json: '{"phase":"working","step":1}',
      },
    ]);
    const result = ws.sent.find((m) => m.type === "local_tool_result" && m.invocation_id === "inv-prog")!;
    expect(result.ok).toBe(true);
    expect(JSON.parse(String(result.result_json))).toEqual({
      first: true,
      invalid: false,
      cyclic: false,
    });
    app.stop();
    await expect(servePromise).resolves.toBe(0);
  });
});
