import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";

import { describe, expect, it } from "vitest";

import {
  App,
  Credentials,
  CredentialsError,
  InvalidArgumentError,
  LevierApp,
  Secret,
  parseAppCliArgs,
  runCli,
} from "levier-app";
import type { LevierAppOptions, ServeOptions } from "levier-app";

function fakeApp(options: { failCredentials?: boolean } = {}) {
  const calls: Array<{ register: boolean; serveOptions?: ServeOptions }> = [];
  let registered = false;
  const app = {
    appId: "app-1",
    appName: "demo",
    server: "http://127.0.0.1:3520",
    mcpRefs: ["github"],
    credentials: new Credentials({
      app_id: "app-1",
      app_name: "demo",
      api_key: new Secret("super-secret"),
      server: "http://127.0.0.1:3520",
    }),
    async run(serveOptions: ServeOptions = {}) {
      calls.push({ register: registered, serveOptions });
      return 0;
    },
  };
  const createApp = (credentialsPath: string | null, appOptions: LevierAppOptions): LevierApp => {
    if (options.failCredentials) throw new CredentialsError("missing credentials");
    expect(appOptions.environ).toBeDefined();
    return app as unknown as LevierApp;
  };
  return {
    app,
    calls,
    createApp,
    register: () => {
      registered = true;
    },
  };
}

function capture() {
  let out = "";
  let err = "";
  return {
    stdout: (text: string) => {
      out += `${text}\n`;
    },
    stderr: (text: string) => {
      err += `${text}\n`;
    },
    get out() {
      return out;
    },
    get err() {
      return err;
    },
  };
}

describe("App CLI", () => {
  it("parses flags, comma-separated mcp refs and validates numeric values", () => {
    const parsed = parseAppCliArgs([
      "--credentials",
      "creds.json",
      "--server=http://levier:3520",
      "--mcp-ref",
      " github, e2e,, ",
      "--max-calls",
      "3",
      "--idle-timeout",
      "1.5",
      "--ping-interval=20",
      "--reconnect-initial",
      "0.5",
      "--reconnect-max",
      "30",
      "--log-level",
      "debug",
      "--config",
      "levier.yaml",
      "--check",
      "--print-config",
      "--version",
      "--help",
    ]);
    expect(parsed).toMatchObject({
      credentials: "creds.json",
      server: "http://levier:3520",
      mcpRefs: ["github", "e2e"],
      maxCalls: 3,
      idleTimeout: 1.5,
      pingInterval: 20,
      reconnectInitial: 0.5,
      reconnectMax: 30,
      logLevel: "debug",
      config: "levier.yaml",
      check: true,
      printConfig: true,
      version: true,
      help: true,
    });
    expect(() => parseAppCliArgs(["--unknown"])).toThrow(/unknown option/);
    expect(() => parseAppCliArgs(["--max-calls", "1.5"])).toThrow(/non-negative integer/);
    expect(() => parseAppCliArgs(["--idle-timeout", "-1"])).toThrow(/non-negative number/);
    expect(() => parseAppCliArgs(["--credentials"])).toThrow(/requires a value/);
  });

  it("handles help/version/check/print-config and redacts secrets", async () => {
    const fake = fakeApp();
    const version = capture();
    expect(
      await runCli(undefined, {
        argv: ["--version"],
        prog: "demo-app",
        stdout: version.stdout,
        stderr: version.stderr,
      }),
    ).toBe(0);
    expect(version.out.trim()).toBe("demo-app 1.0.0");

    const help = capture();
    expect(await runCli(undefined, { argv: ["--help"], stdout: help.stdout, stderr: help.stderr })).toBe(0);
    expect(help.out).toContain("--mcp-ref <csv>");
    expect(help.out).toContain("--print-config");
    expect(help.out).toContain("-h, --help");
    const shortHelp = capture();
    expect(await runCli(undefined, { argv: ["-h"], stdout: shortHelp.stdout, stderr: shortHelp.stderr })).toBe(0);
    expect(shortHelp.out).toContain("Usage: levier-app");

    const check = capture();
    expect(
      await runCli(undefined, {
        argv: ["--check"],
        createApp: fake.createApp,
        stdout: check.stdout,
        stderr: check.stderr,
      }),
    ).toBe(0);
    expect(check.out.trim()).toBe("app demo / app-1");

    const printed = capture();
    expect(
      await runCli(undefined, {
        argv: ["--print-config", "--credentials", "creds.json", "--log-level", "debug"],
        createApp: fake.createApp,
        stdout: printed.stdout,
        stderr: printed.stderr,
      }),
    ).toBe(0);
    expect(printed.out).toContain("app_id: app-1");
    expect(printed.out).toContain("api_key: ***");
    expect(printed.out).toContain("credentials: creds.json");
    expect(printed.out).not.toContain("super-secret");

    expect(
      await runCli(undefined, { argv: ["--unknown"], stdout: capture().stdout, stderr: capture().stderr }),
    ).toBe(2);
  });

  it("maps credentials/config errors and passes serve flags through", async () => {
    const missing = capture();
    expect(
      await runCli(undefined, {
        argv: ["--check"],
        createApp: fakeApp({ failCredentials: true }).createApp,
        stdout: missing.stdout,
        stderr: missing.stderr,
      }),
    ).toBe(3);
    expect(missing.err).toContain("credentials error");
    expect(missing.err).toContain("levier init");

    const usage = capture();
    expect(
      await runCli(undefined, {
        argv: ["--max-calls", "abc"],
        createApp: fakeApp().createApp,
        stdout: usage.stdout,
        stderr: usage.stderr,
      }),
    ).toBe(2);
    expect(usage.err).toContain("non-negative integer");

    const served = fakeApp();
    const serveOut = capture();
    const code = await runCli(
      () => served.register(),
      {
        argv: [
          "--credentials",
          "creds.json",
          "--server",
          "http://srv:3520",
          "--mcp-ref",
          "a, b",
          "--max-calls",
          "2",
          "--idle-timeout",
          "4",
          "--ping-interval",
          "5",
          "--reconnect-initial",
          "1",
          "--reconnect-max",
          "9",
        ],
        createApp: served.createApp,
        stdout: serveOut.stdout,
        stderr: serveOut.stderr,
      },
    );
    expect(code).toBe(0);
    expect(served.calls).toHaveLength(1);
    expect(served.calls[0]).toMatchObject({
      register: true,
      serveOptions: {
        maxCalls: 2,
        idleTimeout: 4,
        pingInterval: 5,
        reconnectInitial: 1,
        reconnectMax: 9,
      },
    });
  });

  it("applies --config profile and --log-level logger and rejects invalid values", async () => {
    const dir = mkdtempSync(path.join(os.tmpdir(), "levier-app-cli-"));
    try {
      const profilePath = path.join(dir, "config.yaml");
      writeFileSync(profilePath, "server: http://profile:3520\nruntime_name: profile-rt\n", "utf8");
      let capturedOptions: LevierAppOptions | null = null;
      const fake = fakeApp();
      const out = capture();
      const code = await runCli(undefined, {
        argv: ["--config", profilePath, "--log-level", "debug", "--check"],
        createApp: (credentialsPath, appOptions) => {
          capturedOptions = appOptions;
          return fake.createApp(credentialsPath, appOptions);
        },
        stdout: out.stdout,
        stderr: out.stderr,
      });
      expect(code).toBe(0);
      expect(capturedOptions).not.toBeNull();
      expect(capturedOptions!.profile).toMatchObject({
        server: "http://profile:3520",
        runtime_name: "profile-rt",
      });
      expect(capturedOptions!.logger).toBeDefined();
      capturedOptions!.logger!.info?.("hello log");
      expect(out.err).toContain("info: hello log");

      const invalidLevel = capture();
      expect(
        await runCli(undefined, {
          argv: ["--log-level", "verbose"],
          createApp: fake.createApp,
          stdout: invalidLevel.stdout,
          stderr: invalidLevel.stderr,
        }),
      ).toBe(2);
      expect(invalidLevel.err).toContain("invalid --log-level");

      const missingConfig = capture();
      expect(
        await runCli(undefined, {
          argv: ["--config", path.join(dir, "missing.yaml"), "--check"],
          createApp: fake.createApp,
          stdout: missingConfig.stdout,
          stderr: missingConfig.stderr,
        }),
      ).toBe(2);
      expect(missingConfig.err).toContain("could not read --config");
    } finally {
      rmSync(dir, { recursive: true, force: true });
    }
  });

  it("supports LevierApp.runCli and high-level App.runCli", async () => {
    const credentials = new Credentials({
      app_id: "app-1",
      app_name: "demo",
      api_key: new Secret("mw_secret"),
      server: "http://levier:3520",
    });
    const low = new LevierApp(credentials, { environ: {}, logger: {} });
    const out = capture();
    expect(await low.runCli(undefined, { argv: ["--check"], stdout: out.stdout, stderr: out.stderr })).toBe(0);
    expect(out.out.trim()).toBe("app demo / app-1");

    const high = new App({ credentials, environ: {}, logger: {} });
    const highOut = capture();
    expect(
      await high.runCli(undefined, { argv: ["--check"], stdout: highOut.stdout, stderr: highOut.stderr }),
    ).toBe(0);
    expect(highOut.out.trim()).toBe("app demo / app-1");
  });

  it("rejects invalid App tool options consistently", () => {
    const app = new App({
      credentials: new Credentials({
        app_id: "app-1",
        app_name: "demo",
        api_key: new Secret("mw_secret"),
        server: "http://levier:3520",
      }),
      environ: {},
      logger: {},
    });
    expect(() => app.tool("bad name", () => ({}))).toThrow(InvalidArgumentError);
  });
});
