/**
 * Levier profile / project / credential resolution rules.
 *
 * This mirrors contracts/sdk/profile.md and contracts/sdk/profile_resolution.py.
 *
 * Copyright 2026 The Levier Authors.
 */
import { readFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";

export const DEFAULT_SERVER = "http://127.0.0.1:3520";
export const DEFAULT_CREDENTIAL_VERSION = 1;
export const APP_CREDENTIALS_ENVS = ["LEVIER_APP_CREDENTIALS", "LEVIER_CREDENTIALS"] as const;
export const APP_SERVER_ENVS = ["LEVIER_SERVER", "LEVIER_APP_URL", "LEVIER_URL"] as const;
export const APP_MCP_REFS_ENV = "LEVIER_APP_MCP_REFS";
export const RUNTIME_CONFIG_ENV = "LEVIER_RUNTIME_CONFIG";
export const MCP_SOCKET_ENV = "LEVIER_MCP_RUNTIME_SOCKET";

export type EnvMap = Record<string, string | undefined>;

export interface ProfileOptions {
  environ?: EnvMap;
  platform?: NodeJS.Platform;
  homedir?: string;
  cwd?: string;
  project?: Record<string, unknown>;
  profile?: Record<string, string>;
}

function envOf(options: ProfileOptions): EnvMap {
  return options.environ ?? process.env;
}

function homedirOf(options: ProfileOptions): string {
  return options.homedir ?? os.homedir();
}

function platformOf(options: ProfileOptions): NodeJS.Platform {
  return options.platform ?? process.platform;
}

export function expandHome(
  value: string,
  homedir = os.homedir(),
  platform: NodeJS.Platform = process.platform,
): string {
  if (value === "~") return homedir;
  if (value.startsWith("~/") || (platform === "win32" && value.startsWith("~\\"))) {
    return path.join(homedir, value.slice(2));
  }
  const match = /^~([^/\\]+)([/\\].*)?$/.exec(value);
  if (match) {
    let username = "";
    try {
      username = os.userInfo().username;
    } catch {
      username = "";
    }
    if (username && match[1] === username) {
      return match[2] ? path.join(homedir, match[2].replace(/^[/\\]/, "")) : homedir;
    }
  }
  return value;
}

export function profilePath(options: ProfileOptions = {}): string {
  const env = envOf(options);
  const home = homedirOf(options);
  const platform = platformOf(options);
  const levierHome = env.LEVIER_HOME;
  if (levierHome) {
    return path.join(expandHome(levierHome, home, platform), "config.yaml");
  }
  if (platform === "win32") {
    const appdata = env.APPDATA;
    if (appdata) {
      return path.join(appdata, "levier", "config.yaml");
    }
  } else if (platform === "darwin") {
    return path.join(home, "Library", "Application Support", "levier", "config.yaml");
  } else {
    const xdg = env.XDG_CONFIG_HOME;
    if (xdg) {
      return path.join(xdg, "levier", "config.yaml");
    }
  }
  return path.join(home, ".config", "levier", "config.yaml");
}

export function parseFlatProfile(text: string): Record<string, string> {
  const source = text.startsWith("\ufeff") ? text.slice(1) : text;
  const values: Record<string, string> = {};
  for (const raw of source.split(/\r\n|\n|\r/)) {
    const line = raw.trim();
    if (!line || line.startsWith("#") || !line.includes(":")) continue;
    const colon = line.indexOf(":");
    const key = line.slice(0, colon).trim();
    let value = line.slice(colon + 1).trim();
    if (!key) continue;
    if (value.length >= 2 && value.startsWith('"') && value.endsWith('"')) {
      try {
        const decoded: unknown = JSON.parse(value);
        if (typeof decoded !== "string") continue;
        value = decoded;
      } catch {
        continue;
      }
    } else if (value.length >= 2 && value.startsWith("'") && value.endsWith("'")) {
      value = value.slice(1, -1).replace(/''/g, "'");
    } else if (value.startsWith('"') || value.startsWith("'")) {
      continue;
    }
    values[key] = value;
  }
  return values;
}

function readUtf8File(file: string, stripBom = false): string | null {
  try {
    const decoder = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true });
    let text = decoder.decode(readFileSync(file));
    if (stripBom && text.startsWith("\ufeff")) text = text.slice(1);
    return text;
  } catch {
    return null;
  }
}

export function profileValues(options: ProfileOptions = {}): Record<string, string> {
  const text = readUtf8File(profilePath(options), true);
  return text === null ? {} : parseFlatProfile(text);
}

export function projectValues(startDir?: string): Record<string, unknown> {
  const base = startDir ?? process.cwd();
  const text = readUtf8File(path.join(base, ".levier.json"));
  if (text === null) return {};
  try {
    const parsed: unknown = JSON.parse(text);
    return parsed !== null && typeof parsed === "object" && !Array.isArray(parsed)
      ? (parsed as Record<string, unknown>)
      : {};
  } catch {
    return {};
  }
}

function resolveProject(options: ProfileOptions): Record<string, unknown> {
  return options.project !== undefined ? options.project : projectValues(options.cwd);
}

function resolveProfile(options: ProfileOptions): Record<string, string> {
  return options.profile !== undefined ? options.profile : profileValues(options);
}

export function resolveAppCredentialsPath(
  appName = "app",
  options: ProfileOptions & { override?: string | null } = {},
): string {
  const env = envOf(options);
  const project = resolveProject(options);
  const profile = resolveProfile(options);
  const home = homedirOf(options);
  const platform = platformOf(options);
  const override = options.override ?? "";
  if (override) return expandHome(override, home, platform);
  const fromEnv = env.LEVIER_APP_CREDENTIALS || env.LEVIER_CREDENTIALS;
  if (fromEnv) return expandHome(fromEnv, home, platform);
  const projectConfigured = project.credentials;
  if (typeof projectConfigured === "string" && projectConfigured) {
    return expandHome(projectConfigured, home, platform);
  }
  const profileConfigured = profile.credentials ?? "";
  if (profileConfigured) return expandHome(profileConfigured, home, platform);
  return path.join(path.dirname(profilePath(options)), `${appName}.json`);
}

export function resolveAppServer(
  credentialsServer = "",
  override?: string | null,
  options: ProfileOptions = {},
): string {
  const env = envOf(options);
  const project = resolveProject(options);
  const profile = resolveProfile(options);
  let value = override || "";
  if (!value) {
    for (const name of APP_SERVER_ENVS) {
      if (env[name]) {
        value = env[name] as string;
        break;
      }
    }
  }
  if (!value && typeof project.server === "string") value = project.server;
  if (!value) value = profile.server ?? "";
  if (!value) value = credentialsServer;
  if (!value) value = DEFAULT_SERVER;
  return String(value).replace(/\/+$/, "");
}

export function defaultMcpRefs(options: ProfileOptions = {}): string[] {
  const env = envOf(options);
  const project = resolveProject(options);
  const profile = resolveProfile(options);
  let raw = env[APP_MCP_REFS_ENV] ?? "";
  if (!raw.trim()) {
    const value = project.mcp_refs;
    raw = typeof value === "string" ? value : "";
  }
  if (!raw.trim()) raw = profile.mcp_refs ?? "";
  return raw
    .split(",")
    .map((item) => item.trim())
    .filter((item) => item.length > 0);
}

function profileString(key: string, options: ProfileOptions = {}): string {
  return String(resolveProfile(options)[key] ?? "");
}

export function defaultRuntimeConfig(options: ProfileOptions = {}): string {
  return profileString("runtime_config", options);
}

export function defaultMcpSocket(options: ProfileOptions = {}): string {
  const env = envOf(options);
  const value = (env[MCP_SOCKET_ENV] ?? "").trim();
  if (value) return value;
  return profileString("mcp_socket", options);
}

export function defaultRuntimeName(options: ProfileOptions = {}): string {
  const profile = resolveProfile(options);
  const value = String(profile.runtime_name ?? "").trim();
  if (value) return value;
  return String(profile.runtime ?? "").trim();
}

export function resolveRuntimeName(override = "", options: ProfileOptions = {}): string {
  const env = envOf(options);
  const project = resolveProject(options);
  const profile = resolveProfile(options);
  let value = override.trim() || (env.LEVIER_RUNTIME_NAME ?? "").trim();
  if (!value) {
    const configured = project.runtime;
    value = typeof configured === "string" ? configured.trim() : "";
  }
  if (!value) value = String(profile.runtime_name ?? "").trim();
  if (!value) value = String(profile.runtime ?? "").trim();
  return value;
}

export function resolveAppName(override = "", options: ProfileOptions = {}): string {
  const env = envOf(options);
  const project = resolveProject(options);
  const profile = resolveProfile(options);
  let value = override.trim() || (env.LEVIER_APP_NAME ?? "").trim();
  if (!value) {
    const configured = project.app_name;
    value = typeof configured === "string" ? configured.trim() : "";
  }
  if (!value) value = String(profile.app_name ?? "").trim();
  return value;
}

export function defaultRuntimeToken(options: ProfileOptions = {}): string {
  return profileString("runtime_token", options);
}

function parseUrlLike(value: string): URL | null {
  const candidate = value.includes("://") ? value : `http://${value}`;
  try {
    return new URL(candidate);
  } catch {
    return null;
  }
}

function bareHostname(url: URL): string {
  return url.hostname.replace(/^\[|\]$/g, "");
}

function hostPort(host: string): string {
  return host.includes(":") ? `[${host}]:3522` : `${host}:3522`;
}

export function defaultMiddlewareAddress(options: ProfileOptions = {}): string {
  const env = envOf(options);
  const value = (env.LEVIER_MIDDLEWARE_ADDRESS ?? "").trim();
  if (value) return value;
  const profile = resolveProfile(options);
  const middleware = String(profile.middleware_address ?? "").trim();
  if (middleware) return middleware;
  const server = String(profile.server ?? "").trim();
  if (server) {
    const parsed = parseUrlLike(server);
    const host = parsed ? bareHostname(parsed) : "";
    if (host) return hostPort(host);
  }
  return "127.0.0.1:3522";
}

export function profileRuntimeBinding(profile: Record<string, string>): string {
  const middleware = String(profile.middleware_address ?? "").trim();
  if (middleware) return middleware;
  const server = String(profile.server ?? "").trim();
  if (!server) return "";
  const parsed = parseUrlLike(server);
  const host = parsed ? bareHostname(parsed) : "";
  if (!host) return "";
  return hostPort(host);
}

function grpcEndpoint(value: string): [string, string] | null {
  const raw = value.trim();
  if (!raw) return null;
  const candidate = raw.includes("://") ? raw : `grpc://${raw}`;
  let parsed: URL;
  try {
    parsed = new URL(candidate);
  } catch {
    return null;
  }
  const host = bareHostname(parsed);
  const port = parsed.port;
  if (!host || !port) return null;
  let normalized = host.toLowerCase();
  if (normalized === "127.0.0.1" || normalized === "localhost" || normalized === "::1") {
    normalized = "loopback";
  }
  return [normalized, port];
}

export function boundRuntimeToken(address: string, options: ProfileOptions = {}): string {
  const profile = resolveProfile(options);
  const token = String(profile.runtime_token ?? "").trim();
  if (!token) return "";
  const target = grpcEndpoint(address);
  if (target === null) return "";
  const bound = grpcEndpoint(profileRuntimeBinding(profile));
  if (bound === null || target[0] !== bound[0] || target[1] !== bound[1]) return "";
  return token;
}
