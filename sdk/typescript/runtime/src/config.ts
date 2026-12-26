/** Runtime configuration loading and validation (runtime.yaml + env + profile). */
import { readFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";

import { ConfigError, MissingCredentialError } from "./errors.js";
import {
  boundRuntimeToken,
  defaultMiddlewareAddress,
  defaultRuntimeConfig,
  defaultRuntimeName,
  expandHome,
  resolveRuntimeName,
  type EnvMap,
  type ProfileOptions,
} from "./profile.js";

export type RuntimeConfigOptions = ProfileOptions;

export interface MiddlewareConfig {
  address: string;
  auth_token: string;
  auth_token_file: string;
  tls: boolean;
}

export interface RuntimeConfig {
  runtime_name: string;
  instance_id: string;
  middleware: MiddlewareConfig;
  runtime_type: string;
  max_concurrent_runs: number;
  labels: Record<string, string>;
  log_level: string;
  capabilities: Record<string, string>;
  session_store: string;
  session_path: string;
  health_address: string;
  sandbox_enabled: boolean;
}

const LEGACY_TYPES = new Set(["normal", "sandbox", "longterm"]);

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function deepCopy<T>(value: T): T {
  if (Array.isArray(value)) return value.map((item) => deepCopy(item)) as T;
  if (isPlainObject(value)) {
    const out: Record<string, unknown> = {};
    for (const [key, item] of Object.entries(value)) out[key] = deepCopy(item);
    return out as T;
  }
  return value;
}

function rejectUnknown(section: Record<string, unknown>, allowed: Set<string>, label: string): void {
  const unknown = Object.keys(section).filter((key) => !allowed.has(key)).sort();
  if (unknown.length > 0) {
    throw new ConfigError(`unknown ${label} field(s): ${unknown.join(", ")}`);
  }
}

function section(data: Record<string, unknown>, name: string, required: boolean): Record<string, unknown> {
  const value = data[name];
  if (value === undefined || value === null) {
    if (required) throw new ConfigError(`${name} is required`);
    return {};
  }
  if (!isPlainObject(value)) throw new ConfigError(`${name} must be a mapping`);
  return value;
}

function setValue(data: Record<string, unknown>, sectionName: string, key: string, value: string | undefined): void {
  if (value === undefined) return;
  let target = data[sectionName];
  if (target === undefined || target === null) {
    target = {};
    data[sectionName] = target;
  }
  if (!isPlainObject(target)) throw new ConfigError(`${sectionName} must be a mapping`);
  target[key] = value;
}

function setNested(data: Record<string, unknown>, sectionName: string, key: string, value: string | undefined): void {
  if (value === undefined) return;
  const runtime = section(data, "runtime", true);
  let nested = runtime[sectionName];
  if (nested === undefined || nested === null) {
    nested = {};
    runtime[sectionName] = nested;
  }
  if (!isPlainObject(nested)) throw new ConfigError(`runtime.${sectionName} must be a mapping`);
  nested[key] = value;
}

function parseLabels(value: string): Record<string, string> {
  const labels: Record<string, string> = {};
  for (const item of value.split(",")) {
    const index = item.indexOf("=");
    if (index < 0 || !item.slice(0, index).trim()) {
      throw new ConfigError("LEVIER_RUNTIME_LABELS must use key=value,key=value");
    }
    labels[item.slice(0, index).trim()] = item.slice(index + 1).trim();
  }
  return labels;
}

function applyEnv(data: Record<string, unknown>, env: EnvMap): void {
  setValue(data, "middleware", "address", env.LEVIER_MIDDLEWARE_ADDRESS);
  setValue(data, "middleware", "tls", env.LEVIER_MIDDLEWARE_TLS);
  setValue(data, "middleware", "auth_token", env.LEVIER_RUNTIME_TOKEN);
  setValue(data, "middleware", "auth_token_file", env.LEVIER_RUNTIME_TOKEN_FILE);
  setValue(data, "runtime", "name", env.LEVIER_RUNTIME_NAME);
  setValue(data, "runtime", "instance_id", env.LEVIER_RUNTIME_INSTANCE_ID);
  setNested(data, "session", "store", env.LEVIER_SESSION_STORE);
  setNested(data, "session", "path", env.LEVIER_SESSION_PATH);
  setValue(data, "runtime", "type", env.LEVIER_RUNTIME_TYPE);
  setValue(data, "runtime", "max_concurrent_runs", env.LEVIER_RUNTIME_MAX_CONCURRENT_RUNS);
  setValue(data, "runtime", "health_address", env.LEVIER_HEALTH_ADDRESS);
  setNested(data, "sandbox", "enabled", env.LEVIER_RUNTIME_SANDBOX);
  if (Object.hasOwn(env, "LEVIER_RUNTIME_CAPABILITIES")) {
    const names = (env.LEVIER_RUNTIME_CAPABILITIES ?? "")
      .split(",")
      .map((item) => item.trim())
      .filter(Boolean);
    section(data, "runtime", true).capabilities = names;
  }
  if (env.LEVIER_RUNTIME_LABELS !== undefined) {
    section(data, "runtime", true).labels = parseLabels(env.LEVIER_RUNTIME_LABELS);
  }
  setValue(data, "logging", "level", env.LEVIER_RUNTIME_LOG_LEVEL);
}

function applyProfileDefaults(
  data: Record<string, unknown>,
  env: EnvMap,
  options: RuntimeConfigOptions,
): void {
  let middleware = data.middleware;
  if (!isPlainObject(middleware)) {
    middleware = {};
    data.middleware = middleware;
  }
  const middlewareData = middleware as Record<string, unknown>;
  if (!middlewareData.address && !env.LEVIER_MIDDLEWARE_ADDRESS) {
    middlewareData.address = defaultMiddlewareAddress(options) || "127.0.0.1:3522";
  }
  if (!middlewareData.auth_token && !middlewareData.auth_token_file) {
    let token = (env.LEVIER_RUNTIME_TOKEN ?? "").trim();
    if (!token) token = boundRuntimeToken(String(middlewareData.address ?? ""), options);
    if (token) middlewareData.auth_token = token;
  }
  let runtime = data.runtime;
  if (!isPlainObject(runtime)) {
    runtime = {};
    data.runtime = runtime;
  }
  const runtimeData = runtime as Record<string, unknown>;
  if (!runtimeData.name) {
    runtimeData.name = resolveRuntimeName("", options) || "local";
  }
  if (!runtimeData.instance_id) {
    runtimeData.instance_id = `${String(runtimeData.name)}-${os.hostname()}-${process.pid}`;
  }
  if (!runtimeData.type && !runtimeData.capabilities) runtimeData.type = "normal";
  if (!runtimeData.max_concurrent_runs) runtimeData.max_concurrent_runs = 4;
  if (!data.logging) data.logging = { level: "info" };
}

function stringField(sectionData: Record<string, unknown>, key: string, fullName: string, def = "", required = false): string {
  const value = Object.hasOwn(sectionData, key) ? sectionData[key] : def;
  if (typeof value !== "string") throw new ConfigError(`${fullName} must be a string`);
  if (required && !value) throw new ConfigError(`${fullName} is required`);
  return value;
}

function positiveIntField(sectionData: Record<string, unknown>, key: string, fullName: string, def: number): number {
  let value: unknown = Object.hasOwn(sectionData, key) ? sectionData[key] : def;
  if (typeof value === "string" && /^\d+$/.test(value.trim())) value = Number(value.trim());
  if (typeof value !== "number" || !Number.isInteger(value) || value <= 0) {
    throw new ConfigError(`${fullName} must be a positive integer`);
  }
  return value;
}

function booleanField(sectionData: Record<string, unknown>, key: string, fullName: string, def: boolean): boolean {
  const value = Object.hasOwn(sectionData, key) ? sectionData[key] : def;
  if (typeof value === "boolean") return value;
  if (typeof value === "string") {
    const lowered = value.toLowerCase();
    if (["true", "1", "yes"].includes(lowered)) return true;
    if (["false", "0", "no"].includes(lowered)) return false;
  }
  throw new ConfigError(`${fullName} must be a boolean`);
}

function stringMapField(sectionData: Record<string, unknown>, key: string, fullName: string): Record<string, string> {
  const value = Object.hasOwn(sectionData, key) ? sectionData[key] : {};
  if (!isPlainObject(value)) throw new ConfigError(`${fullName} must be a mapping`);
  const result: Record<string, string> = {};
  for (const [k, v] of Object.entries(value)) {
    if (typeof k !== "string" || typeof v !== "string") {
      throw new ConfigError(`${fullName} keys and values must be strings`);
    }
    result[k] = v;
  }
  return result;
}

function isLocalAddress(address: string): boolean {
  let host = address.trim();
  if (host.startsWith("[")) {
    host = host.slice(1).split("]", 1)[0] ?? "";
  } else if (host.includes(":")) {
    host = host.slice(0, host.lastIndexOf(":"));
  }
  return ["127.0.0.1", "localhost", "::1", "0.0.0.0", ""].includes(host);
}

function readSecretFile(file: string): string {
  try {
    const decoder = new TextDecoder("utf-8", { fatal: true });
    return decoder.decode(readFileSync(file)).trim();
  } catch (error) {
    throw new ConfigError(`read secret file ${file}: ${error instanceof Error ? error.message : String(error)}`);
  }
}

function validateHealthAddress(address: string): void {
  if (!address) return;
  const match = /^(?:\[([^\]]+)\]|([^:]+))?:(\d+)$/.exec(address);
  if (!match) throw new ConfigError(`runtime.health_address is invalid: ${address}`);
  const port = Number(match[3]);
  if (!Number.isInteger(port) || port < 0 || port > 65535) {
    throw new ConfigError(`runtime.health_address is invalid: ${address}`);
  }
}

function parseConfig(
  data: Record<string, unknown>,
  env: EnvMap,
  options: {
    allowLocalDefaults: boolean;
    baseDir: string | null;
    authTokenFileFromEnv: boolean;
    profileOptions: RuntimeConfigOptions;
  },
): RuntimeConfig {
  rejectUnknown(data, new Set(["middleware", "runtime", "logging"]), "top-level");
  const middlewareData = section(data, "middleware", true);
  const runtimeData = section(data, "runtime", true);
  rejectUnknown(middlewareData, new Set(["address", "tls", "auth_token", "auth_token_file"]), "middleware");

  const address = stringField(middlewareData, "address", "middleware.address", "127.0.0.1:3522");
  if (!address.trim()) throw new ConfigError("middleware.address is required");
  let authToken = stringField(middlewareData, "auth_token", "middleware.auth_token", "");
  let authTokenFile = stringField(middlewareData, "auth_token_file", "middleware.auth_token_file", "");
  const home = options.profileOptions.homedir ?? os.homedir();
  const platform = options.profileOptions.platform ?? process.platform;
  if (authTokenFile) {
    let tokenPath = expandHome(authTokenFile, home, platform);
    if (!path.isAbsolute(tokenPath) && options.baseDir && !options.authTokenFileFromEnv) {
      tokenPath = path.resolve(options.baseDir, tokenPath);
    }
    authTokenFile = tokenPath;
  }
  if (!authToken && authTokenFile) authToken = readSecretFile(authTokenFile);
  if (!authToken && options.allowLocalDefaults && isLocalAddress(address)) {
    authToken = (env.LEVIER_RUNTIME_TOKEN ?? "").trim() || "change-me";
  }
  if (!authToken) {
    throw new MissingCredentialError(
      "middleware.auth_token or middleware.auth_token_file is required (or run `levier up`, which records the local runtime credential)",
    );
  }

  const runtimeName = stringField(runtimeData, "name", "runtime.name", "", true);
  const instanceId = stringField(runtimeData, "instance_id", "runtime.instance_id", "", true);
  if (Object.hasOwn(runtimeData, "capabilities")) {
    throw new ConfigError(
      "runtime.capabilities is no longer read: declare capabilities in the runtime code and keep only their implementation settings here, such as runtime.session.store",
    );
  }
  rejectUnknown(
    runtimeData,
    new Set([
      "name",
      "instance_id",
      "type",
      "max_concurrent_runs",
      "labels",
      "session",
      "sandbox",
      "health_address",
      "graph",
      "final",
    ]),
    "runtime",
  );
  const runtimeType = stringField(runtimeData, "type", "runtime.type", "normal");
  if (!LEGACY_TYPES.has(runtimeType)) {
    throw new ConfigError("runtime.type must be normal, sandbox, or longterm");
  }
  const maxConcurrentRuns = positiveIntField(runtimeData, "max_concurrent_runs", "runtime.max_concurrent_runs", 4);
  const labels = stringMapField(runtimeData, "labels", "runtime.labels");

  const sessionRaw = runtimeData.session;
  if (sessionRaw !== undefined && sessionRaw !== null && !isPlainObject(sessionRaw)) {
    throw new ConfigError("runtime.session must be a mapping");
  }
  const sessionData = isPlainObject(sessionRaw) ? sessionRaw : {};
  rejectUnknown(sessionData, new Set(["store", "path"]), "runtime.session");
  let sessionStore = stringField(sessionData, "store", "runtime.session.store", "none").trim().toLowerCase();
  if (!sessionStore) sessionStore = "none";
  const sessionPath = stringField(sessionData, "path", "runtime.session.path", "").trim();
  if (!["none", "memory", "file"].includes(sessionStore)) {
    throw new ConfigError(`runtime.session.store must be none, memory, or file, got '${sessionStore}'`);
  }
  if (sessionStore === "file" && !sessionPath) {
    throw new ConfigError("runtime.session.path is required for the file store");
  }

  const healthAddress = stringField(
    runtimeData,
    "health_address",
    "runtime.health_address",
    "0.0.0.0:8081",
  ).trim();
  validateHealthAddress(healthAddress);

  const sandboxRaw = runtimeData.sandbox;
  if (sandboxRaw !== undefined && sandboxRaw !== null && !isPlainObject(sandboxRaw)) {
    throw new ConfigError("runtime.sandbox must be a mapping");
  }
  const sandboxData = isPlainObject(sandboxRaw) ? sandboxRaw : {};
  rejectUnknown(sandboxData, new Set(["enabled"]), "runtime.sandbox");
  const sandboxEnabled = booleanField(sandboxData, "enabled", "runtime.sandbox.enabled", false);

  const loggingData = section(data, "logging", false);
  rejectUnknown(loggingData, new Set(["level"]), "logging");
  const logLevel = stringField(loggingData, "level", "logging.level", "info");
  const tls = booleanField(middlewareData, "tls", "middleware.tls", false);

  return {
    runtime_name: runtimeName,
    instance_id: instanceId,
    middleware: {
      address,
      auth_token: authToken,
      auth_token_file: authTokenFile,
      tls,
    },
    runtime_type: runtimeType,
    max_concurrent_runs: maxConcurrentRuns,
    labels,
    log_level: logLevel,
    capabilities: {},
    session_store: sessionStore,
    session_path: sessionPath,
    health_address: healthAddress,
    sandbox_enabled: sandboxEnabled,
  };
}

export async function loadRuntimeConfig(
  configPath?: string | null,
  options: RuntimeConfigOptions = {},
): Promise<RuntimeConfig> {
  const env = options.environ ?? process.env;
  const home = options.homedir ?? os.homedir();
  const platform = options.platform ?? process.platform;
  const configured =
    configPath || env.LEVIER_RUNTIME_CONFIG || defaultRuntimeConfig(options);

  let data: Record<string, unknown> = {};
  let label = "defaults";
  let useProfileDefaults = true;
  let configDir: string | null = null;

  if (configured && String(configured) !== ".") {
    const resolved = expandHome(String(configured), home, platform);
    configDir = path.dirname(path.resolve(resolved));
    label = resolved;
    let text: string;
    try {
      const decoder = new TextDecoder("utf-8", { fatal: true });
      text = decoder.decode(readFileSync(resolved));
    } catch (error) {
      throw new ConfigError(`read config ${resolved}: ${error instanceof Error ? error.message : String(error)}`);
    }
    let raw: unknown;
    try {
      const YAML = await import("yaml");
      raw = YAML.parse(text);
    } catch (error) {
      throw new ConfigError(`parse config ${resolved}: ${error instanceof Error ? error.message : String(error)}`);
    }
    if (raw === null || raw === undefined) raw = {};
    if (!isPlainObject(raw)) throw new ConfigError(`config ${resolved} must be a mapping`);
    data = deepCopy(raw);
    useProfileDefaults = Object.keys(data).length === 0;
  }

  applyEnv(data, env);
  if (useProfileDefaults) applyProfileDefaults(data, env, options);
  let config: RuntimeConfig;
  try {
    config = parseConfig(data, env, {
      allowLocalDefaults: useProfileDefaults,
      baseDir: configDir,
      authTokenFileFromEnv: Boolean((env.LEVIER_RUNTIME_TOKEN_FILE ?? "").trim()),
      profileOptions: options,
    });
  } catch (error) {
    if (error instanceof MissingCredentialError) {
      throw new MissingCredentialError(`validate config ${label}: ${error.message}`);
    }
    if (error instanceof ConfigError) {
      throw new ConfigError(`validate config ${label}: ${error.message}`);
    }
    throw error;
  }
  if (
    config.session_store === "file" &&
    config.session_path &&
    !path.isAbsolute(config.session_path) &&
    configDir !== null &&
    !env.LEVIER_SESSION_PATH
  ) {
    config = { ...config, session_path: path.resolve(configDir, config.session_path) };
  }
  return config;
}

export { ConfigError };
