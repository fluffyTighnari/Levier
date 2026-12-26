import { describe, expect, it } from "vitest";

import * as runtime from "levier-runtime";
import type {
  McpBinding,
  MiddlewareConfig,
  RunFunction,
  RuntimeConfig,
  RuntimeDriver,
  SessionStore,
  ToolCall,
  Message,
  ModelConfig as ModelConfigType,
  Timeouts as TimeoutsType,
  ToolSpec as ToolSpecType,
  ToolResult as ToolResultType,
} from "levier-runtime";
import * as sessionModule from "levier-runtime/session";
import type { SessionStore as SessionStoreType } from "levier-runtime/session";
import * as testingModule from "levier-runtime/testing";
import * as humanModule from "levier-runtime/human";
import * as toolsModule from "levier-runtime/tools";
import * as reactModule from "levier-runtime/react";
import * as cliModule from "levier-runtime/cli";

// Compile-time assertion that required type-only exports remain available.
type _TypeExports = [
  McpBinding,
  MiddlewareConfig,
  RunFunction,
  RuntimeDriver,
  RuntimeConfig,
  SessionStore,
  SessionStoreType,
  ToolCall,
  Message,
  ModelConfigType,
  TimeoutsType,
  ToolSpecType,
  ToolResultType,
];
describe("Runtime public exports", () => {
  it("exports the §7.1 public surface from the root", () => {
    const required = [
      "Runtime",
      "RunContext",
      "Context",
      "RuntimeCapabilities",
      "loadRuntimeConfig",
      "Toolbox",
      "Tool",
      "ToolResult",
      "ToolCallError",
      "ToolSpec",
      "ModelConfig",
      "Timeouts",
      "SessionHandle",
      "SessionUnavailableError",
      "SessionStateError",
      "RuntimeUsageError",
      "ConfigError",
      "SubagentContext",
      "SubagentInfo",
      "SubagentRegistry",
      "MemorySessionStore",
      "FileSessionStore",
      "fromConfig",
    ];
    for (const name of required) {
      expect(runtime, name).toHaveProperty(name);
      expect((runtime as Record<string, unknown>)[name], name).toBeDefined();
    }
    expect(runtime.Context).toBe(runtime.RunContext);
    expect(runtime.SubagentContext).toBe(runtime.SubagentSession);
    expect((runtime as Record<string, unknown>).RuntimeHarness).toBeUndefined();
    expect((runtime as Record<string, unknown>).HarnessResult).toBeUndefined();
    expect((runtime as Record<string, unknown>).FakeTool).toBeUndefined();
    expect((runtime as Record<string, unknown>).ScriptedModel).toBeUndefined();
    for (const name of [
      "ReactAgent",
      "askHuman",
      "registerAskHuman",
      "SuspendRun",
      "UnavailableToolProvider",
      "runCli",
    ]) {
      expect((runtime as Record<string, unknown>)[name], name).toBeUndefined();
    }
  });

  it("keeps optional L3 helpers on explicit subpaths", () => {
    for (const name of [
      "ASK_HUMAN_TOOL",
      "ASK_HUMAN_DESCRIPTION",
      "ASK_HUMAN_SCHEMA",
      "SuspendRun",
      "askHuman",
      "registerAskHuman",
      "ask_human",
      "register_ask_human",
    ]) {
      expect(humanModule, name).toHaveProperty(name);
      expect((humanModule as Record<string, unknown>)[name], name).toBeDefined();
    }
    for (const name of [
      "ToolResult",
      "ToolSpec",
      "UnavailableToolProvider",
      "UnavailableToolExecutor",
      "ExecutorToolProvider",
      "asToolProvider",
      "as_tool_provider",
    ]) {
      expect(toolsModule, name).toHaveProperty(name);
      expect((toolsModule as Record<string, unknown>)[name], name).toBeDefined();
    }
    for (const name of ["ReactAgent", "CheckpointState", "CheckpointError", "capture"]) {
      expect(reactModule, name).toHaveProperty(name);
      expect((reactModule as Record<string, unknown>)[name], name).toBeDefined();
    }
    for (const name of [
      "runCli",
      "run_cli",
      "parseRuntimeCliArgs",
      "redactedRuntimeConfig",
    ]) {
      expect(cliModule, name).toHaveProperty(name);
      expect((cliModule as Record<string, unknown>)[name], name).toBeDefined();
    }
  });

  it("keeps session and testing capabilities in their own subpaths", () => {
    for (const name of [
      "MemorySessionStore",
      "FileSessionStore",
      "fromConfig",
      "from_config",
      "SessionHandle",
      "encodeState",
      "decodeState",
    ]) {
      expect(sessionModule, name).toHaveProperty(name);
    }
    for (const name of ["RuntimeHarness", "HarnessResult", "FakeTool", "ScriptedModel"]) {
      expect(testingModule, name).toHaveProperty(name);
    }
  });

  it("exports driver helpers and canonical model helpers", () => {
    expect(typeof runtime.driverCapabilities).toBe("function");
    expect(typeof runtime.driverRunFunction).toBe("function");
    expect(typeof runtime.normalizeCapabilities).toBe("function");
    expect(typeof runtime.messageFromProto).toBe("function");
    expect(typeof runtime.messageToProto).toBe("function");
    expect(typeof runtime.mcpBindingFromProto).toBe("function");
    expect(typeof runtime.paramsFromProto).toBe("function");
    expect(typeof runtime.optionalServer).toBe("function");
  });
});
