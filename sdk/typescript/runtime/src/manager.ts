/** TaskAssign/Cancel/Reconcile lifecycle for one runtime instance. */
import type { Envelope } from "./gen/messages/middleware/runtime/v1/runtime.js";
import { responseEnvelope } from "./channel/envelope.js";
import { RunContext, type RunChannel, type RuntimeLogger } from "./context.js";
import { EventWriter } from "./events.js";
import type { SessionStore } from "./session.js";
import {
  ModelConfig,
  Timeouts,
  ToolSpec,
  mcpBindingFromProto,
  messageFromProto,
  paramsFromProto,
} from "./types.js";

export type Runner = (ctx: RunContext) => Promise<string> | string;

function runnerFunction(
  runner: Runner | { run(ctx: RunContext): Promise<string> | string },
): Runner {
  if (typeof runner === "function") return runner;
  if (runner && typeof runner.run === "function") return runner.run.bind(runner);
  throw new TypeError("runtime runner must be callable or expose run(ctx)");
}

export interface ManagerConfig {
  runtime_name: string;
  max_concurrent_runs?: number;
  capabilities?: Set<string> | null;
}

export interface RunSender {
  send(envelope: Envelope): Promise<void> | void;
  request?(envelope: Envelope, timeout?: number): Promise<Envelope>;
}

const TERMINAL_STATUSES = new Set(["completed", "failed", "cancelled"]);
const VALID_OUTCOMES = new Set(["completed", "failed", "cancelled", "waiting"]);

function parseResumeValue(raw: unknown): { ok: boolean; value: unknown; set: boolean } {
  if (raw === undefined || raw === null) return { ok: true, value: null, set: false };
  let text: string;
  if (raw instanceof Uint8Array) {
    if (raw.length === 0) return { ok: true, value: null, set: false };
    try {
      text = new TextDecoder("utf-8", { fatal: true }).decode(raw);
    } catch {
      return { ok: false, value: null, set: false };
    }
  } else if (typeof raw === "string") {
    if (!raw) return { ok: true, value: null, set: false };
    text = raw;
  } else {
    return { ok: false, value: null, set: false };
  }
  try {
    return { ok: true, value: JSON.parse(text), set: true };
  } catch {
    return { ok: false, value: null, set: false };
  }
}

export class RunManager {
  readonly sender: RunSender;
  readonly config: ManagerConfig;
  readonly runner: Runner;
  readonly logger: RuntimeLogger;
  readonly session_store: SessionStore | null;
  readonly active = new Map<string, RunContext>();
  private readonly pendingLeases = new Map<string, number>();
  private readonly activeRunners = new Set<Promise<unknown>>();
  private assignTail: Promise<unknown> = Promise.resolve();
  closing = false;

  constructor(
    sender: RunSender,
    config: ManagerConfig,
    runner: Runner | { run(ctx: RunContext): Promise<string> | string },
    options: {
      logger?: RuntimeLogger;
      session_store?: SessionStore | null;
    } = {},
  ) {
    this.sender = sender;
    this.config = config;
    this.runner = runnerFunction(runner);
    this.logger = options.logger ?? {};
    this.session_store = options.session_store ?? null;
  }

  async handle(envelope: Envelope): Promise<void> {
    if (envelope.task_assign) await this.handleTaskAssign(envelope);
    else if (envelope.cancel) await this.handleCancel(envelope);
    else if (envelope.reconcile) await this.handleReconcile(envelope);
  }

  private validationError(envelope: Envelope, assign: NonNullable<Envelope["task_assign"]>): string {
    if (envelope.run_id !== assign.run_id) return "run_id mismatch";
    if (!assign.run_id) return "run_id is required";
    if (!assign.app_id) return "app_id is required";
    if (!Number.isInteger(envelope.attempt) || envelope.attempt < 1) return "attempt must be >= 1";
    const lease = Number(envelope.lease_epoch);
    if (!Number.isFinite(lease) || lease < 1) return "lease_epoch must be >= 1";
    if (this.closing) return "runtime draining";
    if (assign.resume_value_json && !parseResumeValue(assign.resume_value_json).ok) {
      return "resume_value_json is invalid";
    }
    return "";
  }

  private async sendAck(
    request: Envelope,
    accepted: boolean,
    reason = "",
  ): Promise<void> {
    await this.sender.send(responseEnvelope(request, { accepted, reason }, "task_ack"));
  }

  handleTaskAssign(envelope: Envelope): Promise<void> {
    const task = this.assignTail.then(() => this.handleTaskAssignLocked(envelope));
    this.assignTail = task.catch(() => {});
    return task;
  }

  private async handleTaskAssignLocked(envelope: Envelope): Promise<void> {
    const assign = envelope.task_assign!;
    const reason = this.validationError(envelope, assign);
    if (reason) {
      await this.sendAck(envelope, false, reason);
      return;
    }
    const existing = this.active.get(assign.run_id);
    if (existing) {
      const lease = Number(envelope.lease_epoch);
      if (Number(existing.lease_epoch) === lease) {
        await this.sendAck(envelope, true);
        return;
      }
      await this.sendAck(envelope, false, "run already active with different lease_epoch");
      return;
    }
    const pendingLease = this.pendingLeases.get(assign.run_id);
    if (pendingLease !== undefined) {
      if (pendingLease === Number(envelope.lease_epoch)) {
        await this.sendAck(envelope, true);
      } else {
        await this.sendAck(envelope, false, "run already active with different lease_epoch");
      }
      return;
    }
    if (
      this.active.size + this.pendingLeases.size >=
      (this.config.max_concurrent_runs ?? 4)
    ) {
      await this.sendAck(envelope, false, "capacity");
      return;
    }
    this.pendingLeases.set(assign.run_id, Number(envelope.lease_epoch));
    try {
      await this.sendAck(envelope, true);
      const ctx = this.newContext(assign, envelope);
      this.active.set(ctx.run_id, ctx);
      await ctx.emit("RUN_STATUS", { status: "running" });
      const task = this.execute(ctx);
      ctx.task = task;
      void task;
    } finally {
      this.pendingLeases.delete(assign.run_id);
    }
  }

  private newContext(assign: NonNullable<Envelope["task_assign"]>, envelope: Envelope): RunContext {
    const events = new EventWriter(
      this.sender,
      assign.run_id,
      envelope.attempt,
      envelope.lease_epoch,
    );
    const resume = parseResumeValue(assign.resume_value_json);
    const timeoutsProto = assign.timeouts;
    const timeouts = timeoutsProto
      ? Timeouts.fromProto(timeoutsProto)
      : new Timeouts();
    const ctx = new RunContext({
      runtime_name: this.config.runtime_name,
      run_id: assign.run_id,
      app_id: assign.app_id,
      input: assign.input.map((value) => messageFromProto(value)),
      params: paramsFromProto(assign.params),
      model: ModelConfig.fromProto(assign.model),
      tools: assign.tools.map((value) => ToolSpec.fromManifest(value)),
      mcp_bindings: assign.mcp_bindings.map((value) => mcpBindingFromProto(value)),
      timeouts,
      session_id: assign.session_id || null,
      resume_from:
        assign.resume_from?.state && assign.resume_from.state.length > 0
          ? new Uint8Array(assign.resume_from.state)
          : null,
      resume_value: resume.value,
      resume_value_set: resume.set,
      trace_id: assign.trace_context,
      channel: this.sender as RunChannel,
      events,
      attempt: envelope.attempt,
      lease_epoch: envelope.lease_epoch,
      session_store: this.session_store,
      capabilities: this.config.capabilities ?? null,
      logger: this.logger,
      task: null,
    });
    return ctx;
  }

  private async execute(ctx: RunContext): Promise<void> {
    let status = "failed";
    let reason = "";
    let errorCode = "";
    try {
      const runnerPromise = Promise.resolve().then(() => this.runner(ctx));
      this.activeRunners.add(runnerPromise);
      const clearRunner = (): void => {
        this.activeRunners.delete(runnerPromise);
      };
      void runnerPromise.then(clearRunner, (error) => {
        clearRunner();
        if (!ctx.cancelled) {
          this.logger.warn?.("runtime runner rejected after cancellation or terminal", {
            run_id: ctx.run_id,
            error: error instanceof Error ? error.message : String(error),
          });
        }
      });
      const outcome = await Promise.race([
        runnerPromise.then((value) => ({ kind: "status" as const, value })),
        ctx.cancelPromise.then(() => ({ kind: "cancelled" as const })),
      ]);
      if (outcome.kind === "cancelled" || ctx.cancelled) {
        status = "cancelled";
      } else {
        const returned = outcome.value;
        if (typeof returned !== "string" || !VALID_OUTCOMES.has(returned)) {
          reason = `runtime returned invalid status '${String(returned)}'`;
          errorCode = "INVALID_RUNTIME_STATUS";
          status = "failed";
        } else if (
          returned === "waiting" &&
          ctx.capabilities !== null &&
          !ctx.capabilities.has("waiting")
        ) {
          reason = "runtime returned waiting without declaring the waiting capability";
          errorCode = "WAITING_NOT_SUPPORTED";
          status = "failed";
        } else if (returned === "waiting" && !ctx.checkpoint_saved) {
          reason = "waiting requires a saved checkpoint";
          errorCode = "WAITING_WITHOUT_CHECKPOINT";
          status = "failed";
        } else {
          status = returned;
        }
        if (ctx.cancelled) status = "cancelled";
      }
    } catch (error) {
      if (ctx.cancelled) {
        status = "cancelled";
      } else {
        status = "failed";
        reason = error instanceof Error ? error.message : String(error);
        errorCode = "RUNTIME_ERROR";
        this.logger.error?.("runtime run failed", { run_id: ctx.run_id, error: reason });
      }
    }

    if (errorCode && !ctx.cancelled) {
      try {
        await ctx.error(errorCode, reason);
      } catch (error) {
        this.logger.error?.("runtime error event failed", {
          run_id: ctx.run_id,
          error: String(error),
        });
      }
    }
    if (ctx.cancelled) status = "cancelled";
    try {
      await ctx.finishSubagents(status);
    } catch (error) {
      this.logger.warn?.("finish run subagents failed", {
        run_id: ctx.run_id,
        error: error instanceof Error ? error.message : String(error),
      });
    }
    ctx.outcome = status;
    const data: Record<string, unknown> = { status };
    if (reason) data.reason = reason;
    try {
      await ctx.emit("RUN_STATUS", data);
    } catch (error) {
      this.logger.error?.("runtime terminal event failed", {
        run_id: ctx.run_id,
        error: String(error),
      });
    } finally {
      try {
        await ctx.closeToolbox();
      } catch (error) {
        this.logger.warn?.("close run toolbox failed", {
          run_id: ctx.run_id,
          error: String(error),
        });
      }
      this.active.delete(ctx.run_id);
    }
  }

  async handleCancel(envelope: Envelope): Promise<void> {
    this.cancelRun(envelope.run_id);
  }

  async handleReconcile(envelope: Envelope): Promise<void> {
    for (const runId of envelope.reconcile?.cancel_run_ids ?? []) {
      this.cancelRun(runId);
    }
  }

  cancelRun(runId: string): void {
    const ctx = this.active.get(runId);
    if (ctx) ctx.cancel();
  }

  runningRuns(): Array<[string, number]> {
    return [...this.active.values()].map((ctx) => [ctx.run_id, Number(ctx.lease_epoch)]);
  }

  runningCount(): number {
    return this.active.size;
  }

  async close(): Promise<void> {
    this.closing = true;
    const tasks: Promise<void>[] = [];
    for (const ctx of [...this.active.values()]) {
      ctx.cancel();
      if (ctx.task) tasks.push(ctx.task);
    }
    if (tasks.length > 0) await Promise.allSettled(tasks);
    if (this.activeRunners.size > 0) {
      await Promise.allSettled([...this.activeRunners]);
    }
    this.active.clear();
  }
}
