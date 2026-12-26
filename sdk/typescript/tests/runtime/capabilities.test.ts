import { describe, expect, it } from "vitest";

import { ConformanceRunner } from "levier-conformance";
import { runRuntimeSuite } from "../../conformance/src/runtime-suite.js";

describe("Runtime conformance", () => {
  it("passes the 11 RuntimeChannel envelope goldens as G0", async () => {
    const runner = new ConformanceRunner({ side: "runtime", tier: "G0" });
    await runRuntimeSuite(runner);
    expect(runner.summary()).toEqual({ passed: 11, failed: 0, skipped: 0, total: 11 });
  });

  it("passes all 14 capabilities.json G1 cases with no skips", async () => {
    const runner = new ConformanceRunner({ side: "runtime", tier: "G1" });
    await runRuntimeSuite(runner);
    expect(runner.summary()).toEqual({ passed: 14, failed: 0, skipped: 0, total: 14 });
  });

  it("passes all runtime conformance cases by default", async () => {
    const runner = new ConformanceRunner({ side: "runtime" });
    await runRuntimeSuite(runner);
    expect(runner.summary()).toEqual({ passed: 25, failed: 0, skipped: 0, total: 25 });
  });
});
