/** Anthropic Messages API provider. */
import {
  LLMError,
  LLMResponse,
  type DeltaCallback,
  type LLMProvider,
  type Message,
  type ModelConfig,
  type ToolCall,
  type ToolSpec,
} from "./base.js";
import {
  FetchTransport,
  HTTPTransportError,
  collectBody,
  type LLMHttpRequest,
  type LLMHttpTransport,
} from "./http.js";

const DEFAULT_BASE_URL = "https://api.anthropic.com/v1/messages";
const DEFAULT_MAX_TOKENS = 4096;
const DEFAULT_ANTHROPIC_VERSION = "2023-06-01";
const RETRYABLE_STATUS = new Set([408, 409, 429, 500, 502, 503, 504, 529]);

const ERROR_CODE_BY_TYPE: Record<string, string> = {
  authentication_error: "AUTH_FAILED",
  permission_error: "AUTH_FAILED",
  invalid_api_key: "AUTH_FAILED",
  invalid_request_error: "BAD_REQUEST",
  not_found_error: "BAD_REQUEST",
  rate_limit_error: "RATE_LIMITED",
  rate_limit_exceeded: "RATE_LIMITED",
  overloaded_error: "PROVIDER_UNAVAILABLE",
  api_error: "PROVIDER_UNAVAILABLE",
  server_error: "PROVIDER_UNAVAILABLE",
  timeout: "TIMEOUT",
  timeout_error: "TIMEOUT",
};

function parseArguments(argumentsJson: string): Record<string, unknown> {
  if (!argumentsJson) return {};
  let parsed: unknown;
  try {
    parsed = JSON.parse(argumentsJson);
  } catch {
    throw new LLMError("BAD_REQUEST", "model returned invalid tool arguments", false);
  }
  if (parsed !== null && typeof parsed === "object" && !Array.isArray(parsed)) {
    return parsed as Record<string, unknown>;
  }
  return { value: parsed };
}

function convertMessages(messages: Message[]): {
  system: string;
  messages: Array<Record<string, unknown>>;
} {
  const systemParts: string[] = [];
  const converted: Array<Record<string, unknown>> = [];
  let pendingToolResults: Array<Record<string, unknown>> = [];
  const flushToolResults = (): void => {
    if (pendingToolResults.length > 0) {
      converted.push({ role: "user", content: pendingToolResults });
      pendingToolResults = [];
    }
  };
  for (const message of messages) {
    if (message.role === "system") {
      if (message.content) systemParts.push(message.content);
      continue;
    }
    if (message.role === "tool") {
      pendingToolResults.push({
        type: "tool_result",
        tool_use_id: message.tool_call_id ?? "",
        content: message.content,
      });
      continue;
    }
    flushToolResults();
    if (message.role === "assistant" && message.tool_calls?.length) {
      const blocks: Array<Record<string, unknown>> = [];
      if (message.content) blocks.push({ type: "text", text: message.content });
      for (const call of message.tool_calls) {
        blocks.push({
          type: "tool_use",
          id: call.call_id,
          name: call.name,
          input: parseArguments(call.arguments_json ?? ""),
        });
      }
      converted.push({ role: "assistant", content: blocks });
    } else if (message.content) {
      converted.push({ role: message.role, content: message.content });
    }
  }
  flushToolResults();
  return { system: systemParts.join("\n\n"), messages: converted };
}

function toolSchema(tool: ToolSpec): Record<string, unknown> {
  return {
    name: tool.name,
    description: tool.description,
    input_schema:
      tool.input_schema && Object.keys(tool.input_schema).length > 0
        ? tool.input_schema
        : { type: "object" },
  };
}

function mergeUsage(target: Record<string, number>, usage: unknown): void {
  if (usage === null || typeof usage !== "object" || Array.isArray(usage)) return;
  for (const [key, value] of Object.entries(usage as Record<string, unknown>)) {
    if (typeof value === "number" && Number.isInteger(value)) target[key] = value;
  }
}

async function* iterAnthropicSse(
  chunks: AsyncIterable<Uint8Array | string>,
): AsyncGenerator<Record<string, unknown>> {
  const decoder = new TextDecoder("utf-8");
  let buffer = "";
  const parseBlock = (block: string): Record<string, unknown> | null => {
    const dataLines = block
      .split("\n")
      .filter((line) => line.startsWith("data:"))
      .map((line) => line.slice(5).trim());
    if (dataLines.length === 0) return null;
    const data = dataLines.join("\n");
    if (data === "[DONE]") return null;
    try {
      const parsed: unknown = JSON.parse(data);
      return parsed !== null && typeof parsed === "object" && !Array.isArray(parsed)
        ? (parsed as Record<string, unknown>)
        : null;
    } catch {
      return null;
    }
  };
  for await (const chunk of chunks) {
    buffer +=
      typeof chunk === "string"
        ? chunk
        : decoder.decode(chunk, { stream: true });
    buffer = buffer.replace(/\r\n/g, "\n");
    for (;;) {
      const index = buffer.indexOf("\n\n");
      if (index < 0) break;
      const block = buffer.slice(0, index);
      buffer = buffer.slice(index + 2);
      const event = parseBlock(block);
      if (event) yield event;
    }
  }
  buffer += decoder.decode();
  if (buffer.trim()) {
    const event = parseBlock(buffer);
    if (event) yield event;
  }
}

function streamError(event: Record<string, unknown>): LLMError {
  const error =
    event.error !== null && typeof event.error === "object"
      ? (event.error as Record<string, unknown>)
      : {};
  const type = String(error.type ?? "");
  const code = ERROR_CODE_BY_TYPE[type] ?? "PROVIDER_ERROR";
  return new LLMError(
    code,
    String(error.message || "provider stream error"),
    ["TIMEOUT", "RATE_LIMITED", "PROVIDER_UNAVAILABLE"].includes(code),
  );
}

function httpError(status: number, body: string): LLMError {
  let code = RETRYABLE_STATUS.has(status) ? "PROVIDER_UNAVAILABLE" : "PROVIDER_ERROR";
  if (status === 401 || status === 403) code = "AUTH_FAILED";
  else if (status === 408) code = "TIMEOUT";
  else if (status === 429) code = "RATE_LIMITED";
  else if ([400, 404, 422].includes(status)) code = "BAD_REQUEST";
  let message = `provider returned HTTP ${status}`;
  try {
    const payload = JSON.parse(body) as Record<string, unknown>;
    const error =
      payload.error !== null && typeof payload.error === "object"
        ? (payload.error as Record<string, unknown>)
        : {};
    if (error.message) message = String(error.message);
    const mapped = ERROR_CODE_BY_TYPE[String(error.type ?? "")];
    if (mapped) code = mapped;
  } catch {
    // keep defaults
  }
  return new LLMError(
    code,
    message,
    ["TIMEOUT", "RATE_LIMITED", "PROVIDER_UNAVAILABLE"].includes(code),
    status,
  );
}

function parseJsonResponse(body: string, model: ModelConfig): LLMResponse {
  let payload: Record<string, unknown>;
  try {
    const parsed: unknown = JSON.parse(body);
    if (parsed === null || typeof parsed !== "object" || Array.isArray(parsed)) throw new Error("not object");
    payload = parsed as Record<string, unknown>;
  } catch {
    throw new LLMError("BAD_RESPONSE", "provider returned invalid JSON", false);
  }
  const textParts: string[] = [];
  const toolCalls: ToolCall[] = [];
  for (const rawBlock of Array.isArray(payload.content) ? payload.content : []) {
    if (rawBlock === null || typeof rawBlock !== "object") continue;
    const block = rawBlock as Record<string, unknown>;
    if (block.type === "text") textParts.push(String(block.text ?? ""));
    else if (block.type === "tool_use") {
      toolCalls.push({
        call_id: String(block.id ?? ""),
        name: String(block.name ?? ""),
        arguments_json: JSON.stringify(block.input ?? {}),
      });
    }
  }
  const usage: Record<string, number> = {};
  mergeUsage(usage, payload.usage);
  return new LLMResponse({
    content: textParts.join(""),
    tool_calls: toolCalls,
    usage,
    model: String(payload.model || model.model),
  });
}

async function parseStream(
  chunks: AsyncIterable<Uint8Array | string>,
  model: ModelConfig,
  onDelta?: DeltaCallback,
): Promise<LLMResponse> {
  const textParts: string[] = [];
  const toolCalls = new Map<number, { call_id: string; name: string; arguments_json: string }>();
  const usage: Record<string, number> = {};
  let responseModel = model.model;
  for await (const event of iterAnthropicSse(chunks)) {
    const kind = event.type;
    if (kind === "message_start") {
      const message =
        event.message !== null && typeof event.message === "object"
          ? (event.message as Record<string, unknown>)
          : {};
      if (message.model) responseModel = String(message.model);
      mergeUsage(usage, message.usage);
    } else if (kind === "content_block_start") {
      const block =
        event.content_block !== null && typeof event.content_block === "object"
          ? (event.content_block as Record<string, unknown>)
          : {};
      const index = Number(event.index ?? 0);
      if (block.type === "tool_use") {
        toolCalls.set(index, {
          call_id: String(block.id ?? ""),
          name: String(block.name ?? ""),
          arguments_json: "",
        });
      } else if (block.text) {
        const text = String(block.text);
        textParts.push(text);
        if (onDelta) await onDelta(text);
      }
    } else if (kind === "content_block_delta") {
      const index = Number(event.index ?? 0);
      const delta =
        event.delta !== null && typeof event.delta === "object"
          ? (event.delta as Record<string, unknown>)
          : {};
      if (delta.type === "text_delta") {
        const text = String(delta.text ?? "");
        if (text) {
          textParts.push(text);
          if (onDelta) await onDelta(text);
        }
      } else if (delta.type === "input_json_delta") {
        const call =
          toolCalls.get(index) ?? { call_id: "", name: "", arguments_json: "" };
        call.arguments_json += String(delta.partial_json ?? "");
        toolCalls.set(index, call);
      }
    } else if (kind === "message_delta") {
      mergeUsage(usage, event.usage);
    } else if (kind === "error") {
      throw streamError(event);
    } else if (kind === "message_stop") {
      break;
    }
  }
  return new LLMResponse({
    content: textParts.join(""),
    tool_calls: [...toolCalls.entries()]
      .sort(([a], [b]) => a - b)
      .map(([, call]) => ({
        call_id: call.call_id,
        name: call.name,
        arguments_json: call.arguments_json || "{}",
      })),
    usage,
    model: responseModel,
  });
}

export class AnthropicProvider implements LLMProvider {
  transport: LLMHttpTransport;
  api_version: string;
  default_max_tokens: number;
  env: Record<string, string | undefined>;

  constructor(options: {
    transport?: LLMHttpTransport;
    api_version?: string;
    default_max_tokens?: number;
    env?: Record<string, string | undefined>;
  } = {}) {
    this.transport = options.transport ?? new FetchTransport();
    this.api_version = options.api_version ?? DEFAULT_ANTHROPIC_VERSION;
    this.default_max_tokens = options.default_max_tokens ?? DEFAULT_MAX_TOKENS;
    this.env = options.env ?? process.env;
  }

  buildRequest(
    messages: Message[],
    tools: ToolSpec[],
    model: ModelConfig,
  ): LLMHttpRequest {
    if (!model.model) throw new LLMError("BAD_REQUEST", "model is required", false);
    const { system, messages: payloadMessages } = convertMessages(messages);
    let maxTokens = this.default_max_tokens;
    if (model.params.max_tokens !== undefined) {
      const raw = String(model.params.max_tokens).trim();
      if (!/^\d+$/.test(raw) || Number(raw) <= 0 || !Number.isSafeInteger(Number(raw))) {
        throw new LLMError("BAD_REQUEST", "model parameter max_tokens must be a positive integer", false);
      }
      maxTokens = Number(raw);
    }
    const body: Record<string, unknown> = {
      model: model.model,
      max_tokens: maxTokens,
      stream: true,
      messages: payloadMessages,
    };
    if (system) body.system = system;
    if (tools.length > 0) body.tools = tools.map(toolSchema);
    for (const key of ["temperature", "top_p", "top_k"]) {
      if (model.params[key] !== undefined) {
        const raw = String(model.params[key]).trim();
        if (!raw) {
          throw new LLMError("BAD_REQUEST", `model parameter ${key} must be numeric`, false);
        }
        const value = Number(raw);
        if (!Number.isFinite(value)) {
          throw new LLMError("BAD_REQUEST", `model parameter ${key} must be numeric`, false);
        }
        if (key === "top_k" && (!Number.isInteger(value) || value <= 0)) {
          throw new LLMError("BAD_REQUEST", "model parameter top_k must be a positive integer", false);
        }
        body[key] = value;
      }
    }
    const headers: Record<string, string> = {
      accept: "text/event-stream",
      "anthropic-version": this.api_version,
      "content-type": "application/json",
    };
    const apiKey = model.api_key || (this.env.ANTHROPIC_API_KEY ?? "").trim();
    if (apiKey) headers["x-api-key"] = apiKey;
    return {
      url: model.base_url || DEFAULT_BASE_URL,
      headers,
      body: JSON.stringify(body),
    };
  }

  async complete(
    messages: Message[],
    tools: ToolSpec[],
    model: ModelConfig,
    options: { on_delta?: DeltaCallback } = {},
  ): Promise<LLMResponse> {
    const request = this.buildRequest(messages, tools, model);
    let response;
    try {
      response = await this.transport.open(request);
    } catch (error) {
      if (error instanceof HTTPTransportError) {
        if (error.timeout) throw new LLMError("TIMEOUT", error.message, true);
        throw new LLMError("PROVIDER_UNAVAILABLE", error.message, true);
      }
      throw new LLMError(
        "PROVIDER_UNAVAILABLE",
        error instanceof Error ? error.message : String(error),
        true,
      );
    }
    if (response.status !== 200) {
      throw httpError(response.status, await collectBody(response.body));
    }
    if ((response.headers["content-type"] ?? "").includes("application/json")) {
      return parseJsonResponse(await collectBody(response.body), model);
    }
    return parseStream(response.body, model, options.on_delta);
  }
}
