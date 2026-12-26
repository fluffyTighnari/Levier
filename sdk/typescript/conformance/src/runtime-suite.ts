import {
  EventWriter,
  MemorySessionStore,
  ProtoEnvelope,
  RunContext,
  ToolSpec,
  Timeouts,
  type Envelope,
  type RunChannel,
} from "levier-runtime";

import { assertCanonicalError, assertDeepEqual } from "./assertions.js";
import {
  loadConformanceFixtures,
  loadEnvelopesFixture,
  type CapabilityCase,
} from "./fixtures.js";
import type { ConformanceRunner } from "./runner.js";

class NullChannel implements RunChannel {
  readonly sent: Envelope[] = [];
  async send(envelope: Envelope): Promise<void> {
    this.sent.push(envelope);
  }
  async request(envelope: Envelope): Promise<Envelope> {
    return ProtoEnvelope.fromJSON({
      msg_id: "response",
      correlation_id: envelope.msg_id,
      tool_call_result: {
        invocation_id: envelope.tool_call_request?.invocation_id ?? "",
        ok: true,
        result_json: "{}",
      },
    });
  }
}

async function executeCapabilityOperation(
  operation: string,
  declared: string[],
): Promise<void> {
  const channel = new NullChannel();
  const events = new EventWriter(channel, "run-1", 1, "1");
  const ctx = new RunContext({
    runtime_name: "conformance",
    run_id: "run-1",
    app_id: "app-1",
    input: [{ role: "user", content: "hello" }],
    params: {},
    model: null,
    tools: [],
    mcp_bindings: [],
    timeouts: new Timeouts({ run_ms: 1000, tool_ms: 500 }),
    session_id: "session-1",
    resume_from: null,
    trace_id: "trace",
    channel,
    events,
    attempt: 1,
    lease_epoch: "1",
    session_store: new MemorySessionStore(),
    capabilities: new Set(declared),
  });
  switch (operation) {
    case "register_tool":
      ctx.registerTool("lookup", (arguments_) => arguments_);
      return;
    case "emit_custom":
      await ctx.emitCustom("intent", {});
      return;
    case "emit_custom_direct":
      await ctx.emit("CUSTOM", {}, { name: "intent", schema_version: "1" });
      return;
    case "checkpoint":
      await ctx.checkpoint(new Uint8Array([1]));
      return;
    case "wait":
      await ctx.wait(new Uint8Array([1]));
      return;
    case "session_load":
      await ctx.session.load();
      return;
    case "finish_custom":
      await ctx.finish("final", { events: [["intent", {}]] });
      return;
    case "agent": {
      const session = await ctx.agent("helper");
      await session.close();
      return;
    }
    default:
      throw new Error(`unknown conformance operation ${operation}`);
  }
}

export async function runRuntimeSuite(runner: ConformanceRunner): Promise<void> {
  const envelopes = loadEnvelopesFixture();
  for (const [index, raw] of envelopes.messages.entries()) {
    await runner.runCase("runtime", "envelopes", `message_${index}`, "G0", () => {
      const parsed = ProtoEnvelope.fromJSON(raw);
      assertDeepEqual(ProtoEnvelope.toJSON(parsed), raw, `envelope ${index}`);
    });
  }

  const fixtures = loadConformanceFixtures();
  for (const testCase of fixtures.capabilities.cases) {
    if (!runner.shouldRun("runtime", "G1")) continue;
    await runner.runCase("runtime", "capabilities", testCase.name, "G1", async () => {
      const capabilityCase = testCase as CapabilityCase;
      const expected = capabilityCase.expect_error;
      let captured: unknown;
      try {
        await executeCapabilityOperation(capabilityCase.operation, capabilityCase.declared);
      } catch (error) {
        captured = error;
      }
      if (expected) {
        if (captured === undefined) {
          throw new Error(`expected ${expected} but operation succeeded`);
        }
        assertCanonicalError(captured, expected, false);
      } else if (captured !== undefined) {
        throw captured;
      }
    });
  }
}
