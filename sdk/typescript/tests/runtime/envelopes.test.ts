import { readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import { describe, expect, it } from "vitest";

import { Envelope } from "../../runtime/src/gen/messages/middleware/runtime/v1/runtime.js";
import { RuntimeServiceClient } from "../../runtime/src/gen/grpc/middleware/runtime/v1/runtime.js";

const here = path.dirname(fileURLToPath(import.meta.url));
const fixturePath = path.resolve(here, "../../../../tests/contract/envelopes.json");
const legacyFixturePath = path.resolve(here, "../../../../tests/contract/envelopes_legacy.json");

interface EnvelopeFixture {
  messages: Record<string, unknown>[];
}

const fixture = JSON.parse(readFileSync(fixturePath, "utf8")) as EnvelopeFixture;
const legacyFixture = JSON.parse(readFileSync(legacyFixturePath, "utf8")) as EnvelopeFixture;

describe("RuntimeChannel envelopes golden", () => {
  it("contains the 11 shared golden messages", () => {
    expect(fixture.messages).toHaveLength(11);
  });

  for (const [index, raw] of fixture.messages.entries()) {
    it(`round-trips message ${index} via JSON and protobuf binary`, () => {
      const parsed = Envelope.fromJSON(raw);
      expect(Envelope.toJSON(parsed)).toEqual(raw);

      const encoded = Envelope.encode(parsed).finish();
      const decoded = Envelope.decode(encoded);
      expect(Envelope.toJSON(decoded)).toEqual(raw);
    });
  }

  it("round-trips legacy fixtures without add-only tool fields", () => {
    const raw = legacyFixture.messages[0]!;
    const parsed = Envelope.fromJSON(raw);
    expect(Envelope.toJSON(parsed)).toEqual(raw);
    expect(parsed.task_assign?.input[0]?.tool_call_id).toBe("");
    expect(parsed.task_assign?.input[0]?.tool_calls).toEqual([]);
    expect(parsed.task_assign?.tools[0]?.timeout_ms).toBe("0");
    const decoded = Envelope.decode(Envelope.encode(parsed).finish());
    expect(Envelope.toJSON(decoded)).toEqual(raw);
  });

  it("preserves oneof payload, snake_case, int64 strings and Struct", () => {
    const assign = Envelope.fromJSON({
      msg_id: "m1",
      ts_ms: "1730000000000",
      lease_epoch: "7",
      task_assign: {
        run_id: "run-1",
        app_id: "app-1",
        params: { max_steps: 32, nested: { ok: true } },
        input: [{ role: "user", content: "hi" }],
        timeouts: { run_timeout_ms: "1800000", tool_timeout_ms: "60000" },
      },
    });
    expect(assign.msg_id).toBe("m1");
    expect(assign.ts_ms).toBe("1730000000000");
    expect(assign.lease_epoch).toBe("7");
    expect(assign.task_assign?.timeouts?.run_timeout_ms).toBe("1800000");
    expect(Envelope.toJSON(assign)).toEqual({
      msg_id: "m1",
      ts_ms: "1730000000000",
      lease_epoch: "7",
      task_assign: {
        run_id: "run-1",
        app_id: "app-1",
        params: { max_steps: 32, nested: { ok: true } },
        input: [{ role: "user", content: "hi" }],
        timeouts: { run_timeout_ms: "1800000", tool_timeout_ms: "60000" },
      },
    });
  });

  it("preserves ChatMessage tool calls and ToolManifest timeout in JSON/binary", () => {
    const parsed = Envelope.fromJSON({
      msg_id: "m-tool-fields",
      task_assign: {
        run_id: "r",
        app_id: "a",
        input: [
          {
            role: "assistant",
            content: "",
            tool_calls: [
              {
                call_id: "c1",
                name: "lookup",
                arguments_json: "{}",
                invocation_id: "inv-1",
              },
            ],
          },
          { role: "tool", content: "ok", tool_call_id: "c1" },
        ],
        tools: [{ name: "lookup", timeout_ms: "1500" }],
      },
    });
    const json = Envelope.toJSON(parsed) as {
      task_assign: {
        input: Array<{ tool_call_id?: string; tool_calls?: Array<{ invocation_id?: string }> }>;
        tools: Array<{ timeout_ms?: string }>;
      };
    };
    expect(json.task_assign.input[0]!.tool_calls![0]!.invocation_id).toBe("inv-1");
    expect(json.task_assign.input[1]!.tool_call_id).toBe("c1");
    expect(json.task_assign.tools[0]!.timeout_ms).toBe("1500");
    const decoded = Envelope.decode(Envelope.encode(parsed).finish());
    expect(Envelope.toJSON(decoded)).toEqual(json);
  });

  it("preserves bytes in checkpoints across binary encoding", () => {
    const parsed = Envelope.fromJSON({
      msg_id: "m2",
      checkpoint: { session_id: "s-1", event_seq_watermark: "42", state: "AQID" },
    });
    const decoded = Envelope.decode(Envelope.encode(parsed).finish());
    expect(Array.from(decoded.checkpoint?.state ?? [])).toEqual([1, 2, 3]);
    expect(decoded.checkpoint?.event_seq_watermark).toBe("42");
  });

  it("exposes the grpc-js RuntimeServiceClient with a bidi Channel method", () => {
    expect(typeof RuntimeServiceClient).toBe("function");
    expect(RuntimeServiceClient.service).toBeDefined();
    expect(RuntimeServiceClient.service.channel).toBeDefined();
  });

  it("keeps the message module free of grpc-js imports", () => {
    const messageSource = readFileSync(
      path.resolve(
        here,
        "../../runtime/src/gen/messages/middleware/runtime/v1/runtime.ts",
      ),
      "utf8",
    );
    expect(messageSource).not.toContain("@grpc/grpc-js");
  });
});
