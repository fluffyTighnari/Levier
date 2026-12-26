/** RuntimeChannel gRPC client with reconnect, heartbeat and prioritized outbound queues. */
import {
  RuntimeType,
  type Envelope,
} from "../gen/messages/middleware/runtime/v1/runtime.js";
import { newEnvelope } from "./envelope.js";
import { TransportError } from "../errors.js";
import { newUlid } from "../ids.js";

export interface ChannelConfig {
  address: string;
  daemon_id: string;
  runtime_name: string;
  auth_token: string;
  runtime_type?: string;
  max_concurrent_runs?: number;
  version?: string;
  labels?: Record<string, string>;
  capabilities?: Record<string, string>;
  tls?: boolean;
  heartbeat_interval?: number;
  reconnect_initial?: number;
  reconnect_max?: number;
  reconnect_stable_after?: number;
  hello_timeout?: number;
  control_queue_limit?: number;
  event_queue_limit?: number;
}

export interface ChannelStream {
  write(envelope: Envelope): boolean | void;
  end(): void;
  cancel?(): void;
  on(event: "data" | "error" | "end" | "status", listener: (value: any) => void): void;
}

export type StreamFactory = (config: Required<ChannelConfig>) => Promise<ChannelStream>;
export type MessageHandler = (envelope: Envelope) => Promise<void> | void;

export interface ChannelClientOptions {
  onMessage?: MessageHandler;
  runningRuns?: () => Array<[string, number]>;
  runningCount?: () => number;
  streamFactory?: StreamFactory;
  logger?: {
    debug?: (message: string, meta?: Record<string, unknown>) => void;
    info?: (message: string, meta?: Record<string, unknown>) => void;
    warn?: (message: string, meta?: Record<string, unknown>) => void;
    error?: (message: string, meta?: Record<string, unknown>) => void;
  };
  sleep?: (milliseconds: number) => Promise<void>;
  random?: () => number;
}

function normalizeConfig(config: ChannelConfig): Required<ChannelConfig> {
  return {
    address: config.address,
    daemon_id: config.daemon_id,
    runtime_name: config.runtime_name,
    auth_token: config.auth_token,
    runtime_type: config.runtime_type ?? "normal",
    max_concurrent_runs: Math.max(1, config.max_concurrent_runs ?? 4),
    version: config.version ?? "1.0.0",
    labels: { ...(config.labels ?? {}) },
    capabilities: { ...(config.capabilities ?? {}) },
    tls: config.tls ?? false,
    heartbeat_interval: config.heartbeat_interval ?? 10.0,
    reconnect_initial: config.reconnect_initial ?? 1.0,
    reconnect_max: config.reconnect_max ?? 30.0,
    reconnect_stable_after: config.reconnect_stable_after ?? 5.0,
    hello_timeout: config.hello_timeout ?? 3.0,
    control_queue_limit: Math.max(1, Math.floor(config.control_queue_limit ?? 64)),
    event_queue_limit: Math.max(1, Math.floor(config.event_queue_limit ?? 256)),
  };
}

function runtimeTypeValue(value: string): RuntimeType {
  if (value === "sandbox") return RuntimeType.SANDBOX;
  if (value === "longterm") return RuntimeType.LONGTERM;
  return RuntimeType.NORMAL;
}

async function defaultStreamFactory(config: Required<ChannelConfig>): Promise<ChannelStream> {
  const grpc = await import("@grpc/grpc-js");
  const generated = await import("../gen/grpc/middleware/runtime/v1/runtime.js");
  const credentials = config.tls
    ? grpc.credentials.createSsl()
    : grpc.credentials.createInsecure();
  const client = new generated.RuntimeServiceClient(config.address, credentials);
  const stream = client.channel();
  return {
    write(envelope: Envelope) {
      stream.write(envelope);
      return true;
    },
    end() {
      stream.end();
    },
    cancel() {
      stream.cancel();
    },
    on(event, listener) {
      if (event === "data") stream.on("data", listener);
      else if (event === "error") stream.on("error", listener);
      else if (event === "end") stream.on("end", listener);
      else if (event === "status") stream.on("status", listener);
    },
  };
}

function isControlEnvelope(envelope: Envelope): boolean {
  return Boolean(
    envelope.hello ||
      envelope.heartbeat ||
      envelope.task_ack ||
      envelope.tool_call_result ||
      envelope.error,
  );
}

export class ChannelClient {
  readonly config: Required<ChannelConfig>;
  onMessage?: MessageHandler;
  runningRuns: () => Array<[string, number]>;
  runningCount: () => number;
  private readonly streamFactory: StreamFactory;
  private readonly logger;
  private readonly sleepFn: (milliseconds: number) => Promise<void>;
  private readonly random: () => number;

  private readonly controlQueue: Envelope[] = [];
  private readonly outboundQueue: Envelope[] = [];
  private readonly pending = new Map<
    string,
    { resolve: (value: Envelope) => void; reject: (error: Error) => void; timer?: ReturnType<typeof setTimeout> }
  >();
  private readonly connectedWaiters: Array<{ resolve: () => void; reject: (error: Error) => void }> = [];
  private stream: ChannelStream | null = null;
  private currentClose: (() => void) | null = null;
  private connectedFlag = false;
  private initialError: Error | null = null;
  private stopped = true;
  private stopCalled = false;
  private loopPromise: Promise<void> | null = null;
  private pumpRunning = false;
  private pumpWake: (() => void) | null = null;
  private stopResolvers: Array<() => void> = [];

  constructor(config: ChannelConfig, options: ChannelClientOptions = {}) {
    this.config = normalizeConfig(config);
    this.onMessage = options.onMessage;
    this.runningRuns = options.runningRuns ?? (() => []);
    this.runningCount = options.runningCount ?? (() => 0);
    this.streamFactory = options.streamFactory ?? defaultStreamFactory;
    this.logger = options.logger ?? {};
    this.sleepFn = options.sleep ?? ((ms) => new Promise((resolve) => setTimeout(resolve, ms)));
    this.random = options.random ?? Math.random;
  }

  get connected(): boolean {
    return this.connectedFlag;
  }

  async start(): Promise<void> {
    if (this.loopPromise) return;
    this.initialError = null;
    this.stopCalled = false;
    this.stopped = false;
    this.loopPromise = this.#runLoop();
  }

  #failConnectedWaiters(error: Error): void {
    for (const waiter of this.connectedWaiters.splice(0)) {
      waiter.reject(error);
    }
  }

  async stop(): Promise<void> {
    this.stopCalled = true;
    this.stopped = true;
    for (const resolve of this.stopResolvers.splice(0)) resolve();
    const stream = this.stream;
    this.stream = null;
    this.connectedFlag = false;
    const close = this.currentClose;
    this.currentClose = null;
    try {
      stream?.cancel?.();
      stream?.end();
    } catch {
      // ignore
    }
    close?.();
    this.#failPending(new TransportError("channel client stopped"));
    const wake = this.pumpWake;
    this.pumpWake = null;
    wake?.();
    const loop = this.loopPromise;
    this.loopPromise = null;
    if (loop) await loop.catch(() => {});
    for (const waiter of this.connectedWaiters.splice(0)) {
      waiter.reject(new TransportError("channel client stopped"));
    }
  }

  waitConnected(timeout?: number): Promise<void> {
    if (this.connectedFlag) return Promise.resolve();
    if (this.initialError) return Promise.reject(this.initialError);
    if (this.stopCalled) return Promise.reject(new TransportError("channel client is stopped"));
    return new Promise((resolve, reject) => {
      let done = false;
      let timer: ReturnType<typeof setTimeout> | undefined;
      const waiter = {
        resolve: () => {
          if (done) return;
          done = true;
          if (timer !== undefined) clearTimeout(timer);
          resolve();
        },
        reject: (error: Error) => {
          if (done) return;
          done = true;
          if (timer !== undefined) clearTimeout(timer);
          reject(error);
        },
      };
      this.connectedWaiters.push(waiter);
      if (timeout !== undefined) {
        timer = setTimeout(() => {
          const index = this.connectedWaiters.indexOf(waiter);
          if (index >= 0) this.connectedWaiters.splice(index, 1);
          waiter.reject(new TransportError(`channel did not connect within ${timeout}s`));
        }, timeout * 1000);
      }
    });
  }

  async send(envelope: Envelope): Promise<void> {
    if (this.stopped) throw new TransportError("channel client is stopped");
    if (isControlEnvelope(envelope)) {
      if (this.controlQueue.length >= this.config.control_queue_limit) {
        throw new TransportError("channel control queue is full");
      }
      this.controlQueue.push(envelope);
    } else {
      if (this.outboundQueue.length >= this.config.event_queue_limit) {
        this.outboundQueue.shift();
        this.logger.warn?.("channel event queue full; dropped oldest event");
      }
      this.outboundQueue.push(envelope);
    }
    void this.#pump();
  }

  async request(envelope: Envelope, timeout = 30.0): Promise<Envelope> {
    if (!envelope.msg_id) envelope.msg_id = newUlid();
    const key = envelope.msg_id;
    const promise = new Promise<Envelope>((resolve, reject) => {
      const entry: { resolve: (value: Envelope) => void; reject: (error: Error) => void; timer?: ReturnType<typeof setTimeout> } = {
        resolve: (value: Envelope) => {
          if (entry.timer !== undefined) clearTimeout(entry.timer);
          resolve(value);
        },
        reject: (error: Error) => {
          if (entry.timer !== undefined) clearTimeout(entry.timer);
          reject(error);
        },
      };
      if (timeout > 0) {
        entry.timer = setTimeout(() => {
          this.pending.delete(key);
          entry.reject(new TransportError(`channel request timed out after ${timeout}s`));
        }, timeout * 1000);
      }
      this.pending.set(key, entry);
    });
    try {
      await this.send(envelope);
    } catch (error) {
      const entry = this.pending.get(key);
      if (entry?.timer !== undefined) clearTimeout(entry.timer);
      this.pending.delete(key);
      throw error;
    }
    return promise;
  }

  #helloEnvelope(): Envelope {
    const config = this.config;
    return newEnvelope(
      {
        daemon_id: config.daemon_id,
        auth_token: config.auth_token,
        runtime_type: runtimeTypeValue(config.runtime_type),
        max_concurrent_runs: config.max_concurrent_runs,
        version: config.version,
        labels: { ...config.labels },
        running_runs: this.runningRuns().map(([runId, epoch]) => ({
          run_id: runId,
          lease_epoch: String(epoch),
        })),
        runtime_name: config.runtime_name,
        capabilities: { ...config.capabilities },
      },
      "hello",
    );
  }

  #heartbeatEnvelope(): Envelope {
    return newEnvelope(
      {
        running_count: this.runningCount(),
        cpu_load: 0,
        mem_mb: 0,
      },
      "heartbeat",
    );
  }

  async #pump(): Promise<void> {
    if (this.pumpRunning) return;
    this.pumpRunning = true;
    let failed = false;
    try {
      await Promise.resolve();
      for (;;) {
        const stream = this.stream;
        if (!stream || !this.connectedFlag) break;
        const next = this.controlQueue.shift() ?? this.outboundQueue.shift();
        if (!next) break;
        try {
          stream.write(next);
        } catch (error) {
          failed = true;
          if (isControlEnvelope(next)) this.controlQueue.unshift(next);
          else this.outboundQueue.unshift(next);
          this.logger.warn?.("channel write failed", { error: error instanceof Error ? error.message : String(error) });
          this.currentClose?.();
          break;
        }
      }
    } finally {
      this.pumpRunning = false;
      if (
        !failed &&
        this.stream &&
        this.connectedFlag &&
        (this.controlQueue.length > 0 || this.outboundQueue.length > 0)
      ) {
        void this.#pump();
      }
    }
  }

  #failPending(error: Error): void {
    const pending = [...this.pending.values()];
    this.pending.clear();
    for (const item of pending) {
      if (item.timer !== undefined) clearTimeout(item.timer);
      item.reject(error);
    }
  }

  #resolveConnected(): void {
    this.connectedFlag = true;
    for (const waiter of this.connectedWaiters.splice(0)) waiter.resolve();
  }

  async #waitForStop(ms: number): Promise<void> {
    let stopResolve: (() => void) | undefined;
    const stopped = new Promise<void>((resolve) => {
      stopResolve = resolve;
      this.stopResolvers.push(resolve);
    });
    try {
      await Promise.race([this.sleepFn(ms), stopped]);
    } finally {
      if (stopResolve) {
        const index = this.stopResolvers.indexOf(stopResolve);
        if (index >= 0) this.stopResolvers.splice(index, 1);
      }
    }
  }

  async #backoffSleep(seconds: number): Promise<void> {
    const jittered = seconds * (0.75 + this.random() * 0.25);
    await this.#waitForStop(jittered * 1000);
  }

  async #runLoop(): Promise<void> {
    let backoff = this.config.reconnect_initial;
    let connectedOnce = false;
    while (!this.stopped) {
      let stream: ChannelStream | null = null;
      let stopResolver: (() => void) | undefined;
      const stopRace = new Promise<null>((resolve) => {
        stopResolver = () => resolve(null);
        this.stopResolvers.push(stopResolver);
      });
      const factoryPromise = this.streamFactory(this.config);
      try {
        stream = await Promise.race([factoryPromise, stopRace]);
      } catch (error) {
        this.logger.warn?.("channel connect failed", { error: error instanceof Error ? error.message : String(error) });
        if (stopResolver) {
          const index = this.stopResolvers.indexOf(stopResolver);
          if (index >= 0) this.stopResolvers.splice(index, 1);
        }
        if (this.stopped) break;
        if (!connectedOnce) {
          const initial = new TransportError(
            `initial channel connection failed: ${error instanceof Error ? error.message : String(error)}`,
          );
          this.initialError = initial;
          this.#failConnectedWaiters(initial);
          break;
        }
        await this.#backoffSleep(backoff);
        backoff = Math.min(backoff * 2, this.config.reconnect_max);
        continue;
      }
      if (stopResolver) {
        const index = this.stopResolvers.indexOf(stopResolver);
        if (index >= 0) this.stopResolvers.splice(index, 1);
      }
      if (stream === null || this.stopped) {
        void factoryPromise.then(
          (lateStream) => {
            try {
              lateStream.cancel?.();
              lateStream.end();
            } catch {
              // ignore
            }
          },
          () => {},
        );
        if (stream) {
          try {
            stream.cancel?.();
            stream.end();
          } catch {
            // ignore
          }
        }
        break;
      }
      const connectedAt = Date.now();
      let closeResolve: (() => void) | undefined;
      const closed = new Promise<void>((resolve) => {
        closeResolve = resolve;
      });
      const close = (): void => {
        if (this.currentClose === close) this.currentClose = null;
        closeResolve?.();
      };
      this.currentClose = close;
      stream.on("data", (value: Envelope) => {
        this.#handleIncoming(value);
      });
      stream.on("error", (error: unknown) => {
        this.logger.warn?.("channel stream error", { error: error instanceof Error ? error.message : String(error) });
        close();
      });
      stream.on("end", close);
      stream.on("status", (status: { code?: number }) => {
        if (status && typeof status === "object" && status.code && status.code !== 0) close();
      });
      this.stream = stream;
      let helloFailed: Error | null = null;
      try {
        stream.write(this.#helloEnvelope());
      } catch (error) {
        helloFailed = error instanceof Error ? error : new Error(String(error));
        this.logger.warn?.("channel hello write failed", { error: helloFailed.message });
        close();
      }
      if (helloFailed) {
        if (!connectedOnce) {
          const initial = new TransportError(`initial channel hello failed: ${helloFailed.message}`);
          this.initialError = initial;
          this.#failConnectedWaiters(initial);
          this.stream = null;
          this.currentClose = null;
          try {
            stream.cancel?.();
            stream.end();
          } catch {
            // ignore
          }
          break;
        }
        await closed;
      } else {
        connectedOnce = true;
        if (!this.stopped) {
          this.#resolveConnected();
          void this.#pump();
        }
      }
      let heartbeatTimer: ReturnType<typeof setInterval> | null = null;
      if (this.config.heartbeat_interval > 0) {
        heartbeatTimer = setInterval(() => {
          if (this.stream === stream && this.connectedFlag) {
            void this.send(this.#heartbeatEnvelope()).catch(() => {});
          }
        }, this.config.heartbeat_interval * 1000);
        heartbeatTimer.unref?.();
      }
      await closed;
      if (heartbeatTimer !== null) clearInterval(heartbeatTimer);
      this.connectedFlag = false;
      this.#failPending(new TransportError("channel connection closed"));
      if (this.stream === stream) this.stream = null;
      try {
        stream.cancel?.();
        stream.end();
      } catch {
        // ignore
      }
      if (this.stopped) break;
      const stable = Date.now() - connectedAt >= this.config.reconnect_stable_after * 1000;
      if (stable) backoff = this.config.reconnect_initial;
      await this.#backoffSleep(backoff);
      if (!stable) backoff = Math.min(backoff * 2, this.config.reconnect_max);
    }
  }

  #handleIncoming(envelope: Envelope): void {
    if (envelope.correlation_id && this.pending.has(envelope.correlation_id)) {
      const entry = this.pending.get(envelope.correlation_id)!;
      this.pending.delete(envelope.correlation_id);
      entry.resolve(envelope);
      return;
    }
    if (this.onMessage) {
      try {
        void Promise.resolve(this.onMessage(envelope)).catch((error) => {
          this.logger.error?.("channel message handler failed", { error: error instanceof Error ? error.message : String(error) });
        });
      } catch (error) {
        this.logger.error?.("channel message handler failed", { error: error instanceof Error ? error.message : String(error) });
      }
    }
  }
}

export { defaultStreamFactory };
