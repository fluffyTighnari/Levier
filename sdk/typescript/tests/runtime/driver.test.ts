import { describe, expect, it } from "vitest";

import {
  CAPABILITY_NAMES,
  InvalidArgumentError,
  McpBinding,
  ModelConfig,
  RuntimeCapabilities,
  Timeouts,
  ToolCallError,
  ToolResult,
  ToolSpec,
  UNSET,
  driverCapabilities,
  driverRunFunction,
  mcpBindingFromProto,
  messageFromProto,
  messageToProto,
  normalizeCapabilities,
  paramsFromProto,
} from "levier-runtime";
import {
  ToolApproval,
  ToolScope,
} from "../../runtime/src/gen/messages/middleware/runtime/v1/runtime.js";
import { ToolCallError as ErrorToolCallError } from "../../runtime/src/errors.js";

describe("Runtime capabilities and driver helpers", () => {
  it("normalizes waiting to checkpoint and exports enabled labels", () => {
    const caps = new RuntimeCapabilities({ waiting: true, session: true });
    expect(caps.asDict()).toMatchObject({
      checkpoint: true,
      waiting: true,
      session: true,
      custom_events: false,
    });
    expect(caps.asLabels()).toEqual({ checkpoint: "true", waiting: "true", session: "true" });
    expect(new RuntimeCapabilities().asLabels()).toEqual({});
    expect(CAPABILITY_NAMES).toEqual([
      "checkpoint",
      "custom_events",
      "runtime_tools",
      "providers",
      "waiting",
      "sandbox",
      "session",
    ]);
  });

  it("supports strict, empty and legacy declarations and rejects unknown names", () => {
    expect(normalizeCapabilities(undefined)).toBeUndefined();
    expect(normalizeCapabilities(null)).toBeUndefined();
    expect(normalizeCapabilities([])).toEqual(new Set());
    expect(normalizeCapabilities(new RuntimeCapabilities())).toEqual(new Set());
    expect([...normalizeCapabilities(["session", "waiting"])!].sort()).toEqual(["checkpoint", "session", "waiting"]);
    expect([...normalizeCapabilities(new Set(["session"]))!].sort()).toEqual(["session"]);
    function* capabilityGenerator(): Generator<string> {
      yield "runtime_tools";
      yield "waiting";
    }
    expect([...normalizeCapabilities(capabilityGenerator())!].sort()).toEqual([
      "checkpoint",
      "runtime_tools",
      "waiting",
    ]);
    expect([...normalizeCapabilities({ session: true, providers: "true", checkpoint: false, runtime_tools: 1 })!].sort()).toEqual([
      "providers",
      "session",
    ]);
    expect(() => normalizeCapabilities(["unknown"])).toThrow(InvalidArgumentError);
    expect(() => normalizeCapabilities(new Set(["unknown"]))).toThrow(InvalidArgumentError);
    expect(() => RuntimeCapabilities.fromNames(["unknown"])).toThrow(/unknown runtime capabilities/);

    expect(driverCapabilities({ capabilities: new RuntimeCapabilities({ checkpoint: true }) }).asLabels()).toEqual({
      checkpoint: "true",
    });
    expect(
      driverCapabilities({ capabilities: () => ({ session: "true", waiting: false }) }).asLabels(),
    ).toEqual({ session: "true" });
    expect(driverCapabilities({ capabilities: () => ["runtime_tools"] }).asLabels()).toEqual({
      runtime_tools: "true",
    });
    expect(driverCapabilities({ capabilities: new Set(["session"]) }).asLabels()).toEqual({
      session: "true",
    });
    const callableDriver = Object.assign(async () => "completed", {
      capabilities: new RuntimeCapabilities({ checkpoint: true }),
    });
    expect(driverCapabilities(callableDriver).asLabels()).toEqual({ checkpoint: "true" });
    expect(driverCapabilities({ capabilities: capabilityGenerator() }).asLabels()).toMatchObject({
      checkpoint: "true",
      runtime_tools: "true",
      waiting: "true",
    });
    expect(driverCapabilities({}).asLabels()).toEqual({});
    expect(() => driverCapabilities({ capabilities: new Set(["nope"]) })).toThrow(InvalidArgumentError);
    expect(() => driverCapabilities({ capabilities: ["nope"] })).toThrow(InvalidArgumentError);

    const driver = {
      value: 7,
      run() {
        return Promise.resolve(String(this.value));
      },
    };
    const run = driverRunFunction<(ctx: unknown) => Promise<string>>(driver);
    expect(typeof run).toBe("function");
    expect(() => driverRunFunction(5)).toThrow(InvalidArgumentError);
  });
});

describe("Runtime canonical L1 models", () => {
  it("maps ToolSpec input_schema object at the proto boundary", () => {
    const spec = ToolSpec.fromManifest({
      name: "lookup",
      description: "Lookup",
      input_schema_json: '{"type":"object","properties":{"q":{"type":"string"}}}',
      scope: ToolScope.LOCAL,
      approval: ToolApproval.TOOL_APPROVAL_HUMAN,
      timeout_ms: "2500",
    });
    expect(spec).toMatchObject({
      name: "lookup",
      description: "Lookup",
      input_schema: { type: "object", properties: { q: { type: "string" } } },
      scope: "local",
      approval: "human",
      timeout_ms: 2500,
    });
    expect(JSON.parse(spec.inputSchemaJson())).toEqual(spec.input_schema);
    const globalDefault = ToolSpec.fromManifest({
      name: "g",
      description: "",
      input_schema_json: "not json",
      scope: ToolScope.TOOL_SCOPE_UNSPECIFIED,
      approval: ToolApproval.TOOL_APPROVAL_AUTO,
      timeout_ms: "0",
    });
    expect(globalDefault).toMatchObject({ scope: "global", approval: "auto", input_schema: {} });
  });

  it("preserves tool_call fields across the ChatMessage proto boundary", () => {
    const l1 = {
      role: "assistant" as const,
      content: "calling",
      name: "agent",
      tool_call_id: "call-1",
      tool_calls: [{ call_id: "call-1", name: "lookup", arguments_json: "{}" }],
    };
    const proto = messageToProto(l1);
    expect(proto).toEqual({
      role: "assistant",
      content: "calling",
      name: "agent",
      tool_call_id: "call-1",
      tool_calls: [{ call_id: "call-1", name: "lookup", arguments_json: "{}", invocation_id: "" }],
    });
    expect(messageFromProto(proto)).toEqual({
      role: "assistant",
      content: "calling",
      name: "agent",
      tool_call_id: "call-1",
      tool_calls: [{ call_id: "call-1", name: "lookup", arguments_json: "{}" }],
    });
    const back = messageFromProto({
      role: "tool",
      content: "result",
      name: "",
      tool_call_id: "call-1",
      tool_calls: [],
    });
    expect(back).toEqual({ role: "tool", content: "result", tool_call_id: "call-1" });
    expect(
      messageFromProto({ role: "user", content: "hi", name: "", tool_call_id: "", tool_calls: [] }),
    ).toEqual({ role: "user", content: "hi" });
    expect(messageToProto({ role: "user", content: "hi" })).toEqual({
      role: "user",
      content: "hi",
      name: "",
      tool_call_id: "",
      tool_calls: [],
    });
  });

  it("maps ModelConfig, McpBinding, Timeouts and Struct params", () => {
    const model = ModelConfig.fromProto({
      provider: "openai",
      model: "gpt",
      api_key: "secret",
      base_url: "http://llm",
      params: { temperature: "0.2" },
    })!;
    expect(model).toMatchObject({ provider: "openai", model: "gpt", base_url: "http://llm" });
    expect(model.api_key).toBe("secret");
    expect(JSON.stringify(model)).not.toContain("secret");
    expect(ModelConfig.fromProto(undefined)).toBeNull();
    expect(ModelConfig.fromProto({ provider: "", model: "x", api_key: "", base_url: "", params: {} })).toBeNull();

    const binding: McpBinding = mcpBindingFromProto({
      server_name: "fs",
      transport: "stdio",
      command: "mcp-fs",
      args: ["--root", "/tmp"],
      env: { MODE: "test" },
      url: "",
      headers: {},
      allowed_tools: ["read"],
      namespace: "mcp__fs__",
    });
    expect(binding.namespace).toBe("mcp__fs__");
    expect(binding.args).toEqual(["--root", "/tmp"]);
    expect(Timeouts.fromProto({ run_timeout_ms: "1800000", tool_timeout_ms: "60000" })).toMatchObject({
      run_ms: 1800000,
      tool_ms: 60000,
    });
    expect(Timeouts.fromProto(undefined)).toBeInstanceOf(Timeouts);
    expect(paramsFromProto({ max_steps: 32, nested: { ok: true } })).toEqual({
      max_steps: 32,
      nested: { ok: true },
    });
    expect(paramsFromProto({ fields: { max_steps: 32, nested: { ok: true } } })).toEqual({
      max_steps: 32,
      nested: { ok: true },
    });
    expect(paramsFromProto(undefined)).toEqual({});
  });

  it("parses ToolResult JSON, defaults and errors", () => {
    const ok = new ToolResult({ ok: true, result_json: '{"a":1}' });
    expect(ok.json()).toEqual({ a: 1 });
    expect(new ToolResult({ ok: true, result_json: " " }).json()).toBeNull();
    const failed = new ToolResult({ ok: false, error_code: "TOOL_TIMEOUT", error_message: "slow", retryable: true });
    expect(failed.json({ fallback: true })).toEqual({ fallback: true });
    expect(() => failed.json()).toThrow(ToolCallError);
    expect(() => failed.json()).toThrow(ErrorToolCallError);
    try {
      failed.json();
    } catch (error) {
      const toolError = error as ToolCallError;
      expect(toolError.code).toBe("TOOL_TIMEOUT");
      expect(toolError.error_message).toBe("slow");
      expect(toolError.retryable).toBe(true);
      expect(toolError.result).toBe(failed);
    }
    expect(UNSET).toBeDefined();
    expect(() => new ToolResult({ ok: true, result_json: "{bad" }).json()).toThrow(/BAD_TOOL_RESULT/);
    expect(ToolCallError.fromResult(failed, "lookup").tool_name).toBe("lookup");
  });
});
