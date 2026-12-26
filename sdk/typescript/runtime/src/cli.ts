/** Command-line shell shared by built-in Levier TypeScript runtimes. */
import { ConfigError, MissingCredentialError, TransportError } from "./errors.js";
import { defaultRuntimeConfig, type EnvMap } from "./profile.js";
import { Runtime } from "./runtime.js";

export interface ParsedRuntimeCli {
  config: string;
  check: boolean;
  printConfig: boolean;
  version: boolean;
  help: boolean;
  logLevel: string;
}

export type RuntimeServeFunction = (
  runtime: Runtime,
  args: ParsedRuntimeCli,
) => Promise<number | void> | number | void;

export interface RuntimeCliOptions {
  prog?: string;
  version?: string;
  defaultConfig?: string;
  serve?: RuntimeServeFunction;
  configEnv?: readonly string[];
  validate?: (runtime: Runtime, args: ParsedRuntimeCli) => void | Promise<void>;
  printConfigExtra?: (runtime: Runtime, args: ParsedRuntimeCli) => readonly string[];
  argv?: readonly string[];
  environ?: EnvMap;
  stdout?: (text: string) => void;
  stderr?: (text: string) => void;
}

function usage(prog: string): string {
  return `Usage: ${prog} [options]

Options:
  --config <path>       path to runtime YAML configuration (or LEVIER_RUNTIME_CONFIG)
  --check               validate configuration and exit
  --print-config        print redacted configuration and exit
  --version             print version and exit
  --log-level <level>   override log level
  --help, -h            show this help`;
}

export function parseRuntimeCliArgs(
  argv: readonly string[],
  defaultConfig = "",
): ParsedRuntimeCli {
  const parsed: ParsedRuntimeCli = {
    config: defaultConfig,
    check: false,
    printConfig: false,
    version: false,
    help: false,
    logLevel: "",
  };
  for (let index = 0; index < argv.length; index += 1) {
    const raw = argv[index]!;
    if (raw === "-h") {
      parsed.help = true;
      continue;
    }
    if (!raw.startsWith("--")) throw new ConfigError(`unexpected argument: ${raw}`);
    const equals = raw.indexOf("=");
    const flag = equals >= 0 ? raw.slice(0, equals) : raw;
    const value = (): string => {
      if (equals >= 0) return raw.slice(equals + 1);
      const next = argv[index + 1];
      if (next === undefined) throw new ConfigError(`${flag} requires a value`);
      index += 1;
      return next;
    };
    switch (flag) {
      case "--help":
        parsed.help = true;
        break;
      case "--version":
        parsed.version = true;
        break;
      case "--check":
        parsed.check = true;
        break;
      case "--print-config":
        parsed.printConfig = true;
        break;
      case "--config":
        parsed.config = value();
        break;
      case "--log-level":
        parsed.logLevel = value();
        break;
      default:
        throw new ConfigError(`unknown option: ${flag}`);
    }
  }
  return parsed;
}

function configExitCode(error: unknown): number {
  if (error instanceof MissingCredentialError) return 3;
  const message = (error instanceof Error ? error.message : String(error)).toLowerCase();
  if (
    message.includes("runtime token") &&
    (message.includes("required") || message.includes("missing"))
  ) {
    return 3;
  }
  return 2;
}

const CONNECTION_ERROR_CODES = new Set([
  "ECONNREFUSED",
  "ECONNRESET",
  "ECONNABORTED",
  "ETIMEDOUT",
  "ENOTFOUND",
  "EAI_AGAIN",
  "EHOSTUNREACH",
  "ENETUNREACH",
  "EPIPE",
]);

function isUpstreamError(error: unknown): boolean {
  if (error instanceof TransportError) return true;
  if (error instanceof Error && error.name === "TimeoutError") return true;
  if (error !== null && typeof error === "object") {
    const record = error as { code?: unknown; cause?: unknown };
    if (
      typeof record.code === "string" &&
      CONNECTION_ERROR_CODES.has(record.code)
    ) {
      return true;
    }
    if (record.cause && record.cause !== error && isUpstreamError(record.cause)) {
      return true;
    }
  }
  return false;
}

export function redactedRuntimeConfig(
  runtime: Runtime,
  extraLines: readonly string[] = [],
): string {
  const config = runtime.config;
  const lines = [
    `runtime: ${config.runtime_name}`,
    `instance_id: ${config.instance_id}`,
    `runtime_type: ${config.runtime_type}`,
    `middleware_address: ${config.middleware.address}`,
    `middleware_tls: ${String(config.middleware.tls).toLowerCase()}`,
    `middleware_auth_token: ${
      config.middleware.auth_token ? "***" : "(empty)"
    }`,
    `max_concurrent_runs: ${config.max_concurrent_runs}`,
    `log_level: ${config.log_level}`,
    ...extraLines,
  ];
  return lines.join("\n");
}

function normalizeOptions(
  first: RuntimeCliOptions | string,
  rest: unknown[],
): RuntimeCliOptions {
  if (typeof first !== "string") return first;
  const [version, defaultConfig, serve, argv, extra] = rest as [
    string | undefined,
    string | undefined,
    RuntimeServeFunction | undefined,
    readonly string[] | undefined,
    Omit<
      RuntimeCliOptions,
      "prog" | "version" | "defaultConfig" | "serve" | "argv"
    > | undefined,
  ];
  return {
    ...(extra ?? {}),
    prog: first,
    ...(version !== undefined ? { version } : {}),
    ...(defaultConfig !== undefined ? { defaultConfig } : {}),
    ...(serve !== undefined ? { serve } : {}),
    ...(argv !== undefined ? { argv } : {}),
  };
}

export async function runCli(options: RuntimeCliOptions): Promise<number>;
export async function runCli(
  prog: string,
  version: string,
  defaultConfig: string,
  serve: RuntimeServeFunction,
  argv?: readonly string[],
  options?: Omit<
    RuntimeCliOptions,
    "prog" | "version" | "defaultConfig" | "serve" | "argv"
  >,
): Promise<number>;
export async function runCli(
  first: RuntimeCliOptions | string,
  ...rest: unknown[]
): Promise<number> {
  const options = normalizeOptions(first, rest);
  const prog = options.prog ?? "levier-runtime";
  const version = options.version ?? "1.0.0";
  const environ = options.environ ?? process.env;
  const stdout = options.stdout ?? ((text: string) => process.stdout.write(`${text}\n`));
  const stderr = options.stderr ?? ((text: string) => process.stderr.write(`${text}\n`));
  const envConfig =
    (options.configEnv ?? [])
      .map((name) => environ[name])
      .find((value): value is string => typeof value === "string" && value.length > 0) ??
    "";
  const defaultConfig =
    envConfig ||
    (typeof environ.LEVIER_RUNTIME_CONFIG === "string" && environ.LEVIER_RUNTIME_CONFIG
      ? environ.LEVIER_RUNTIME_CONFIG
      : "") ||
    defaultRuntimeConfig({ environ }) ||
    options.defaultConfig ||
    "";

  let parsed: ParsedRuntimeCli;
  try {
    parsed = parseRuntimeCliArgs(options.argv ?? process.argv.slice(2), defaultConfig);
  } catch (error) {
    stderr(`${prog} config error: ${error instanceof Error ? error.message : String(error)}`);
    return 2;
  }
  if (parsed.help) {
    stdout(usage(prog));
    return 0;
  }
  if (parsed.version) {
    stdout(`${prog} ${version}`);
    return 0;
  }

  const env: EnvMap = { ...environ };
  if (parsed.logLevel) env.LEVIER_RUNTIME_LOG_LEVEL = parsed.logLevel;
  let runtime: Runtime;
  try {
    runtime = await Runtime.fromConfig(parsed.config || undefined, { environ: env });
  } catch (error) {
    if (error instanceof ConfigError) {
      stderr(`${prog} config error: ${error.message}`);
      return configExitCode(error);
    }
    stderr(`${prog} runtime error: ${error instanceof Error ? error.message : String(error)}`);
    return 1;
  }

  if (options.validate) {
    try {
      await options.validate(runtime, parsed);
    } catch (error) {
      stderr(`${prog} config error: ${error instanceof Error ? error.message : String(error)}`);
      return configExitCode(error);
    }
  }
  if (parsed.check) {
    stdout(`runtime ${runtime.config.runtime_name} / ${runtime.config.instance_id}`);
    return 0;
  }
  if (parsed.printConfig) {
    const extra = options.printConfigExtra?.(runtime, parsed) ?? [];
    stdout(redactedRuntimeConfig(runtime, extra));
    return 0;
  }
  if (!options.serve) {
    stderr(`${prog} runtime error: no serve function configured`);
    return 1;
  }
  try {
    const result = await options.serve(runtime, parsed);
    return typeof result === "number" ? result : 0;
  } catch (error) {
    if (error instanceof ConfigError || error instanceof MissingCredentialError) {
      stderr(`${prog} config error: ${error instanceof Error ? error.message : String(error)}`);
      return configExitCode(error);
    }
    const message = error instanceof Error ? error.message : String(error);
    if (isUpstreamError(error)) {
      stderr(`${prog} upstream error: ${message}`);
      return 4;
    }
    stderr(`${prog} runtime error: ${message}`);
    return 1;
  }
}

export const run_cli = runCli;
