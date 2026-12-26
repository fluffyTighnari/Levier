import { describe, expect, it } from "vitest";

import { SDK_VERSION as APP_VERSION } from "levier-app";
import { CONFORMANCE_VERSION } from "levier-conformance";
import { SDK_VERSION as RUNTIME_VERSION } from "levier-runtime";

describe("typescript workspace", () => {
  it("exposes package entry points", () => {
    expect(APP_VERSION).toBe("1.0.0");
    expect(RUNTIME_VERSION).toBe("1.0.0");
    expect(CONFORMANCE_VERSION).toBe("1.0.0");
  });
});
