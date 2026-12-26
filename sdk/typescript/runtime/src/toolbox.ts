/** Unified tool surface over App, global, Runtime-local and MCP tools. */
import { ToolResult, ToolSpec } from "./types.js";

export type ToolCaller = (payload: string, invocationId: string) => Promise<ToolResult>;

export class Tool {
  readonly name: string;
  readonly description: string;
  readonly schema_json: string;
  readonly scope: string;
  readonly timeout_ms: number;
  readonly approval: string;
  private readonly caller: ToolCaller;

  constructor(init: {
    name: string;
    description?: string;
    schema_json?: string;
    scope?: string;
    timeout_ms?: number;
    approval?: string;
    caller: ToolCaller;
  }) {
    this.name = init.name;
    this.description = init.description ?? "";
    this.schema_json = init.schema_json ?? "{}";
    this.scope = init.scope ?? "global";
    this.timeout_ms = init.timeout_ms ?? 0;
    this.approval = init.approval ?? "auto";
    this.caller = init.caller;
  }

  async call(
    arguments_: Record<string, unknown> | string | null | undefined = undefined,
    options: { invocation_id?: string } = {},
  ): Promise<ToolResult> {
    let payload: string;
    if (arguments_ === null || arguments_ === undefined) payload = "{}";
    else if (typeof arguments_ === "string") payload = arguments_;
    else if (typeof arguments_ === "object" && !Array.isArray(arguments_)) {
      payload = JSON.stringify(arguments_);
    } else {
      throw new TypeError("tool arguments must be a mapping or JSON string");
    }
    return this.caller(payload, options.invocation_id ?? "");
  }
}

export class Toolbox implements Iterable<Tool> {
  readonly tools: Tool[];
  private readonly byName: Map<string, Tool>;
  mcpClient: {
    close_session(session_id: string): Promise<void>;
    close(): Promise<void>;
  } | null = null;
  mcpSessions: string[] = [];
  logger?: { warn?: (message: string, meta?: Record<string, unknown>) => void };

  constructor(
    tools: Tool[],
    options: {
      mcp?: Toolbox["mcpClient"];
      sessions?: string[];
      logger?: Toolbox["logger"];
    } = {},
  ) {
    this.tools = [...tools];
    this.byName = new Map(this.tools.map((tool) => [tool.name, tool]));
    this.mcpClient = options.mcp ?? null;
    this.mcpSessions = [...(options.sessions ?? [])];
    this.logger = options.logger;
  }

  static async open(ctx: unknown): Promise<Toolbox> {
    const context = ctx as {
      tools: ToolSpec[];
      logger?: {
        warn?: (message: string, meta?: Record<string, unknown>) => void;
      };
      callTool: (
        name: string,
        args: string,
        options: { invocation_id: string },
      ) => Promise<ToolResult>;
      openMcpTools?: () => Promise<{
        tools: Tool[];
        mcp?: Toolbox["mcpClient"];
        sessions?: string[];
      }>;
    };
    const tools: Tool[] = [];
    const seen = new Set<string>();
    for (const spec of context.tools) {
      if (seen.has(spec.name)) continue;
      seen.add(spec.name);
      tools.push(
        new Tool({
          name: spec.name,
          description: spec.description,
          schema_json: JSON.stringify(spec.input_schema),
          scope: spec.scope,
          timeout_ms: spec.timeout_ms,
          approval: spec.approval,
          caller: (payload, invocationId) =>
            context.callTool(spec.name, payload, { invocation_id: invocationId }),
        }),
      );
    }
    let mcp: Toolbox["mcpClient"] | undefined;
    let sessions: string[] = [];
    if (typeof context.openMcpTools === "function") {
      const opened = await context.openMcpTools();
      mcp = opened.mcp;
      sessions = opened.sessions ?? [];
      for (const tool of opened.tools) {
        if (seen.has(tool.name)) {
          context.logger?.warn?.("MCP tool conflicts with visible tool; skipping", {
            tool: tool.name,
          });
          continue;
        }
        seen.add(tool.name);
        tools.push(tool);
      }
    }
    return new Toolbox(tools, { mcp, sessions, logger: context.logger });
  }

  get length(): number {
    return this.tools.length;
  }

  [Symbol.iterator](): Iterator<Tool> {
    return this.tools[Symbol.iterator]();
  }

  at(index: number): Tool | undefined {
    const normalized = index < 0 ? this.tools.length + index : index;
    return this.tools[normalized];
  }

  find(name: string): Tool | null {
    return this.byName.get(name) ?? null;
  }

  local(): Tool[] {
    return this.tools.filter((tool) => tool.scope !== "mcp");
  }

  mcp(): Tool[] {
    return this.tools.filter((tool) => tool.scope === "mcp");
  }

  specs(): ToolSpec[] {
    return this.tools.map((tool) => {
      let schema: Record<string, unknown> = {};
      try {
        const parsed: unknown = JSON.parse(tool.schema_json || "{}");
        if (parsed !== null && typeof parsed === "object" && !Array.isArray(parsed)) {
          schema = parsed as Record<string, unknown>;
        }
      } catch {
        schema = {};
      }
      return new ToolSpec({
        name: tool.name,
        description: tool.description,
        input_schema: schema,
        scope: tool.scope,
        timeout_ms: tool.timeout_ms,
        approval: tool.approval,
      });
    });
  }

  async call(
    name: string,
    arguments_: Record<string, unknown> | string | null | undefined = undefined,
    options: { invocation_id?: string } = {},
  ): Promise<ToolResult> {
    const tool = this.byName.get(name);
    if (!tool) {
      return new ToolResult({
        ok: false,
        error_code: "TOOL_NOT_FOUND",
        error_message: `unknown tool '${name}'`,
      });
    }
    return tool.call(arguments_, options);
  }

  async close(): Promise<void> {
    if (this.mcpClient === null) return;
    for (const sessionId of this.mcpSessions) {
      try {
        await this.mcpClient.close_session(sessionId);
      } catch (error) {
        this.logger?.warn?.("close MCP session failed", { error: String(error) });
      }
    }
    this.mcpSessions = [];
    const client = this.mcpClient;
    this.mcpClient = null;
    await client.close();
  }
}
