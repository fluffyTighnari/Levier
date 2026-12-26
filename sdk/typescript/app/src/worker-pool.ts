/** Bounded worker-thread executor for self-contained synchronous App tools. */
import { Worker } from "node:worker_threads";

import { WORKER_SCRIPT } from "./worker.js";

export interface WorkerCallContext {
  readonly invocation_id: string;
  readonly run_id: string;
  readonly correlation_id: string;
  readonly cancelled: boolean;
  wait(timeoutSeconds?: number): boolean;
  progress(value: unknown): boolean;
}

export interface WorkerRunOptions {
  source: string;
  args: Record<string, unknown>;
  context: {
    invocation_id: string;
    run_id: string;
    correlation_id: string;
  };
  onProgress?: (value: unknown) => void;
}

export interface WorkerTaskHandle {
  promise: Promise<unknown>;
  cancel(): void;
}

export class WorkerCancelledError extends Error {
  constructor(message = "worker task cancelled") {
    super(message);
    this.name = "WorkerCancelledError";
  }
}

export class WorkerToolError extends Error {
  readonly error_name: string;
  readonly error_code: string;
  readonly retryable: boolean;

  constructor(error: { name?: string; message?: string; code?: string; retryable?: boolean }) {
    super(error.message || "worker tool failed");
    this.name = error.name || "Error";
    this.error_name = error.name || "Error";
    this.error_code = error.code || "";
    this.retryable = Boolean(error.retryable);
  }
}

interface QueuedJob {
  cancelled: () => boolean;
  run: () => void;
  cancel: () => void;
}

export class WorkerPool {
  readonly size: number;
  #active = 0;
  #closed = false;
  #nextTaskId = 1;
  readonly #queue: QueuedJob[] = [];
  readonly #activeJobs = new Set<WorkerTaskHandle>();
  readonly #activePromises = new Set<Promise<unknown>>();
  readonly #cleanups = new Set<Promise<void>>();
  #closePromise: Promise<void> | null = null;

  constructor(size = 4) {
    if (!Number.isInteger(size) || size <= 0) {
      throw new RangeError("worker pool size must be a positive integer");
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

  execute(options: WorkerRunOptions): WorkerTaskHandle {
    const taskId = this.#nextTaskId++;
    const sab = new SharedArrayBuffer(4);
    const cancelView = new Int32Array(sab);
    let cancelled = false;
    let started = false;
    let worker: Worker | null = null;
    let settleInner: ((error: unknown) => void) | null = null;
    let resolveOuter!: (value: unknown) => void;
    let rejectOuter!: (error: unknown) => void;
    let job: QueuedJob;

    const promise = new Promise<unknown>((resolve, reject) => {
      resolveOuter = resolve;
      rejectOuter = reject;
    });
    promise.catch(() => {});

    const cleanupWorker = async (): Promise<void> => {
      const current = worker;
      worker = null;
      if (!current) return;
      current.removeAllListeners();
      await current.terminate().catch(() => {});
    };

    const run = (): void => {
      started = true;
      this.#active += 1;
      const cleanupPromise = (async () => {
        try {
          if (cancelled || this.#closed) throw new WorkerCancelledError();
          const activeWorker = new Worker(WORKER_SCRIPT, { eval: true });
          worker = activeWorker;
          const value = await new Promise<unknown>((resolve, reject) => {
            settleInner = reject;
            activeWorker.on("message", (message: Record<string, unknown>) => {
              if (!message || message.taskId !== taskId) return;
              if (message.type === "progress") {
                if (!cancelled) options.onProgress?.(message.value);
                return;
              }
              if (message.type === "result") {
                if (message.ok) resolve(message.value);
                else {
                  reject(new WorkerToolError((message.error ?? {}) as Record<string, unknown>));
                }
              }
            });
            activeWorker.on("error", (error) => reject(error));
            activeWorker.on("exit", (code) => {
              if (!cancelled) reject(new Error(`worker exited with code ${code}`));
            });
            activeWorker.postMessage({
              type: "run",
              taskId,
              source: options.source,
              args: options.args,
              context: options.context,
              sab,
            });
          });
          if (cancelled) throw new WorkerCancelledError();
          resolveOuter(value);
        } catch (error) {
          rejectOuter(cancelled ? new WorkerCancelledError() : error);
        } finally {
          settleInner = null;
          await cleanupWorker();
          this.#active = Math.max(0, this.#active - 1);
          this.#drain();
        }
      })();
      this.#cleanups.add(cleanupPromise);
      void cleanupPromise.then(
        () => this.#cleanups.delete(cleanupPromise),
        () => this.#cleanups.delete(cleanupPromise),
      );
    };

    const cancel = (): void => {
      if (cancelled) return;
      cancelled = true;
      Atomics.store(cancelView, 0, 1);
      if (started) {
        const current = worker;
        if (current) {
          current.removeAllListeners();
          void current.terminate().catch(() => {});
        }
        settleInner?.(new WorkerCancelledError());
        settleInner = null;
        rejectOuter(new WorkerCancelledError());
      } else {
        const index = this.#queue.indexOf(job);
        if (index >= 0) this.#queue.splice(index, 1);
        rejectOuter(new WorkerCancelledError());
      }
    };

    job = { cancelled: () => cancelled, run, cancel };
    const handle: WorkerTaskHandle = { promise, cancel };
    if (this.#closed) {
      cancelled = true;
      rejectOuter(new WorkerCancelledError("worker pool is closed"));
      return handle;
    }
    this.#activeJobs.add(handle);
    this.#activePromises.add(promise);
    const cleanup = (): void => {
      this.#activeJobs.delete(handle);
      this.#activePromises.delete(promise);
    };
    void promise.then(cleanup, cleanup);
    if (this.#active < this.size) {
      run();
    } else {
      this.#queue.push(job);
    }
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
      const queued = this.#queue.splice(0);
      for (const job of queued) {
        if (!job.cancelled()) job.cancel();
      }
      for (const handle of [...this.#activeJobs]) handle.cancel();
      await Promise.allSettled([...this.#activePromises, ...this.#cleanups]);
      while (this.#cleanups.size > 0) {
        await Promise.allSettled([...this.#cleanups]);
      }
    })();
    return this.#closePromise;
  }
}
