import { describe, expect, it } from "vitest";

import {
  ConformanceRunner,
  assertCanonicalError,
  assertDeepEqual,
  loadConformanceFixtures,
} from "levier-conformance";
import { normalizeRunInput } from "levier-app";
import { runAppSuite } from "../../conformance/src/app-suite.js";

describe("App SDK conformance", () => {
  it("passes all 10 messages.json G0 cases through normalizeRunInput", () => {
    const fixtures = loadConformanceFixtures();
    for (const testCase of fixtures.messages.cases) {
      const prompt = testCase.prompt === undefined ? null : testCase.prompt;
      const messages = testCase.messages === undefined ? null : testCase.messages;
      if (testCase.expect_error) {
        let captured: unknown;
        try {
          normalizeRunInput(prompt, messages);
        } catch (error) {
          captured = error;
        }
        expect(captured, testCase.name).toBeDefined();
        assertCanonicalError(captured, testCase.expect_error, false);
      } else {
        assertDeepEqual(normalizeRunInput(prompt, messages), testCase.expect_input, testCase.name);
      }
    }
  });

  it("runs the app suite for G0 (messages 10 + run.submit 1)", async () => {
    const runner = new ConformanceRunner({ side: "app", tier: "G0" });
    await runAppSuite(runner);
    expect(runner.summary()).toEqual({ passed: 11, failed: 0, skipped: 0, total: 11 });
  });

  it("runs the app suite for G1 context/pending cases", async () => {
    const runner = new ConformanceRunner({ side: "app", tier: "G1" });
    await runAppSuite(runner);
    expect(runner.summary()).toEqual({ passed: 9, failed: 0, skipped: 0, total: 9 });
  });

  it("runs all app conformance cases by default", async () => {
    const runner = new ConformanceRunner({ side: "app" });
    await runAppSuite(runner);
    expect(runner.summary()).toEqual({ passed: 20, failed: 0, skipped: 0, total: 20 });
  });
});
