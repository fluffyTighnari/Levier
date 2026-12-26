import { readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import { describe, expect, it } from "vitest";

import {
  boundRuntimeToken,
  defaultMcpSocket,
  defaultMiddlewareAddress,
  defaultRuntimeName,
  parseFlatProfile,
  resolveRuntimeName,
  resolveAppName,
} from "levier-runtime";

const here = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(here, "../../../..");
const fixture = JSON.parse(
  readFileSync(path.join(repoRoot, "contracts/cli/profile-fixtures/profile_cases.json"), "utf8"),
) as {
  profile_parse: Array<{
    name: string;
    text: string;
    expected: Record<string, string>;
    absent?: string[];
  }>;
  name_resolution: Array<{
    name: string;
    kind: "runtime" | "app";
    override: string;
    environ: Record<string, string>;
    project: Record<string, unknown>;
    profile: Record<string, string>;
    expected: string;
  }>;
};

describe("Runtime profile resolution", () => {
  it("shares the 7 flat profile parse vectors", () => {
    for (const testCase of fixture.profile_parse) {
      const parsed = parseFlatProfile(testCase.text);
      const normalized = { ...parsed };
      const canonical = (normalized.runtime_name ?? "").trim();
      if (canonical) normalized.runtime_name = canonical;
      else {
        const legacy = (normalized.runtime ?? "").trim();
        if (legacy) normalized.runtime_name = legacy;
        else delete normalized.runtime_name;
      }
      delete normalized.runtime;
      for (const [key, value] of Object.entries(testCase.expected)) {
        expect(normalized[key], `${testCase.name}.${key}`).toBe(value);
      }
      for (const absent of testCase.absent ?? []) {
        expect(parsed).not.toHaveProperty(absent);
      }
    }
  });

  it("resolves runtime and app names with the shared precedence", () => {
    for (const testCase of fixture.name_resolution) {
      const options = {
        environ: testCase.environ,
        project: testCase.project,
        profile: testCase.profile,
      };
      const actual =
        testCase.kind === "runtime"
          ? resolveRuntimeName(testCase.override, options)
          : resolveAppName(testCase.override, options);
      expect(actual, testCase.name).toBe(testCase.expected);
    }
  });

  it("resolves runtime defaults, middleware address, mcp socket and bound tokens", () => {
    expect(defaultRuntimeName({ profile: { runtime_name: "r1", runtime: "legacy" } })).toBe("r1");
    expect(defaultRuntimeName({ profile: { runtime_name: " ", runtime: "legacy" } })).toBe("legacy");
    expect(
      defaultMiddlewareAddress({
        environ: {},
        profile: { middleware_address: "mw:9999", server: "http://s:3520" },
      }),
    ).toBe("mw:9999");
    expect(defaultMiddlewareAddress({ environ: {}, profile: { server: "http://host.test:3520" } })).toBe(
      "host.test:3522",
    );
    expect(defaultMiddlewareAddress({ environ: {}, profile: {} })).toBe("127.0.0.1:3522");
    expect(defaultMcpSocket({ environ: { LEVIER_MCP_RUNTIME_SOCKET: " /tmp/mcp " }, profile: { mcp_socket: "/p" } })).toBe(
      "/tmp/mcp",
    );
    expect(defaultMcpSocket({ environ: {}, profile: { mcp_socket: "/p" } })).toBe("/p");
    const profile = { runtime_token: "secret", server: "http://localhost:3520" };
    expect(boundRuntimeToken("127.0.0.1:3522", { environ: {}, profile })).toBe("secret");
    expect(boundRuntimeToken("http://[::1]:3522", { environ: {}, profile })).toBe("secret");
    expect(boundRuntimeToken("elsewhere:3522", { environ: {}, profile })).toBe("");
  });
});
