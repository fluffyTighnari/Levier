import { mkdtempSync, mkdirSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

import { afterAll, describe, expect, it } from "vitest";

import {
  boundRuntimeToken,
  defaultMcpRefs,
  defaultMcpSocket,
  defaultMiddlewareAddress,
  defaultRuntimeName,
  parseFlatProfile,
  profilePath,
  profileValues,
  projectValues,
  resolveAppCredentialsPath,
  resolveAppName,
  resolveAppServer,
  resolveRuntimeName,
} from "levier-app";

const here = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(here, "../../../..");
const fixture = JSON.parse(
  (await import("node:fs")).readFileSync(
    path.join(repoRoot, "contracts/cli/profile-fixtures/profile_cases.json"),
    "utf8",
  ),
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
  server_resolution: Array<{
    name: string;
    override: string;
    environ: Record<string, string>;
    project: Record<string, unknown>;
    profile: Record<string, string>;
    credentials_server: string;
    expected: string;
  }>;
  credentials_resolution: Array<{
    name: string;
    override: string;
    environ: Record<string, string>;
    project: Record<string, unknown>;
    profile: Record<string, string>;
    home?: string;
    expected: string;
  }>;
};

const tempDirs: string[] = [];
function tempDir(): string {
  const dir = mkdtempSync(path.join(os.tmpdir(), "levier-ts-profile-"));
  tempDirs.push(dir);
  return dir;
}

afterAll(() => {
  for (const dir of tempDirs) rmSync(dir, { recursive: true, force: true });
});

function normalizeProfileForCase(parsed: Record<string, string>): Record<string, string> {
  const normalized = { ...parsed };
  const canonical = (normalized.runtime_name ?? "").trim();
  if (canonical) {
    normalized.runtime_name = canonical;
  } else {
    const legacy = (normalized.runtime ?? "").trim();
    if (legacy) normalized.runtime_name = legacy;
    else delete normalized.runtime_name;
  }
  delete normalized.runtime;
  return normalized;
}

describe("profile fixtures (18 cases)", () => {
  it("covers all 7 flat-profile parse cases", () => {
    expect(fixture.profile_parse).toHaveLength(7);
    for (const testCase of fixture.profile_parse) {
      const parsed = parseFlatProfile(testCase.text);
      const normalized = normalizeProfileForCase(parsed);
      for (const [key, value] of Object.entries(testCase.expected)) {
        expect(normalized[key], `${testCase.name}.${key}`).toBe(value);
      }
      for (const absent of testCase.absent ?? []) {
        expect(parsed).not.toHaveProperty(absent);
      }
    }
  });

  it("parses raw legacy runtime key without normalizing it", () => {
    expect(parseFlatProfile("\ufeffruntime: legacy-runtime\r\nserver: ''\r\n")).toEqual({
      runtime: "legacy-runtime",
      server: "",
    });
  });

  it("covers all 4 name resolution cases", () => {
    expect(fixture.name_resolution).toHaveLength(4);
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

  it("covers all 2 server resolution cases", () => {
    expect(fixture.server_resolution).toHaveLength(2);
    for (const testCase of fixture.server_resolution) {
      const actual = resolveAppServer(testCase.credentials_server, testCase.override, {
        environ: testCase.environ,
        project: testCase.project,
        profile: testCase.profile,
      });
      expect(actual, testCase.name).toBe(testCase.expected);
    }
  });

  it("covers all 5 credentials path resolution cases", () => {
    expect(fixture.credentials_resolution).toHaveLength(5);
    for (const testCase of fixture.credentials_resolution) {
      const environ = { ...testCase.environ };
      if (testCase.home) environ.LEVIER_HOME = testCase.home;
      const actual = resolveAppCredentialsPath("app", {
        override: testCase.override,
        environ,
        project: testCase.project,
        profile: testCase.profile,
      });
      const expected = testCase.expected.replace("$LEVIER_HOME", testCase.home ?? "");
      expect(path.normalize(actual), testCase.name).toBe(path.normalize(expected));
    }
  });
});

describe("profile path and flat parsing", () => {
  it("resolves profile paths per platform", () => {
    const home = path.join(path.sep, "home", "user");
    expect(profilePath({ environ: { LEVIER_HOME: "/custom" }, homedir: home })).toBe(
      path.join("/custom", "config.yaml"),
    );
    expect(
      profilePath({ environ: { APPDATA: "/appdata", XDG_CONFIG_HOME: "/xdg" }, platform: "win32", homedir: home }),
    ).toBe(path.join("/appdata", "levier", "config.yaml"));
    expect(
      profilePath({ environ: { XDG_CONFIG_HOME: "/xdg" }, platform: "win32", homedir: home }),
    ).toBe(path.join(home, ".config", "levier", "config.yaml"));
    expect(
      profilePath({ environ: { XDG_CONFIG_HOME: "/xdg" }, platform: "darwin", homedir: home }),
    ).toBe(path.join(home, "Library", "Application Support", "levier", "config.yaml"));
    expect(
      profilePath({ environ: { XDG_CONFIG_HOME: "/xdg" }, platform: "linux", homedir: home }),
    ).toBe(path.join("/xdg", "levier", "config.yaml"));
    expect(profilePath({ environ: {}, platform: "linux", homedir: home })).toBe(
      path.join(home, ".config", "levier", "config.yaml"),
    );
  });

  it("reads BOM/CRLF profile values and ignores invalid files", () => {
    const dir = tempDir();
    writeFileSync(
      path.join(dir, "config.yaml"),
      "\ufeffserver: \"http://x:3520\"\r\nruntime: legacy\r\nbad: \"unterminated\r\n",
      "utf8",
    );
    const values = profileValues({ environ: { LEVIER_HOME: dir } });
    expect(values).toEqual({ server: "http://x:3520", runtime: "legacy" });
    expect(profileValues({ environ: { LEVIER_HOME: path.join(dir, "missing") } })).toEqual({});

    const invalid = tempDir();
    writeFileSync(path.join(invalid, "config.yaml"), Buffer.from([0xff, 0xfe]));
    expect(profileValues({ environ: { LEVIER_HOME: invalid } })).toEqual({});
  });

  it("reads project .levier.json only when it is a JSON object", () => {
    const dir = tempDir();
    writeFileSync(path.join(dir, ".levier.json"), '{"server":"http://p:3520","app_name":"demo"}', "utf8");
    expect(projectValues(dir)).toEqual({ server: "http://p:3520", app_name: "demo" });
    mkdirSync(path.join(dir, "array"));
    writeFileSync(path.join(dir, "array", ".levier.json"), "[1,2]", "utf8");
    expect(projectValues(path.join(dir, "array"))).toEqual({});
    writeFileSync(path.join(dir, "array", ".levier.json"), "{bad", "utf8");
    expect(projectValues(path.join(dir, "array"))).toEqual({});
    writeFileSync(
      path.join(dir, "array", ".levier.json"),
      Buffer.concat([Buffer.from([0xef, 0xbb, 0xbf]), Buffer.from('{"server":"http://x"}')]),
    );
    expect(projectValues(path.join(dir, "array"))).toEqual({});
  });

  it("resolves MCP refs/socket, runtime name and bound token", () => {
    expect(
      defaultMcpRefs({
        environ: { LEVIER_APP_MCP_REFS: " a, ,b " },
        project: { mcp_refs: "ignored" },
        profile: { mcp_refs: "ignored" },
      }),
    ).toEqual(["a", "b"]);
    expect(
      defaultMcpRefs({
        environ: {},
        project: { mcp_refs: " p1,p2 " },
        profile: { mcp_refs: "ignored" },
      }),
    ).toEqual(["p1", "p2"]);
    expect(defaultMcpRefs({ environ: {}, project: {}, profile: { mcp_refs: "x, y" } })).toEqual(["x", "y"]);

    expect(
      defaultMcpSocket({ environ: { LEVIER_MCP_RUNTIME_SOCKET: " /tmp/s " }, profile: { mcp_socket: "/p" } }),
    ).toBe("/tmp/s");
    expect(defaultMcpSocket({ environ: {}, profile: { mcp_socket: "/p" } })).toBe("/p");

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

    const profile = { runtime_token: "secret", server: "http://localhost:3520" };
    expect(boundRuntimeToken("127.0.0.1:3522", { environ: {}, profile })).toBe("secret");
    expect(boundRuntimeToken("http://localhost:3522", { environ: {}, profile })).toBe("secret");
    expect(boundRuntimeToken("other:3522", { environ: {}, profile })).toBe("");
    expect(boundRuntimeToken("127.0.0.1:9999", { environ: {}, profile })).toBe("");
  });
});
