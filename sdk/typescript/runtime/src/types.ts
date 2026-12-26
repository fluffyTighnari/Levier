/** Canonical L1 Runtime models and wire-boundary adapters. */
import {
  Struct,
} from "./gen/messages/google/protobuf/struct.js";
import {
  ToolApproval,
  ToolScope,
  type ChatMessage,
  type McpBinding as ProtoMcpBinding,
  type ModelProfile,
  type TimeoutProfile,
  type ToolCall as ProtoToolCall,
  type ToolCallResult as ProtoToolCallResult,
  type ToolManifest,
} from "./gen/messages/middleware/runtime/v1/runtime.js";
import { ToolCallError } from "./errors.js";

export const UNSET = Symbol("UNSET");

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

export function cloneJson<T>(value: T): T {
  return JSON.parse(JSON.stringify(value)) as T;
}

export type MessageRole = "system" | "user" | "assistant" | "tool";

export interface ToolCall {
  call_id: string;
  name: string;
  arguments_json?: string;
  invocation_id?: string;
}

export interface Message {
  role: MessageRole;
  content: string;
  name?: string;
  tool_call_id?: string;
  tool_calls?: ToolCall[];
}

function toolCallFromProto(value: ProtoToolCall): ToolCall {
  const call: ToolCall = { call_id: value.call_id, name: value.name };
  if (value.arguments_json) call.arguments_json = value.arguments_json;
  if (value.invocation_id) call.invocation_id = value.invocation_id;
  return call;
}

function toolCallToProto(value: ToolCall): ProtoToolCall {
  return {
    call_id: value.call_id ?? "",
    name: value.name ?? "",
    arguments_json: value.arguments_json ?? "",
    invocation_id: value.invocation_id ?? "",
  };
}

export function messageFromProto(value: ChatMessage): Message {
  const message: Message = { role: value.role as MessageRole, content: value.content };
  if (value.name) message.name = value.name;
  if (value.tool_call_id) message.tool_call_id = value.tool_call_id;
  if (value.tool_calls && value.tool_calls.length > 0) {
    message.tool_calls = value.tool_calls.map(toolCallFromProto);
  }
  return message;
}

export function messageToProto(value: Message): ChatMessage {
  return {
    role: value.role,
    content: value.content ?? "",
    name: value.name ?? "",
    tool_call_id: value.tool_call_id ?? "",
    tool_calls: (value.tool_calls ?? []).map(toolCallToProto),
  };
}

export class ModelConfig {
  provider: string;
  model: string;
  declare api_key: string;
  base_url: string;
  params: Record<string, string>;

  constructor(init: {
    provider?: string;
    model?: string;
    api_key?: string;
    base_url?: string;
    params?: Record<string, string>;
  } = {}) {
    this.provider = init.provider ?? "";
    this.model = init.model ?? "";
    Object.defineProperty(this, "api_key", {
      value: init.api_key ?? "",
      enumerable: false,
      writable: true,
      configurable: true,
    });
    this.base_url = init.base_url ?? "";
    this.params = { ...(init.params ?? {}) };
  }

  static fromProfile(value: ModelProfile): ModelConfig {
    return new ModelConfig({
      provider: value.provider,
      model: value.model,
      api_key: value.api_key,
      base_url: value.base_url,
      params: { ...value.params },
    });
  }

  static fromProto(value: ModelProfile | undefined): ModelConfig | null {
    if (!value || !value.provider || !value.model) return null;
    return ModelConfig.fromProfile(value);
  }

  toJSON(): Record<string, unknown> {
    return {
      provider: this.provider,
      model: this.model,
      base_url: this.base_url,
      params: { ...this.params },
    };
  }
}

export class ToolSpec {
  name: string;
  description: string;
  input_schema: Record<string, unknown>;
  scope: string;
  timeout_ms: number;
  approval: string;

  constructor(init: {
    name: string;
    description?: string;
    input_schema?: Record<string, unknown>;
    scope?: string;
    timeout_ms?: number;
    approval?: string;
  }) {
    this.name = init.name;
    this.description = init.description ?? "";
    this.input_schema = { ...(init.input_schema ?? {}) };
    this.scope = init.scope ?? "global";
    this.timeout_ms = init.timeout_ms ?? 0;
    this.approval = init.approval ?? "auto";
  }

  static fromManifest(value: ToolManifest): ToolSpec {
    let schema: Record<string, unknown> = {};
    if (value.input_schema_json) {
      try {
        const parsed: unknown = JSON.parse(value.input_schema_json);
        if (isPlainObject(parsed)) schema = parsed;
      } catch {
        schema = {};
      }
    }
    const scope =
      value.scope === ToolScope.LOCAL
        ? "local"
        : value.scope === ToolScope.GLOBAL
          ? "global"
          : "global";
    const approval = value.approval === ToolApproval.TOOL_APPROVAL_HUMAN ? "human" : "auto";
    return new ToolSpec({
      name: value.name,
      description: value.description,
      input_schema: schema,
      scope,
      approval,
      timeout_ms: Number(value.timeout_ms || 0),
    });
  }

  inputSchemaJson(): string {
    return JSON.stringify(this.input_schema);
  }
}

export interface McpBinding {
  server_name: string;
  transport: string;
  command: string;
  args: string[];
  env: Record<string, string>;
  url: string;
  headers: Record<string, string>;
  allowed_tools: string[];
  namespace: string;
}

export function mcpBindingFromProto(value: ProtoMcpBinding): McpBinding {
  return {
    server_name: value.server_name,
    transport: value.transport,
    command: value.command,
    args: [...value.args],
    env: { ...value.env },
    url: value.url,
    headers: { ...value.headers },
    allowed_tools: [...value.allowed_tools],
    namespace: value.namespace,
  };
}

export class Timeouts {
  run_ms: number;
  tool_ms: number;

  constructor(init: { run_ms?: number; tool_ms?: number } = {}) {
    this.run_ms = init.run_ms ?? 0;
    this.tool_ms = init.tool_ms ?? 0;
  }

  static fromProto(value: TimeoutProfile | undefined): Timeouts {
    if (!value) return new Timeouts();
    const run = Number(value.run_timeout_ms || 0);
    const tool = Number(value.tool_timeout_ms || 0);
    return new Timeouts({
      run_ms: Number.isFinite(run) ? run : 0,
      tool_ms: Number.isFinite(tool) ? tool : 0,
    });
  }
}

export class ToolResult {
  ok: boolean;
  result_json: string;
  error_code: string;
  error_message: string;
  retryable: boolean;

  constructor(init: {
    ok: boolean;
    result_json?: string;
    error_code?: string;
    error_message?: string;
    retryable?: boolean;
  }) {
    this.ok = init.ok;
    this.result_json = init.result_json ?? "";
    this.error_code = init.error_code ?? "";
    this.error_message = init.error_message ?? "";
    this.retryable = init.retryable ?? false;
  }

  static fromProto(value: ProtoToolCallResult): ToolResult {
    return new ToolResult({
      ok: value.ok,
      result_json: value.result_json,
      error_code: value.error?.code ?? "",
      error_message: value.error?.message ?? "",
      retryable: value.error?.retryable ?? false,
    });
  }

  json(defaultValue: unknown = UNSET): unknown {
    if (!this.ok) {
      if (defaultValue !== UNSET) return defaultValue;
      throw ToolCallError.fromResult(this);
    }
    if (!this.result_json.trim()) return null;
    try {
      return JSON.parse(this.result_json);
    } catch (error) {
      throw new ToolCallError({
        tool_name: "",
        error_code: "BAD_TOOL_RESULT",
        error_message: `tool result is not valid JSON: ${error instanceof Error ? error.message : String(error)}`,
        retryable: false,
        result: this,
      });
    }
  }
}

export function paramsFromProto(value: unknown): Record<string, unknown> {
  if (!value) return {};
  if (isPlainObject(value)) {
    if ("fields" in value && isPlainObject(value.fields)) {
      try {
        const unwrapped = Struct.unwrap(value as unknown as Struct);
        if (isPlainObject(unwrapped)) return unwrapped;
      } catch {
        // fall through
      }
      return { ...value.fields };
    }
    return { ...value };
  }
  return {};
}

export interface Event {
  run_id: string;
  attempt: number;
  seq: number;
  source: string;
  event_type: string;
  ts_ms: number;
  data: Record<string, unknown>;
  name?: string;
  schema_version?: string;
  ephemeral?: boolean;
}

export interface RunRef {
  run_id: string;
  status: string;
  attempt?: number;
  session_id?: string;
  trace_id?: string;
  [key: string]: unknown;
}

export interface SessionRef {
  session_id: string;
  app_id?: string;
  status?: string;
  [key: string]: unknown;
}

export interface Checkpoint {
  session_id: string;
  event_seq_watermark: number;
  state: Uint8Array;
}
