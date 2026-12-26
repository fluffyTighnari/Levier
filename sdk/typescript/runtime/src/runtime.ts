/** Runtime process lifecycle. */
import { ChannelClient, type ChannelConfig, type StreamFactory } from "./channel/client.js";
import { ConfigError, RuntimeStartupError } from "./errors.js";
import { loadRuntimeConfig, type RuntimeConfig, type RuntimeConfigOptions } from "./config.js";
import { RunContext, type RuntimeLogger } from "./context.js";
import {
  RuntimeCapabilities,
  driverCapabilities,
  driverRunFunction,
  normalizeCapabilities,
  type CapabilityDeclaration,
  type RuntimeDriver,
} from "./driver.js";
import { RunManager } from "./manager.js";
import { optionalServer } from "./health.js";
import {
  fromConfig as sessionStoreFromConfig,
  type SessionStore,
} from "./session.js";
import type { EnvMap } from "./profile.js";

export type RunFunction = (ctx: RunContext) => Promise<string> | string;

export interface RuntimeOptions {
  logger?: RuntimeLogger;
  session_store?: SessionStore | null;
  channel?: ChannelClient;
  streamFactory?: StreamFactory;
}

function enabled(value: unknown): boolean {
  return String(value).trim().toLowerCase() === "true";
}

function capabilityLabels(
  declared: CapabilityDeclaration | RuntimeCapabilities | undefined,
  configured: Record<string, string>,
): Record<string, string> {
  if (declared === undefined || declared === null) {
    const names = Object.entries(configured)
      .filter(([, value]) => enabled(value))
      .map(([name]) => name);
    return RuntimeCapabilities.fromNames(names).asLabels();
  }
  if (declared instanceof RuntimeCapabilities) return declared.asLabels();
  if (
    typeof declared === "object" &&
    !Array.isArray(declared) &&
    typeof (declared as Iterable<unknown>)[Symbol.iterator] !== "function"
  ) {
    const merged: Record<string, unknown> = { ...configured, ...(declared as Record<string, unknown>) };
    const names = Object.entries(merged)
      .filter(([, value]) => value === true || enabled(value))
      .map(([name]) => name);
    return RuntimeCapabilities.fromNames(names).asLabels();
  }
  const declaredSet = normalizeCapabilities(declared as CapabilityDeclaration) ?? new Set<string>();
  const names = new Set<string>(declaredSet);
  for (const [name, value] of Object.entries(configured)) {
    if (enabled(value)) names.add(name);
  }
  return RuntimeCapabilities.fromNames(names).asLabels();
}

export interface ServeOptions {
  capabilities?: CapabilityDeclaration | RuntimeCapabilities;
  handleSignals?: boolean;
  hasSessionStore?: boolean;
}

export interface CheckpointClock { now?(): number }

export class Runtime {
  readonly config: RuntimeConfig;
  readonly logger: RuntimeLogger;
  private explicitStore: SessionStore | null | undefined;
  private resolvedStore: SessionStore | null | undefined;
  private stopResolve: (() => void) | null = null;
  private stopPromise: Promise<void> | null = null;
  private injectedChannel?: ChannelClient;
  private readonly streamFactory?: StreamFactory;

  constructor(config: RuntimeConfig, options: RuntimeOptions = {}) {
    this.config = config;
    this.logger = options.logger ?? {};
    this.explicitStore = options.session_store;
    this.injectedChannel = options.channel;
    this.streamFactory = options.streamFactory;
  }

  static async fromConfig(
    path?: string | null,
    options: RuntimeConfigOptions & RuntimeOptions = {},
  ): Promise<Runtime> {
    const config = await loadRuntimeConfig(path, options);
    return new Runtime(config, options);
  }

  sessionStore(): SessionStore | null {
    if (this.explicitStore !== undefined) return this.explicitStore;
    if (this.resolvedStore === undefined) {
      this.resolvedStore = sessionStoreFromConfig(
        this.config.session_store,
        this.config.session_path,
      );
    }
    return this.resolvedStore;
  }

  stop(): void {
    const resolve = this.stopResolve;
    this.stopResolve = null;
    resolve?.();
  }

  static async start(run: RunFunction, options: {
    capabilities?: CapabilityDeclaration | RuntimeCapabilities;
    config?: RuntimeConfig | string | null;
    environ?: EnvMap;
    handleSignals?: boolean;
    logger?: RuntimeLogger;
    session_store?: SessionStore | null;
    channel?: ChannelClient;
  } = {}): Promise<void> {
    let config: RuntimeConfig;
    if (
      options.config !== null &&
      options.config !== undefined &&
      typeof options.config === "object" &&
      "middleware" in options.config
    ) {
      config = options.config;
    } else {
      config = await loadRuntimeConfig(
        typeof options.config === "string" ? options.config : undefined,
        { environ: options.environ },
      );
    }
    const runtime = new Runtime(config, {
      logger: options.logger,
      session_store: options.session_store,
      channel: options.channel,
    });
    await runtime.serve(run, {
      capabilities: options.capabilities,
      handleSignals: options.handleSignals ?? true,
    });
  }

  async run(run: RunFunction, options: ServeOptions = {}): Promise<void> {
    await this.serve(run, { ...options, handleSignals: options.handleSignals ?? true });
  }

  async serve(run: RunFunction, options: ServeOptions = {}): Promise<void> {
    const labels = capabilityLabels(options.capabilities, this.config.capabilities);
    const strictAdmission =
      (options.capabilities !== undefined && options.capabilities !== null) ||
      Object.values(this.config.capabilities).some(enabled);
    if (this.config.sandbox_enabled) labels.sandbox = "true";
    const store = this.sessionStore();
    const storeReady = options.hasSessionStore ?? store !== null;
    if (enabled(labels.session) && !storeReady) {
      throw new RuntimeStartupError(
        "this runtime declares the session capability but has no session store; give it one (runtime.session.store) or stop declaring it",
      );
    }
    const channel =
      this.injectedChannel ??
      new ChannelClient(
        {
          address: this.config.middleware.address,
          daemon_id: this.config.instance_id,
          runtime_name: this.config.runtime_name,
          auth_token: this.config.middleware.auth_token,
          runtime_type: this.config.runtime_type,
          max_concurrent_runs: this.config.max_concurrent_runs,
          version: "1.0.0",
          labels: { ...this.config.labels },
          capabilities: labels,
          tls: this.config.middleware.tls,
        },
        { logger: this.logger, streamFactory: this.streamFactory },
      );
    const manager = new RunManager(
      channel,
      {
        runtime_name: this.config.runtime_name,
        max_concurrent_runs: this.config.max_concurrent_runs,
        capabilities: strictAdmission ? new Set(Object.keys(labels)) : null,
      },
      run,
      { logger: this.logger, session_store: store },
    );
    channel.onMessage = (envelope) => manager.handle(envelope);
    channel.runningRuns = () => manager.runningRuns();
    channel.runningCount = () => manager.runningCount();

    let stopped = false;
    let resolveStop: (() => void) | undefined;
    const stopEvent = new Promise<void>((resolve) => {
      resolveStop = () => {
        if (!stopped) {
          stopped = true;
          resolve();
        }
      };
    });
    this.stopResolve = () => resolveStop?.();
    this.stopPromise = stopEvent;
    const signals: Array<[NodeJS.Signals, () => void]> = [];
    if (options.handleSignals !== false) {
      for (const signal of ["SIGINT", "SIGTERM"] as NodeJS.Signals[]) {
        const handler = (): void => this.stop();
        signals.push([signal, handler]);
        process.on(signal, handler);
      }
    }
    const health = optionalServer(this.config.health_address, {
      is_ready: () => channel.connected,
      logger: this.logger,
    });
    try {
      if (health) await health.start();
      await channel.start();
      await channel.waitConnected();
      await stopEvent;
    } finally {
      for (const [signal, handler] of signals) process.off(signal, handler);
      await manager.close();
      await channel.stop();
      if (health) await health.stop();
      this.stopResolve = null;
      this.stopPromise = null;
    }
  }

  async serveDriver(
    driver: RuntimeDriver | RunFunction,
    options: { handleSignals?: boolean } = {},
  ): Promise<void> {
    const hooks = driver as unknown as Record<string, unknown>;
    const onStart = hooks.on_start;
    if (typeof onStart === "function") {
      const result = onStart.call(driver, this);
      if (result && typeof (result as Promise<unknown>).then === "function") await result;
    }
    const driverStore = (driver as { session_store?: unknown }).session_store;
    if (driverStore !== null && driverStore !== undefined && typeof driverStore !== "function") {
      if (this.explicitStore === undefined) this.explicitStore = driverStore as SessionStore;
    }
    const declared =
      typeof driver === "object" && driver !== null && "capabilities" in driver &&
      (driver as { capabilities?: unknown }).capabilities !== undefined &&
      (driver as { capabilities?: unknown }).capabilities !== null;
    const capabilities = declared ? driverCapabilities(driver) : undefined;
    try {
      await this.serve(driverRunFunction<RunFunction>(driver as unknown), {
        capabilities: capabilities as RuntimeCapabilities | undefined,
        handleSignals: options.handleSignals ?? true,
      });
    } finally {
      const onShutdown = hooks.on_shutdown;
      if (typeof onShutdown === "function") {
        const result = onShutdown.call(driver, this);
        if (result && typeof (result as Promise<unknown>).then === "function") await result;
      }
    }
  }

  static async startDriver(
    driver: RuntimeDriver | RunFunction,
    options: {
      config?: RuntimeConfig | string | null;
      environ?: EnvMap;
      handleSignals?: boolean;
      logger?: RuntimeLogger;
      session_store?: SessionStore | null;
      channel?: ChannelClient;
    } = {},
  ): Promise<void> {
    let config: RuntimeConfig;
    if (
      options.config !== null &&
      options.config !== undefined &&
      typeof options.config === "object" &&
      "middleware" in options.config
    ) {
      config = options.config;
    } else {
      config = await loadRuntimeConfig(
        typeof options.config === "string" ? options.config : undefined,
        { environ: options.environ },
      );
    }
    const runtime = new Runtime(config, {
      logger: options.logger,
      session_store: options.session_store,
      channel: options.channel,
    });
    await runtime.serveDriver(driver, { handleSignals: options.handleSignals ?? true });
  }
}

export { ConfigError };
