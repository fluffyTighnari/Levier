import { describe, expect, it } from "vitest";

import {
  ChannelClient,
  Runtime,
  RuntimeCapabilities,
  RuntimeStartupError,
  type ChannelStream,
  type RuntimeConfig,
} from "levier-runtime";
import type { Envelope } from "../../runtime/src/gen/messages/middleware/runtime/v1/runtime.js";
import { assignEnvelope, waitFor } from "./helpers.js";

class FakeStream implements ChannelStream {
  readonly writes: Envelope[] = [];
  private readonly listeners = new Map<string, Array<(value: any) => void>>();
  write(envelope: Envelope): boolean {
    this.writes.push(envelope);
    return true;
  }
  end(): void {}
  cancel(): void {}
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
}

function config(overrides: Partial<RuntimeConfig> = {}): RuntimeConfig {
  return {
    runtime_name: "rt1",
    instance_id: "inst-1",
    middleware: {
      address: "127.0.0.1:3522",
      auth_token: "token",
      auth_token_file: "",
      tls: false,
    },
    runtime_type: "normal",
    max_concurrent_runs: 2,
    labels: { pool: "test" },
    log_level: "info",
    capabilities: {},
    session_store: "none",
    session_path: "",
    health_address: "",
    sandbox_enabled: false,
    ...overrides,
  };
}

function fakeStreamFactory(streams: FakeStream[]) {
  return async () => {
    const stream = new FakeStream();
    streams.push(stream);
    return stream;
  };
}

describe("Runtime lifecycle", () => {
  it("serves runs through an injected channel, reports sandbox capability and stops cleanly", async () => {
    const streams: FakeStream[] = [];
    const runtime = new Runtime(config({ sandbox_enabled: true }), {
      streamFactory: fakeStreamFactory(streams),
    });
    let seenRun = false;
    const servePromise = runtime.serve(
      async (ctx) => {
        seenRun = true;
        expect(ctx.run_id).toBe("run-1");
        await ctx.reply("done");
        return "completed";
      },
      {
        capabilities: new RuntimeCapabilities({ runtime_tools: true }),
        handleSignals: false,
      },
    );
    await waitFor(() => streams.length === 1 && streams[0]!.writes.length > 0);
    const hello = streams[0]!.writes[0]!.hello!;
    expect(hello).toMatchObject({
      daemon_id: "inst-1",
      runtime_name: "rt1",
      max_concurrent_runs: 2,
      labels: { pool: "test" },
    });
    expect(hello.capabilities).toMatchObject({
      runtime_tools: "true",
      sandbox: "true",
    });
    streams[0]!.sendData(assignEnvelope());
    await waitFor(
      () =>
        streams[0]!.writes.some((e) => e.task_ack?.accepted === true) &&
        streams[0]!.writes.some((e) => e.event?.data?.status === "completed"),
    );
    expect(seenRun).toBe(true);
    runtime.stop();
    await expect(servePromise).resolves.toBeUndefined();
  });

  it("refuses session capability without a store", async () => {
    const runtime = new Runtime(config(), { streamFactory: fakeStreamFactory([]) });
    await expect(
      runtime.serve(async () => "completed", {
        capabilities: new RuntimeCapabilities({ session: true }),
        handleSignals: false,
      }),
    ).rejects.toBeInstanceOf(RuntimeStartupError);
  });

  it("supports driver hooks and capabilities", async () => {
    const streams: FakeStream[] = [];
    const hooks: string[] = [];
    const driver = {
      capabilities: new RuntimeCapabilities({ checkpoint: true }),
      async on_start(runtime: Runtime) {
        hooks.push(`start:${runtime.config.runtime_name}`);
      },
      async on_shutdown() {
        hooks.push("shutdown");
      },
      async run() {
        return "completed";
      },
    };
    const runtime = new Runtime(config(), { streamFactory: fakeStreamFactory(streams) });
    const servePromise = runtime.serveDriver(driver, { handleSignals: false });
    await waitFor(() => streams.length === 1 && streams[0]!.writes.length > 0);
    expect(streams[0]!.writes[0]!.hello!.capabilities).toMatchObject({ checkpoint: "true" });
    runtime.stop();
    await expect(servePromise).resolves.toBeUndefined();
    expect(hooks).toEqual(["start:rt1", "shutdown"]);
  });

  it("exposes async fromConfig/start helpers", async () => {
    expect(typeof Runtime.start).toBe("function");
    expect(typeof Runtime.fromConfig).toBe("function");
    const runtime = await Runtime.fromConfig(undefined, {
      environ: {},
      profile: {},
      homedir: "/tmp/nonexistent-levier-home",
      platform: "linux",
    });
    expect(runtime.config.runtime_name).toBe("local");
    expect(runtime.config.middleware.auth_token).toBe("change-me");
  });
});
