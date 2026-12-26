import { describe, expect, it } from "vitest";

import { EventWriter, InvalidArgumentError } from "levier-runtime";
import type { Envelope } from "../../runtime/src/gen/messages/middleware/runtime/v1/runtime.js";
import { EventType } from "../../runtime/src/gen/messages/middleware/runtime/v1/runtime.js";

function makeWriter() {
  const sent: Envelope[] = [];
  const writer = new EventWriter(
    {
      send(envelope: Envelope) {
        sent.push(envelope);
      },
    },
    "run-1",
    2,
    "7",
  );
  return { writer, sent };
}

describe("Runtime EventWriter", () => {
  it("assigns monotonic seq to persistent events and zero to ephemeral events", async () => {
    const { writer, sent } = makeWriter();
    await writer.emit("RUN_STATUS", { status: "running" });
    await writer.emit("MESSAGE_DELTA", { message_id: "m1", delta: "hi" }, { ephemeral: true });
    await writer.flushDeltas();
    await writer.emit("MESSAGE_COMPLETED", { message_id: "m1", role: "assistant", content: "hi" });
    expect(writer.seq).toBe(2);
    expect(sent).toHaveLength(3);
    expect(sent[0]!.event).toMatchObject({
      seq: "1",
      type: EventType.RUN_STATUS,
      ephemeral: false,
      source: "daemon",
      data: { status: "running" },
    });
    expect(sent[1]!.event).toMatchObject({
      seq: "0",
      type: EventType.MESSAGE_DELTA,
      ephemeral: true,
      data: { message_id: "m1", delta: "hi" },
      source: "daemon",
    });
    expect(sent[2]!.event).toMatchObject({ seq: "2", type: EventType.MESSAGE_COMPLETED });
    for (const envelope of sent) {
      expect(envelope.run_id).toBe("run-1");
      expect(envelope.attempt).toBe(2);
      expect(envelope.lease_epoch).toBe("7");
      expect(typeof envelope.msg_id).toBe("string");
    }
  });

  it("validates custom event metadata and fixed event names", async () => {
    const { writer, sent } = makeWriter();
    await expect(writer.emit("CUSTOM", {})).rejects.toBeInstanceOf(InvalidArgumentError);
    await expect(writer.emit("CUSTOM", {}, { name: "intent" })).rejects.toThrow(/schema_version/);
    await expect(writer.emit("CUSTOM", {}, { name: " ", schema_version: "1" })).rejects.toThrow(/name/);
    await expect(writer.emit("RUN_STATUS", {}, { name: "x", schema_version: "1" })).rejects.toThrow(
      /only valid for CUSTOM/,
    );
    await expect(writer.emit("NOT_A_TYPE", {})).rejects.toBeInstanceOf(InvalidArgumentError);
    await writer.emit("CUSTOM", { a: 1 }, { name: "intent", schema_version: "1" });
    expect(sent).toHaveLength(1);
    expect(sent[0]!.event).toMatchObject({
      seq: "1",
      type: EventType.CUSTOM,
      name: "intent",
      schema_version: "1",
      data: { a: 1 },
    });
  });

  it("coalesces deltas by 256 chars, by timer and flushes before persistent events", async () => {
    const { writer, sent } = makeWriter();
    await writer.emit("MESSAGE_DELTA", { message_id: "m1", step: 1, delta: "a" }, { ephemeral: true });
    await writer.emit("MESSAGE_DELTA", { message_id: "m1", delta: "b" }, { ephemeral: true });
    expect(sent).toHaveLength(0);
    await writer.emit("MESSAGE_DELTA", { message_id: "m1", delta: "x".repeat(256) }, { ephemeral: true });
    expect(sent).toHaveLength(1);
    expect(sent[0]!.event?.type).toBe(EventType.MESSAGE_DELTA);
    expect(sent[0]!.event?.seq).toBe("0");
    expect(sent[0]!.event?.ephemeral).toBe(true);

    await writer.emit("MESSAGE_DELTA", { message_id: "m1", delta: "late" }, { ephemeral: true });
    await writer.emit("RUN_STATUS", { status: "completed" });
    expect(sent).toHaveLength(3);
    expect(sent[1]!.event?.data).toEqual({ message_id: "m1", delta: "late" });
    expect(sent[2]!.event).toMatchObject({ type: EventType.RUN_STATUS, seq: "1" });

    await writer.emit("MESSAGE_DELTA", { message_id: "m2", delta: "timer" }, { ephemeral: true });
    expect(sent).toHaveLength(3);
    await new Promise((resolve) => setTimeout(resolve, 80));
    expect(sent).toHaveLength(4);
    expect(sent[3]!.event?.data).toEqual({ message_id: "m2", delta: "timer" });
  });

  it("validates fixed event payloads and strict JSON", async () => {
    const { writer } = makeWriter();
    const invalid: Array<[string, Record<string, unknown>, Record<string, unknown>?]> = [
      ["RUN_STATUS", {}],
      ["RUN_STATUS", { status: "unknown" }],
      ["MESSAGE_DELTA", { message_id: "m1", delta: "x" }],
      ["MESSAGE_DELTA", { delta: "x" }],
      ["MESSAGE_COMPLETED", { role: "assistant", content: "x" }],
      ["MESSAGE_COMPLETED", { message_id: "m1", role: "assistant" }],
      ["TOOL_CALL_BEGIN", { invocation_id: "i1", tool_name: "t" }],
      ["TOOL_CALL_BEGIN", { invocation_id: "", tool_name: "t", arguments_json: "{}" }],
      ["TOOL_CALL_END", { invocation_id: "i1", tool_name: "t", ok: true, duration_ms: 1 }],
      ["TOOL_CALL_END", { invocation_id: "i1", tool_name: "t", ok: false, duration_ms: 1 }],
      ["TOOL_CALL_END", { invocation_id: "i1", tool_name: "t", ok: true, duration_ms: -1, result_json: "{}" }],
      ["USAGE", {}],
      ["USAGE", { input_tokens: "3" }],
      ["ERROR", { code: "X", message: "bad" }],
      ["CHECKPOINT_SAVED", { session_id: "", event_seq_watermark: -1 }],
      ["RUN_STATUS", { status: "running", bad: Number.NaN }],
    ];
    for (const [type, data, options] of invalid) {
      await expect(writer.emit(type, data, options), `${type} ${JSON.stringify(data)}`).rejects.toBeInstanceOf(
        InvalidArgumentError,
      );
    }
    await expect(writer.emit(EventType.EVENT_TYPE_UNSPECIFIED, {})).rejects.toBeInstanceOf(
      InvalidArgumentError,
    );
    await expect(writer.emit(EventType.UNRECOGNIZED, {})).rejects.toBeInstanceOf(
      InvalidArgumentError,
    );

    await writer.emit("TOOL_CALL_BEGIN", {
      invocation_id: "i1",
      tool_name: "echo",
      arguments_json: '{"x":1}',
    });
    await writer.emit("TOOL_CALL_END", {
      invocation_id: "i1",
      tool_name: "echo",
      ok: true,
      duration_ms: 12,
      result_json: "{}",
    });
    await writer.emit("TOOL_CALL_END", {
      invocation_id: "i2",
      tool_name: "echo",
      ok: false,
      duration_ms: 1,
      error_code: "TOOL_TIMEOUT",
      error_message: "slow",
      retryable: true,
    });
    await writer.emit("USAGE", { input_tokens: 1, output_tokens: 2, total_tokens: 3 });
    await writer.emit("ERROR", { code: "RUNTIME_ERROR", message: "bad", retryable: false });
    await writer.emit("CHECKPOINT_SAVED", { session_id: "", event_seq_watermark: 5 });
  });

  it("blocks persistent events after a terminal RUN_STATUS but allows waiting then terminal", async () => {
    const { writer, sent } = makeWriter();
    await writer.emit("RUN_STATUS", { status: "waiting", reason: "pause" });
    await writer.emit("MESSAGE_COMPLETED", { message_id: "m1", role: "assistant", content: "ok" });
    await writer.emit("RUN_STATUS", { status: "completed" });
    expect(sent).toHaveLength(3);
    await expect(writer.emit("ERROR", { code: "X", message: "late", retryable: false })).rejects.toMatchObject({
      code: "RUNTIME_USAGE",
    });
    await expect(writer.emit("RUN_STATUS", { status: "failed" })).rejects.toMatchObject({
      code: "RUNTIME_USAGE",
    });
    await expect(writer.emit("CUSTOM", {}, { name: "x", schema_version: "1" })).rejects.toMatchObject({
      code: "RUNTIME_USAGE",
    });
    // Ephemeral deltas do not consume persistent seq or violate terminal lookup.
    await writer.emit("MESSAGE_DELTA", { message_id: "m2", delta: "late" }, { ephemeral: true });
    await writer.flushDeltas();
    expect(writer.seq).toBe(3);
  });

  it("emits checkpoint envelopes with watermark and bytes", async () => {
    const { writer, sent } = makeWriter();
    await writer.emit("RUN_STATUS", { status: "running" });
    const covered = await writer.emitCheckpoint("s-1", Uint8Array.from([1, 2, 3]));
    expect(covered).toBe(1);
    expect(sent[1]!.checkpoint).toMatchObject({
      session_id: "s-1",
      event_seq_watermark: "1",
    });
    expect(Array.from(sent[1]!.checkpoint!.state)).toEqual([1, 2, 3]);
    expect(sent[1]!.run_id).toBe("run-1");
    expect(await writer.emitCheckpoint("", Uint8Array.from([9]), { watermark: 4 })).toBe(4);
    expect(sent[2]!.checkpoint?.event_seq_watermark).toBe("4");
  });
});
