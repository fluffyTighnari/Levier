/** JSON-RPC client for the independent MCP runtime (newline-delimited JSON). */
import net from "node:net";
import { StringDecoder } from "node:string_decoder";

import { McpRuntimeError } from "../errors.js";
import { ToolResult, ToolSpec, type McpBinding } from "../types.js";

export interface McpSessionInfo {
  session_id: string;
  tools: ToolSpec[];
}

export interface McpRuntimeClientOptions {
  default_timeout?: number;
}

interface PendingEntry {
  resolve: (value: Record<string, unknown>) => void;
  reject: (error: Error) => void;
  timer?: ReturnType<typeof setTimeout>;
}

function parseEndpoint(endpoint: string): net.NetConnectOpts {
  const value = endpoint.trim();
  if (value.startsWith("tcp://")) {
    const rest = value.slice("tcp://".length);
    const index = rest.lastIndexOf(":");
    if (index <= 0) throw new McpRuntimeError("MCP_RUNTIME_UNAVAILABLE", `invalid MCP runtime TCP endpoint: '${endpoint}'`, true);
    return { host: rest.slice(0, index), port: Number(rest.slice(index + 1)) };
  }
  if (!value.includes("://") && !value.includes("/") && !value.includes("\\") && value.includes(":")) {
    const index = value.lastIndexOf(":");
    const host = value.slice(0, index);
    const port = value.slice(index + 1);
    if (host && /^\d+$/.test(port)) return { host, port: Number(port) };
  }
  return { path: value };
}

function bindingDict(binding: McpBinding): Record<string, unknown> {
  return {
    server_name: binding.server_name,
    transport: binding.transport,
    command: binding.command,
    args: [...binding.args],
    env: { ...binding.env },
    url: binding.url,
    headers: { ...binding.headers },
    allowed_tools: [...binding.allowed_tools],
    namespace: binding.namespace,
  };
}

function parseToolSpec(tool: Record<string, unknown>): ToolSpec {
  let inputSchema: Record<string, unknown> = {};
  const rawJson = tool.input_schema_json;
  if (typeof rawJson === "string" && rawJson) {
    try {
      const parsed: unknown = JSON.parse(rawJson);
      if (parsed !== null && typeof parsed === "object" && !Array.isArray(parsed)) {
        inputSchema = parsed as Record<string, unknown>;
      }
    } catch {
      inputSchema = {};
    }
  } else if (tool.input_schema && typeof tool.input_schema === "object" && !Array.isArray(tool.input_schema)) {
    inputSchema = { ...(tool.input_schema as Record<string, unknown>) };
  }
  const rawTimeout = Number(tool.timeout_ms ?? 0);
  return new ToolSpec({
    name: String(tool.name ?? ""),
    description: String(tool.description ?? ""),
    input_schema: inputSchema,
    scope: "mcp",
    timeout_ms: Number.isFinite(rawTimeout) && rawTimeout > 0 ? Math.floor(rawTimeout) : 0,
    approval: String(tool.approval ?? "auto") === "human" ? "human" : "auto",
  });
}

export class McpRuntimeClient {
  readonly socket_path: string;
  readonly default_timeout: number;
  private socket: net.Socket | null = null;
  private buffer = "";
  private decoder = new StringDecoder("utf8");
  private nextId = 1;
  private readonly pending = new Map<number, PendingEntry>();
  private closing = false;
  private connectPromise: Promise<void> | null = null;

  constructor(socketPath: string, options: McpRuntimeClientOptions = {}) {
    if (!socketPath) throw new Error("socket_path is required");
    this.socket_path = socketPath;
    this.default_timeout = options.default_timeout ?? 30.0;
  }

  async health(): Promise<Record<string, unknown>> {
    const result = await this.request("mcp.health", {});
    return result !== null && typeof result === "object" && !Array.isArray(result)
      ? (result as Record<string, unknown>)
      : {};
  }

  async open(binding: McpBinding): Promise<McpSessionInfo> {
    const result = await this.request("mcp.open", bindingDict(binding), 60.0);
    if (result === null || typeof result !== "object" || Array.isArray(result)) {
      throw new McpRuntimeError("BAD_RESPONSE", "mcp.open returned an invalid result");
    }
    const record = result as Record<string, unknown>;
    const rawTools = Array.isArray(record.tools) ? record.tools : [];
    const tools = rawTools
      .filter(
        (item): item is Record<string, unknown> =>
          item !== null && typeof item === "object" && !Array.isArray(item),
      )
      .map(parseToolSpec);
    return { session_id: String(record.session_id ?? ""), tools };
  }

  async call(
    sessionId: string,
    toolName: string,
    argumentsJson: string,
    timeoutMs: number,
  ): Promise<ToolResult> {
    const timeout = Math.max(1, timeoutMs) / 1000;
    const result = await this.request(
      "mcp.call",
      {
        session_id: sessionId,
        tool_name: toolName,
        arguments_json: argumentsJson,
        timeout_ms: timeoutMs,
      },
      timeout + 5,
    );
    if (result === null || typeof result !== "object" || Array.isArray(result)) {
      throw new McpRuntimeError("BAD_RESPONSE", "mcp.call returned an invalid result");
    }
    const record = result as Record<string, unknown>;
    if (record.ok) {
      return new ToolResult({ ok: true, result_json: String(record.result_json ?? "") });
    }
    const error =
      record.error !== null && typeof record.error === "object" && !Array.isArray(record.error)
        ? (record.error as Record<string, unknown>)
        : {};
    return new ToolResult({
      ok: false,
      error_code: String(error.code ?? "TOOL_EXEC_ERROR"),
      error_message: String(error.message ?? ""),
      retryable: Boolean(error.retryable ?? false),
    });
  }

  async closeSession(sessionId: string): Promise<void> {
    if (!sessionId) return;
    await this.request("mcp.close", { session_id: sessionId });
  }

  close_session(sessionId: string): Promise<void> {
    return this.closeSession(sessionId);
  }

  async close(): Promise<void> {
    this.closing = true;
    this.failPending(new McpRuntimeError("MCP_RUNTIME_UNAVAILABLE", "client closed"));
    const socket = this.socket;
    this.socket = null;
    if (socket) {
      socket.removeAllListeners();
      socket.destroy();
    }
  }

  private failPending(error: Error): void {
    const entries = [...this.pending.values()];
    this.pending.clear();
    for (const entry of entries) {
      if (entry.timer !== undefined) clearTimeout(entry.timer);
      entry.reject(error);
    }
  }

  private handleLine(line: string): void {
    let response: unknown;
    try {
      response = JSON.parse(line);
    } catch {
      return;
    }
    if (response === null || typeof response !== "object" || Array.isArray(response)) return;
    const record = response as Record<string, unknown>;
    const id = record.id;
    if (typeof id !== "number") return;
    const entry = this.pending.get(id);
    if (!entry) return;
    this.pending.delete(id);
    if (entry.timer !== undefined) clearTimeout(entry.timer);
    entry.resolve(record);
  }

  private attach(socket: net.Socket): void {
    this.buffer = "";
    this.decoder = new StringDecoder("utf8");
    socket.on("data", (chunk: Buffer) => {
      this.buffer += this.decoder.write(chunk);
      for (;;) {
        const index = this.buffer.indexOf("\n");
        if (index < 0) break;
        const line = this.buffer.slice(0, index);
        this.buffer = this.buffer.slice(index + 1);
        this.handleLine(line);
      }
    });
    const fail = (reason: string): void => {
      if (this.socket === socket) this.socket = null;
      this.buffer = "";
      this.decoder = new StringDecoder("utf8");
      this.failPending(new McpRuntimeError("MCP_RUNTIME_UNAVAILABLE", reason, true));
    };
    socket.on("error", (error) => fail(`MCP runtime connection error: ${error.message}`));
    socket.on("close", () => fail("MCP runtime connection closed"));
  }

  private async ensureConnected(): Promise<void> {
    if (this.socket && !this.closing) return;
    if (this.closing) throw new McpRuntimeError("MCP_RUNTIME_UNAVAILABLE", "client is closed");
    if (this.connectPromise) return this.connectPromise;
    const promise = new Promise<void>((resolve, reject) => {
      let target: net.NetConnectOpts;
      try {
        target = parseEndpoint(this.socket_path);
      } catch (error) {
        reject(error);
        return;
      }
      const socket = net.createConnection(target);
      let settled = false;
      socket.once("connect", () => {
        if (settled) return;
        settled = true;
        this.socket = socket;
        this.attach(socket);
        resolve();
      });
      socket.once("error", (error) => {
        if (settled) return;
        settled = true;
        reject(
          new McpRuntimeError(
            "MCP_RUNTIME_UNAVAILABLE",
            `connect MCP runtime at ${this.socket_path}: ${error.message}`,
            true,
          ),
        );
      });
    });
    this.connectPromise = promise;
    try {
      await promise;
    } finally {
      this.connectPromise = null;
    }
  }

  private async request(
    method: string,
    params: Record<string, unknown>,
    timeoutSeconds?: number,
  ): Promise<unknown> {
    await this.ensureConnected();
    const socket = this.socket;
    if (!socket || this.closing) {
      throw new McpRuntimeError("MCP_RUNTIME_UNAVAILABLE", "client is closed", true);
    }
    const id = this.nextId;
    this.nextId += 1;
    const timeout = timeoutSeconds ?? this.default_timeout;
    const responsePromise = new Promise<Record<string, unknown>>((resolve, reject) => {
      const entry: PendingEntry = { resolve, reject };
      entry.timer = setTimeout(() => {
        this.pending.delete(id);
        reject(
          new McpRuntimeError(
            "MCP_RUNTIME_TIMEOUT",
            `MCP runtime did not answer '${method}' in time`,
            true,
          ),
        );
      }, timeout * 1000);
      this.pending.set(id, entry);
    });
    try {
      socket.write(`${JSON.stringify({ jsonrpc: "2.0", id, method, params })}\n`);
    } catch (error) {
      const entry = this.pending.get(id);
      if (entry?.timer !== undefined) clearTimeout(entry.timer);
      this.pending.delete(id);
      throw new McpRuntimeError(
        "MCP_RUNTIME_UNAVAILABLE",
        `write MCP runtime request failed: ${error instanceof Error ? error.message : String(error)}`,
        true,
      );
    }
    let response: Record<string, unknown>;
    try {
      response = await responsePromise;
    } finally {
      const entry = this.pending.get(id);
      if (entry?.timer !== undefined) clearTimeout(entry.timer);
      this.pending.delete(id);
    }
    const error = response.error;
    if (error !== null && typeof error === "object" && !Array.isArray(error)) {
      const record = error as Record<string, unknown>;
      const data =
        record.data !== null && typeof record.data === "object" && !Array.isArray(record.data)
          ? (record.data as Record<string, unknown>)
          : {};
      throw new McpRuntimeError(
        String(record.code ?? "MCP_RUNTIME_ERROR"),
        String(record.message ?? "MCP runtime error"),
        Boolean(data.retryable ?? false),
      );
    }
    return response.result;
  }
}
