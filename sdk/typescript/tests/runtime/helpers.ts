import {
  EventWriter,
  RunContext,
  Timeouts,
  ToolResult,
  responseEnvelope,
  type Envelope,
  type RunChannel,
  type SessionStore,
} from "levier-runtime";
import { Envelope as EnvelopeCodec } from "../../runtime/src/gen/messages/middleware/runtime/v1/runtime.js";

export class FakeChannel implements RunChannel {
  readonly sent: Envelope[] = [];
  readonly results: ToolResult[] = [];

  async send(envelope: Envelope): Promise<void> {
    this.sent.push(envelope);
  }

  async request(envelope: Envelope): Promise<Envelope> {
    this.sent.push(envelope);
    const payload = envelope.tool_call_request;
    const result = this.results.shift() ?? new ToolResult({ ok: true, result_json: "{}" });
    return responseEnvelope(
      envelope,
      {
        invocation_id: payload?.invocation_id ?? "",
        ok: result.ok,
        result_json: result.result_json,
        error: result.ok
          ? undefined
          : {
              code: result.error_code,
              message: result.error_message,
              retryable: result.retryable,
            },
      },
      "tool_call_result",
    );
  }
}

export function makeContext(overrides: Record<string, unknown> = {}) {
  const channel = (overrides.channel as FakeChannel | undefined) ?? new FakeChannel();
  const events =
    (overrides.events as EventWriter | undefined) ??
    new EventWriter(channel, (overrides.run_id as string) ?? "run-1", 1, "1");
  const ctx = new RunContext({
    runtime_name: "rt1",
    run_id: "run-1",
    app_id: "app-1",
    input: [{ role: "user", content: "hello" }],
    params: {},
    model: null,
    tools: [],
    mcp_bindings: [],
    timeouts: new Timeouts({ run_ms: 60000, tool_ms: 1000 }),
    attempt: 1,
    lease_epoch: "1",
    trace_id: "trace-1",
    channel,
    events,
    capabilities: new Set<string>(),
    ...overrideObject(overrides),
  } as ConstructorParameters<typeof RunContext>[0]);
  return { ctx, channel, events };
}

function overrideObject(value: Record<string, unknown>): Record<string, unknown> {
  const copy = { ...value };
  delete copy.channel;
  delete copy.events;
  return copy;
}

export function assignEnvelope(options: {
  run_id?: string;
  app_id?: string;
  attempt?: number;
  lease_epoch?: string | number;
  envelope_run_id?: string;
  msg_id?: string;
  resume_value_json?: unknown;
  session_id?: string;
  params?: Record<string, unknown>;
  input?: Array<Record<string, unknown>>;
} = {}): Envelope {
  const runId = options.run_id === undefined ? "run-1" : options.run_id;
  const appId = options.app_id === undefined ? "app-1" : options.app_id;
  const raw: Record<string, unknown> = {
    msg_id: options.msg_id ?? "msg-assign-1",
    ts_ms: "1730000000000",
    run_id: options.envelope_run_id ?? runId,
    attempt: options.attempt ?? 1,
    lease_epoch: String(options.lease_epoch ?? "1"),
    task_assign: {
      run_id: runId,
      app_id: appId,
      params: options.params ?? { max_steps: 8 },
      input: options.input ?? [{ role: "user", content: "hello" }],
      session_id: options.session_id ?? "",
      trace_context: "trace-1",
    },
  };
  if (options.resume_value_json !== undefined) {
    const value = options.resume_value_json as Uint8Array;
    // Uint8Array is not JSON-friendly; build through typed envelope and set field.
    const envelope = EnvelopeCodec.fromJSON(raw);
    envelope.task_assign!.resume_value_json = value;
    return envelope;
  }
  return EnvelopeCodec.fromJSON(raw);
}

export async function waitFor(predicate: () => boolean, timeoutMs = 1500): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  while (!predicate()) {
    if (Date.now() >= deadline) throw new Error("waitFor timeout");
    await new Promise((resolve) => setTimeout(resolve, 5));
  }
}

export function memoryStore(): SessionStore {
  return new (class {
    private readonly data = new Map<string, Uint8Array>();
    async load(id: string) {
      const value = this.data.get(id);
      return value ? new Uint8Array(value) : null;
    }
    async save(id: string, state: Uint8Array) {
      this.data.set(id, new Uint8Array(state));
    }
    async delete(id: string) {
      this.data.delete(id);
    }
  })();
}
