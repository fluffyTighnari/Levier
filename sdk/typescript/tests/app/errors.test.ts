import { describe, expect, it } from "vitest";

import {
  AppInactiveError,
  CredentialsError,
  HTTPError,
  InvalidArgumentError,
  LevierError,
  ProtocolError,
  ToolCancelledError,
  ToolExecutionError,
  TransportError,
  WaitTimeoutError,
} from "levier-app";

describe("canonical App errors", () => {
  it("maps codes, retryable flags and metadata", () => {
    const base = new LevierError("base", {
      code: "X",
      retryable: true,
      details: { a: 1 },
      request_id: "req-base",
    });
    expect([base.code, base.retryable, base.details, base.request_id]).toEqual([
      "X",
      true,
      { a: 1 },
      "req-base",
    ]);
    const transport = new TransportError("net", { request_id: "req-net", details: { host: "x" } });
    expect(transport.request_id).toBe("req-net");
    expect(transport.details).toEqual({ host: "x" });
    expect(new ProtocolError("bad", { request_id: "req-proto" }).request_id).toBe("req-proto");
    expect(new AppInactiveError("off", { request_id: "req-inactive" }).request_id).toBe("req-inactive");
    expect(new CredentialsError("creds", { request_id: "req-creds" }).request_id).toBe("req-creds");

    const http = new HTTPError(409, "SESSION_ACTIVE", "busy", false, {
      request_id: "req-1",
      details: { active: 1 },
    });
    expect(http).toBeInstanceOf(LevierError);
    expect(http.status).toBe(409);
    expect(http.code).toBe("SESSION_ACTIVE");
    expect(http.message).toBe("busy");
    expect(http.retryable).toBe(false);
    expect(http.request_id).toBe("req-1");
    expect(http.details).toEqual({ active: 1 });

    expect(new TransportError().code).toBe("TRANSPORT_ERROR");
    expect(new TransportError().retryable).toBe(true);
    expect(new ProtocolError().code).toBe("PROTOCOL_ERROR");
    expect(new AppInactiveError().code).toBe("APP_INACTIVE");
    expect(new CredentialsError().code).toBe("CREDENTIALS_ERROR");
    expect(new InvalidArgumentError().code).toBe("INVALID_ARGUMENT");

    const tool = new ToolExecutionError("TOOL_TIMEOUT", "slow", true, {
      details: { elapsed: 1 },
      request_id: "req-tool",
    });
    expect([tool.code, tool.retryable, tool.details, tool.request_id]).toEqual([
      "TOOL_TIMEOUT",
      true,
      { elapsed: 1 },
      "req-tool",
    ]);
    expect(new ToolCancelledError().code).toBe("TOOL_CANCELLED");

    const wait = new WaitTimeoutError("run-1", 5);
    expect(wait.code).toBe("TRANSPORT_ERROR");
    expect(wait.retryable).toBe(true);
    expect(wait.run_id).toBe("run-1");
    expect(wait.timeout).toBe(5);
  });
});
