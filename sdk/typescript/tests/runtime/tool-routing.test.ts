import { describe, expect, it } from "vitest";

import {
  RuntimeUsageError,
  ToolCallError,
  ToolResult,
  ToolSpec,
  UNSET,
  Toolbox,
} from "levier-runtime";
import { FakeChannel, makeContext } from "./helpers.js";

describe("Runtime tool routing and toolbox", () => {
  it("registers runtime-local tools with validation and capability gating", () => {
    const { ctx } = makeContext({ capabilities: new Set(["runtime_tools"]) });
    ctx.registerTool(" echo ", (args) => args, {
      schema: { type: "object", properties: { x: { type: "number" } } },
      timeout_ms: 50,
    });
    expect(ctx.tools).toHaveLength(1);
    expect(ctx.tools[0]).toMatchObject({
      name: "echo",
      scope: "runtime",
      timeout_ms: 50,
      input_schema: { type: "object", properties: { x: { type: "number" } } },
    });
    expect(() => ctx.registerTool("echo", () => ({}))).toThrow(/already registered/);
    expect(() => ctx.registerTool("has space", () => ({}))).toThrow(/whitespace/);
    expect(() => ctx.registerTool("", () => ({}))).toThrow(/name is required/);
    expect(() => ctx.registerTool("bad timeout", () => ({}))).toThrow(/whitespace/);
    expect(() => ctx.registerTool("x", () => ({}), { timeout_ms: -1 })).toThrow(/negative/);
    expect(() => ctx.registerTool("bad", 3 as unknown as () => unknown)).toThrow(/callable/);
    expect(() => ctx.registerTool("bad_schema", () => ({}), { schema: "[1]" })).toThrow(/JSON object/);
    expect(() => ctx.registerTool("bad_schema2", () => ({}), { schema: "{bad" })).toThrow(/valid JSON/);

    const noCaps = makeContext({ capabilities: new Set() }).ctx;
    expect(() => noCaps.registerTool("x", () => ({}))).toThrow(RuntimeUsageError);

    const conflict = makeContext({
      capabilities: new Set(["runtime_tools"]),
      tools: [new ToolSpec({ name: "clash", scope: "local" })],
    }).ctx;
    expect(() => conflict.registerTool("clash", () => ({}))).toThrow(/conflicts/);

    const decorated = ctx.tool("decorated", { description: "d" })((args) => args);
    expect(typeof decorated).toBe("function");
    expect(decorated({ a: 1 })).toEqual({ a: 1 });
    expect(ctx.tools.some((tool) => tool.name === "decorated")).toBe(true);
  });

  it("executes runtime tools with result mapping, timeouts and arguments errors", async () => {
    const { ctx, channel } = makeContext({ capabilities: new Set(["runtime_tools"]) });
    ctx.registerTool("echo", (args) => ({ echo: args }));
    ctx.registerTool("boom", () => {
      throw new Error("boom");
    });
    ctx.registerTool("bad_json", () => Number.NaN);
    ctx.registerTool("slow", () => new Promise(() => {}), { timeout_ms: 5 });

    const ok = await ctx.callTool("echo", { x: 1 }, { invocation_id: "i1" });
    expect(ok).toMatchObject({ ok: true, result_json: '{"echo":{"x":1}}' });
    const begin = channel.sent.find(
      (e) => e.event?.data?.invocation_id === "i1" && e.event.type === 4,
    )!.event!;
    expect(begin.data).toMatchObject({ tool_scope: "runtime", tool_name: "echo" });

    const badArgs = await ctx.callTool("echo", "{not json");
    expect(badArgs).toMatchObject({ ok: false, error_code: "BAD_TOOL_ARGUMENTS" });
    const nonObject = await ctx.callTool("echo", "[1,2]");
    expect(nonObject.ok).toBe(false);
    const failed = await ctx.callTool("boom", {});
    expect(failed).toMatchObject({ ok: false, error_code: "TOOL_EXEC_ERROR", error_message: "boom" });
    const badJson = await ctx.callTool("bad_json", {});
    expect(badJson).toMatchObject({ ok: false, error_code: "TOOL_EXEC_ERROR" });
    const timed = await ctx.callTool("slow", {});
    expect(timed).toMatchObject({ ok: false, error_code: "TOOL_TIMEOUT", retryable: true });

    const silent = await ctx.callTool("echo", { y: 2 }, { invocation_id: "i2", emit_events: false });
    expect(silent.ok).toBe(true);
  });

  it("parses callJson defaults/errors and invokes provider tool calls", async () => {
    const channel = new FakeChannel();
    const tools = [new ToolSpec({ name: "remote", scope: "global" })];
    const { ctx } = makeContext({
      channel,
      tools,
      capabilities: new Set(["runtime_tools"]),
    });
    ctx.registerTool("echo", (args) => ({ echo: args }));
    expect(await ctx.callJson("echo", { a: 1 })).toEqual({ echo: { a: 1 } });
    channel.results.push(new ToolResult({ ok: false, error_code: "NO", error_message: "no", retryable: false }));
    expect(await ctx.callJson("missing", {}, { default: "fallback" })).toBe("fallback");
    channel.results.push(new ToolResult({ ok: false, error_code: "NO", error_message: "no", retryable: false }));
    await expect(ctx.callJson("missing", {})).rejects.toBeInstanceOf(ToolCallError);

    channel.results.push(new ToolResult({ ok: true, result_json: "not json" }));
    await expect(ctx.callJson("remote", {})).rejects.toMatchObject({ error_code: "BAD_TOOL_RESULT" });
    channel.results.push(new ToolResult({ ok: true, result_json: "" }));
    expect(await ctx.callJson("remote", {})).toBeNull();

    channel.results.push(new ToolResult({ ok: false, error_code: "BAD", error_message: "no", retryable: false }));
    await expect(ctx.callJson("remote", {})).rejects.toMatchObject({
      tool_name: "remote",
      error_code: "BAD",
      error_message: "no",
    });

    channel.results.push(new ToolResult({ ok: true, result_json: "{}" }));
    const toolbox = await ctx.toolbox();
    const one = await ctx.invoke({ name: "remote", arguments: { a: 1 }, invocation_id: "cap-1" }, { toolbox });
    expect(one.ok).toBe(true);
    channel.results.push(new ToolResult({ ok: true, result_json: "{}" }));
    const all = await ctx.invokeAll(
      {
        tool_calls: [
          { name: "echo", arguments: { b: 2 }, call_id: "call-1" },
          { name: "remote", arguments_json: "{}", invocation_id: "inv-2" },
        ],
      },
      { toolbox },
    );
    expect(all).toHaveLength(2);
    expect(all[0]!.ok).toBe(true);
    expect(UNSET).toBeDefined();
  });

  it("opens a toolbox snapshot and routes calls/unknown names", async () => {
    const { ctx } = makeContext({
      tools: [
        new ToolSpec({ name: "a", scope: "local" }),
        new ToolSpec({ name: "b", scope: "mcp" }),
        new ToolSpec({ name: "a", scope: "global" }),
      ],
    });
    const toolbox = await ctx.toolbox();
    expect(Array.from(toolbox).map((t) => t.name)).toEqual(["a", "b"]);
    expect(toolbox.at(0)?.name).toBe("a");
    expect(toolbox.at(5)).toBeUndefined();
    expect(toolbox.local().map((t) => t.name)).toEqual(["a"]);
    expect(toolbox.mcp().map((t) => t.name)).toEqual(["b"]);
    const unknown = await toolbox.call("missing", {});
    expect(unknown).toMatchObject({ ok: false, error_code: "TOOL_NOT_FOUND" });
    await expect(toolbox.call("a", 3 as unknown as string)).rejects.toThrow(TypeError);
    const direct = new Toolbox([]);
    expect(direct.length).toBe(0);
    await direct.close();
  });
});
