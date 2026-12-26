/** Canonical public data types for the TypeScript App SDK. */

export type JsonObject = Record<string, unknown>;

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

export interface SubmitRunOptions {
  /** Structured messages; mutually exclusive with a prompt argument. */
  messages?: unknown;
  runtime?: string;
  runtimeType?: string;
  sessionId?: string;
  provider?: string;
  model?: string;
  maxSteps?: number;
  runMs?: number;
  toolMs?: number;
  idempotencyKey?: string;
  params?: Record<string, unknown>;
}

export interface WaitRunOptions {
  timeout?: number;
  interval?: number;
}

export interface ListEventsOptions {
  afterAttempt?: number;
  afterSeq?: number;
  limit?: number;
}

export interface ListSessionsOptions {
  limit?: number;
}

export interface WsToken {
  ws_url: string;
  token: import("./credentials.js").Secret;
  expires_in: number;
}
