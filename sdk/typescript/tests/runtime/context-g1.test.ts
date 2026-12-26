import { describe, expect, it } from "vitest";

import {
  EventType,
  RuntimeUsageError,
  SessionUnavailableError,
  SubagentRegistry,
  type Envelope,
  type RunChannel,
} from "levier-runtime";
import { FakeChannel, memoryStore, makeContext } from "./helpers.js";

class FailingChannel implements RunChannel {
  async send(_envelope: Envelope): Promise<void> {
    throw new Error("send failed");
  }
}

describe("RunContext G1 operations", () => {
  it("validates finish before replying and emits reply then CUSTOM", async () => {
    const { ctx, channel } = makeContext({ capabilities: new Set(["custom_events"]) });
    const invalid: Array<Parameters<typeof ctx.finish>[1]> = [
      { events: [["", {}]] },
      { events: [["x", "not-object" as unknown as Record<string, unknown>]] },
      { events: [["x", { bad: Number.NaN }]] },
      { events: [["only-one"] as unknown as [string, Record<string, unknown>]] },
    ];
    for (const options of invalid) {
      await expect(ctx.finish("reply", options)).rejects.toBeInstanceOf(RuntimeUsageError);
      expect(channel.sent).toHaveLength(0);
    }
    await ctx.finish("answer", {
      role: "assistant",
      events: [
        ["intent", { ended: false }],
        { name: "second", data: { n: 1 }, schema_version: "2" },
      ],
    });
    const events = channel.sent.map((e) => e.event!);
    expect(events.map((e) => e.type)).toEqual([
      EventType.MESSAGE_COMPLETED,
      EventType.CUSTOM,
      EventType.CUSTOM,
    ]);
    expect(events[0]!.data).toMatchObject({ role: "assistant", content: "answer" });
    expect(events[1]).toMatchObject({ name: "intent", schema_version: "1", data: { ended: false } });
    expect(events[2]).toMatchObject({ name: "second", schema_version: "2", data: { n: 1 } });
  });

  it("gates custom events and validates emit options", async () => {
    const empty = makeContext({ capabilities: new Set() });
    await expect(empty.ctx.emitCustom("x", {})).rejects.toMatchObject({ code: "RUNTIME_USAGE" });
    await expect(empty.ctx.emit("CUSTOM", {}, { name: "x", schema_version: "1" })).rejects.toMatchObject({
      code: "RUNTIME_USAGE",
    });
    await expect(empty.ctx.emit("CUSTOM", {}, { name: "", schema_version: "1" })).rejects.toMatchObject({
      code: "RUNTIME_USAGE",
    });
    await expect(empty.ctx.emit("RUN_STATUS", { status: "running" }, { name: "x" })).rejects.toMatchObject({
      code: "RUNTIME_USAGE",
    });
    await expect(empty.ctx.emit("RUN_STATUS", "bad" as never)).rejects.toBeInstanceOf(RuntimeUsageError);
    await expect(empty.ctx.emit("UNKNOWN", {})).rejects.toMatchObject({ code: "RUNTIME_USAGE" });

    const legacy = makeContext({ capabilities: undefined }).ctx;
    await legacy.emitCustom("x", { ok: true });
    expect(legacy.capabilities).toBeNull();
  });

  it("handles checkpoint size/capability/failure and wait/resume semantics", async () => {
    const noCap = makeContext({ capabilities: new Set() }).ctx;
    await expect(noCap.checkpoint(new Uint8Array([1]))).rejects.toMatchObject({ code: "RUNTIME_USAGE" });
    await expect(noCap.wait(new Uint8Array([1]))).rejects.toMatchObject({ code: "RUNTIME_USAGE" });

    const { ctx, channel } = makeContext({
      capabilities: new Set(["waiting"]),
      session_id: "sess-1",
      resume_from: Uint8Array.from([1, 2]),
      resume_value: null,
      resume_value_set: true,
    });
    expect(ctx.resume_from).toEqual(Uint8Array.from([1, 2]));
    expect(ctx.resume_value).toBeNull();
    expect(ctx.resume_value_set).toBe(true);
    expect(ctx.capabilities).toEqual(new Set(["checkpoint", "waiting"]));
    await expect(ctx.checkpoint(new Uint8Array(1024 * 1024 + 1))).rejects.toMatchObject({
      code: "RUNTIME_USAGE",
    });
    expect(ctx.checkpoint_saved).toBe(false);
    expect(await ctx.wait({ step: 2 })).toBe("waiting");
    expect(ctx.checkpoint_saved).toBe(true);
    const cyclic: Record<string, unknown> = {};
    cyclic.self = cyclic;
    await expect(ctx.checkpoint(cyclic)).rejects.toBeInstanceOf(RuntimeUsageError);
    await expect(ctx.checkpoint({ bad: Number.NaN })).rejects.toBeInstanceOf(RuntimeUsageError);
    const checkpointEnvelope = channel.sent.find((e) => e.checkpoint)!;
    expect(checkpointEnvelope.checkpoint).toMatchObject({ session_id: "sess-1" });
    expect(JSON.parse(new TextDecoder().decode(checkpointEnvelope.checkpoint!.state))).toEqual({
      step: 2,
    });
    const saved = channel.sent.find((e) => e.event?.type === EventType.CHECKPOINT_SAVED)!.event!;
    expect(saved.data).toMatchObject({ session_id: "sess-1" });

    const failing = makeContext({
      capabilities: new Set(["checkpoint"]),
      channel: new FailingChannel(),
      events: undefined,
    });
    await expect(failing.ctx.checkpoint(new Uint8Array([1]))).rejects.toThrow("send failed");
    expect(failing.ctx.checkpoint_saved).toBe(false);
  });

  it("enforces session capability on ctx.session", async () => {
    const denied = makeContext({
      capabilities: new Set(["checkpoint"]),
      session_id: "session-1",
      session_store: memoryStore(),
    }).ctx;
    expect(denied.session.available).toBe(false);
    await expect(denied.session.load()).rejects.toBeInstanceOf(SessionUnavailableError);

    const allowed = makeContext({
      capabilities: new Set(["session"]),
      session_id: "session-1",
      session_store: memoryStore(),
    }).ctx;
    expect(allowed.session.available).toBe(true);
    await allowed.session.save({ messages: [1] });
    expect(await allowed.session.load()).toEqual({ messages: [1] });
  });

  it("implements minimal agent gate stub with AGENT_STARTED/FINISHED events", async () => {
    const noCap = makeContext({ capabilities: new Set(["checkpoint"]) }).ctx;
    await expect(noCap.agent("helper")).rejects.toMatchObject({ code: "RUNTIME_USAGE" });

    const { ctx, channel } = makeContext({ capabilities: new Set(["custom_events"]) });
    const handle = await ctx.agent("helper", { agent_id: "agent-1" });
    expect(handle.agent_id).toBe("agent-1");
    expect(ctx.subagents.running().map((a) => a.agent_id)).toEqual(["agent-1"]);
    await handle.reply("sub");
    await handle.emitCustom("sub_event", { x: 1 });
    await handle.error("SUB_ERROR", "oops", { retryable: true });
    const finished = await handle.close("completed");
    expect(finished).toMatchObject({ agent_id: "agent-1", status: "completed" });
    expect(handle.closed).toBe(true);
    await handle.close();
    expect(ctx.subagents.all()).toHaveLength(1);
    expect(ctx.subagents.asDicts()[0]).toMatchObject({ agent_id: "agent-1", status: "completed" });
    const customs = channel.sent.filter((e) => e.event?.type === EventType.CUSTOM).map((e) => e.event!);
    expect(customs.map((e) => e.name)).toEqual(["AGENT_STARTED", "sub_event", "AGENT_FINISHED"]);
    expect(customs[0]!.data).toMatchObject({ agent: "helper", agent_id: "agent-1" });
    expect(customs[2]!.data).toMatchObject({ agent: "helper", agent_id: "agent-1", status: "completed" });
    const completed = channel.sent.find((e) => e.event?.type === EventType.MESSAGE_COMPLETED)!.event!;
    expect(completed.data).toMatchObject({ agent: "helper", agent_id: "agent-1" });

    const registry = new SubagentRegistry();
    expect(() => registry.start(" ")).toThrow(RuntimeUsageError);
    const info = registry.start("a");
    expect(registry.get(info.agent_id)).toBe(info);
    expect(registry.finish("missing")).toBeNull();
  });

  it("finalizes agents on failure, explicit status and parent cancellation", async () => {
    const failedRun = makeContext({ capabilities: new Set(["custom_events"]) });
    await expect(
      failedRun.ctx.runAgent("helper", async () => {
        throw new Error("body failed");
      }),
    ).rejects.toThrow("body failed");
    expect(failedRun.ctx.subagents.all()[0]).toMatchObject({
      name: "helper",
      status: "failed",
      error: "body failed",
    });
    const failedFinished = failedRun.channel.sent
      .filter((e) => e.event?.type === EventType.CUSTOM && e.event.name === "AGENT_FINISHED")
      .map((e) => e.event!);
    expect(failedFinished.at(-1)!.data).toMatchObject({ agent: "helper", status: "failed", error: "body failed" });

    const cancelled = makeContext({ capabilities: new Set(["custom_events"]) });
    const session = await cancelled.ctx.agent("cancel-me");
    await session.emit("RUN_STATUS", { status: "running" });
    await session.error("SUB_ERROR", "bad");
    cancelled.ctx.cancel();
    await new Promise((resolve) => setTimeout(resolve, 10));
    expect(session.closed).toBe(true);
    expect(cancelled.ctx.subagents.all()[0]!.status).toBe("cancelled");
    const events = cancelled.channel.sent.map((e) => e.event!);
    expect(events.find((e) => e.type === EventType.RUN_STATUS)!.data).toMatchObject({
      agent: "cancel-me",
      agent_id: session.agent_id,
    });
    expect(events.find((e) => e.type === EventType.ERROR)!.data).toMatchObject({
      code: "SUB_ERROR",
      message: "bad",
      agent: "cancel-me",
      agent_id: session.agent_id,
    });
    expect(
      events.filter((e) => e.type === EventType.CUSTOM && e.name === "AGENT_FINISHED").at(-1)!.data,
    ).toMatchObject({ agent: "cancel-me", status: "cancelled" });

    const explicit = makeContext({ capabilities: new Set(["custom_events"]) });
    const explicitSession = await explicit.ctx.agent("explicit");
    const info = await explicitSession.close("cancelled", "stopped");
    expect(info).toMatchObject({ status: "cancelled", error: "stopped" });
  });
});
