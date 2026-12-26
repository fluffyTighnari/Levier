import net from "node:net";

import { afterEach, describe, expect, it } from "vitest";

import {
  EventType,
  ModelConfig,
  ToolCallError,
  ToolSpec,
  type McpBinding,
} from "levier-runtime";
import { LLMResponse } from "levier-runtime/llm";
import { McpRuntimeClient } from "levier-runtime/mcp";
import { CheckpointState, ReactAgent } from "levier-runtime/react";
import { FakeChannel, makeContext, waitFor } from "./helpers.js";

interface RpcRequest {
  id: number;
  method: string;
  params: Record<string, unknown>;
}

class FakeMcpServer {
  readonly requests: RpcRequest[] = [];
  readonly sockets = new Set<net.Socket>();
  private readonly server: net.Server;
  port = 0;
  slowHealth = false;
  slowMs = 120;
  dropOnHealth = false;
  failClose = false;
  slowCall = false;
  includeApprove = false;
  approveCalls = 0;

  constructor() {
    this.server = net.createServer((socket) => {
      this.sockets.add(socket);
      socket.on("close", () => this.sockets.delete(socket));
      let buffer = "";
      socket.on("data", (chunk) => {
        buffer += chunk.toString("utf8");
        for (;;) {
          const index = buffer.indexOf("\n");
          if (index < 0) break;
          const line = buffer.slice(0, index);
          buffer = buffer.slice(index + 1);
          const request = JSON.parse(line) as RpcRequest;
          this.requests.push(request);
          void this.respond(request, socket);
        }
      });
    });
  }

  async start(): Promise<void> {
    await new Promise<void>((resolve) => this.server.listen(0, "127.0.0.1", resolve));
    this.port = (this.server.address() as net.AddressInfo).port;
  }

  endpoint(): string {
    return `tcp://127.0.0.1:${this.port}`;
  }

  private write(socket: net.Socket, payload: Record<string, unknown>): void {
    if (!socket.destroyed) socket.write(`${JSON.stringify(payload)}\n`);
  }

  private async respond(request: RpcRequest, socket: net.Socket): Promise<void> {
    const reply = (result: unknown) => this.write(socket, { jsonrpc: "2.0", id: request.id, result });
    switch (request.method) {
      case "mcp.health": {
        if (this.dropOnHealth) {
          socket.destroy();
          return;
        }
        if (this.slowHealth) await new Promise((resolve) => setTimeout(resolve, this.slowMs));
        reply({ ok: true });
        return;
      }
      case "mcp.open": {
        if (request.params.server_name === "bad") {
          this.write(socket, {
            jsonrpc: "2.0",
            id: request.id,
            error: { code: "MCP_SERVER_ERROR", message: "open failed", data: { retryable: true } },
          });
          return;
        }
        if (request.params.server_name === "nosession") {
          reply({ session_id: "", tools: [] });
          return;
        }
        const tools = [
          {
            name: "mcp__fs__read",
            description: "Read a file",
            input_schema_json: '{"type":"object","properties":{"path":{"type":"string"}}}',
          },
          { name: "mcp__fs__fail", description: "Fails", input_schema_json: '{"type":"object"}' },
          { name: "mcp__fs__conflict", description: "Conflict", input_schema_json: "{}" },
          { name: "mcp__fs__slow", description: "Slow", input_schema_json: "{}" },
          {
            name: "mcp__fs__timed",
            description: "Timed",
            input_schema_json: "{}",
            timeout_ms: 2500,
            approval: "human",
          },
        ];
        if (this.includeApprove) {
          tools.push({
            name: "mcp__fs__approve",
            description: "Needs approval",
            input_schema_json: "{}",
            timeout_ms: 0,
            approval: "human",
          });
        }
        reply({ session_id: "sess-fs", tools });
        return;
      }
      case "mcp.call": {
        if (request.params.tool_name === "mcp__fs__approve") {
          if (this.approveCalls === 0) {
            this.approveCalls += 1;
            reply({
              ok: false,
              error: {
                code: "TOOL_APPROVAL_REQUIRED",
                message: "needs approval",
                retryable: false,
              },
            });
            return;
          }
          reply({ ok: true, result_json: '{"approved":true}' });
          return;
        }
        if (request.params.tool_name === "mcp__fs__slow" && this.slowCall) {
          await new Promise((resolve) => setTimeout(resolve, 2000));
          reply({ ok: true, result_json: "{}" });
          return;
        }
        if (request.params.tool_name === "mcp__fs__fail") {
          reply({
            ok: false,
            error: { code: "MCP_TOOL_FAILED", message: "bad", retryable: true },
          });
          return;
        }
        reply({ ok: true, result_json: '{"content":"hello"}' });
        return;
      }
      case "mcp.close": {
        if (this.failClose) {
          this.write(socket, {
            jsonrpc: "2.0",
            id: request.id,
            error: { code: "MCP_CLOSE_FAILED", message: "no", data: { retryable: false } },
          });
          return;
        }
        reply({});
        return;
      }
      default:
        this.write(socket, {
          jsonrpc: "2.0",
          id: request.id,
          error: { code: "METHOD_NOT_FOUND", message: "unknown method" },
        });
    }
  }

  async close(): Promise<void> {
    for (const socket of this.sockets) socket.destroy();
    await new Promise<void>((resolve) => this.server.close(() => resolve()));
  }
}

const servers: FakeMcpServer[] = [];
async function startServer(): Promise<FakeMcpServer> {
  const server = new FakeMcpServer();
  await server.start();
  servers.push(server);
  return server;
}

afterEach(async () => {
  delete process.env.LEVIER_MCP_RUNTIME_SOCKET;
  for (const server of servers.splice(0)) await server.close();
});

function binding(overrides: Partial<McpBinding> = {}): McpBinding {
  return {
    server_name: "fs",
    transport: "stdio",
    command: "mcp-fs",
    args: ["--root", "/tmp"],
    env: { MODE: "test" },
    url: "",
    headers: {},
    allowed_tools: ["read"],
    namespace: "mcp__fs__",
    ...overrides,
  };
}

describe("MCP runtime client", () => {
  it("opens sessions, maps tools, calls tools, correlates concurrent responses and closes", async () => {
    const server = await startServer();
    server.slowHealth = true;
    server.slowMs = 30;
    const client = new McpRuntimeClient(server.endpoint(), { default_timeout: 1 });
    const [health, session] = await Promise.all([client.health(), client.open(binding())]);
    expect(health).toEqual({ ok: true });
    expect(session.session_id).toBe("sess-fs");
    expect(session.tools.map((tool) => tool.name)).toEqual([
      "mcp__fs__read",
      "mcp__fs__fail",
      "mcp__fs__conflict",
      "mcp__fs__slow",
      "mcp__fs__timed",
    ]);
    expect(session.tools[0]).toMatchObject({
      description: "Read a file",
      scope: "mcp",
      input_schema: { type: "object", properties: { path: { type: "string" } } },
    });
    expect(session.tools.find((tool) => tool.name === "mcp__fs__timed")).toMatchObject({
      timeout_ms: 2500,
      approval: "human",
    });
    const openRequest = server.requests.find((r) => r.method === "mcp.open")!;
    expect(openRequest.params).toMatchObject({
      server_name: "fs",
      transport: "stdio",
      command: "mcp-fs",
      args: ["--root", "/tmp"],
      namespace: "mcp__fs__",
    });

    const ok = await client.call("sess-fs", "mcp__fs__read", '{"path":"/x"}', 1000);
    expect(ok).toMatchObject({ ok: true, result_json: '{"content":"hello"}' });
    const callRequest = server.requests.find((r) => r.method === "mcp.call")!;
    expect(callRequest.params).toMatchObject({
      session_id: "sess-fs",
      tool_name: "mcp__fs__read",
      arguments_json: '{"path":"/x"}',
      timeout_ms: 1000,
    });
    const failed = await client.call("sess-fs", "mcp__fs__fail", "{}", 1000);
    expect(failed).toMatchObject({
      ok: false,
      error_code: "MCP_TOOL_FAILED",
      error_message: "bad",
      retryable: true,
    });
    await client.closeSession("sess-fs");
    expect(server.requests.some((r) => r.method === "mcp.close")).toBe(true);
    await client.close();
  });

  it("maps open errors, timeouts and connection failures", async () => {
    const server = await startServer();
    const client = new McpRuntimeClient(server.endpoint(), { default_timeout: 1 });
    await expect(client.open(binding({ server_name: "bad" }))).rejects.toMatchObject({
      name: "McpRuntimeError",
      code: "MCP_SERVER_ERROR",
      message: "open failed",
      retryable: true,
    });
    await client.close();

    server.slowHealth = true;
    server.slowMs = 200;
    const slow = new McpRuntimeClient(server.endpoint(), { default_timeout: 0.02 });
    await expect(slow.health()).rejects.toMatchObject({
      code: "MCP_RUNTIME_TIMEOUT",
      retryable: true,
    });
    await slow.close();

    const unreachable = new McpRuntimeClient("tcp://127.0.0.1:1", { default_timeout: 0.2 });
    await expect(unreachable.health()).rejects.toMatchObject({
      code: "MCP_RUNTIME_UNAVAILABLE",
      retryable: true,
    });
    await unreachable.close();
    await expect(unreachable.health()).rejects.toMatchObject({ code: "MCP_RUNTIME_UNAVAILABLE" });

    server.slowHealth = false;
    server.dropOnHealth = true;
    const dropping = new McpRuntimeClient(server.endpoint(), { default_timeout: 1 });
    await expect(dropping.health()).rejects.toMatchObject({
      code: "MCP_RUNTIME_UNAVAILABLE",
      retryable: true,
    });
    await dropping.close();
  });
});

describe("RunContext MCP toolbox integration", () => {
  it("opens MCP bindings lazily, skips conflicts, routes calls and closes sessions", async () => {
    const server = await startServer();
    process.env.LEVIER_MCP_RUNTIME_SOCKET = server.endpoint();
    const warnings: Array<{ message: string; meta?: Record<string, unknown> }> = [];
    const channel = new FakeChannel();
    const { ctx } = makeContext({
      channel,
      tools: [new ToolSpec({ name: "mcp__fs__conflict", description: "Control", scope: "local" })],
      mcp_bindings: [binding()],
      capabilities: new Set(["runtime_tools"]),
      logger: { warn: (message: string, meta?: Record<string, unknown>) => warnings.push({ message, meta }) },
    });
    const toolbox = await ctx.toolbox();
    expect(toolbox.tools.map((tool) => tool.name).sort()).toEqual([
      "mcp__fs__conflict",
      "mcp__fs__fail",
      "mcp__fs__read",
      "mcp__fs__slow",
      "mcp__fs__timed",
    ]);
    expect(toolbox.mcp().map((tool) => tool.name).sort()).toEqual([
      "mcp__fs__fail",
      "mcp__fs__read",
      "mcp__fs__slow",
      "mcp__fs__timed",
    ]);
    expect(toolbox.specs().find((spec) => spec.name === "mcp__fs__timed")).toMatchObject({
      timeout_ms: 2500,
      approval: "human",
    });
    expect(warnings.some((w) => String(w.meta?.tool) === "mcp__fs__conflict")).toBe(true);

    expect(await ctx.callJson("mcp__fs__read", { path: "/x" })).toEqual({ content: "hello" });
    const call = server.requests.find((r) => r.method === "mcp.call")!;
    expect(call.params).toMatchObject({
      session_id: "sess-fs",
      tool_name: "mcp__fs__read",
      arguments_json: '{"path":"/x"}',
      timeout_ms: 1000,
    });
    expect(await ctx.callJson("mcp__fs__timed", {})).toEqual({ content: "hello" });
    expect(
      server.requests.filter((r) => r.method === "mcp.call").at(-1)!.params,
    ).toMatchObject({ tool_name: "mcp__fs__timed", timeout_ms: 2500 });
    expect(await ctx.callJson("mcp__fs__timed", {}, { timeout_ms: 7 })).toEqual({
      content: "hello",
    });
    expect(
      server.requests.filter((r) => r.method === "mcp.call").at(-1)!.params,
    ).toMatchObject({ tool_name: "mcp__fs__timed", timeout_ms: 7 });
    await expect(ctx.callJson("mcp__fs__fail", {})).rejects.toBeInstanceOf(ToolCallError);
    try {
      await ctx.callJson("mcp__fs__fail", {});
    } catch (error) {
      expect(error).toMatchObject({ error_code: "MCP_TOOL_FAILED", retryable: true });
    }
    const begin = channel.sent.find(
      (e) => e.event?.type === EventType.TOOL_CALL_BEGIN && e.event.data?.tool_scope === "mcp",
    )!.event!;
    expect(begin.data).toMatchObject({ tool_name: "mcp__fs__read", tool_scope: "mcp" });
    const end = channel.sent.find(
      (e) => e.event?.type === EventType.TOOL_CALL_END && e.event.data?.tool_name === "mcp__fs__read",
    )!.event!;
    expect(end.data).toMatchObject({ ok: true, tool_scope: "mcp" });

    await ctx.closeToolbox();
    await waitFor(() => server.requests.filter((r) => r.method === "mcp.close").length >= 1);
  });

  it("emits an ERROR and skips failed MCP bindings", async () => {
    const server = await startServer();
    process.env.LEVIER_MCP_RUNTIME_SOCKET = server.endpoint();
    const channel = new FakeChannel();
    const { ctx } = makeContext({
      channel,
      mcp_bindings: [binding({ server_name: "bad" })],
      capabilities: new Set<string>(),
    });
    const toolbox = await ctx.toolbox();
    expect(toolbox.length).toBe(0);
    const error = channel.sent.find((e) => e.event?.type === EventType.ERROR)!.event!;
    expect(error.data).toMatchObject({
      code: "MCP_SERVER_ERROR",
      message: "open failed",
      retryable: true,
    });
    await ctx.closeToolbox();
  });

  it("warns and skips when bindings exist but no MCP socket is configured", async () => {
    const warnings: string[] = [];
    const { ctx } = makeContext({
      mcp_bindings: [binding()],
      mcp_socket: "",
      logger: { warn: (message: string) => warnings.push(message) },
    });
    const toolbox = await ctx.toolbox();
    expect(toolbox.length).toBe(0);
    expect(warnings.some((message) => message.includes("no MCP runtime socket"))).toBe(true);
  });

  it("emits ERROR for an empty MCP session and maps slow MCP calls to TOOL_TIMEOUT", async () => {
    const server = await startServer();
    process.env.LEVIER_MCP_RUNTIME_SOCKET = server.endpoint();
    const noSessionChannel = new FakeChannel();
    const noSession = makeContext({
      channel: noSessionChannel,
      mcp_bindings: [binding({ server_name: "nosession" })],
      capabilities: new Set<string>(),
    }).ctx;
    const toolbox = await noSession.toolbox();
    expect(toolbox.length).toBe(0);
    expect(
      noSessionChannel.sent.find((e) => e.event?.type === EventType.ERROR)!.event!.data,
    ).toMatchObject({
      code: "MCP_RUNTIME_ERROR",
      retryable: true,
    });
    const noSessionData = noSessionChannel.sent.find(
      (e) => e.event?.type === EventType.ERROR,
    )!.event!.data as Record<string, unknown> | undefined;
    expect(String(noSessionData?.message ?? "")).toContain("returned no session");

    server.slowCall = true;
    const slowChannel = new FakeChannel();
    const slow = makeContext({
      channel: slowChannel,
      mcp_bindings: [binding()],
      capabilities: new Set<string>(),
    }).ctx;
    await slow.toolbox();
    const result = await slow.callTool("mcp__fs__slow", {}, { timeout_ms: 1 });
    expect(result).toMatchObject({
      ok: false,
      error_code: "TOOL_TIMEOUT",
      retryable: true,
    });
    await slow.closeToolbox();
    // Routes are cleared after closing: calls fall back to the control-plane bridge.
    await slow.callTool("mcp__fs__read", {});
    expect(
      slowChannel.sent.some((e) => e.tool_call_request?.tool_name === "mcp__fs__read"),
    ).toBe(true);
  }, 10000);

  it("routes approval pause and resume of an MCP tool through MCP instead of the control bridge", async () => {
    const server = await startServer();
    server.includeApprove = true;
    process.env.LEVIER_MCP_RUNTIME_SOCKET = server.endpoint();
    const model = new ModelConfig({ provider: "scripted", model: "m", api_key: "k" });
    const firstChannel = new FakeChannel();
    const first = makeContext({
      channel: firstChannel,
      model,
      mcp_bindings: [binding()],
      capabilities: new Set(["checkpoint", "waiting", "runtime_tools"]),
      mcp_socket: server.endpoint(),
    });
    const firstLlm = {
      async complete() {
        return new LLMResponse({
          tool_calls: [
            {
              call_id: "c1",
              name: "mcp__fs__approve",
              arguments_json: "{}",
            },
          ],
        });
      },
    };
    expect(await new ReactAgent(firstLlm).run(first.ctx)).toBe("waiting");
    expect(
      firstChannel.sent.some((envelope) => envelope.tool_call_request),
    ).toBe(false);
    const approvalEnd = firstChannel.sent.find(
      (envelope) => envelope.event?.type === EventType.TOOL_CALL_END,
    )!.event!;
    expect(approvalEnd.data).toMatchObject({
      tool_name: "mcp__fs__approve",
      ok: false,
      error_code: "TOOL_APPROVAL_REQUIRED",
    });
    const checkpoint = CheckpointState.decode(
      firstChannel.sent.find((envelope) => envelope.checkpoint)!.checkpoint!
        .state,
    );
    expect(checkpoint.pending_call).toMatchObject({
      call_id: "c1",
      name: "mcp__fs__approve",
      kind: "permission",
    });
    expect(server.approveCalls).toBe(1);

    const resumedChannel = new FakeChannel();
    const resumed = makeContext({
      channel: resumedChannel,
      model,
      mcp_bindings: [binding()],
      capabilities: new Set(["checkpoint", "waiting", "runtime_tools"]),
      mcp_socket: server.endpoint(),
      resume_from: checkpoint.encode(),
      resume_value: { approve: true },
      resume_value_set: true,
    });
    let resumedMessages: unknown[] = [];
    const resumedLlm = {
      async complete(messages: unknown) {
        resumedMessages = [...(messages as unknown[])];
        return new LLMResponse({ content: "done" });
      },
    };
    expect(await new ReactAgent(resumedLlm).run(resumed.ctx)).toBe("completed");
    expect(
      resumedChannel.sent.some((envelope) => envelope.tool_call_request),
    ).toBe(false);
    expect(server.approveCalls).toBe(1);
    expect(
      server.requests.filter((request) => request.method === "mcp.call"),
    ).toHaveLength(2);
    const toolMessage = (resumedMessages as Array<Record<string, unknown>>).at(-1)!;
    expect(toolMessage).toMatchObject({
      role: "tool",
      tool_call_id: "c1",
      content: '{"approved":true}',
    });
    const resumedEnd = resumedChannel.sent.find(
      (envelope) => envelope.event?.type === EventType.TOOL_CALL_END,
    )!.event!;
    expect(resumedEnd.data).toMatchObject({
      tool_name: "mcp__fs__approve",
      ok: true,
      result_json: '{"approved":true}',
    });
  }, 10000);

  it("warns when closing an MCP session fails and still closes the client", async () => {
    const server = await startServer();
    server.failClose = true;
    process.env.LEVIER_MCP_RUNTIME_SOCKET = server.endpoint();
    const warnings: string[] = [];
    const { ctx } = makeContext({
      mcp_bindings: [binding()],
      capabilities: new Set<string>(),
      logger: { warn: (message: string) => warnings.push(message) },
    });
    await ctx.toolbox();
    await expect(ctx.closeToolbox()).resolves.toBeUndefined();
    expect(warnings.some((message) => message.includes("close MCP session failed"))).toBe(true);
    await waitFor(() => server.sockets.size === 0);
  });
});
