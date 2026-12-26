/**
 * Canonical Levier App credentials.
 *
 * Reads the same 0600 JSON credential file as the Levier CLI; secrets never
 * serialize through repr/string/JSON helpers.
 *
 * Copyright 2026 The Levier Authors.
 */
import { createHash } from "node:crypto";
import { chmodSync, existsSync, mkdirSync, readFileSync, renameSync, statSync, unlinkSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { inspect } from "node:util";

import { CredentialsError } from "./errors.js";
import {
  DEFAULT_CREDENTIAL_VERSION,
  DEFAULT_SERVER,
  expandHome,
  resolveAppCredentialsPath,
  resolveAppServer,
  type ProfileOptions,
} from "./profile.js";

export { DEFAULT_CREDENTIAL_VERSION, DEFAULT_SERVER };

export class Secret {
  #value: string;

  constructor(value: string) {
    this.#value = value;
  }

  reveal(): string {
    return this.#value;
  }

  toString(): string {
    return "***";
  }

  toJSON(): string {
    return "***";
  }

  [inspect.custom](): string {
    return "Secret('***')";
  }
}

export interface CredentialsInit {
  app_id: string;
  app_name: string;
  api_key: Secret;
  server?: string;
  created_at?: string;
  updated_at?: string;
  credential_version?: number;
}

export class Credentials {
  readonly app_id: string;
  readonly app_name: string;
  readonly api_key: Secret;
  readonly server: string;
  readonly created_at: string;
  readonly updated_at: string;
  readonly credential_version: number;

  constructor(init: CredentialsInit) {
    this.app_id = init.app_id;
    this.app_name = init.app_name;
    this.api_key = init.api_key;
    this.server = init.server ?? "";
    this.created_at = init.created_at ?? "";
    this.updated_at = init.updated_at ?? "";
    this.credential_version = init.credential_version ?? DEFAULT_CREDENTIAL_VERSION;
  }

  summary(): Record<string, string> {
    return {
      app_id: this.app_id,
      app_name: this.app_name,
      server: this.server,
      api_key: "***",
    };
  }
}

export function defaultCredentialsPath(appName = "app", options: ProfileOptions = {}): string {
  return resolveAppCredentialsPath(appName, options);
}

export interface CredentialsOptions extends ProfileOptions {
  /** Test seam for POSIX mode-bit validation on hosts without POSIX mode bits. */
  statMode?: number;
}

export function loadCredentials(
  targetPath?: string | null,
  options: CredentialsOptions = {},
): Credentials {
  const home = options.homedir ?? os.homedir();
  const platform = options.platform ?? process.platform;
  const target = targetPath
    ? expandHome(targetPath, home, platform)
    : resolveAppCredentialsPath("app", options);

  let info;
  try {
    info = statSync(target);
  } catch (error) {
    const code = (error as NodeJS.ErrnoException).code;
    if (code === "ENOENT") {
      throw new CredentialsError(`credentials file not found: ${target}`);
    }
    throw new CredentialsError(
      `cannot access credentials file ${target}: ${(error as Error).message}`,
    );
  }
  if (info.isDirectory()) {
    throw new CredentialsError(`credentials path is a directory: ${target}`);
  }
  const mode = options.statMode ?? info.mode;
  if (platform !== "win32" && (mode & 0o077) !== 0) {
    throw new CredentialsError(`credentials file must be 0600: ${target}`);
  }

  let text: string;
  try {
    const bytes = readFileSync(target);
    text = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true }).decode(bytes);
  } catch (error) {
    throw new CredentialsError(`read credentials: ${(error as Error).message}`);
  }

  let payload: unknown;
  try {
    payload = JSON.parse(text);
  } catch (error) {
    throw new CredentialsError(`read credentials: ${(error as Error).message}`);
  }
  if (payload === null || typeof payload !== "object" || Array.isArray(payload)) {
    throw new CredentialsError("credentials file must contain a JSON object");
  }
  const data = payload as Record<string, unknown>;
  const appId = data.app_id;
  const appName = data.app_name;
  const apiKey = data.api_key;
  const server = Object.hasOwn(data, "server") ? data.server : "";
  const createdAt = Object.hasOwn(data, "created_at") ? data.created_at : "";
  const updatedAt = Object.hasOwn(data, "updated_at") ? data.updated_at : "";
  const version = Object.hasOwn(data, "credential_version")
    ? data.credential_version
    : DEFAULT_CREDENTIAL_VERSION;
  if (typeof appId !== "string" || !appId) {
    throw new CredentialsError("credentials require app_id");
  }
  if (typeof appName !== "string" || !appName) {
    throw new CredentialsError("credentials require app_name");
  }
  if (typeof apiKey !== "string" || !apiKey) {
    throw new CredentialsError("credentials require api_key");
  }
  if (
    typeof server !== "string" ||
    typeof createdAt !== "string" ||
    typeof updatedAt !== "string"
  ) {
    throw new CredentialsError("credentials metadata must be strings");
  }
  if (
    typeof version !== "number" ||
    !Number.isInteger(version) ||
    version !== DEFAULT_CREDENTIAL_VERSION
  ) {
    throw new CredentialsError(`unsupported credential_version ${String(version)}`);
  }
  return new Credentials({
    app_id: appId,
    app_name: appName,
    api_key: new Secret(apiKey),
    server: server.replace(/\/+$/, ""),
    created_at: createdAt,
    updated_at: updatedAt,
    credential_version: version,
  });
}

export function resolveServer(
  credentials: Credentials,
  override?: string | null,
  options: ProfileOptions = {},
): string {
  return resolveAppServer(credentials.server, override, options);
}

export function credentialFingerprint(credentials: Credentials): string {
  return createHash("sha256").update(credentials.api_key.reveal(), "utf8").digest("hex").slice(0, 12);
}

export function saveCredentials(targetPath: string, credentials: Credentials): void {
  const home = os.homedir();
  const target = expandHome(targetPath, home);
  mkdirSync(path.dirname(target), { recursive: true, mode: 0o700 });
  const payload = {
    credential_version: DEFAULT_CREDENTIAL_VERSION,
    app_id: credentials.app_id,
    app_name: credentials.app_name,
    api_key: credentials.api_key.reveal(),
    server: credentials.server.replace(/\/+$/, ""),
    created_at: credentials.created_at,
    updated_at: credentials.updated_at,
  };
  const temp = `${target}.tmp`;
  try {
    writeFileSync(temp, `${JSON.stringify(payload)}\n`, { encoding: "utf8", mode: 0o600 });
    chmodSync(temp, 0o600);
    renameSync(temp, target);
    chmodSync(target, 0o600);
  } finally {
    if (existsSync(temp)) {
      try {
        unlinkSync(temp);
      } catch {
        // best effort cleanup
      }
    }
  }
}
