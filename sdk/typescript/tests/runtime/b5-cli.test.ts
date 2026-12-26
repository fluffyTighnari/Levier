import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";

import { afterAll, describe, expect, it } from "vitest";

import { runCli, run_cli } from "levier-runtime/cli";
import { ConfigError, TransportError } from "levier-runtime";

const dirs: string[] = [];
function tempDir(): string {
  const dir = mkdtempSync(path.join(os.tmpdir(), "levier-ts-runtime-cli-"));
  dirs.push(dir);
  return dir;
}

afterAll(() => {
  for (const dir of dirs) rmSync(dir, { recursive: true, force: true });
});

const VALID = `middleware:
  address: "127.0.0.1:3522"
  auth_token: "super-secret-token"
runtime:
  name: "demo"
  instance_id: "demo-1"
`;

function writeConfig(body: string): string {
  const dir = tempDir();
  const file = path.join(dir, "runtime.yaml");
  writeFileSync(file, body, "utf8");
  return file;
}

async function invoke(
  args: string[],
  options: {
    validate?: (runtime: unknown, parsed: unknown) => void | Promise<void>;
    printConfigExtra?: (runtime: unknown, parsed: unknown) => readonly string[];
    serve?: (
      runtime: unknown,
      parsed: unknown,
    ) => Promise<number | void> | number | void;
    configEnv?: readonly string[];
    environ?: Record<string, string | undefined>;
  } = {},
) {
  let stdout = "";
  let stderr = "";
  const code = await runCli({
    prog: "demo-runtime",
    version: "1.2.3",
    defaultConfig: "missing-default.yaml",
    argv: args,
    environ: { LEVIER_HOME: tempDir(), ...(options.environ ?? {}) },
    stdout: (text) => {
      stdout += `${text}\n`;
    },
    stderr: (text) => {
      stderr += `${text}\n`;
    },
    ...options,
  });
  return { code, stdout, stderr };
}

describe("Runtime CLI", () => {
  it("prints help/version without loading configuration", async () => {
    const version = await invoke(["--version"]);
    expect(version.code).toBe(0);
    expect(version.stdout).toContain("demo-runtime 1.2.3");

    const help = await invoke(["--help"]);
    expect(help.code).toBe(0);
    expect(help.stdout).toContain("Usage: demo-runtime");
    expect(help.stdout).toContain("--print-config");
    const shortHelp = await invoke(["-h"]);
    expect(shortHelp.code).toBe(0);
    expect(shortHelp.stdout).toContain("--config");
  });

  it("validates and prints redacted config including extra lines", async () => {
    const file = writeConfig(VALID);
    const check = await invoke(["--config", file, "--check"]);
    expect(check.code).toBe(0);
    expect(check.stdout).toContain("runtime demo / demo-1");

    const printed = await invoke(["--config", file, "--print-config"], {
      printConfigExtra: () => ["session_store: none"],
    });
    expect(printed.code).toBe(0);
    expect(printed.stdout).toContain("middleware_auth_token: ***");
    expect(printed.stdout).toContain("session_store: none");
    expect(printed.stdout).not.toContain("super-secret-token");

    const equals = await invoke([`--config=${file}`, "--check"]);
    expect(equals.code).toBe(0);
    expect(equals.stdout).toContain("runtime demo / demo-1");

    const logged = await invoke([
      "--config",
      file,
      "--print-config",
      "--log-level",
      "debug",
    ]);
    expect(logged.code).toBe(0);
    expect(logged.stdout).toContain("log_level: debug");
  });

  it("uses explicit config environment names before other defaults", async () => {
    const first = writeConfig(VALID.replace('"demo"', '"from-env"'));
    const second = writeConfig(VALID.replace('"demo"', '"from-default"'));
    const result = await invoke(["--check"], {
      configEnv: ["CUSTOM_RUNTIME_CONFIG"],
      environ: {
        CUSTOM_RUNTIME_CONFIG: first,
        LEVIER_RUNTIME_CONFIG: second,
      },
    });
    expect(result.code).toBe(0);
    expect(result.stdout).toContain("runtime from-env / demo-1");
  });

  it("maps config/usage errors to exit 2 and missing tokens to exit 3", async () => {
    const missing = await invoke([
      "--config",
      path.join(tempDir(), "missing.yaml"),
      "--check",
    ]);
    expect(missing.code).toBe(2);
    expect(missing.stderr).toContain("config error");

    const unknown = await invoke(["--nope"]);
    expect(unknown.code).toBe(2);
    expect(unknown.stderr).toContain("config error");

    const positional = await invoke(["--config"]);
    expect(positional.code).toBe(2);

    const file = writeConfig(VALID);
    const rejected = await invoke(["--config", file, "--check"], {
      validate: () => {
        throw new ConfigError("runtime.graph is required");
      },
    });
    expect(rejected.code).toBe(2);
    expect(rejected.stderr).toContain("runtime.graph is required");

    const validateToken = await invoke(["--config", file, "--check"], {
      validate: () => {
        throw new Error("runtime token is required");
      },
    });
    expect(validateToken.code).toBe(3);
    expect(validateToken.stderr).toContain("config error");

    const missingToken = writeConfig(
      VALID.replace('  address: "127.0.0.1:3522"\n', '  address: "levier:3522"\n').replace(
        '  auth_token: "super-secret-token"\n',
        "",
      ),
    );
    const credential = await invoke(["--config", missingToken, "--check"]);
    expect(credential.code).toBe(3);
    expect(credential.stderr).toContain("config error");
    expect(credential.stderr.toLowerCase()).toContain("token");
  });

  it("maps connection errors to exit 4 and runtime errors to exit 1", async () => {
    const file = writeConfig(VALID);
    const connection = await invoke(["--config", file], {
      serve: async () => {
        throw new TransportError("connection refused");
      },
    });
    expect(connection.code).toBe(4);
    expect(connection.stderr).toContain("upstream error");

    const genericConnection = await invoke(["--config", file], {
      serve: async () => {
        throw Object.assign(new Error("connect ECONNREFUSED"), {
          code: "ECONNREFUSED",
        });
      },
    });
    expect(genericConnection.code).toBe(4);

    const runtimeError = await invoke(["--config", file], {
      serve: async () => {
        throw new Error("boom");
      },
    });
    expect(runtimeError.code).toBe(1);
    expect(runtimeError.stderr).toContain("runtime error");

    for (const message of [
      "model timeout",
      "runtime unavailable",
      "upstream runtime exploded",
    ]) {
      const classified = await invoke(["--config", file], {
        serve: async () => {
          throw new Error(message);
        },
      });
      expect(classified.code, message).toBe(1);
      expect(classified.stderr, message).toContain("runtime error");
    }

    const serveConfig = await invoke(["--config", file], {
      serve: async () => {
        throw new ConfigError("bad runtime option");
      },
    });
    expect(serveConfig.code).toBe(2);
    expect(serveConfig.stderr).toContain("config error");
  });

  it("supports the positional run_cli wrapper", async () => {
    const file = writeConfig(VALID);
    let stdout = "";
    const code = await run_cli(
      "demo-runtime",
      "1.2.3",
      "missing-default.yaml",
      async () => {},
      ["--config", file, "--check"],
      {
        environ: { LEVIER_HOME: tempDir() },
        stdout: (text) => {
          stdout += `${text}\n`;
        },
      },
    );
    expect(code).toBe(0);
    expect(stdout).toContain("runtime demo / demo-1");
  });
});
