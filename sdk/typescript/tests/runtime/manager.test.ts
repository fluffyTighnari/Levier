import { describe, expect, it } from "vitest";

import {
  EventType,
  RunManager,
  type RunContext,
} from "levier-runtime";
import { Envelope } from "../../runtime/src/gen/messages/middleware/runtime/v1/runtime.js";
import { FakeChannel, assignEnvelope, waitFor } from "./helpers.js";

function manager(
  runner: (ctx: RunContext) => Promise<string> | string,
  options: { max?: number; capabilities?: Set<string> | null; sessionStore?: unknown } = {},
) {
  const channel = new FakeChannel();
  const mgr = new RunManager(
    channel,
    {
      runtime_name: "rt1",
      max_concurrent_runs: options.max ?? 4,
      capabilities: options.capabilities === undefined ? new Set<string>() : options.capabilities,
    },
    runner,
    { session_store: (options.sessionStore as never) ?? null },
  );
  return { mgr, channel };
}

describe("RunManager lifecycle", () => {
  it("acks TaskAssign, creates RunContext, emits running/terminal and cleans up", async () => {
    let seen: RunContext | null = null;
    const { mgr, channel } = manager(async (ctx) => {
      seen = ctx;
      expect(ctx.runtime_name).toBe("rt1");
      expect(ctx.input).toEqual([{ role: "user", content: "hello" }]);
      expect(ctx.params).toEqual({ max_steps: 8 });
      expect(ctx.trace_id).toBe("trace-1");
      await ctx.reply("hi");
      return "completed";
    });
    await mgr.handle(assignEnvelope());
    await waitFor(() => mgr.active.size === 0 && channel.sent.some((e) => e.event?.data?.status === "completed"));
    expect(seen).not.toBeNull();
    const ack = channel.sent.find((e) => e.task_ack)!.task_ack!;
    expect(ack).toMatchObject({ accepted: true, reason: "" });
    const running = channel.sent.find((e) => e.event?.data?.status === "running")!.event!;
    expect(running.seq).toBe("1");
    const completed = channel.sent.filter((e) => e.event?.type === EventType.RUN_STATUS).at(-1)!.event!;
    expect(completed.data).toMatchObject({ status: "completed" });
    expect(mgr.runningCount()).toBe(0);
    expect(mgr.runningRuns()).toEqual([]);
  });

  it("preserves tool-call fields from TaskAssign input into ctx.input", async () => {
    const { mgr, channel } = manager(async (ctx) => {
      expect(ctx.input).toEqual([
        {
          role: "assistant",
          content: "",
          tool_call_id: "call-1",
          tool_calls: [{ call_id: "call-1", name: "lookup", arguments_json: "{}" }],
        },
      ]);
      return "completed";
    });
    await mgr.handle(
      assignEnvelope({
        input: [
          {
            role: "assistant",
            content: "",
            tool_call_id: "call-1",
            tool_calls: [{ call_id: "call-1", name: "lookup", arguments_json: "{}" }],
          },
        ],
      }),
    );
    await waitFor(() => mgr.active.size === 0 && channel.sent.some((e) => e.event?.data?.status === "completed"));
  });

  it("rejects invalid TaskAssign envelopes and capacity/duplicate/conflicting epochs", async () => {
    let releaseFirst: ((status: string) => void) | undefined;
    const { mgr, channel } = manager(
      (ctx) =>
        ctx.run_id === "run-1"
          ? new Promise<string>((resolve) => {
              releaseFirst = resolve;
            })
          : Promise.resolve("completed"),
      { max: 1 },
    );
    const invalidCases: Array<[Envelope, string]> = [
      [assignEnvelope({ envelope_run_id: "other" }), "run_id mismatch"],
      [assignEnvelope({ run_id: "" }), "run_id is required"],
      [assignEnvelope({ app_id: "" }), "app_id is required"],
      [assignEnvelope({ attempt: 0 }), "attempt must be >= 1"],
      [assignEnvelope({ lease_epoch: "0" }), "lease_epoch must be >= 1"],
      [assignEnvelope({ resume_value_json: Uint8Array.from([0x7b]) }), "resume_value_json is invalid"],
    ];
    for (const [envelope, reason] of invalidCases) {
      await mgr.handle(envelope);
      const ack = channel.sent.filter((e) => e.task_ack).at(-1)!.task_ack!;
      expect(ack).toMatchObject({ accepted: false, reason });
    }

    await mgr.handle(assignEnvelope({ run_id: "run-1" }));
    await waitFor(() => mgr.active.has("run-1"));
    expect(channel.sent.filter((e) => e.task_ack).at(-1)!.task_ack!.accepted).toBe(true);

    const ackCountBefore = channel.sent.filter((e) => e.task_ack).length;
    await mgr.handle(assignEnvelope({ run_id: "run-1", lease_epoch: "1", msg_id: "dup-1" }));
    const dupAcks = channel.sent.filter((e) => e.task_ack);
    expect(dupAcks.length).toBe(ackCountBefore + 1);
    expect(dupAcks.at(-1)!.task_ack).toMatchObject({ accepted: true });

    await mgr.handle(assignEnvelope({ run_id: "run-1", lease_epoch: "2", msg_id: "diff-epoch" }));
    expect(channel.sent.filter((e) => e.task_ack).at(-1)!.task_ack).toMatchObject({
      accepted: false,
      reason: "run already active with different lease_epoch",
    });

    await mgr.handle(assignEnvelope({ run_id: "run-2", msg_id: "cap" }));
    expect(channel.sent.filter((e) => e.task_ack).at(-1)!.task_ack).toMatchObject({
      accepted: false,
      reason: "capacity",
    });
    expect(mgr.runningRuns()).toEqual([["run-1", 1]]);

    mgr.closing = true;
    await mgr.handle(assignEnvelope({ run_id: "run-3", msg_id: "drain" }));
    expect(channel.sent.filter((e) => e.task_ack).at(-1)!.task_ack).toMatchObject({
      accepted: false,
      reason: "runtime draining",
    });
    mgr.closing = false;
    releaseFirst?.("completed");
    await waitFor(() => mgr.active.size === 0);
  });

  it("maps runner errors/invalid statuses/waiting gates to ERROR + failed", async () => {
    const cases: Array<{
      runner: (ctx: RunContext) => Promise<string> | string;
      code: string;
      capabilities?: Set<string> | null;
    }> = [
      {
        runner: () => {
          throw new Error("kaboom");
        },
        code: "RUNTIME_ERROR",
      },
      { runner: () => "weird", code: "INVALID_RUNTIME_STATUS" },
      { runner: () => "waiting", code: "WAITING_WITHOUT_CHECKPOINT", capabilities: new Set(["waiting"]) },
      { runner: () => "waiting", code: "WAITING_NOT_SUPPORTED", capabilities: new Set() },
    ];
    for (const testCase of cases) {
      const { mgr, channel } = manager(testCase.runner, { capabilities: testCase.capabilities });
      await mgr.handle(assignEnvelope());
      await waitFor(() => mgr.active.size === 0);
      const error = channel.sent.find((e) => e.event?.type === EventType.ERROR)!.event!;
      expect(error.data).toMatchObject({ code: testCase.code, retryable: false });
      expect(channel.sent.filter((e) => e.event?.type === EventType.RUN_STATUS).at(-1)!.event!.data).toMatchObject({
        status: "failed",
      });
    }
  });

  it("returns waiting when declared and checkpoint saved", async () => {
    const { mgr, channel } = manager(
      async (ctx) => {
        await ctx.checkpoint({ step: 1 });
        await ctx.emit("CHECKPOINT_SAVED", { session_id: "", event_seq_watermark: 1 });
        return "waiting";
      },
      { capabilities: new Set(["waiting"]) },
    );
    await mgr.handle(assignEnvelope());
    await waitFor(() => mgr.active.size === 0);
    expect(channel.sent.filter((e) => e.event?.type === EventType.RUN_STATUS).at(-1)!.event!.data).toMatchObject({
      status: "waiting",
    });
    expect(channel.sent.some((e) => e.checkpoint)).toBe(true);
    expect(channel.sent.some((e) => e.event?.type === EventType.ERROR)).toBe(false);
  });

  it("cancels active runs on Cancel/Reconcile and close without ERROR", async () => {
    const { mgr, channel } = manager(
      async (ctx) => {
        await ctx.cancelPromise;
        return "cancelled";
      },
      { max: 2 },
    );
    await mgr.handle(assignEnvelope({ run_id: "run-1" }));
    await waitFor(() => mgr.active.has("run-1"));
    const cancel = Envelope.fromJSON({
      msg_id: "cancel-1",
      ts_ms: "1",
      run_id: "run-1",
      cancel: { reason: "user" },
    });
    await mgr.handle(cancel);
    await waitFor(() => mgr.active.size === 0);
    expect(channel.sent.filter((e) => e.event?.type === EventType.RUN_STATUS).at(-1)!.event!.data).toMatchObject({
      status: "cancelled",
    });
    expect(channel.sent.some((e) => e.event?.type === EventType.ERROR)).toBe(false);

    await mgr.handle(assignEnvelope({ run_id: "run-2", msg_id: "m2" }));
    await waitFor(() => mgr.active.has("run-2"));
    const reconcile = Envelope.fromJSON({
      msg_id: "rec-1",
      ts_ms: "1",
      reconcile: { cancel_run_ids: ["run-2", "unknown"] },
    });
    await mgr.handle(reconcile);
    await waitFor(() => mgr.active.size === 0);

    await mgr.handle(assignEnvelope({ run_id: "run-3", msg_id: "m3" }));
    await waitFor(() => mgr.active.has("run-3"));
    await mgr.close();
    expect(mgr.active.size).toBe(0);
    expect(mgr.closing).toBe(true);
  });
});
