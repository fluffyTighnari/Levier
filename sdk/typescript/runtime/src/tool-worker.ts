/** Bounded worker-thread executor for runtime-local tool handlers. */
import { Worker } from "node:worker_threads";

const WORKER_SCRIPT = String.raw`
const { parentPort } = require("node:worker_threads");
parentPort.on("message", async (message) => {
  if (!message || message.type !== "run") return;
  const { taskId, source, args } = message;
  try {
    const fn = (0, eval)("(" + source + ")");
    if (typeof fn !== "function") throw new TypeError("tool handler is not a function");
    const value = await fn(args);
    parentPort.postMessage({ type: "result", taskId, ok: true, value });
  } catch (error) {
    parentPort.postMessage({
      type: "result",
      taskId,
      ok: false,
      error: {
        name: error && error.name ? String(error.name) : "Error",
        message: error && error.message ? String(error.message) : String(error),
        code: error && error.code ? String(error.code) : "",
        retryable: !!(error && error.retryable),
        kind: error && error.kind ? String(error.kind) : "",
      },
    });
  }
});
`;

export class ToolWorkerCancelledError extends Error {
  constructor(message = "tool worker cancelled") {
    super(message);
    this.name = "ToolWorkerCancelledError";
  }
}

export class ToolWorkerError extends Error {
  readonly error_name: string;
  readonly error_code: string;
  readonly retryable: boolean;
  readonly kind: string;

  constructor(error: {
    name?: string;
    message?: string;
    code?: string;
    retryable?: boolean;
    kind?: string;
  }) {
    super(error.message || "tool worker failed");
    this.name = error.name || "Error";
    this.error_name = error.name || "Error";
    this.error_code = error.code || "";
    this.retryable = Boolean(error.retryable);
    this.kind = error.kind || "";
  }
}

interface Job {
  cancelled: () => boolean;
  run: () => void;
  cancel: () => void;
}

export class ToolWorkerPool {
  readonly size: number;
  #active = 0;
  #closed = false;
  #nextTaskId = 1;
  readonly #queue: Job[] = [];
  readonly #jobs = new Set<{ cancel(): void }>();
  readonly #cleanups = new Set<Promise<void>>();
  readonly #promises = new Set<Promise<unknown>>();
  #closePromise: Promise<void> | null = null;

  constructor(size = 4) {
    if (!Number.isInteger(size) || size <= 0) {
      throw new RangeError("tool worker pool size must be a positive integer");
    }
    this.size = size;
  }

  get active(): number {
    return this.#active;
  }

  get queued(): number {
    return this.#queue.length;
  }

  get closed(): boolean {
    return this.#closed;
  }

  execute(handler: (args: Record<string, unknown>) => unknown, args: Record<string, unknown>): {
    promise: Promise<unknown>;
    cancel(): void;
  } {
    const taskId = this.#nextTaskId++;
    let cancelled = false;
    let started = false;
    let worker: Worker | null = null;
    let rejectInner: ((error: unknown) => void) | null = null;
    let resolveOuter!: (value: unknown) => void;
    let rejectOuter!: (error: unknown) => void;
    let job: Job;

    const promise = new Promise<unknown>((resolve, reject) => {
      resolveOuter = resolve;
      rejectOuter = reject;
    });
    promise.catch(() => {});

    const run = (): void => {
      started = true;
      this.#active += 1;
      const cleanup = (async () => {
        try {
          if (cancelled || this.#closed) throw new ToolWorkerCancelledError();
          const activeWorker = new Worker(WORKER_SCRIPT, { eval: true });
          worker = activeWorker;
          const value = await new Promise<unknown>((resolve, reject) => {
            rejectInner = reject;
            activeWorker.on("message", (message: Record<string, unknown>) => {
              if (!message || message.taskId !== taskId) return;
              if (message.type === "result") {
                if (message.ok) resolve(message.value);
                else reject(new ToolWorkerError((message.error ?? {}) as Record<string, unknown>));
              }
            });
            activeWorker.on("error", (error) => reject(error));
            activeWorker.on("exit", (code) => {
              if (!cancelled) reject(new Error(`tool worker exited with code ${code}`));
            });
            activeWorker.postMessage({
              type: "run",
              taskId,
              source: Function.prototype.toString.call(handler),
              args,
            });
          });
          if (cancelled) throw new ToolWorkerCancelledError();
          resolveOuter(value);
        } catch (error) {
          rejectOuter(cancelled ? new ToolWorkerCancelledError() : error);
        } finally {
          rejectInner = null;
          const current = worker;
          worker = null;
          if (current) {
            current.removeAllListeners();
            await current.terminate().catch(() => {});
          }
          this.#active = Math.max(0, this.#active - 1);
          this.#drain();
        }
      })();
      this.#cleanups.add(cleanup);
      void cleanup.then(
        () => this.#cleanups.delete(cleanup),
        () => this.#cleanups.delete(cleanup),
      );
    };

    const cancel = (): void => {
      if (cancelled) return;
      cancelled = true;
      if (started) {
        const current = worker;
        if (current) {
          current.removeAllListeners();
          void current.terminate().catch(() => {});
        }
        rejectInner?.(new ToolWorkerCancelledError());
        rejectInner = null;
        rejectOuter(new ToolWorkerCancelledError());
      } else {
        const index = this.#queue.indexOf(job);
        if (index >= 0) this.#queue.splice(index, 1);
        rejectOuter(new ToolWorkerCancelledError());
      }
    };

    job = { cancelled: () => cancelled, run, cancel };
    const handle = { promise, cancel };
    if (this.#closed) {
      cancelled = true;
      rejectOuter(new ToolWorkerCancelledError("tool worker pool is closed"));
      return handle;
    }
    this.#jobs.add(handle);
    this.#promises.add(promise);
    const remove = (): void => {
      this.#jobs.delete(handle);
      this.#promises.delete(promise);
    };
    void promise.then(remove, remove);
    if (this.#active < this.size) run();
    else this.#queue.push(job);
    return handle;
  }

  #drain(): void {
    while (!this.#closed && this.#active < this.size && this.#queue.length > 0) {
      const next = this.#queue.shift()!;
      if (next.cancelled()) continue;
      next.run();
    }
  }

  close(): Promise<void> {
    if (this.#closePromise) return this.#closePromise;
    this.#closed = true;
    this.#closePromise = (async () => {
      for (const job of this.#queue.splice(0)) {
        if (!job.cancelled()) job.cancel();
      }
      for (const job of [...this.#jobs]) job.cancel();
      await Promise.allSettled([...this.#promises, ...this.#cleanups]);
      while (this.#cleanups.size > 0) await Promise.allSettled([...this.#cleanups]);
    })();
    return this.#closePromise;
  }
}

let sharedPool = new ToolWorkerPool(4);

export function getToolWorkerPool(): ToolWorkerPool {
  if (sharedPool.closed) sharedPool = new ToolWorkerPool(4);
  return sharedPool;
}

export function closeToolWorkerPool(): Promise<void> {
  return sharedPool.close();
}
