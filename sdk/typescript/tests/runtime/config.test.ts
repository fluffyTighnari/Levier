import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";

import { afterAll, describe, expect, it } from "vitest";

import {
  ConfigError,
  MissingCredentialError,
  loadRuntimeConfig,
} from "levier-runtime";

const tempDirs: string[] = [];
function tempDir(): string {
  const dir = mkdtempSync(path.join(os.tmpdir(), "levier-ts-runtime-config-"));
  tempDirs.push(dir);
  return dir;
}
afterAll(() => {
  for (const dir of tempDirs) rmSync(dir, { recursive: true, force: true });
});

describe("Runtime configuration", () => {
  it("derives local defaults from an empty environment and profile", async () => {
    const dir = tempDir();
    writeFileSync(
      path.join(dir, "config.yaml"),
      "server: http://127.0.0.1:3520\nruntime_name: profile-rt\nruntime_token: profile-token\n",
      "utf8",
    );
    const config = await loadRuntimeConfig(undefined, {
      environ: { LEVIER_HOME: dir },
      platform: "linux",
    });
    expect(config.runtime_name).toBe("profile-rt");
    expect(config.middleware.address).toBe("127.0.0.1:3522");
    expect(config.middleware.auth_token).toBe("profile-token");
    expect(config.middleware.tls).toBe(false);
    expect(config.instance_id.startsWith("profile-rt-")).toBe(true);
    expect(config.runtime_type).toBe("normal");
    expect(config.max_concurrent_runs).toBe(4);
    expect(config.labels).toEqual({});
    expect(config.log_level).toBe("info");
    expect(config.capabilities).toEqual({});
    expect(config.session_store).toBe("none");
    expect(config.session_path).toBe("");
    expect(config.health_address).toBe("0.0.0.0:8081");
    expect(config.sandbox_enabled).toBe(false);
  });

  it("allows the local development token only for local defaults", async () => {
    const dir = tempDir();
    const config = await loadRuntimeConfig(undefined, {
      environ: { LEVIER_HOME: dir },
      profile: {},
      platform: "linux",
    });
    expect(config.middleware.auth_token).toBe("change-me");
    expect(config.runtime_name).toBe("local");

    const file = path.join(dir, "runtime.yaml");
    writeFileSync(
      file,
      "middleware:\n  address: 127.0.0.1:3522\nruntime:\n  name: r1\n  instance_id: i1\n",
      "utf8",
    );
    await expect(loadRuntimeConfig(file, { environ: {}, profile: {}, platform: "linux" })).rejects.toMatchObject({
      name: "MissingCredentialError",
      code: "CREDENTIALS_ERROR",
    });
  });

  it("loads runtime.yaml, resolves relative paths and validates fields", async () => {
    const dir = tempDir();
    writeFileSync(path.join(dir, "token.txt"), "file-secret\n", "utf8");
    const file = path.join(dir, "runtime.yaml");
    writeFileSync(
      file,
      [
        "middleware:",
        "  address: mw.internal:3522",
        "  tls: true",
        "  auth_token_file: token.txt",
        "runtime:",
        "  name: rt-file",
        "  instance_id: inst-file",
        "  type: longterm",
        "  max_concurrent_runs: '8'",
        "  labels:",
        "    pool: gpu",
        "  health_address: 127.0.0.1:9090",
        "  session:",
        "    store: file",
        "    path: sessions",
        "  sandbox:",
        "    enabled: true",
        "logging:",
        "  level: debug",
      ].join("\n"),
      "utf8",
    );
    const config = await loadRuntimeConfig(file, { environ: {}, platform: "linux" });
    expect(config.middleware.address).toBe("mw.internal:3522");
    expect(config.middleware.tls).toBe(true);
    expect(config.middleware.auth_token).toBe("file-secret");
    expect(config.middleware.auth_token_file).toBe(path.join(dir, "token.txt"));
    expect(config.runtime_name).toBe("rt-file");
    expect(config.instance_id).toBe("inst-file");
    expect(config.runtime_type).toBe("longterm");
    expect(config.max_concurrent_runs).toBe(8);
    expect(config.labels).toEqual({ pool: "gpu" });
    expect(config.health_address).toBe("127.0.0.1:9090");
    expect(config.session_store).toBe("file");
    expect(config.session_path).toBe(path.resolve(dir, "sessions"));
    expect(config.sandbox_enabled).toBe(true);
    expect(config.log_level).toBe("debug");

    const prefix =
      "middleware:\n  address: 127.0.0.1:3522\n  auth_token: tok\nruntime:\n  name: r1\n  instance_id: i1\n";
    const invalid: Array<[string, string]> = [
      [`${prefix}unknown_top: 1\n`, "unknown top-level"],
      [`${prefix}  capabilities: [session]\n`, "runtime.capabilities"],
      [`${prefix}  type: weird\n`, "runtime.type"],
      [`${prefix}  max_concurrent_runs: 0\n`, "positive integer"],
      [`${prefix}  labels: { pool: 3 }\n`, "keys and values must be strings"],
      [`${prefix}  session:\n    store: file\n`, "runtime.session.path is required"],
      [`${prefix}  session:\n    store: nope\n`, "session.store must be"],
      [`${prefix}  health_address: nonsense\n`, "health_address is invalid"],
      [`${prefix}  sandbox:\n    enabled: maybe\n`, "must be a boolean"],
      [`${prefix}logging:\n  level: 3\n`, "logging.level must be a string"],
    ];
    for (const [text, message] of invalid) {
      const pathFile = path.join(dir, `bad-${Math.random().toString(16).slice(2)}.yaml`);
      writeFileSync(pathFile, text, "utf8");
      try {
        await loadRuntimeConfig(pathFile, { environ: {}, platform: "linux" });
        throw new Error(`expected ConfigError for ${text}`);
      } catch (error) {
        expect(error).toBeInstanceOf(ConfigError);
        expect((error as ConfigError).code).toBe("CONFIG_ERROR");
        expect((error as ConfigError).message).toContain(message);
      }
    }
    await expect(loadRuntimeConfig(path.join(dir, "missing.yaml"), { environ: {} })).rejects.toBeInstanceOf(
      ConfigError,
    );
  });

  it("applies all environment overrides and rejects LEVIER_RUNTIME_CAPABILITIES", async () => {
    const dir = tempDir();
    const file = path.join(dir, "runtime.yaml");
    writeFileSync(
      file,
      "middleware:\n  address: 127.0.0.1:3522\n  auth_token: tok\nruntime:\n  name: r1\n  instance_id: i1\n",
      "utf8",
    );
    const config = await loadRuntimeConfig(file, {
      environ: {
        LEVIER_MIDDLEWARE_ADDRESS: "env-mw:3522",
        LEVIER_MIDDLEWARE_TLS: "yes",
        LEVIER_RUNTIME_TOKEN: "env-token",
        LEVIER_RUNTIME_NAME: "env-rt",
        LEVIER_RUNTIME_INSTANCE_ID: "env-inst",
        LEVIER_RUNTIME_TYPE: "sandbox",
        LEVIER_RUNTIME_MAX_CONCURRENT_RUNS: "12",
        LEVIER_RUNTIME_LABELS: "pool=gpu, region=cn",
        LEVIER_RUNTIME_LOG_LEVEL: "warn",
        LEVIER_SESSION_STORE: "memory",
        LEVIER_SESSION_PATH: "/env/sessions",
        LEVIER_HEALTH_ADDRESS: "",
        LEVIER_RUNTIME_SANDBOX: "1",
      },
      platform: "linux",
    });
    expect(config.middleware.address).toBe("env-mw:3522");
    expect(config.middleware.tls).toBe(true);
    expect(config.middleware.auth_token).toBe("env-token");
    expect(config.runtime_name).toBe("env-rt");
    expect(config.instance_id).toBe("env-inst");
    expect(config.runtime_type).toBe("sandbox");
    expect(config.max_concurrent_runs).toBe(12);
    expect(config.labels).toEqual({ pool: "gpu", region: "cn" });
    expect(config.log_level).toBe("warn");
    expect(config.session_store).toBe("memory");
    expect(config.session_path).toBe("/env/sessions");
    expect(config.health_address).toBe("");
    expect(config.sandbox_enabled).toBe(true);

    await expect(
      loadRuntimeConfig(file, { environ: { LEVIER_RUNTIME_CAPABILITIES: "" }, platform: "linux" }),
    ).rejects.toMatchObject({ code: "CONFIG_ERROR" });
    await expect(
      loadRuntimeConfig(file, { environ: { LEVIER_RUNTIME_CAPABILITIES: "session" }, platform: "linux" }),
    ).rejects.toMatchObject({ code: "CONFIG_ERROR" });
    await expect(
      loadRuntimeConfig(file, { environ: { LEVIER_RUNTIME_LABELS: "bad" }, platform: "linux" }),
    ).rejects.toMatchObject({ code: "CONFIG_ERROR" });
    await expect(
      loadRuntimeConfig(file, { environ: { LEVIER_RUNTIME_MAX_CONCURRENT_RUNS: "0" }, platform: "linux" }),
    ).rejects.toMatchObject({ code: "CONFIG_ERROR" });
    await expect(
      loadRuntimeConfig(file, { environ: { LEVIER_MIDDLEWARE_TLS: "maybe" }, platform: "linux" }),
    ).rejects.toMatchObject({ code: "CONFIG_ERROR" });
    expect(new MissingCredentialError()).toBeInstanceOf(ConfigError);
  });
});
