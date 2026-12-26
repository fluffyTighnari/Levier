/** Per-run event sequencing for the Runtime SDK. */
import {
  EventType,
  type Envelope,
} from "./gen/messages/middleware/runtime/v1/runtime.js";
import { newEnvelope } from "./channel/envelope.js";
import { InvalidArgumentError, RuntimeUsageError } from "./errors.js";

export interface EventSender {
  send(envelope: Envelope): Promise<void> | void;
}

const EVENT_TYPE_MAP: Record<string, EventType> = {
  RUN_STATUS: EventType.RUN_STATUS,
  MESSAGE_DELTA: EventType.MESSAGE_DELTA,
  MESSAGE_COMPLETED: EventType.MESSAGE_COMPLETED,
  TOOL_CALL_BEGIN: EventType.TOOL_CALL_BEGIN,
  TOOL_CALL_END: EventType.TOOL_CALL_END,
  USAGE: EventType.USAGE,
  ERROR: EventType.ERROR,
  CHECKPOINT_SAVED: EventType.CHECKPOINT_SAVED,
  CUSTOM: EventType.CUSTOM,
};

const DELTA_FLUSH_MS = 50;
const DELTA_FLUSH_CHARS = 256;

const FIXED_EVENT_TYPES = new Set<EventType>([
  EventType.RUN_STATUS,
  EventType.MESSAGE_DELTA,
  EventType.MESSAGE_COMPLETED,
  EventType.TOOL_CALL_BEGIN,
  EventType.TOOL_CALL_END,
  EventType.USAGE,
  EventType.ERROR,
  EventType.CHECKPOINT_SAVED,
  EventType.CUSTOM,
]);

const RUN_STATUSES = new Set(["running", "waiting", "completed", "failed", "cancelled", "timeout"]);
const TERMINAL_STATUSES = new Set(["completed", "failed", "cancelled", "timeout"]);

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function assertStrictJson(value: unknown, path = "data", seen = new WeakSet<object>()): void {
  if (typeof value === "number" && !Number.isFinite(value)) {
    throw new InvalidArgumentError(`event payload has non-finite number at ${path}`);
  }
  if (typeof value === "function" || typeof value === "symbol" || typeof value === "bigint") {
    throw new InvalidArgumentError(`event payload is not JSON serializable at ${path}`);
  }
  if (value !== null && typeof value === "object") {
    if (seen.has(value)) throw new InvalidArgumentError(`event payload contains a cycle at ${path}`);
    seen.add(value);
    if (Array.isArray(value)) {
      value.forEach((item, index) => assertStrictJson(item, `${path}[${index}]`, seen));
    } else {
      for (const [key, child] of Object.entries(value as Record<string, unknown>)) {
        assertStrictJson(child, `${path}.${key}`, seen);
      }
    }
    seen.delete(value);
  }
}

function requireNonEmptyString(data: Record<string, unknown>, key: string, type: string): string {
  const value = data[key];
  if (typeof value !== "string" || !value.trim()) {
    throw new InvalidArgumentError(`${type} event requires non-empty string ${key}`);
  }
  return value;
}

function requireString(data: Record<string, unknown>, key: string, type: string): string {
  const value = data[key];
  if (typeof value !== "string") {
    throw new InvalidArgumentError(`${type} event requires string ${key}`);
  }
  return value;
}

function validateEventPayload(
  type: EventType,
  data: Record<string, unknown>,
  ephemeral: boolean,
): void {
  if (!isPlainObject(data)) {
    throw new InvalidArgumentError("event payload must be a JSON object");
  }
  assertStrictJson(data);
  switch (type) {
    case EventType.RUN_STATUS: {
      const status = data.status;
      if (typeof status !== "string" || !RUN_STATUSES.has(status)) {
        throw new InvalidArgumentError(`RUN_STATUS.status must be one of ${[...RUN_STATUSES].join("|")}`);
      }
      if (data.reason !== undefined && typeof data.reason !== "string") {
        throw new InvalidArgumentError("RUN_STATUS.reason must be a string");
      }
      return;
    }
    case EventType.MESSAGE_DELTA: {
      if (!ephemeral) throw new InvalidArgumentError("MESSAGE_DELTA must be ephemeral");
      requireNonEmptyString(data, "message_id", "MESSAGE_DELTA");
      requireString(data, "delta", "MESSAGE_DELTA");
      return;
    }
    case EventType.MESSAGE_COMPLETED: {
      requireNonEmptyString(data, "message_id", "MESSAGE_COMPLETED");
      requireNonEmptyString(data, "role", "MESSAGE_COMPLETED");
      requireString(data, "content", "MESSAGE_COMPLETED");
      if (data.tool_calls !== undefined && !Array.isArray(data.tool_calls)) {
        throw new InvalidArgumentError("MESSAGE_COMPLETED.tool_calls must be an array");
      }
      return;
    }
    case EventType.TOOL_CALL_BEGIN: {
      requireNonEmptyString(data, "invocation_id", "TOOL_CALL_BEGIN");
      requireNonEmptyString(data, "tool_name", "TOOL_CALL_BEGIN");
      requireString(data, "arguments_json", "TOOL_CALL_BEGIN");
      return;
    }
    case EventType.TOOL_CALL_END: {
      requireNonEmptyString(data, "invocation_id", "TOOL_CALL_END");
      requireNonEmptyString(data, "tool_name", "TOOL_CALL_END");
      if (typeof data.ok !== "boolean") {
        throw new InvalidArgumentError("TOOL_CALL_END.ok must be a boolean");
      }
      if (typeof data.duration_ms !== "number" || !Number.isFinite(data.duration_ms) || data.duration_ms < 0) {
        throw new InvalidArgumentError("TOOL_CALL_END.duration_ms must be a non-negative number");
      }
      if (data.ok) {
        requireString(data, "result_json", "TOOL_CALL_END");
      } else {
        requireNonEmptyString(data, "error_code", "TOOL_CALL_END");
        requireString(data, "error_message", "TOOL_CALL_END");
        if (typeof data.retryable !== "boolean") {
          throw new InvalidArgumentError("TOOL_CALL_END.retryable must be a boolean");
        }
      }
      return;
    }
    case EventType.USAGE: {
      const usageKeys = [
        "input_tokens",
        "output_tokens",
        "total_tokens",
        "cache_read_tokens",
        "cache_write_tokens",
      ];
      const present = usageKeys.filter((key) => data[key] !== undefined);
      if (present.length === 0) {
        throw new InvalidArgumentError("USAGE event requires token count fields");
      }
      for (const key of present) {
        const value = data[key];
        if (typeof value !== "number" || !Number.isFinite(value) || value < 0) {
          throw new InvalidArgumentError(`USAGE.${key} must be a non-negative number`);
        }
      }
      return;
    }
    case EventType.ERROR: {
      requireNonEmptyString(data, "code", "ERROR");
      requireString(data, "message", "ERROR");
      if (typeof data.retryable !== "boolean") {
        throw new InvalidArgumentError("ERROR.retryable must be a boolean");
      }
      return;
    }
    case EventType.CHECKPOINT_SAVED: {
      requireString(data, "session_id", "CHECKPOINT_SAVED");
      const watermark = data.event_seq_watermark;
      if (
        !(
          (typeof watermark === "number" && Number.isInteger(watermark) && watermark >= 0) ||
          (typeof watermark === "string" && /^\d+$/.test(watermark))
        )
      ) {
        throw new InvalidArgumentError("CHECKPOINT_SAVED.event_seq_watermark must be a non-negative integer");
      }
      return;
    }
    case EventType.CUSTOM:
      return;
    default:
      throw new InvalidArgumentError("unknown runtime event type");
  }
}

export interface EmitOptions {
  ephemeral?: boolean;
  name?: string;
  schema_version?: string;
}

export class EventWriter {
  readonly sender: EventSender;
  readonly run_id: string;
  readonly attempt: number;
  readonly lease_epoch: number | string;
  seq = 0;
  private deltaBuckets = new Map<
    string,
    { parts: string[]; meta: Record<string, unknown> }
  >();
  private deltaTimer: ReturnType<typeof setTimeout> | null = null;
  private terminal = false;

  constructor(
    sender: EventSender,
    run_id: string,
    attempt: number,
    lease_epoch: number | string,
  ) {
    this.sender = sender;
    this.run_id = run_id;
    this.attempt = attempt;
    this.lease_epoch = lease_epoch;
  }

  async emit(
    eventType: string | EventType,
    data: Record<string, unknown> = {},
    options: EmitOptions = {},
  ): Promise<void> {
    let wireType: EventType;
    if (typeof eventType === "string") {
      const mapped = EVENT_TYPE_MAP[eventType];
      if (mapped === undefined) {
        throw new InvalidArgumentError(`unknown runtime event type '${eventType}'`);
      }
      wireType = mapped;
    } else {
      if (!FIXED_EVENT_TYPES.has(eventType)) {
        throw new InvalidArgumentError(`unknown runtime event type ${String(eventType)}`);
      }
      wireType = eventType;
    }
    const name = options.name ?? "";
    const schemaVersion = options.schema_version ?? "";
    if (wireType === EventType.CUSTOM) {
      if (!String(name).trim()) throw new InvalidArgumentError("custom event name is required");
      if (!String(schemaVersion).trim()) {
        throw new InvalidArgumentError("custom event schema_version is required");
      }
    } else if (name || schemaVersion) {
      throw new InvalidArgumentError("event name and schema_version are only valid for CUSTOM events");
    }
    if (this.terminal && !options.ephemeral) {
      throw new RuntimeUsageError("persistent events are not allowed after a terminal RUN_STATUS");
    }
    validateEventPayload(wireType, data, Boolean(options.ephemeral));
    if (options.ephemeral && wireType === EventType.MESSAGE_DELTA) {
      await this.bufferDelta(data);
      return;
    }
    await this.flushDeltas();
    let seq = 0;
    const nextSeq = options.ephemeral ? 0 : this.seq + 1;
    if (!options.ephemeral) seq = nextSeq;
    try {
      await this.sendEvent(wireType, data, seq, Boolean(options.ephemeral), name, schemaVersion);
    } catch (error) {
      throw error;
    }
    if (!options.ephemeral) this.seq = nextSeq;
    if (
      wireType === EventType.RUN_STATUS &&
      !options.ephemeral &&
      typeof data.status === "string" &&
      TERMINAL_STATUSES.has(data.status)
    ) {
      this.terminal = true;
    }
  }

  private async bufferDelta(data: Record<string, unknown>): Promise<void> {
    const key = typeof data.message_id === "string" && data.message_id ? data.message_id : "__default__";
    let bucket = this.deltaBuckets.get(key);
    if (!bucket) {
      bucket = { parts: [], meta: {} };
      this.deltaBuckets.set(key, bucket);
    }
    const text = String(data.delta ?? "");
    if (text) bucket.parts.push(text);
    for (const metaKey of ["message_id", "step"]) {
      if (Object.hasOwn(data, metaKey)) bucket.meta[metaKey] = data[metaKey];
    }
    const total = bucket.parts.reduce((sum, part) => sum + part.length, 0);
    if (total >= DELTA_FLUSH_CHARS) {
      await this.flushDeltas();
      return;
    }
    if (this.deltaTimer === null) {
      this.deltaTimer = setTimeout(() => {
        this.deltaTimer = null;
        void this.flushDeltas().catch(() => {});
      }, DELTA_FLUSH_MS);
      this.deltaTimer.unref?.();
    }
  }

  async flushDeltas(): Promise<void> {
    if (this.deltaTimer !== null) {
      clearTimeout(this.deltaTimer);
      this.deltaTimer = null;
    }
    if (this.deltaBuckets.size === 0) return;
    const pending = [...this.deltaBuckets.entries()];
    this.deltaBuckets.clear();
    for (const [, bucket] of pending) {
      if (bucket.parts.length === 0 && Object.keys(bucket.meta).length === 0) continue;
      const data = { ...bucket.meta, delta: bucket.parts.join("") };
      await this.sendEvent(EventType.MESSAGE_DELTA, data, 0, true, "", "");
    }
  }

  private async sendEvent(
    wireType: EventType,
    data: Record<string, unknown>,
    seq: number,
    ephemeral: boolean,
    name: string,
    schemaVersion: string,
  ): Promise<void> {
    const event = {
      seq: String(seq),
      type: wireType,
      ephemeral,
      data: data ?? {},
      source: "daemon",
      name,
      schema_version: schemaVersion,
    };
    await this.sender.send(
      newEnvelope(event, "event", {
        run_id: this.run_id,
        attempt: this.attempt,
        lease_epoch: this.lease_epoch,
      }),
    );
  }

  async emitCheckpoint(
    sessionId: string,
    state: Uint8Array,
    options: { watermark?: number } = {},
  ): Promise<number> {
    const covered = options.watermark ?? this.seq;
    const checkpoint = {
      session_id: sessionId,
      event_seq_watermark: String(covered),
      state: state instanceof Uint8Array ? state : new Uint8Array(state),
    };
    await this.sender.send(
      newEnvelope(checkpoint, "checkpoint", {
        run_id: this.run_id,
        attempt: this.attempt,
        lease_epoch: this.lease_epoch,
      }),
    );
    return covered;
  }
}
