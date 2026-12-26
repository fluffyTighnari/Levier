import { describe, expect, it } from "vitest";

import {
  ChannelClient,
  HealthServer,
  TransportError,
  type ChannelStream,
} from "levier-runtime";
import type { Envelope } from "../../runtime/src/gen/messages/middleware/runtime/v1/runtime.js";
import { newEnvelope } from "../../runtime/src/channel/envelope.js";

class FakeStream implements ChannelStream {
  readonly writes: Envelope[] = [];
  private readonly listeners = new Map<string, Array<(value: any) => void>>();
  ended = false;
  cancelled = false;

  write(envelope: Envelope): boolean {
    this.writes.push(envelope);
    return true;
  }

  end(): void {
    this.ended = true;
  }

  cancel(): void {
    this.cancelled = true;
  }

  on(event: "data" | "error" | "end" | "status", listener: (value: any) => void): void {
    const list = this.listeners.get(event) ?? [];
    list.push(listener);
    this.listeners.set(event, list);
  }

  emit(event: "data" | "error" | "end" | "status", value: unknown): void {
    for (const listener of this.listeners.get(event) ?? []) listener(value);
  }

  sendData(envelope: Envelope): void {
    this.emit("data", envelope);
  }

  serverClose(): void {
    this.ended = true;
    this.emit("end", undefined);
  }

  serverError(error: Error): void {
    this.emit("error", error);
  }
}

function baseConfig(overrides: Record<string, unknown> = {}) {
  return {
    address: "127.0.0.1:3522",
    daemon_id: "daemon-1",
    runtime_name: "rt1",
    auth_token: "runtime-token",
    runtime_type: "normal",
    max_concurrent_runs: 4,
    version: "1.0.0",
    labels: { pool: "test" },
    capabilities: { session: "true" },
    reconnect_initial: 0.01,
    reconnect_max: 0.02,
    reconnect_stable_after: 5,
    heartbeat_interval: 0,
    ...overrides,
  };
}

async function waitFor(predicate: () => boolean, timeoutMs = 1000): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  while (!predicate()) {
    if (Date.now() >= deadline) throw new Error("waitFor timeout");
    await new Promise((resolve) => setTimeout(resolve, 5));
  }
}

describe("Runtime ChannelClient", () => {
  it("opens a stream, sends Hello first, forwards messages and correlates responses", async () => {
    const streams: FakeStream[] = [];
    const messages: Envelope[] = [];
    const client = new ChannelClient(baseConfig({ heartbeat_interval: 0.005 }), {
      runningRuns: () => [["run-1", 7]],
      runningCount: () => 2,
      streamFactory: async () => {
        const stream = new FakeStream();
        streams.push(stream);
        return stream;
      },
      onMessage: (envelope) => {
        messages.push(envelope);
      },
      random: () => 0.5,
    });
    await client.start();
    await client.waitConnected(1);
    expect(client.connected).toBe(true);
    expect(streams).toHaveLength(1);
    const hello = streams[0]!.writes[0]!;
    expect(hello.hello).toMatchObject({
      daemon_id: "daemon-1",
      auth_token: "runtime-token",
      runtime_type: 1,
      max_concurrent_runs: 4,
      version: "1.0.0",
      labels: { pool: "test" },
      runtime_name: "rt1",
      capabilities: { session: "true" },
      running_runs: [{ run_id: "run-1", lease_epoch: "7" }],
    });

    await waitFor(() => streams[0]!.writes.some((e) => e.heartbeat));
    const heartbeat = streams[0]!.writes.find((e) => e.heartbeat)!;
    expect(heartbeat.heartbeat?.running_count).toBe(2);

    const incoming = newEnvelope({ reason: "user" }, "cancel", { run_id: "run-1" });
    streams[0]!.sendData(incoming);
    await waitFor(() => messages.length === 1);
    expect(messages[0]!.cancel?.reason).toBe("user");

    const request = newEnvelope({ invocation_id: "i1", tool_name: "echo", arguments_json: "{}", timeout_ms: "1000" }, "tool_call_request");
    const pending = client.request(request);
    await waitFor(() => streams[0]!.writes.some((e) => e.tool_call_request));
    streams[0]!.sendData(
      newEnvelope({ invocation_id: "i1", ok: true, result_json: "{}" }, "tool_call_result", {
        correlation_id: request.msg_id,
      }),
    );
    const response = await pending;
    expect(response.tool_call_result?.ok).toBe(true);
    await client.stop();
    expect(client.connected).toBe(false);
  });

  it("prioritizes control envelopes over queued event envelopes", async () => {
    const streams: FakeStream[] = [];
    const client = new ChannelClient(baseConfig(), {
      streamFactory: async () => {
        const stream = new FakeStream();
        streams.push(stream);
        return stream;
      },
    });
    await client.start();
    await client.waitConnected(1);
    const stream = streams[0]!;
    const before = stream.writes.length;
    const event = newEnvelope(
      { seq: "1", type: 1, ephemeral: false, data: { status: "running" }, source: "daemon", name: "", schema_version: "" },
      "event",
      { run_id: "run-1" },
    );
    const heartbeat = newEnvelope({ running_count: 1, cpu_load: 0, mem_mb: 0 }, "heartbeat");
    const outbound = client.send(event);
    const control = client.send(heartbeat);
    await Promise.all([outbound, control]);
    await waitFor(() => stream.writes.length >= before + 2);
    expect(stream.writes[before]!.heartbeat).toBeDefined();
    expect(stream.writes[before + 1]!.event).toBeDefined();
    await client.stop();
  });

  it("reconnects after stream end/error with jittered exponential backoff", async () => {
    const streams: FakeStream[] = [];
    const sleeps: number[] = [];
    const client = new ChannelClient(baseConfig(), {
      streamFactory: async () => {
        const stream = new FakeStream();
        streams.push(stream);
        return stream;
      },
      sleep: async (ms) => {
        sleeps.push(ms);
      },
      random: () => 0.5,
    });
    await client.start();
    await client.waitConnected(1);
    const pending = client.request(
      newEnvelope({ invocation_id: "i1", tool_name: "echo", arguments_json: "{}", timeout_ms: "1000" }, "tool_call_request"),
    );
    const pendingRejected = pending.catch((error) => error);
    streams[0]!.serverClose();
    await waitFor(() => streams.length === 2 && streams[1]!.writes.length > 0);
    expect(sleeps).toHaveLength(1);
    // initial 0.01s * jitter (0.75 + 0.5*0.25 = 0.875) = 8.75ms
    expect(sleeps[0]!).toBeGreaterThan(8);
    expect(sleeps[0]!).toBeLessThan(10);
    expect(streams[1]!.writes[0]!.hello?.daemon_id).toBe("daemon-1");
    await client.waitConnected(1);
    const rejection = await pendingRejected;
    expect(rejection).toBeInstanceOf(TransportError);
    streams[1]!.serverError(new Error("lost"));
    await waitFor(() => streams.length === 3);
    await client.stop();
  });

  it("uses default reconnect/heartbeat settings and applies exponential backoff with cap and stable reset", async () => {
    const defaults = new ChannelClient({
      address: "127.0.0.1:3522",
      daemon_id: "d",
      runtime_name: "r",
      auth_token: "t",
    });
    expect(defaults.config).toMatchObject({
      runtime_type: "normal",
      max_concurrent_runs: 4,
      version: "1.0.0",
      tls: false,
      heartbeat_interval: 10,
      reconnect_initial: 1,
      reconnect_max: 30,
      reconnect_stable_after: 5,
      hello_timeout: 3,
    });

    const runCase = async (stableAfter: number) => {
      const streams: FakeStream[] = [];
      const sleeps: number[] = [];
      const client = new ChannelClient(
        baseConfig({
          reconnect_initial: 0.01,
          reconnect_max: 0.02,
          reconnect_stable_after: stableAfter,
        }),
        {
          streamFactory: async () => {
            const stream = new FakeStream();
            streams.push(stream);
            return stream;
          },
          sleep: async (ms) => {
            sleeps.push(ms);
          },
          random: () => 0.5,
        },
      );
      await client.start();
      await client.waitConnected(1);
      for (let index = 0; index < 3; index += 1) {
        await waitFor(() => streams.length > index);
        streams[index]!.serverClose();
        await waitFor(() => streams.length > index + 1 && streams[index + 1]!.writes.length > 0);
      }
      await client.stop();
      return sleeps.map((ms) => Math.round(ms * 100) / 100);
    };

    const unstable = await runCase(100);
    expect(unstable).toEqual([8.75, 17.5, 17.5]);
    const stable = await runCase(0);
    expect(stable).toEqual([8.75, 8.75, 8.75]);
  });

  it("fails the initial connection without retrying and reclaims late streams after stop", async () => {
    const sleeps: number[] = [];
    let attempts = 0;
    const client = new ChannelClient(baseConfig({ reconnect_max: 0.05 }), {
      streamFactory: async () => {
        attempts += 1;
        throw new Error("connect refused");
      },
      sleep: async (ms) => {
        sleeps.push(ms);
      },
      random: () => 0.5,
    });
    await client.start();
    await expect(client.waitConnected(1)).rejects.toMatchObject({
      code: "TRANSPORT_ERROR",
      message: expect.stringContaining("initial channel connection failed"),
    });
    expect(attempts).toBe(1);
    expect(sleeps).toEqual([]);
    await client.stop();

    let resolveLate: ((stream: ChannelStream) => void) | undefined;
    const late = new FakeStream();
    const lateClient = new ChannelClient(baseConfig(), {
      streamFactory: () =>
        new Promise<ChannelStream>((resolve) => {
          resolveLate = resolve;
        }),
    });
    await lateClient.start();
    await lateClient.stop();
    resolveLate?.(late);
    await waitFor(() => late.cancelled && late.ended);
  });

  it("times out requests, rejects waitConnected after stop and rejects sends after stop", async () => {
    const waitingStreams: FakeStream[] = [];
    const waiting = new ChannelClient(baseConfig(), {
      streamFactory: async () => {
        const stream = new FakeStream();
        waitingStreams.push(stream);
        return stream;
      },
    });
    const beforeStart = waiting.waitConnected(1);
    await waiting.start();
    await expect(beforeStart).resolves.toBeUndefined();
    await waiting.stop();

    const client = new ChannelClient(baseConfig(), {
      streamFactory: () =>
        new Promise<ChannelStream>(() => {
          // never resolves
        }),
    });
    await client.start();
    await expect(client.waitConnected(0.01)).rejects.toMatchObject({ code: "TRANSPORT_ERROR" });
    await client.stop();
    await expect(client.waitConnected()).rejects.toBeInstanceOf(TransportError);
    await expect(client.send(newEnvelope({}, "heartbeat"))).rejects.toBeInstanceOf(TransportError);

    const streams: FakeStream[] = [];
    const connected = new ChannelClient(baseConfig(), {
      streamFactory: async () => {
        const stream = new FakeStream();
        streams.push(stream);
        return stream;
      },
    });
    await connected.start();
    await connected.waitConnected(1);
    await expect(
      connected.request(newEnvelope({ invocation_id: "i1", tool_name: "echo", arguments_json: "{}", timeout_ms: "1000" }, "tool_call_request"), 0.01),
    ).rejects.toMatchObject({ code: "TRANSPORT_ERROR" });
    await connected.stop();
  });

  it("bounds configurable control/event queues, drops oldest events and flushes by priority", async () => {
    let resolveStream!: (stream: ChannelStream) => void;
    const warnings: string[] = [];
    const client = new ChannelClient(
      baseConfig({ control_queue_limit: 2, event_queue_limit: 2 }),
      {
        streamFactory: () =>
          new Promise<ChannelStream>((resolve) => {
            resolveStream = resolve;
          }),
        logger: { warn: (message: string) => warnings.push(message) },
      },
    );
    await client.start();
    const heartbeat = (count: number) =>
      newEnvelope({ running_count: count, cpu_load: 0, mem_mb: 0 }, "heartbeat");
    await client.send(heartbeat(1));
    await client.send(heartbeat(2));
    await expect(client.send(heartbeat(3))).rejects.toThrow(/control queue is full/);
    const event = (seq: number) =>
      newEnvelope(
        {
          seq: String(seq),
          type: 1,
          ephemeral: false,
          data: { status: "running" },
          source: "daemon",
          name: "",
          schema_version: "",
        },
        "event",
        { run_id: "run-1" },
      );
    await client.send(event(1));
    await client.send(event(2));
    await client.send(event(3));
    expect(warnings.some((message) => message.includes("event queue full"))).toBe(true);

    const stream = new FakeStream();
    resolveStream(stream);
    await client.waitConnected(1);
    await waitFor(() => stream.writes.length >= 5);
    expect(stream.writes[0]!.hello).toBeDefined();
    expect(
      stream.writes
        .slice(1)
        .map((envelope) => envelope.heartbeat?.running_count ?? envelope.event?.seq),
    ).toEqual([1, 2, "2", "3"]);
    await client.stop();
  });

  it("preserves queued control messages across a reconnect after a write failure", async () => {
    class FailingControlStream extends FakeStream {
      failControl = true;
      override write(envelope: Envelope): boolean {
        if (this.failControl && !envelope.hello) {
          this.failControl = false;
          throw new Error("write failed");
        }
        return super.write(envelope);
      }
    }
    const streams: FakeStream[] = [];
    const client = new ChannelClient(baseConfig(), {
      streamFactory: async () => {
        const stream = streams.length === 0 ? new FailingControlStream() : new FakeStream();
        streams.push(stream);
        return stream;
      },
      sleep: async () => {},
      random: () => 0.5,
    });
    await client.start();
    await client.waitConnected(1);
    await client.send(newEnvelope({ running_count: 5, cpu_load: 0, mem_mb: 0 }, "heartbeat"));
    await waitFor(
      () => streams.length >= 2 && streams[1]!.writes.some((envelope) => envelope.heartbeat?.running_count === 5),
    );
    expect(streams[1]!.writes[0]!.hello).toBeDefined();
    await client.stop();
  });

  it("does not mark connected or ready when the initial Hello write fails", async () => {
    class HelloFailStream extends FakeStream {
      override write(envelope: Envelope): boolean {
        if (envelope.hello) throw new Error("hello refused");
        return super.write(envelope);
      }
    }
    let attempts = 0;
    const client = new ChannelClient(baseConfig(), {
      streamFactory: async () => {
        attempts += 1;
        return new HelloFailStream();
      },
      sleep: async () => {},
      random: () => 0.5,
    });
    const health = new HealthServer("127.0.0.1:0", { is_ready: () => client.connected });
    await health.start();
    try {
      const base = `http://127.0.0.1:${health.bound!.port}`;
      expect((await fetch(`${base}/readyz`)).status).toBe(503);
      await client.start();
      await expect(client.waitConnected(1)).rejects.toMatchObject({
        code: "TRANSPORT_ERROR",
        message: expect.stringContaining("initial channel hello failed"),
      });
      expect(client.connected).toBe(false);
      expect(attempts).toBe(1);
      expect((await fetch(`${base}/readyz`)).status).toBe(503);
    } finally {
      await client.stop();
      await health.stop();
    }
  });
});
