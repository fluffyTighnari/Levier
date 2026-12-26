import { describe, expect, it } from "vitest";

import {
  CONFORMANCE_HELP,
  ConformanceRunner,
  FakeTransport,
  assertCanonicalError,
  assertContextResult,
  assertHttpRequests,
  assertLimit,
  assertNonNegativeInt,
  loadConformanceFixtures,
  parseConformanceArgs,
  tierForContextCase,
} from "levier-conformance";

describe("conformance fixture framework", () => {
  it("loads the three shared fixture documents", () => {
    const fixtures = loadConformanceFixtures();
    expect(fixtures.messages.version).toBe("1");
    expect(fixtures.messages.cases).toHaveLength(10);
    expect(fixtures.capabilities.version).toBe("1");
    expect(fixtures.capabilities.cases).toHaveLength(14);
    expect(fixtures.contextOperations.version).toBe("1");
    expect(fixtures.contextOperations.cases).toHaveLength(10);
  });

  it("assigns run.submit to G0 and the rest of context_operations to G1", () => {
    const { contextOperations } = loadConformanceFixtures();
    for (const testCase of contextOperations.cases) {
      expect(tierForContextCase(testCase)).toBe(
        testCase.operation === "run.submit" ? "G0" : "G1",
      );
    }
  });

  it("asserts canonical errors with code and retryable", () => {
    expect(() => assertCanonicalError({ code: "INVALID_ARGUMENT", retryable: false }, "INVALID_ARGUMENT")).not.toThrow();
    expect(() => assertCanonicalError({ code: "SESSION_ACTIVE", retryable: false }, "SESSION_ACTIVE")).not.toThrow();
    expect(() => assertCanonicalError({ code: "SESSION_ACTIVE", retryable: true }, "SESSION_ACTIVE")).toThrow();
    expect(() => assertCanonicalError({ code: "OTHER", retryable: false }, "SESSION_ACTIVE")).toThrow();
  });

  it("records HTTP requests and asserts method/path/body subset", async () => {
    const transport = new FakeTransport();
    transport.setResponse({ run_id: "run-1", status: "queued" }, 202);
    const response = await transport.request("POST", "http://levier:3520/api/v1/runs", {
      body: { input: [{ role: "user", content: "hi" }], runtime_name: "react1", extra: true },
    });
    expect(response.status).toBe(202);
    expect(() =>
      assertHttpRequests(transport, {
        baseUrl: "http://levier:3520",
        expectedLines: ["POST /api/v1/runs"],
        expectBody: { input: [{ role: "user", content: "hi" }], runtime_name: "react1" },
      }),
    ).not.toThrow();
    expect(() =>
      assertHttpRequests(transport, {
        baseUrl: "http://levier:3520",
        expectedLines: ["GET /api/v1/runs"],
      }),
    ).toThrow();
  });

  it("asserts context result shapes", () => {
    expect(() =>
      assertContextResult({
        caseName: "list",
        kind: "sessions",
        actual: [{ session_id: "s1" }],
        response: { sessions: [{ session_id: "s1" }] },
      }),
    ).not.toThrow();
    expect(() =>
      assertContextResult({
        caseName: "rotate",
        kind: "fresh_session_id",
        actual: "a".repeat(32),
        input: { session_id: "session-1" },
      }),
    ).not.toThrow();
    expect(() =>
      assertContextResult({
        caseName: "rotate",
        kind: "fresh_session_id",
        actual: "session-1",
        input: { session_id: "session-1" },
      }),
    ).toThrow();
    expect(() =>
      assertContextResult({
        caseName: "pending",
        actual: { kind: "question", tool: "ask_human", question: "proceed?" },
        expected: { kind: "question", tool: "ask_human", question: "proceed?" },
      }),
    ).not.toThrow();
  });

  it("validates numeric arguments", () => {
    expect(() => assertNonNegativeInt(0, "after_seq")).not.toThrow();
    expect(() => assertNonNegativeInt(-1, "after_seq")).toThrow();
    expect(() => assertLimit(1000, 1000)).not.toThrow();
    expect(() => assertLimit(0, 1000)).toThrow();
    expect(() => assertLimit(1001, 1000)).toThrow();
  });

  it("runs cases, filters side/tier, rejects G0 skips and reports stats", async () => {
    const runner = new ConformanceRunner({
      side: "app",
      tier: "G0",
      declaredSkips: {},
    });
    await runner.runCase("app", "messages", "ok", "G0", () => {});
    await runner.runCase("app", "messages", "bad", "G0", () => {
      throw new Error("boom");
    });
    await runner.runCase("app", "context", "g1", "G1", () => {});
    await runner.runCase("runtime", "messages", "other-side", "G0", () => {});

    expect(runner.summary()).toEqual({ passed: 1, failed: 1, skipped: 0, total: 2 });
    expect(runner.format()).toContain("conformance summary: passed=1 failed=1 skipped=0 total=2");
    expect(() => runner.skip("app", "messages", "g0", "G0")).toThrow(/G0 conformance case cannot be skipped/);

    const g1 = new ConformanceRunner({
      side: "app",
      tier: "G1",
      declaredSkips: { "app:context:legacy": "declared in README" },
    });
    g1.skip("app", "context", "legacy", "G1");
    expect(() => g1.skip("app", "context", "undeclared", "G1")).toThrow(/must be declared/);
    expect(g1.summary()).toEqual({ passed: 0, failed: 0, skipped: 1, total: 1 });
  });

  it("parses CLI args with defaults and help", () => {
    expect(parseConformanceArgs([])).toEqual({ help: false, side: "all", tier: "all" });
    expect(parseConformanceArgs(["--side", "app", "--tier", "G0"])).toEqual({
      help: false,
      side: "app",
      tier: "G0",
    });
    expect(parseConformanceArgs(["--help"])).toEqual({ help: true, side: "all", tier: "all" });
    expect(() => parseConformanceArgs(["--side", "nope"])).toThrow();
    expect(CONFORMANCE_HELP).toContain("Usage: levier-conformance");
  });
});
