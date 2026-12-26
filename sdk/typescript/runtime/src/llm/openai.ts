/** OpenAI-compatible chat completions provider (DeepSeek/OpenAI). */
import {
  LLMError,
  LLMResponse,
  type DeltaCallback,
  type LLMProvider,
  type Message,
  type ToolCall,
  type ToolSpec,
} from "./base.js";
import { ModelConfig } from "../types.js";
import {
  FetchTransport,
  HTTPTransportError,
  collectBody,
  type LLMHttpRequest,
  type LLMHttpTransport,
} from "./http.js";

const RETRYABLE_STATUS = new Set([408, 409, 429, 500, 502, 503, 504, 529]);
const DEFAULT_DEEPSEEK_BASE = "https://api.deepseek.com";
const DEFAULT_OPENAI_BASE = "https://api.openai.com/v1";
const DEFAULT_DEEPSEEK_MODEL = "deepseek-flash";

const ERROR_CODE_BY_TYPE: Record<string, string> = {
  authentication_error: "AUTH_FAILED",
  invalid_api_key: "AUTH_FAILED",
  invalid_request_error: "BAD_REQUEST",
  rate_limit_error: "RATE_LIMITED",
  rate_limit_exceeded: "RATE_LIMITED",
  overloaded_error: "PROVIDER_UNAVAILABLE",
  server_error: "PROVIDER_UNAVAILABLE",
  timeout: "TIMEOUT",
  timeout_error: "TIMEOUT",
};

function resolveModel(model: ModelConfig, env: Record<string, string | undefined>): ModelConfig {
  const provider = (model.provider || "").toLowerCase();
  if (provider !== "deepseek" && provider !== "openai") return model;
  const isDeepSeek = provider === "deepseek";
  const envKey = isDeepSeek ? "DEEPSEEK_API_KEY" : "OPENAI_API_KEY";
  const envBase = isDeepSeek ? "DEEPSEEK_BASE_URL" : "OPENAI_BASE_URL";
  const envModel = isDeepSeek ? "DEEPSEEK_MODEL" : "OPENAI_MODEL";
  const defaultBase = isDeepSeek ? DEFAULT_DEEPSEEK_BASE : DEFAULT_OPENAI_BASE;
  const defaultModel = isDeepSeek ? DEFAULT_DEEPSEEK_MODEL : "";
  const apiKey = model.api_key || (env[envKey] ?? "").trim();
  if (!apiKey) {
    throw new LLMError("PROVIDER_UNAVAILABLE", `${envKey} is required for provider ${provider}`, false);
  }
  const baseUrl = model.base_url || (env[envBase] ?? "").trim() || defaultBase;
  const modelName = model.model || (env[envModel] ?? "").trim() || defaultModel;
  if (!modelName) throw new LLMError("BAD_REQUEST", "model is required", false);
  return new ModelConfig({ ...model, api_key: apiKey, base_url: baseUrl, model: modelName });
}

function convertMessage(message: Message): Record<string, unknown> {
  const converted: Record<string, unknown> = { role: message.role, content: message.content };
  if (message.name) converted.name = message.name;
  if (message.role === "tool" && message.tool_call_id) {
    converted.tool_call_id = message.tool_call_id;
  }
  if (message.role === "assistant" && message.tool_calls?.length) {
    converted.tool_calls = message.tool_calls.map((call) => ({
      id: call.call_id,
      type: "function",
      function: { name: call.name, arguments: call.arguments_json || "{}" },
    }));
  }
  return converted;
}

function toolSchema(tool: ToolSpec): Record<string, unknown> {
  const schema = tool.input_schema;
  return {
    type: "function",
    function: {
      name: tool.name,
      description: tool.description,
      parameters: schema && Object.keys(schema).length > 0 ? schema : { type: "object" },
    },
  };
}

function parseJsonResponse(body: string, model: ModelConfig): LLMResponse {
  let payload: unknown;
  try {
    payload = JSON.parse(body);
  } catch {
    throw new LLMError("BAD_RESPONSE", "provider returned invalid JSON", false);
  }
  if (payload === null || typeof payload !== "object" || Array.isArray(payload)) {
    throw new LLMError("BAD_RESPONSE", "provider returned invalid JSON", false);
  }
  const record = payload as Record<string, unknown>;
  const choices = record.choices;
  if (!Array.isArray(choices) || choices.length === 0) {
    throw new LLMError("BAD_RESPONSE", "provider returned no choices", false);
  }
  const first = choices[0] as Record<string, unknown>;
  const message =
    first.message !== null && typeof first.message === "object"
      ? (first.message as Record<string, unknown>)
      : {};
  const content = typeof message.content === "string" ? message.content : "";
  const toolCalls: ToolCall[] = [];
  if (Array.isArray(message.tool_calls)) {
    for (const rawCall of message.tool_calls) {
      if (rawCall === null || typeof rawCall !== "object") continue;
      const call = rawCall as Record<string, unknown>;
      const fn =
        call.function !== null && typeof call.function === "object"
          ? (call.function as Record<string, unknown>)
          : {};
      const argumentsValue = fn.arguments ?? "{}";
      const argumentsJson =
        typeof argumentsValue === "string" ? argumentsValue : JSON.stringify(argumentsValue);
      toolCalls.push({
        call_id: String(call.id ?? ""),
        name: String(fn.name ?? ""),
        arguments_json: argumentsJson,
      });
    }
  }
  const usage: Record<string, number> = {};
  if (record.usage !== null && typeof record.usage === "object" && !Array.isArray(record.usage)) {
    for (const [key, value] of Object.entries(record.usage as Record<string, unknown>)) {
      if (typeof value === "number" && Number.isInteger(value)) usage[key] = value;
    }
  }
  return new LLMResponse({
    content,
    tool_calls: toolCalls,
    usage,
    model: String(record.model || model.model),
  });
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

async function* iterOpenAiSse(
  chunks: AsyncIterable<Uint8Array | string>,
): AsyncGenerator<Record<string, unknown>> {
  const decoder = new TextDecoder("utf-8");
  let buffer = "";
  const processLine = (rawLine: string): Record<string, unknown> | null | undefined => {
    const line = rawLine.replace(/\r$/, "");
    if (!line || line.startsWith(":")) return null;
    if (!line.startsWith("data:")) return null;
    const data = line.slice(5).trim();
    if (data === "[DONE]") return undefined;
    try {
      const parsed: unknown = JSON.parse(data);
      return parsed !== null && typeof parsed === "object" && !Array.isArray(parsed)
        ? (parsed as Record<string, unknown>)
        : null;
    } catch {
      throw new LLMError("BAD_RESPONSE", "provider returned invalid SSE JSON", false);
    }
  };
  for await (const chunk of chunks) {
    buffer += typeof chunk === "string" ? chunk : decoder.decode(chunk, { stream: true });
    for (;;) {
      const index = buffer.indexOf("\n");
      if (index < 0) break;
      const line = buffer.slice(0, index);
      buffer = buffer.slice(index + 1);
      const event = processLine(line);
      if (event === undefined) return;
      if (event) yield event;
    }
  }
  buffer += decoder.decode();
  if (buffer) {
    const event = processLine(buffer);
    if (event) yield event;
  }
}

async function parseStream(
  chunks: AsyncIterable<Uint8Array | string>,
  model: ModelConfig,
  onDelta?: DeltaCallback,
): Promise<LLMResponse> {
  const textParts: string[] = [];
  const toolCalls = new Map<number, { call_id: string; name: string; arguments: string }>();
  const usage: Record<string, number> = {};
  let responseModel = model.model;
  for await (const event of iterOpenAiSse(chunks)) {
    if (event.error) throw streamError(event);
    if (event.model) responseModel = String(event.model);
    if (event.usage !== null && typeof event.usage === "object" && !Array.isArray(event.usage)) {
      for (const [key, value] of Object.entries(event.usage as Record<string, unknown>)) {
        if (typeof value === "number" && Number.isInteger(value)) usage[key] = value;
      }
    }
    const choices = Array.isArray(event.choices) ? event.choices : [];
    for (const rawChoice of choices) {
      if (rawChoice === null || typeof rawChoice !== "object") continue;
      const choice = rawChoice as Record<string, unknown>;
      const delta =
        choice.delta !== null && typeof choice.delta === "object"
          ? (choice.delta as Record<string, unknown>)
          : {};
      const content = delta.content;
      if (content) {
        textParts.push(String(content));
        if (onDelta) await onDelta(String(content));
      }
      const rawToolCalls = Array.isArray(delta.tool_calls) ? delta.tool_calls : [];
      for (const rawCall of rawToolCalls) {
        if (rawCall === null || typeof rawCall !== "object") continue;
        const call = rawCall as Record<string, unknown>;
        const index = Number(call.index ?? 0);
        const entry = toolCalls.get(index) ?? { call_id: "", name: "", arguments: "" };
        if (call.id) entry.call_id = String(call.id);
        const fn =
          call.function !== null && typeof call.function === "object"
            ? (call.function as Record<string, unknown>)
            : {};
        if (fn.name) entry.name = String(fn.name);
        if (fn.arguments) entry.arguments += String(fn.arguments);
        toolCalls.set(index, entry);
      }
    }
  }
  return new LLMResponse({
    content: textParts.join(""),
    tool_calls: [...toolCalls.entries()]
      .sort(([a], [b]) => a - b)
      .map(([index, entry]) => ({
        call_id: entry.call_id || `call_${index}`,
        name: entry.name,
        arguments_json: entry.arguments || "{}",
      })),
    usage,
    model: responseModel,
  });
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
    // keep status-based error
  }
  return new LLMError(
    code,
    message,
    ["TIMEOUT", "RATE_LIMITED", "PROVIDER_UNAVAILABLE"].includes(code),
    status,
  );
}

export class OpenAICompatibleProvider implements LLMProvider {
  transport: LLMHttpTransport;
  stream: boolean;
  env: Record<string, string | undefined>;

  constructor(options: {
    transport?: LLMHttpTransport;
    stream?: boolean;
    env?: Record<string, string | undefined>;
  } = {}) {
    this.transport = options.transport ?? new FetchTransport();
    this.stream = options.stream ?? true;
    this.env = options.env ?? process.env;
  }

  buildRequest(
    messages: Message[],
    tools: ToolSpec[],
    model: ModelConfig,
  ): LLMHttpRequest {
    const resolved = resolveModel(model, this.env);
    if (!resolved.model) throw new LLMError("BAD_REQUEST", "model is required", false);
    const body: Record<string, unknown> = {
      model: resolved.model,
      messages: messages.map(convertMessage),
      stream: this.stream,
    };
    if (tools.length > 0) {
      body.tools = tools.map(toolSchema);
      body.tool_choice = "auto";
    }
    const numericParam = (key: string): number | undefined => {
      if (resolved.params[key] === undefined) return undefined;
      const raw = String(resolved.params[key]).trim();
      if (!raw) {
        throw new LLMError("BAD_REQUEST", `model parameter ${key} must be numeric`, false);
      }
      const value = Number(raw);
      if (!Number.isFinite(value)) {
        throw new LLMError("BAD_REQUEST", `model parameter ${key} must be numeric`, false);
      }
      return value;
    };
    const temperature = numericParam("temperature");
    if (temperature !== undefined) body.temperature = temperature;
    const topP = numericParam("top_p");
    if (topP !== undefined) body.top_p = topP;
    if (resolved.params.top_k !== undefined) {
      throw new LLMError(
        "BAD_REQUEST",
        "model parameter top_k is not supported by OpenAI-compatible providers",
        false,
      );
    }
    if (resolved.params.max_tokens !== undefined) {
      const raw = String(resolved.params.max_tokens).trim();
      if (!/^\d+$/.test(raw) || Number(raw) <= 0) {
        throw new LLMError("BAD_REQUEST", "model parameter max_tokens must be a positive integer", false);
      }
      const maxTokens = Number(raw);
      if (!Number.isSafeInteger(maxTokens)) {
        throw new LLMError("BAD_REQUEST", "model parameter max_tokens must be a positive integer", false);
      }
      body.max_tokens = maxTokens;
    }
    const headers: Record<string, string> = {
      "Content-Type": "application/json",
      Accept: "application/json",
    };
    if (resolved.api_key) headers.Authorization = `Bearer ${resolved.api_key}`;
    const baseUrl = resolved.base_url.replace(/\/+$/, "");
    return {
      url: `${baseUrl}/chat/completions`,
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
    const resolved = resolveModel(model, this.env);
    const request = this.buildRequest(messages, tools, resolved);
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
      const body = await collectBody(response.body);
      throw httpError(response.status, body);
    }
    if ((response.headers["content-type"] ?? "").includes("application/json")) {
      return parseJsonResponse(await collectBody(response.body), resolved);
    }
    return parseStream(response.body, resolved, options.on_delta);
  }
}
