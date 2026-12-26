import { describe, expect, it } from "vitest";

import {
  ConfigError,
  InvalidArgumentError,
  LLMError,
  McpRuntimeError,
  MissingCredentialError,
  ProtocolError,
  RuntimeUsageError,
  SessionStateError,
  SessionStoreError,
  SessionUnavailableError,
  TransportError,
} from "levier-runtime";

describe("Runtime canonical error metadata", () => {
  it("forwards details and request_id across error kinds", () => {
    const cases = [
      new InvalidArgumentError("bad", { details: { field: "x" }, request_id: "r1" }),
      new ConfigError("cfg", { details: { key: "x" }, request_id: "r2" }),
      new MissingCredentialError("token", { details: { env: "TOKEN" }, request_id: "r3" }),
      new TransportError("net", { details: { retry: 1 }, request_id: "r4" }),
      new ProtocolError("proto", { details: { frame: 1 }, request_id: "r5" }),
      new RuntimeUsageError("usage", { details: { op: "x" }, request_id: "r6" }),
      new SessionUnavailableError("session", { details: { id: "s" }, request_id: "r7" }),
      new SessionStateError("state", { details: { id: "s" }, request_id: "r8" }),
      new SessionStoreError("store", { details: { path: "/tmp" }, request_id: "r8b" }),
      new McpRuntimeError("MCP_RUNTIME_ERROR", "mcp", true, {
        details: { server: "x" },
        request_id: "r9",
      }),
      new LLMError("BAD_REQUEST", "llm", false, 400, {
        details: { provider: "x" },
        request_id: "r10",
      }),
    ];
    const expectedIds = ["r1", "r2", "r3", "r4", "r5", "r6", "r7", "r8", "r8b", "r9", "r10"];
    for (const [index, error] of cases.entries()) {
      expect(error.request_id).toBe(expectedIds[index]);
      expect(error.details).toBeDefined();
    }
    expect(new SessionStoreError().code).toBe("SESSION_STORE_ERROR");
    expect(new MissingCredentialError().code).toBe("CREDENTIALS_ERROR");
    expect(new LLMError("BAD_REQUEST", "x", false, 400).status).toBe(400);
  });
});
