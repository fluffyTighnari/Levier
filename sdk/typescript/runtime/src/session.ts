/** Session stores and the ctx.session handle (C3). */
import { randomBytes } from "node:crypto";
import { mkdirSync } from "node:fs";
import { readFile, rename, unlink, writeFile } from "node:fs/promises";
import path from "node:path";

import {
  ConfigError,
  SessionStateError,
  SessionStoreError,
  SessionUnavailableError,
} from "./errors.js";

export interface SessionStore {
  load(session_id: string): Promise<Uint8Array | null>;
  save(session_id: string, state: Uint8Array): Promise<void>;
  delete(session_id: string): Promise<void>;
}

function checkId(sessionId: string): string {
  const value = String(sessionId ?? "").trim();
  if (!value) throw new Error("session_id is required");
  return value;
}

export class MemorySessionStore implements SessionStore {
  private readonly sessions = new Map<string, Uint8Array>();

  async load(sessionId: string): Promise<Uint8Array | null> {
    const value = this.sessions.get(checkId(sessionId));
    return value ? new Uint8Array(value) : null;
  }

  async save(sessionId: string, state: Uint8Array): Promise<void> {
    this.sessions.set(checkId(sessionId), new Uint8Array(state));
  }

  async delete(sessionId: string): Promise<void> {
    this.sessions.delete(checkId(sessionId));
  }

  get size(): number {
    return this.sessions.size;
  }
}

export class FileSessionStore implements SessionStore {
  readonly directory: string;
  private readonly tails = new Map<string, Promise<unknown>>();

  constructor(directory: string) {
    this.directory = directory;
    mkdirSync(this.directory, { recursive: true });
  }

  private filePath(sessionId: string): string {
    const value = checkId(sessionId);
    if (value.includes("/") || value.includes("\\") || value === "." || value === "..") {
      throw new Error(`session_id '${value}' is not a safe file name`);
    }
    return path.join(this.directory, `${value}.session`);
  }

  private enqueue<T>(file: string, action: () => Promise<T>): Promise<T> {
    const previous = this.tails.get(file) ?? Promise.resolve();
    const run = previous.catch(() => {}).then(action);
    this.tails.set(file, run);
    const cleanup = (): void => {
      if (this.tails.get(file) === run) this.tails.delete(file);
    };
    void run.then(cleanup, cleanup);
    return run;
  }

  async load(sessionId: string): Promise<Uint8Array | null> {
    const file = this.filePath(sessionId);
    try {
      return new Uint8Array(await readFile(file));
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code === "ENOENT") return null;
      throw error;
    }
  }

  async save(sessionId: string, state: Uint8Array): Promise<void> {
    const file = this.filePath(sessionId);
    return this.enqueue(file, async () => {
      const temp = `${file}.${process.pid}.${randomBytes(6).toString("hex")}.tmp`;
      try {
        await writeFile(temp, state);
        await rename(temp, file);
      } catch (error) {
        await unlink(temp).catch(() => {});
        throw error;
      }
    });
  }

  async delete(sessionId: string): Promise<void> {
    const file = this.filePath(sessionId);
    return this.enqueue(file, async () => {
      try {
        await unlink(file);
      } catch (error) {
        if ((error as NodeJS.ErrnoException).code !== "ENOENT") throw error;
      }
    });
  }
}

export function fromConfig(store: string, sessionPath: string): SessionStore | null {
  const kind = String(store || "").trim().toLowerCase();
  if (kind === "" || kind === "none") return null;
  if (kind === "memory") return new MemorySessionStore();
  if (kind === "file") {
    if (!sessionPath) throw new ConfigError("runtime.session.path is required for the file store");
    return new FileSessionStore(sessionPath);
  }
  throw new ConfigError(`unknown session store '${store}'; use memory, file, or none`);
}
export const from_config = fromConfig;

export function describe(store: SessionStore | null): Record<string, unknown> {
  if (store === null) return { store: "none" };
  if (store instanceof FileSessionStore) return { store: "file", path: store.directory };
  if (store instanceof MemorySessionStore) return { store: "memory" };
  return { store: store.constructor.name };
}

function assertStrictJsonObject(value: unknown, label: string): Record<string, unknown> {
  if (value === null || typeof value !== "object" || Array.isArray(value)) {
    throw new SessionStateError(`${label} must be a JSON object`);
  }
  const seen = new WeakSet<object>();
  const visit = (item: unknown, where: string): void => {
    if (typeof item === "number" && !Number.isFinite(item)) {
      throw new SessionStateError(`${label} is not valid JSON: non-finite number at ${where}`);
    }
    if (typeof item === "function" || typeof item === "symbol" || typeof item === "bigint") {
      throw new SessionStateError(`${label} is not valid JSON: non-serializable value at ${where}`);
    }
    if (item !== null && typeof item === "object") {
      if (seen.has(item)) throw new SessionStateError(`${label} is not valid JSON: cycle at ${where}`);
      seen.add(item);
      if (Array.isArray(item)) item.forEach((entry, index) => visit(entry, `${where}[${index}]`));
      else {
        for (const [key, child] of Object.entries(item as Record<string, unknown>)) {
          visit(child, `${where}.${key}`);
        }
      }
      seen.delete(item);
    }
  };
  visit(value, "state");
  return { ...(value as Record<string, unknown>) };
}

export function encodeState(payload: Record<string, unknown>): Uint8Array {
  const clean = assertStrictJsonObject(payload, "session state payload");
  return new TextEncoder().encode(JSON.stringify(clean));
}

export function decodeState(state: Uint8Array): Record<string, unknown> {
  let parsed: unknown;
  try {
    const text = new TextDecoder("utf-8", { fatal: true }).decode(state);
    parsed = JSON.parse(text);
  } catch (error) {
    throw new SessionStateError(
      `session state is not valid JSON: ${error instanceof Error ? error.message : String(error)}`,
    );
  }
  if (parsed === null || typeof parsed !== "object" || Array.isArray(parsed)) {
    throw new SessionStateError("session state must be a JSON object");
  }
  return parsed as Record<string, unknown>;
}

function cloneJson<T>(value: T): T {
  return JSON.parse(JSON.stringify(value)) as T;
}

/**
 * Async-disposable edit scope returned by `SessionHandle.withSessionEdit`.
 * Changes are persisted only when `commit()` is awaited; leaving the scope
 * without committing (for example on an exception) discards them.
 */
export class SessionEditScope<
  T extends Record<string, unknown> = Record<string, unknown>,
> implements AsyncDisposable {
  readonly #handle: SessionHandle;
  readonly #state: T;
  #pending: Promise<void> | null = null;
  #committed = false;
  #disposed = false;

  constructor(handle: SessionHandle, state: T) {
    this.#handle = handle;
    this.#state = state;
  }

  get state(): T {
    return this.#state;
  }

  get committed(): boolean {
    return this.#committed;
  }

  get disposed(): boolean {
    return this.#disposed;
  }

  async commit(): Promise<void> {
    if (this.#disposed) throw new SessionStateError("session edit scope is already disposed");
    if (this.#pending === null) {
      const pending = this.#handle.save(this.#state);
      this.#pending = pending;
      try {
        await pending;
      } catch (error) {
        this.#pending = null;
        throw error;
      }
      this.#committed = true;
      return;
    }
    await this.#pending;
    this.#committed = true;
  }

  async rollback(): Promise<void> {
    if (this.#pending !== null) await this.#pending.catch(() => {});
    this.#committed = false;
  }

  async [Symbol.asyncDispose](): Promise<void> {
    if (this.#disposed) return;
    this.#disposed = true;
    if (this.#pending !== null) await this.#pending;
  }
}

export class SessionHandle {
  readonly session_id: string;
  private readonly store: SessionStore | null;
  private readonly enabled: boolean | undefined;

  constructor(
    store: SessionStore | null,
    sessionId: string | null | undefined,
    options: { enabled?: boolean } = {},
  ) {
    this.store = store;
    this.session_id = (sessionId ?? "").trim();
    this.enabled = options.enabled;
  }

  get available(): boolean {
    if (this.enabled === false) return false;
    return this.store !== null && Boolean(this.session_id);
  }

  private requireStore(): SessionStore {
    if (this.enabled === false) {
      throw new SessionUnavailableError(
        "ctx.session requires the 'session' runtime capability; declare RuntimeCapabilities(session=True) in runtime code",
      );
    }
    if (!this.session_id) {
      throw new SessionUnavailableError(
        "ctx.session requires a session_id; submit the Run with session_id or runtime_type=longterm",
      );
    }
    if (this.store === null) {
      throw new SessionUnavailableError(
        "ctx.session requires a runtime session store; configure runtime.session.store: file with runtime.session.path, or runtime.session.store: memory in runtime.yaml",
      );
    }
    return this.store;
  }

  async loadRaw(): Promise<Uint8Array | null> {
    const store = this.requireStore();
    try {
      const raw = await store.load(this.session_id);
      return raw === null ? null : new Uint8Array(raw);
    } catch (error) {
      if (error instanceof SessionStateError || error instanceof SessionUnavailableError || error instanceof SessionStoreError) {
        throw error;
      }
      throw new SessionStoreError(error instanceof Error ? error.message : String(error));
    }
  }

  async saveRaw(state: Uint8Array): Promise<void> {
    const store = this.requireStore();
    try {
      await store.save(this.session_id, new Uint8Array(state));
    } catch (error) {
      if (error instanceof SessionStateError || error instanceof SessionUnavailableError || error instanceof SessionStoreError) {
        throw error;
      }
      throw new SessionStoreError(error instanceof Error ? error.message : String(error));
    }
  }

  async load(defaultValue: unknown = undefined): Promise<Record<string, unknown>> {
    const raw = await this.loadRaw();
    if (raw === null || raw.length === 0) {
      const fallback = defaultValue === undefined || defaultValue === null ? {} : defaultValue;
      const clean = assertStrictJsonObject(fallback, "session state default");
      return cloneJson(clean);
    }
    return decodeState(raw);
  }

  async save(state: Record<string, unknown>): Promise<void> {
    const clean = assertStrictJsonObject(state, "session state");
    await this.saveRaw(new TextEncoder().encode(JSON.stringify(clean)));
  }

  async delete(): Promise<void> {
    const store = this.requireStore();
    try {
      await store.delete(this.session_id);
    } catch (error) {
      if (error instanceof SessionStateError || error instanceof SessionUnavailableError || error instanceof SessionStoreError) {
        throw error;
      }
      throw new SessionStoreError(error instanceof Error ? error.message : String(error));
    }
  }

  async withSessionEdit<T extends Record<string, unknown> = Record<string, unknown>>(
    defaultValue?: unknown,
  ): Promise<SessionEditScope<T>>;
  async withSessionEdit<T = Record<string, unknown>>(
    defaultValue: unknown,
    mutate: (state: Record<string, unknown>) => T | Promise<T>,
  ): Promise<Record<string, unknown>>;
  async withSessionEdit<T = Record<string, unknown>>(
    defaultValueOrMutate?: unknown,
    maybeMutate?: (state: Record<string, unknown>) => T | Promise<T>,
  ): Promise<SessionEditScope<Record<string, unknown>> | Record<string, unknown>> {
    if (typeof maybeMutate === "function") {
      return this.edit(defaultValueOrMutate, maybeMutate);
    }
    const state = await this.load(defaultValueOrMutate);
    return new SessionEditScope(this, state);
  }

  async edit<T = Record<string, unknown>>(
    defaultValueOrMutate: unknown,
    maybeMutate?: (state: Record<string, unknown>) => T | Promise<T>,
  ): Promise<Record<string, unknown>> {
    let mutate: ((state: Record<string, unknown>) => T | Promise<T>) | undefined = maybeMutate;
    let defaultValue: unknown = defaultValueOrMutate;
    if (typeof defaultValueOrMutate === "function" && maybeMutate === undefined) {
      mutate = defaultValueOrMutate as (state: Record<string, unknown>) => T | Promise<T>;
      defaultValue = undefined;
    }
    if (typeof mutate !== "function") throw new SessionStateError("session edit callback is required");
    const state = await this.load(defaultValue);
    await mutate(state);
    await this.save(state);
    return state;
  }
}
