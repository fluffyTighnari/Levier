/** ReactAgent checkpoint encoding and validation (schema version 1). */
import type { Message, MessageRole, ToolCall } from "../types.js";

export const CHECKPOINT_VERSION = 1;

export class CheckpointError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "CheckpointError";
  }
}

export type PendingCallKind = "answer" | "permission";

export interface PendingToolCall {
  call_id: string;
  name: string;
  arguments_json: string;
  invocation_id: string;
}

export interface PendingCallState {
  call_id: string;
  name: string;
  arguments_json: string;
  step: number;
  invocation_id: string;
  kind: PendingCallKind;
  remaining_calls?: PendingToolCall[];
}

export interface CheckpointStateInit {
  session_id?: string;
  run_id: string;
  attempt: number;
  runtime_name: string;
  step?: number;
  messages?: Message[];
  pending_call?: PendingCallState | null;
  last_event_attempt?: number;
  last_event_seq?: number;
  created_at?: string;
  version?: number;
}

function now(): string {
  return new Date().toISOString();
}

function intField(value: unknown, name: string, minimum = 0): number {
  if (typeof value !== "number" || !Number.isInteger(value) || value < minimum) {
    throw new CheckpointError(`${name} must be an integer >= ${minimum}`);
  }
  return value;
}

function strField(value: unknown, name: string, allowEmpty = true): string {
  if (value === null || value === undefined) {
    if (allowEmpty) return "";
    throw new CheckpointError(`${name} is required`);
  }
  if (typeof value !== "string") {
    throw new CheckpointError(`${name} must be a string`);
  }
  if (!allowEmpty && !value) {
    throw new CheckpointError(`${name} is required`);
  }
  return value;
}

function messageToDict(message: Message): Record<string, unknown> {
  const payload: Record<string, unknown> = {
    role: message.role,
    content: message.content ?? "",
  };
  if (message.name) payload.name = message.name;
  if (message.tool_call_id) payload.tool_call_id = message.tool_call_id;
  if (message.tool_calls && message.tool_calls.length > 0) {
    payload.tool_calls = message.tool_calls.map((call: ToolCall) => {
      const encoded: Record<string, unknown> = {
        call_id: call.call_id ?? "",
        name: call.name ?? "",
        arguments_json: call.arguments_json ?? "",
      };
      if (call.invocation_id) encoded.invocation_id = call.invocation_id;
      return encoded;
    });
  }
  return payload;
}

function messageFromRaw(raw: unknown): Message {
  if (raw === null || typeof raw !== "object" || Array.isArray(raw)) {
    throw new CheckpointError("message must be an object");
  }
  const item = raw as Record<string, unknown>;
  const role = strField(item.role, "message.role", false);
  const message: Message = {
    role: role as MessageRole,
    content: strField(item.content, "message.content"),
  };
  const name = strField(item.name, "message.name");
  if (name) message.name = name;
  const toolCallId = strField(item.tool_call_id, "message.tool_call_id");
  if (toolCallId) message.tool_call_id = toolCallId;
  const rawCalls = item.tool_calls ?? [];
  if (!Array.isArray(rawCalls)) {
    throw new CheckpointError("message.tool_calls must be a list");
  }
  if (rawCalls.length > 0) {
    message.tool_calls = rawCalls.map((callRaw): ToolCall => {
      if (callRaw === null || typeof callRaw !== "object" || Array.isArray(callRaw)) {
        throw new CheckpointError("tool call must be an object");
      }
      const call = callRaw as Record<string, unknown>;
      const out: ToolCall = {
        call_id: strField(call.call_id, "tool_call.call_id"),
        name: strField(call.name, "tool_call.name", false),
        arguments_json: strField(call.arguments_json, "tool_call.arguments_json"),
      };
      if (typeof call.invocation_id === "string" && call.invocation_id) {
        out.invocation_id = call.invocation_id;
      }
      return out;
    });
  }
  return message;
}

function pendingFromRaw(raw: unknown): PendingCallState | null {
  if (raw === null || raw === undefined) return null;
  if (typeof raw !== "object" || Array.isArray(raw)) {
    throw new CheckpointError("pending_call must be an object");
  }
  const item = raw as Record<string, unknown>;
  const pending: PendingCallState = {
    call_id: strField(item.call_id, "pending_call.call_id"),
    name: strField(item.name, "pending_call.name", false),
    arguments_json: strField(item.arguments_json, "pending_call.arguments_json"),
    step: intField(item.step ?? 0, "pending_call.step", 0),
    invocation_id: strField(item.invocation_id, "pending_call.invocation_id"),
    kind: item.kind === "permission" ? "permission" : "answer",
  };
  if (item.remaining_calls !== undefined && item.remaining_calls !== null) {
    if (!Array.isArray(item.remaining_calls)) {
      throw new CheckpointError("pending_call.remaining_calls must be a list");
    }
    pending.remaining_calls = item.remaining_calls.map((entry): PendingToolCall => {
      if (entry === null || typeof entry !== "object" || Array.isArray(entry)) {
        throw new CheckpointError("remaining tool call must be an object");
      }
      const call = entry as Record<string, unknown>;
      return {
        call_id: strField(call.call_id, "remaining_call.call_id"),
        name: strField(call.name, "remaining_call.name", false),
        arguments_json: strField(call.arguments_json, "remaining_call.arguments_json"),
        invocation_id: strField(call.invocation_id, "remaining_call.invocation_id"),
      };
    });
  }
  return pending;
}

export class CheckpointState {
  session_id: string;
  run_id: string;
  attempt: number;
  runtime_name: string;
  step: number;
  messages: Message[];
  pending_call: PendingCallState | null;
  last_event_attempt: number;
  last_event_seq: number;
  created_at: string;
  version: number;

  constructor(init: CheckpointStateInit) {
    this.session_id = init.session_id ?? "";
    this.run_id = init.run_id;
    this.attempt = init.attempt;
    this.runtime_name = init.runtime_name;
    this.step = init.step ?? 0;
    this.messages = [...(init.messages ?? [])];
    this.pending_call = init.pending_call ?? null;
    this.last_event_attempt = init.last_event_attempt ?? init.attempt;
    this.last_event_seq = init.last_event_seq ?? 0;
    this.created_at = init.created_at || now();
    this.version = init.version ?? CHECKPOINT_VERSION;
  }

  encode(): Uint8Array {
    const payload = {
      version: this.version,
      session_id: this.session_id,
      run_id: this.run_id,
      attempt: this.attempt,
      runtime_name: this.runtime_name,
      step: this.step,
      messages: this.messages.map(messageToDict),
      pending_call: this.pending_call,
      last_event_attempt: this.last_event_attempt,
      last_event_seq: this.last_event_seq,
      created_at: this.created_at || now(),
    };
    return new TextEncoder().encode(JSON.stringify(payload));
  }

  static decode(data: Uint8Array): CheckpointState {
    if (!data || data.length === 0) throw new CheckpointError("checkpoint is empty");
    let parsed: unknown;
    try {
      parsed = JSON.parse(new TextDecoder("utf-8", { fatal: true }).decode(data));
    } catch {
      throw new CheckpointError("checkpoint is not valid JSON");
    }
    if (parsed === null || typeof parsed !== "object" || Array.isArray(parsed)) {
      throw new CheckpointError("checkpoint must be an object");
    }
    const payload = parsed as Record<string, unknown>;
    const version = intField(payload.version, "version", 0);
    if (version !== CHECKPOINT_VERSION) {
      throw new CheckpointError(`unsupported checkpoint version ${version}`);
    }
    const rawMessages = payload.messages;
    if (!Array.isArray(rawMessages)) throw new CheckpointError("messages must be a list");
    return new CheckpointState({
      session_id: strField(payload.session_id, "session_id"),
      run_id: strField(payload.run_id, "run_id", false),
      runtime_name: strField(payload.runtime_name, "runtime_name", false),
      attempt: intField(payload.attempt, "attempt", 1),
      step: intField(payload.step, "step", 0),
      messages: rawMessages.map(messageFromRaw),
      pending_call: pendingFromRaw(payload.pending_call),
      last_event_attempt: intField(payload.last_event_attempt, "last_event_attempt", 0),
      last_event_seq: intField(payload.last_event_seq, "last_event_seq", 0),
      created_at: strField(payload.created_at, "created_at"),
      version,
    });
  }
}

export function capture(init: CheckpointStateInit): CheckpointState {
  return new CheckpointState(init);
}
