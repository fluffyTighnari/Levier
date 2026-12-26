/**
 * Small HTTP client for the Levier App API.
 *
 * Copyright 2026 The Levier Authors.
 */
import { randomUUID } from "node:crypto";

import { Secret, loadCredentials, type CredentialsOptions } from "./credentials.js";
import { TransportError, HTTPError, InvalidArgumentError, WaitTimeoutError } from "./errors.js";
import { resolveAppServer, type ProfileOptions } from "./profile.js";
import type {
  ListEventsOptions,
  ListSessionsOptions,
  SubmitRunOptions,
  WaitRunOptions,
  WsToken,
} from "./types.js";

export interface HttpRequest {
  method: string;
  url: string;
  headers: Record<string, string>;
  body?: string;
}

export interface HttpResponse {
  status: number;
  headers: Record<string, string>;
  body: string;
}

export interface HttpTransport {
  send(request: HttpRequest): Promise<HttpResponse>;
}

export class FetchTransport implements HttpTransport {
  readonly timeout: number;

  constructor(timeout = 15.0) {
    this.timeout = timeout;
  }

  async send(request: HttpRequest): Promise<HttpResponse> {
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), this.timeout * 1000);
    try {
      const response = await fetch(request.url, {
        method: request.method,
        headers: request.headers,
        body: request.body,
        signal: controller.signal,
      });
      const headers: Record<string, string> = {};
      response.headers.forEach((value, key) => {
        headers[key] = value;
      });
      return { status: response.status, headers, body: await response.text() };
    } catch (error) {
      if (controller.signal.aborted) {
        throw new TransportError(`request timed out after ${this.timeout}s`);
      }
      throw new TransportError(error instanceof Error ? error.message : String(error));
    } finally {
      clearTimeout(timer);
    }
  }
}

export function assertJsonFinite(value: unknown, path = "value"): void {
  if (typeof value === "number" && !Number.isFinite(value)) {
    throw new InvalidArgumentError(`non-finite JSON number at ${path}`);
  }
  if (Array.isArray(value)) {
    value.forEach((item, index) => assertJsonFinite(item, `${path}[${index}]`));
    return;
  }
  if (value !== null && typeof value === "object") {
    for (const [key, child] of Object.entries(value as Record<string, unknown>)) {
      assertJsonFinite(child, `${path}.${key}`);
    }
  }
}

export function strictJsonStringify(value: unknown): string {
  assertJsonFinite(value);
  let text: string | undefined;
  try {
    text = JSON.stringify(value);
  } catch (error) {
    throw new InvalidArgumentError(error instanceof Error ? error.message : String(error));
  }
  if (text === undefined) throw new InvalidArgumentError("value is not JSON serializable");
  return text;
}

function parseJsonObject(text: string): Record<string, unknown> | null {
  try {
    const parsed: unknown = JSON.parse(text);
    if (parsed !== null && typeof parsed === "object" && !Array.isArray(parsed)) {
      return parsed as Record<string, unknown>;
    }
    return null;
  } catch {
    return null;
  }
}

function decodeJsonResponse(response: HttpResponse): Record<string, unknown> {
  const parsed = parseJsonObject(response.body);
  if (parsed === null) {
    throw new HTTPError(response.status, "BAD_RESPONSE", "invalid JSON: JSON body must be an object");
  }
  return parsed;
}

function errorFromResponse(response: HttpResponse): HTTPError {
  const payload = parseJsonObject(response.body);
  if (payload === null) {
    return new HTTPError(response.status, "HTTP_ERROR", "request failed");
  }
  const rawError = payload.error;
  const error =
    rawError !== null && typeof rawError === "object" && !Array.isArray(rawError)
      ? (rawError as Record<string, unknown>)
      : {};
  return new HTTPError(
    response.status,
    String(error.code || "HTTP_ERROR"),
    String(error.message || "request failed"),
    Boolean(error.retryable),
    {
      request_id: String(error.request_id || payload.request_id || ""),
      details: error.details,
    },
  );
}

function requireOk(response: HttpResponse, expected: number | number[]): Record<string, unknown> {
  const statuses = Array.isArray(expected) ? expected : [expected];
  if (!statuses.includes(response.status)) {
    throw errorFromResponse(response);
  }
  return decodeJsonResponse(response);
}

export function validateNonNegativeInt(value: unknown, name: string): number {
  if (typeof value !== "number" || !Number.isInteger(value)) {
    throw new InvalidArgumentError(`${name} must be an integer`);
  }
  if (value < 0) throw new InvalidArgumentError(`${name} must be non-negative`);
  return value;
}

export function validateLimit(value: unknown, maximum = 1000): number {
  if (typeof value !== "number" || !Number.isInteger(value)) {
    throw new InvalidArgumentError("limit must be an integer");
  }
  if (value < 1 || value > maximum) {
    throw new InvalidArgumentError(`limit must be between 1 and ${maximum}`);
  }
  return value;
}

const MESSAGE_ROLES = new Set(["system", "user", "assistant", "tool"]);

function asMessageRecord(item: unknown): Record<string, unknown> {
  if (item === null || typeof item !== "object" || Array.isArray(item)) {
    throw new InvalidArgumentError("each message must be a mapping");
  }
  const source = item as Record<string, unknown>;
  const rawRole = source.role;
  if (typeof rawRole !== "string" || !rawRole.trim()) {
    throw new InvalidArgumentError("each message requires a non-empty string role");
  }
  const role = rawRole.trim();
  if (!MESSAGE_ROLES.has(role)) {
    throw new InvalidArgumentError("message role must be system, user, assistant, or tool");
  }
  if (!Object.hasOwn(source, "content") || typeof source.content !== "string") {
    throw new InvalidArgumentError("each message requires a string content");
  }
  const message: Record<string, unknown> = {
    role,
    content: source.content,
  };
  if (Object.hasOwn(source, "name")) {
    if (typeof source.name !== "string") {
      throw new InvalidArgumentError("message name must be a string");
    }
    if (source.name) message.name = source.name;
  }
  if (Object.hasOwn(source, "tool_call_id")) {
    if (typeof source.tool_call_id !== "string") {
      throw new InvalidArgumentError("message tool_call_id must be a string");
    }
    if (source.tool_call_id) message.tool_call_id = source.tool_call_id;
  }
  if (Object.hasOwn(source, "tool_calls")) {
    if (!Array.isArray(source.tool_calls)) {
      throw new InvalidArgumentError("message tool_calls must be a list");
    }
    message.tool_calls = source.tool_calls.map((call) => {
      if (call === null || typeof call !== "object" || Array.isArray(call)) {
        throw new InvalidArgumentError("each tool call must be a mapping");
      }
      const record = call as Record<string, unknown>;
      if (typeof record.call_id !== "string" || typeof record.name !== "string" || !record.name) {
        throw new InvalidArgumentError("tool call requires string call_id and name");
      }
      const normalized: Record<string, unknown> = {
        call_id: record.call_id,
        name: record.name,
      };
      if (Object.hasOwn(record, "arguments_json")) {
        if (typeof record.arguments_json !== "string") {
          throw new InvalidArgumentError("tool call arguments_json must be a string");
        }
        normalized.arguments_json = record.arguments_json;
      }
      if (Object.hasOwn(record, "invocation_id")) {
        if (typeof record.invocation_id !== "string") {
          throw new InvalidArgumentError("tool call invocation_id must be a string");
        }
        normalized.invocation_id = record.invocation_id;
      }
      return normalized;
    });
  }
  return message;
}

/** Normalize prompt shorthand or structured messages into Run input. */
export function normalizeRunInput(prompt: unknown, messages: unknown): Array<Record<string, unknown>> {
  const hasPrompt = prompt !== null && prompt !== undefined;
  const hasMessages = messages !== null && messages !== undefined;
  if (hasPrompt && hasMessages) {
    throw new InvalidArgumentError("pass either prompt or messages, not both");
  }
  if (hasMessages) {
    if (typeof messages === "string" || typeof messages === "object" && !Array.isArray(messages)) {
      throw new InvalidArgumentError("messages must be a sequence of message objects");
    }
    if (!Array.isArray(messages)) {
      throw new InvalidArgumentError("messages must be a sequence of message objects");
    }
    const normalized = messages.map(asMessageRecord);
    if (normalized.length === 0) {
      throw new InvalidArgumentError("messages must not be empty");
    }
    return normalized;
  }
  if (typeof prompt !== "string" || !prompt.trim()) {
    throw new InvalidArgumentError("prompt or messages is required");
  }
  return [{ role: "user", content: prompt }];
}

export interface LevierClientOptions {
  transport?: HttpTransport;
  timeout?: number;
}

export class LevierClient {
  readonly server: string;
  readonly appId: string;
  readonly transport: HttpTransport;
  #apiKey: string;

  constructor(
    server: string,
    appId: string,
    apiKey: string | Secret,
    transport?: HttpTransport,
    timeout = 15.0,
  ) {
    this.server = server.replace(/\/+$/, "");
    this.appId = appId;
    this.#apiKey = typeof apiKey === "string" ? apiKey : apiKey.reveal();
    this.transport = transport ?? new FetchTransport(timeout);
  }

  static fromCredentials(
    path?: string | null,
    options: CredentialsOptions &
      ProfileOptions &
      LevierClientOptions & { server?: string | null } = {},
  ): LevierClient {
    const credentials = loadCredentials(path, options);
    return new LevierClient(
      resolveAppServer(credentials.server, options.server ?? null, options),
      credentials.app_id,
      credentials.api_key,
      options.transport,
      options.timeout,
    );
  }

  async request(
    method: string,
    path: string,
    options: { body?: Record<string, unknown>; headers?: Record<string, string> } = {},
  ): Promise<HttpResponse> {
    const headers: Record<string, string> = {
      Authorization: `Bearer ${this.#apiKey}`,
      Accept: "application/json",
    };
    let body: string | undefined;
    if (options.body !== undefined) {
      headers["Content-Type"] = "application/json";
      body = strictJsonStringify(options.body);
    }
    if (options.headers) Object.assign(headers, options.headers);
    return this.transport.send({ method, url: this.server + path, headers, body });
  }

  async getApp(): Promise<Record<string, unknown>> {
    const response = await this.request("GET", `/api/v1/apps/${encodeURIComponent(this.appId)}`);
    return requireOk(response, 200);
  }

  async updateTools(
    appName: string,
    tools: unknown[],
    options: { mcpRefs?: string[] | null } = {},
  ): Promise<Record<string, unknown>> {
    const body: Record<string, unknown> = { name: appName, multiagent: false };
    if (tools.length > 0) body.tools = tools;
    if (options.mcpRefs !== undefined && options.mcpRefs !== null) {
      body.mcp_refs = [...options.mcpRefs];
    }
    const response = await this.request("POST", "/api/v1/apps", { body });
    return requireOk(response, 200);
  }

  async listModelProviders(): Promise<Array<Record<string, unknown>>> {
    const response = await this.request("GET", "/api/v1/model-providers");
    const payload = requireOk(response, 200);
    if (!Array.isArray(payload.providers)) {
      throw new HTTPError(response.status, "BAD_RESPONSE", "providers must be a list");
    }
    return payload.providers.filter(
      (item): item is Record<string, unknown> =>
        item !== null && typeof item === "object" && !Array.isArray(item),
    );
  }

  async createWsToken(): Promise<WsToken> {
    const response = await this.request("POST", "/api/v1/ws-token");
    const payload = requireOk(response, 200);
    const wsUrl = payload.ws_url;
    const token = payload.ws_token;
    const expiresIn = payload.expires_in;
    if (typeof wsUrl !== "string" || !wsUrl) {
      throw new HTTPError(response.status, "BAD_RESPONSE", "ws_url is required");
    }
    if (typeof token !== "string" || !token) {
      throw new HTTPError(response.status, "BAD_RESPONSE", "ws_token is required");
    }
    if (typeof expiresIn !== "number" || !Number.isInteger(expiresIn) || expiresIn <= 0) {
      throw new HTTPError(response.status, "BAD_RESPONSE", "expires_in must be positive");
    }
    return { ws_url: wsUrl, token: new Secret(token), expires_in: expiresIn };
  }

  async createRun(
    payload: Record<string, unknown>,
    idempotencyKey = "",
  ): Promise<Record<string, unknown>> {
    const headers = idempotencyKey ? { "Idempotency-Key": idempotencyKey } : undefined;
    const response = await this.request("POST", "/api/v1/runs", { body: payload, headers });
    const result = requireOk(response, 202);
    if (typeof result.run_id !== "string" || !result.run_id.trim()) {
      throw new HTTPError(response.status, "BAD_RESPONSE", "run_id is required");
    }
    if (typeof result.status !== "string" || !result.status.trim()) {
      throw new HTTPError(response.status, "BAD_RESPONSE", "status is required");
    }
    return result;
  }

  async submitRun(
    prompt: string | null | undefined = null,
    options: SubmitRunOptions = {},
  ): Promise<Record<string, unknown>> {
    const input = normalizeRunInput(prompt, options.messages);
    const params: Record<string, unknown> = {
      max_steps: options.maxSteps ?? 8,
      ...(options.params ?? {}),
    };
    const payload: Record<string, unknown> = {
      params,
      input,
      timeouts: {
        run_ms: options.runMs ?? 60000,
        tool_ms: options.toolMs ?? 10000,
      },
    };
    const runtime = (options.runtime ?? "").trim();
    if (runtime) payload.runtime_name = runtime;
    if (options.runtimeType) payload.runtime = options.runtimeType;
    if (options.sessionId !== undefined && options.sessionId !== null) {
      if (typeof options.sessionId !== "string") {
        throw new InvalidArgumentError("session_id must be a string");
      }
      const sessionId = options.sessionId.trim();
      if (sessionId) payload.session_id = sessionId;
    }
    const provider = options.provider ?? "";
    const model = options.model ?? "";
    if (provider || model) payload.model = { provider, model };
    return this.createRun(payload, options.idempotencyKey ?? "");
  }

  async waitRun(
    runId: string,
    options: WaitRunOptions = {},
  ): Promise<Record<string, unknown>> {
    const timeout = options.timeout ?? 300.0;
    if (!(timeout > 0)) throw new InvalidArgumentError("timeout must be positive");
    const interval = options.interval && options.interval > 0 ? options.interval : 0.5;
    const deadline = Date.now() + timeout * 1000;
    const terminal = new Set(["completed", "failed", "cancelled", "timeout", "waiting"]);
    for (;;) {
      const run = await this.getRun(runId);
      const status = String(run.status ?? "");
      if (terminal.has(status)) return run;
      if (Date.now() >= deadline) throw new WaitTimeoutError(runId, timeout);
      await new Promise((resolve) => setTimeout(resolve, interval * 1000));
    }
  }

  async getRun(runId: string): Promise<Record<string, unknown>> {
    const response = await this.request("GET", `/api/v1/runs/${encodeURIComponent(runId)}`);
    return requireOk(response, 200);
  }

  async listEvents(
    runId: string,
    options: ListEventsOptions = {},
  ): Promise<Record<string, unknown>> {
    const afterAttempt = validateNonNegativeInt(options.afterAttempt ?? 0, "after_attempt");
    const afterSeq = validateNonNegativeInt(options.afterSeq ?? 0, "after_seq");
    const limit = validateLimit(options.limit ?? 1000, 1000);
    const query = new URLSearchParams({
      after_attempt: String(afterAttempt),
      after_seq: String(afterSeq),
      limit: String(limit),
    });
    const response = await this.request(
      "GET",
      `/api/v1/runs/${encodeURIComponent(runId)}/events?${query.toString()}`,
    );
    return requireOk(response, 200);
  }

  async getEvents(
    runId: string,
    options: ListEventsOptions = {},
  ): Promise<Array<Record<string, unknown>>> {
    const payload = await this.listEvents(runId, options);
    if (!Array.isArray(payload.events)) return [];
    return payload.events.filter(
      (event): event is Record<string, unknown> =>
        event !== null && typeof event === "object" && !Array.isArray(event),
    );
  }

  async cancelRun(runId: string): Promise<Record<string, unknown>> {
    const response = await this.request(
      "POST",
      `/api/v1/runs/${encodeURIComponent(runId)}/cancel`,
    );
    return requireOk(response, 200);
  }

  async resumeRun(runId: string, resume?: unknown): Promise<Record<string, unknown>> {
    const body = resume === undefined ? undefined : { resume };
    const response = await this.request(
      "POST",
      `/api/v1/runs/${encodeURIComponent(runId)}/resume`,
      body === undefined ? {} : { body },
    );
    return requireOk(response, 200);
  }

  async listSessions(options: ListSessionsOptions = {}): Promise<Array<Record<string, unknown>>> {
    const limit = validateLimit(options.limit ?? 50, 1000);
    const response = await this.request("GET", `/api/v1/sessions?limit=${limit}`);
    const payload = requireOk(response, 200);
    if (!Array.isArray(payload.sessions)) return [];
    return payload.sessions.filter(
      (session): session is Record<string, unknown> =>
        session !== null && typeof session === "object" && !Array.isArray(session),
    );
  }

  async getSession(sessionId: string): Promise<Record<string, unknown>> {
    const normalized = validateSessionId(sessionId);
    const response = await this.request(
      "GET",
      `/api/v1/sessions/${encodeURIComponent(normalized)}`,
    );
    return requireOk(response, 200);
  }

  async listSessionEvents(
    sessionId: string,
    options: ListEventsOptions = {},
  ): Promise<Record<string, unknown>> {
    const normalized = validateSessionId(sessionId);
    const afterAttempt = validateNonNegativeInt(options.afterAttempt ?? 0, "after_attempt");
    const afterSeq = validateNonNegativeInt(options.afterSeq ?? 0, "after_seq");
    const limit = validateLimit(options.limit ?? 1000, 1000);
    const query = new URLSearchParams({
      after_attempt: String(afterAttempt),
      after_seq: String(afterSeq),
      limit: String(limit),
    });
    const response = await this.request(
      "GET",
      `/api/v1/sessions/${encodeURIComponent(normalized)}/events?${query.toString()}`,
    );
    return requireOk(response, 200);
  }

  async getSessionEvents(
    sessionId: string,
    options: ListEventsOptions = {},
  ): Promise<Array<Record<string, unknown>>> {
    const payload = await this.listSessionEvents(sessionId, options);
    if (!Array.isArray(payload.events)) return [];
    return payload.events.filter(
      (event): event is Record<string, unknown> =>
        event !== null && typeof event === "object" && !Array.isArray(event),
    );
  }

  async closeSession(sessionId: string): Promise<Record<string, unknown>> {
    const normalized = validateSessionId(sessionId);
    const response = await this.request(
      "POST",
      `/api/v1/sessions/${encodeURIComponent(normalized)}/close`,
    );
    return requireOk(response, 200);
  }

  async rotateSession(sessionId = "", close = true): Promise<string> {
    if (typeof sessionId !== "string") {
      throw new InvalidArgumentError("session_id must be a string");
    }
    const normalized = sessionId.trim();
    if (normalized && close) await this.closeSession(normalized);
    return randomUUID().replace(/-/g, "");
  }
}

function validateSessionId(sessionId: unknown): string {
  if (typeof sessionId !== "string") {
    throw new InvalidArgumentError("session_id must be a string");
  }
  const normalized = sessionId.trim();
  if (!normalized) throw new InvalidArgumentError("session_id is required");
  return normalized;
}
