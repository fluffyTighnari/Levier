import { describe, expect, it } from "vitest";

import {
  EventType,
  RuntimeUsageError,
  ToolResult,
  ToolSpec,
  newEnvelope,
} from "levier-runtime";
import { FakeChannel, makeContext } from "./helpers.js";

describe("RunContext G0 contract", () => {
  it("exposes assigned fields, structured logger and reply/error events", async () => {
    const logs: Array<{ method: string; message: string; meta?: Record<string, unknown> }> = [];
    const { ctx, channel } = makeContext({
      logger: {
        info: (message: string, meta?: Record<string, unknown>) => logs.push({ method: "info", message, meta }),
        error: (message: string, meta?: Record<string, unknown>) => logs.push({ method: "error", message, meta }),
      },
      params: { max_steps: 8 },
      session_id: "sess-1",
    });
    expect(ctx).toMatchObject({
      runtime_name: "rt1",
      run_id: "run-1",
      app_id: "app-1",
      attempt: 1,
      trace_id: "trace-1",
      session_id: "sess-1",
      params: { max_steps: 8 },
      resume_value_set: false,
      cancelled: false,
    });
    expect(ctx.input).toEqual([{ role: "user", content: "hello" }]);
    expect(typeof ctx.started_at).toBe("string");
    ctx.logger.info?.("hello", { extra: 1 });
    expect(logs).toEqual([
      {
        method: "info",
        message: "hello",
        meta: {
          runtime_name: "rt1",
          run_id: "run-1",
          app_id: "app-1",
          attempt: 1,
          trace_id: "trace-1",
          extra: 1,
        },
      },
    ]);

    await ctx.reply("done");
    expect(channel.sent).toHaveLength(1);
    const completed = channel.sent[0]!.event!;
    expect(completed.type).toBe(EventType.MESSAGE_COMPLETED);
    expect(completed.seq).toBe("1");
    expect(completed.data).toMatchObject({ role: "assistant", content: "done" });
    expect(typeof (completed.data as Record<string, unknown>).message_id).toBe("string");

    await ctx.error("RUNTIME_ERROR", "bad", { retryable: true, data: { extra: "x" } });
    expect(channel.sent[1]!.event).toMatchObject({
      type: EventType.ERROR,
      seq: "2",
      data: { code: "RUNTIME_ERROR", message: "bad", retryable: true, extra: "x" },
    });
  });

  it("creates and cancels through AbortController/cancelPromise", async () => {
    const { ctx } = makeContext();
    let resolved = false;
    void ctx.cancelPromise.then(() => {
      resolved = true;
    });
    expect(ctx.cancel_event.signal.aborted).toBe(false);
    ctx.cancel();
    expect(ctx.cancelled).toBe(true);
    expect(ctx.cancel_event.signal.aborted).toBe(true);
    await Promise.resolve();
    expect(resolved).toBe(true);
    ctx.cancel();
  });

  it("keeps tool routing metadata and closeToolbox idempotent", async () => {
    const channel = new FakeChannel();
    const tools = [
      new ToolSpec({
        name: "local_tool",
        description: "Local",
        input_schema: { type: "object" },
        scope: "local",
      }),
    ];
    const { ctx } = makeContext({ channel, tools, capabilities: new Set(["runtime_tools"]) });
    ctx.registerTool("runtime_echo", (args) => ({ echo: args }), { description: "echo" });
    expect(ctx.tools.map((t) => t.name)).toEqual(["local_tool", "runtime_echo"]);
    expect(ctx.tools[1]).toMatchObject({ scope: "runtime", description: "echo" });
    const toolbox = await ctx.toolbox();
    expect(toolbox.length).toBe(2);
    expect(toolbox.find("runtime_echo")).not.toBeNull();
    expect(toolbox.local().map((t) => t.name)).toEqual(["local_tool", "runtime_echo"]);
    expect(toolbox.specs().map((t) => t.name)).toEqual(["local_tool", "runtime_echo"]);
    expect(() => ctx.registerTool("late", () => ({}))).toThrow(RuntimeUsageError);
    await ctx.closeToolbox();
    await ctx.closeToolbox();
  });

  it("routes control-plane tools through tool_call_request/response envelopes", async () => {
    const channel = new FakeChannel();
    channel.results.push(new ToolResult({ ok: true, result_json: '{"value":42}' }));
    const tools = [new ToolSpec({ name: "lookup", description: "Lookup", scope: "global" })];
    const { ctx } = makeContext({ channel, tools });
    const result = await ctx.callTool("lookup", { q: "x" }, { invocation_id: "inv-1" });
    expect(result).toMatchObject({ ok: true, result_json: '{"value":42}' });
    const request = channel.sent.find((e) => e.tool_call_request)!.tool_call_request!;
    expect(request).toMatchObject({
      invocation_id: "inv-1",
      tool_name: "lookup",
      arguments_json: '{"q":"x"}',
      timeout_ms: "1000",
    });
    const begin = channel.sent.find((e) => e.event?.type === EventType.TOOL_CALL_BEGIN)!.event!;
    expect(begin.data).toMatchObject({
      invocation_id: "inv-1",
      tool_name: "lookup",
      arguments_json: '{"q":"x"}',
      tool_scope: "global",
    });
    const end = channel.sent.find((e) => e.event?.type === EventType.TOOL_CALL_END)!.event!;
    expect(end.data).toMatchObject({
      invocation_id: "inv-1",
      tool_name: "lookup",
      ok: true,
      result_json: '{"value":42}',
      tool_scope: "global",
    });
    await expect(ctx.callTool("", {})).rejects.toThrow(RuntimeUsageError);
    await expect(ctx.callTool("lookup", 3 as unknown as string)).rejects.toThrow(RuntimeUsageError);
    await expect(ctx.callTool("lookup", {}, { timeout_ms: 1.5 })).rejects.toThrow(RuntimeUsageError);
    await expect(ctx.callTool("lookup", {}, { timeout_ms: -1 })).rejects.toThrow(RuntimeUsageError);
    expect(newEnvelope({}, "heartbeat").msg_id).toBeTruthy();
  });
});
