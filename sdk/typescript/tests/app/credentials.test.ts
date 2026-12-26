import { chmodSync, mkdtempSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";

import { inspect } from "node:util";
import { afterAll, describe, expect, it } from "vitest";

import {
  Credentials,
  CredentialsError,
  Secret,
  credentialFingerprint,
  defaultCredentialsPath,
  loadCredentials,
  resolveServer,
  saveCredentials,
} from "levier-app";

const tempDirs: string[] = [];
function tempDir(): string {
  const dir = mkdtempSync(path.join(os.tmpdir(), "levier-ts-cred-"));
  tempDirs.push(dir);
  return dir;
}

afterAll(() => {
  for (const dir of tempDirs) rmSync(dir, { recursive: true, force: true });
});

function writeCredential(dir: string, payload: unknown, name = "app.json"): string {
  const file = path.join(dir, name);
  writeFileSync(file, typeof payload === "string" || Buffer.isBuffer(payload) ? payload : JSON.stringify(payload), {
    encoding: "utf8",
    mode: 0o600,
  });
  if (process.platform !== "win32") chmodSync(file, 0o600);
  return file;
}

describe("credentials", () => {
  it("round-trips the canonical credential file and redacts the secret", () => {
    const dir = tempDir();
    const file = path.join(dir, "nested", "app.json");
    const credentials = new Credentials({
      app_id: "app-1",
      app_name: "demo",
      api_key: new Secret("mw_secret"),
      server: "http://127.0.0.1:3520/",
    });
    saveCredentials(file, credentials);
    if (process.platform !== "win32") {
      expect(statSync(file).mode & 0o777).toBe(0o600);
    }
    const loaded = loadCredentials(file);
    expect(loaded.app_id).toBe("app-1");
    expect(loaded.app_name).toBe("demo");
    expect(loaded.api_key.reveal()).toBe("mw_secret");
    expect(loaded.server).toBe("http://127.0.0.1:3520");
    expect(loaded.credential_version).toBe(1);

    const secret = loaded.api_key;
    expect(String(secret)).toBe("***");
    expect(JSON.stringify(secret)).toBe('"***"');
    expect(JSON.stringify(loaded)).not.toContain("mw_secret");
    expect(inspect(secret)).toBe("Secret('***')");
    expect(inspect(loaded)).not.toContain("mw_secret");
    expect(loaded.summary()).toEqual({
      app_id: "app-1",
      app_name: "demo",
      server: "http://127.0.0.1:3520",
      api_key: "***",
    });
    expect(credentialFingerprint(loaded)).toHaveLength(12);
    expect(JSON.parse(readFileSync(file, "utf8")).credential_version).toBe(1);
  });

  it("loads legacy files with defaults", () => {
    const dir = tempDir();
    const file = writeCredential(dir, { app_id: "a", app_name: "n", api_key: "mw_x" });
    const loaded = loadCredentials(file);
    expect(loaded.app_id).toBe("a");
    expect(loaded.credential_version).toBe(1);
    expect(loaded.server).toBe("");
  });

  it("uses global profile for path and server", () => {
    const dir = tempDir();
    const credentialsFile = path.join(dir, "credentials", "demo.json");
    writeFileSync(
      path.join(dir, "config.yaml"),
      "server: http://levier.internal:3520\ncredentials: " + credentialsFile + "\n",
      "utf8",
    );
    const environ = { LEVIER_HOME: dir };
    expect(defaultCredentialsPath("demo", { environ })).toBe(credentialsFile);
    const credentials = new Credentials({
      app_id: "app-1",
      app_name: "demo",
      api_key: new Secret("mw_secret"),
      server: "http://stale.test:3520",
    });
    expect(resolveServer(credentials, undefined, { environ })).toBe("http://levier.internal:3520");
  });

  it("maps missing files and read errors to CredentialsError", () => {
    const dir = tempDir();
    expect(() => loadCredentials(path.join(dir, "missing.json"))).toThrow(CredentialsError);
    expect(() => loadCredentials(dir)).toThrow(/credentials path is a directory/);
  });

  it("rejects invalid UTF-8, non-object JSON and boolean credential_version", () => {
    const dir = tempDir();
    const invalid = writeCredential(dir, Buffer.from([0xff, 0xfe, 0x00]), "invalid.json");
    expect(() => loadCredentials(invalid)).toThrow(/read credentials/);

    const arrayFile = writeCredential(dir, "[1,2]", "array.json");
    expect(() => loadCredentials(arrayFile)).toThrow(/JSON object/);

    const boolVersion = writeCredential(
      dir,
      { app_id: "a", app_name: "n", api_key: "mw_x", credential_version: true },
      "bool.json",
    );
    expect(() => loadCredentials(boolVersion)).toThrow(CredentialsError);

    const wrongVersion = writeCredential(
      dir,
      { app_id: "a", app_name: "n", api_key: "mw_x", credential_version: 2 },
      "wrong.json",
    );
    expect(() => loadCredentials(wrongVersion)).toThrow(/unsupported credential_version/);
  });

  it("enforces POSIX 0600 via platform/mode injection on every host", () => {
    const dir = tempDir();
    const file = writeCredential(dir, { app_id: "a", app_name: "n", api_key: "mw_x" }, "mode.json");
    expect(() => loadCredentials(file, { platform: "linux", statMode: 0o644 })).toThrow(/must be 0600/);
    expect(loadCredentials(file, { platform: "linux", statMode: 0o600 }).app_id).toBe("a");
    expect(loadCredentials(file, { platform: "win32", statMode: 0o644 }).app_id).toBe("a");

    if (process.platform !== "win32") {
      chmodSync(file, 0o640);
      expect(() => loadCredentials(file)).toThrow(/must be 0600/);
      chmodSync(file, 0o600);
    }
  });

  it("rejects explicit null metadata/version and UTF-8 BOM credentials", () => {
    const dir = tempDir();
    expect(() =>
      loadCredentials(writeCredential(dir, { app_id: "a", app_name: "n", api_key: "k", server: null })),
    ).toThrow(/metadata must be strings/);
    expect(() =>
      loadCredentials(writeCredential(dir, { app_id: "a", app_name: "n", api_key: "k", credential_version: null })),
    ).toThrow(/unsupported credential_version/);
    const bom = Buffer.concat([
      Buffer.from([0xef, 0xbb, 0xbf]),
      Buffer.from(JSON.stringify({ app_id: "a", app_name: "n", api_key: "k" }), "utf8"),
    ]);
    expect(() => loadCredentials(writeCredential(dir, bom, "bom.json"))).toThrow(/read credentials/);
  });

  it("validates required string fields", () => {
    const dir = tempDir();
    expect(() => loadCredentials(writeCredential(dir, { app_name: "n", api_key: "k" }))).toThrow(/app_id/);
    expect(() => loadCredentials(writeCredential(dir, { app_id: "a", api_key: "k" }))).toThrow(/app_name/);
    expect(() => loadCredentials(writeCredential(dir, { app_id: "a", app_name: "n" }))).toThrow(/api_key/);
    expect(() =>
      loadCredentials(writeCredential(dir, { app_id: "a", app_name: "n", api_key: "k", server: 1 })),
    ).toThrow(/metadata must be strings/);
  });
});
