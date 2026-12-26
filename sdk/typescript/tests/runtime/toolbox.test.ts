import { describe, expect, it } from "vitest";

import { Tool, Toolbox } from "levier-runtime";
import { makeContext } from "./helpers.js";

describe("Toolbox surface", () => {
  it("supports length, iteration, positive/negative indexing, find, local/mcp, specs and call", async () => {
    const { ctx } = makeContext({
      tools: [
        { name: "local", description: "L", input_schema: { type: "object" }, scope: "local" } as never,
        { name: "mcp_tool", description: "M", input_schema: { type: "object" }, scope: "mcp" } as never,
      ],
    });
    const toolbox = await ctx.toolbox();
    expect(toolbox.length).toBe(2);
    expect([...toolbox].map((tool) => tool.name)).toEqual(["local", "mcp_tool"]);
    expect(toolbox.at(0)?.name).toBe("local");
    expect(toolbox.at(-1)?.name).toBe("mcp_tool");
    expect(toolbox.at(5)).toBeUndefined();
    expect(toolbox.find("local")?.scope).toBe("local");
    expect(toolbox.find("missing")).toBeNull();
    expect(toolbox.local().map((tool) => tool.name)).toEqual(["local"]);
    expect(toolbox.mcp().map((tool) => tool.name)).toEqual(["mcp_tool"]);
    expect(toolbox.specs().map((spec) => spec.name)).toEqual(["local", "mcp_tool"]);
    const missing = await toolbox.call("missing", {});
    expect(missing).toMatchObject({ ok: false, error_code: "TOOL_NOT_FOUND" });
    await expect(toolbox.call("local", 42 as unknown as string)).rejects.toThrow(TypeError);
  });

  it("closes MCP sessions tolerantly and still closes the client", async () => {
    const calls: string[] = [];
    const closed: string[] = [];
    const mcp = {
      async close_session(sessionId: string) {
        calls.push(sessionId);
        throw new Error("close failed");
      },
      async close() {
        closed.push("client");
      },
    };
    const warnings: string[] = [];
    const toolbox = new Toolbox([], {
      mcp,
      sessions: ["s1", "s2"],
      logger: { warn: (message: string) => warnings.push(message) },
    });
    await toolbox.close();
    expect(calls).toEqual(["s1", "s2"]);
    expect(closed).toEqual(["client"]);
    expect(warnings.length).toBe(2);
    expect(toolbox.mcpClient).toBeNull();
    await toolbox.close();
  });

  it("calls a scripted custom caller and parses JSON arguments", async () => {
    const payloads: string[] = [];
    const toolbox = new Toolbox([
      new Tool({
        name: "echo",
        description: "Echo",
        schema_json: '{"type":"object"}',
        scope: "local",
        caller: async (payload: string) => {
          payloads.push(payload);
          return { ok: true, result_json: payload, error_code: "", error_message: "", retryable: false } as never;
        },
      }),
    ]);
    expect((await toolbox.call("echo", { a: 1 })).result_json).toBe('{"a":1}');
    expect((await toolbox.call("echo", '{"b":2}')).result_json).toBe('{"b":2}');
    expect((await toolbox.call("echo")).result_json).toBe("{}");
    expect(payloads).toEqual(['{"a":1}', '{"b":2}', "{}"]);
  });
});
