/** Command-line shell for Levier TypeScript Apps. */
import { readFileSync } from "node:fs";

import {
  LevierApp,
  SDK_VERSION,
  type LevierAppOptions,
  type LoggerLike,
  type ServeOptions,
} from "./app.js";
import { CredentialsError, HTTPError, InvalidArgumentError, ProtocolError, TransportError } from "./errors.js";
import { parseFlatProfile, type EnvMap } from "./profile.js";

export interface ParsedAppCli {
  credentials?: string;
  server?: string;
  mcpRefs?: string[];
  maxCalls?: number;
  idleTimeout?: number;
  pingInterval?: number;
  reconnectInitial?: number;
  reconnectMax?: number;
  logLevel?: string;
  config?: string;
  check: boolean;
  printConfig: boolean;
  version: boolean;
  help: boolean;
}

export interface AppCliOptions {
  argv?: readonly string[];
  prog?: string;
  environ?: EnvMap;
  stdout?: (text: string) => void;
  stderr?: (text: string) => void;
  createApp?: (credentialsPath: string | null, options: LevierAppOptions) => LevierApp;
  existingApp?: LevierApp;
  serveOptions?: ServeOptions;
}

export class CliUsageError extends Error {
  readonly exitCode = 2;

  constructor(message: string) {
    super(message);
    this.name = "CliUsageError";
  }
}

const USAGE = `Usage: levier-app [options]

Options:
  --credentials <path>       credentials file (or LEVIER_CREDENTIALS / levier init)
  --server <url>             Levier HTTP address
  --mcp-ref <csv>            comma-separated MCP refs
  --max-calls <n>            stop after N tool calls (0 = unlimited)
  --idle-timeout <seconds>   stop after N idle seconds
  --ping-interval <seconds>  WebSocket ping interval
  --reconnect-initial <s>    initial reconnect delay
  --reconnect-max <s>        maximum reconnect delay
  --log-level <level>        logging level (debug/info/warn/error/silent)
  --config <path>            flat profile YAML path used for App defaults
  --check                    validate credentials/configuration and exit
  --print-config             print redacted configuration and exit
  --version                  print SDK version and exit
  -h, --help                 show this help
`;

function parseNumber(flag: string, raw: string, integer = false): number {
  const value = Number(raw);
  if (!Number.isFinite(value) || value < 0 || (integer && !Number.isInteger(value))) {
    throw new CliUsageError(`${flag} must be a ${integer ? "non-negative integer" : "non-negative number"}`);
  }
  return value;
}

export function parseAppCliArgs(argv: readonly string[]): ParsedAppCli {
  const parsed: ParsedAppCli = {
    check: false,
    printConfig: false,
    version: false,
    help: false,
  };
  for (let index = 0; index < argv.length; index += 1) {
    const raw = argv[index]!;
    if (raw === "-h") {
      parsed.help = true;
      continue;
    }
    if (!raw.startsWith("--")) throw new CliUsageError(`unexpected argument: ${raw}`);
    const equals = raw.indexOf("=");
    const flag = equals >= 0 ? raw.slice(0, equals) : raw;
    let inline: string | undefined = equals >= 0 ? raw.slice(equals + 1) : undefined;
    const value = (): string => {
      if (inline !== undefined) {
        const result = inline;
        inline = undefined;
        return result;
      }
      const next = argv[index + 1];
      if (next === undefined) throw new CliUsageError(`${flag} requires a value`);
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
      case "--credentials":
        parsed.credentials = value();
        break;
      case "--server":
        parsed.server = value();
        break;
      case "--mcp-ref":
        parsed.mcpRefs = [
          ...(parsed.mcpRefs ?? []),
          ...value()
            .split(",")
            .map((item) => item.trim())
            .filter(Boolean),
        ];
        break;
      case "--max-calls":
        parsed.maxCalls = parseNumber(flag, value(), true);
        break;
      case "--idle-timeout":
        parsed.idleTimeout = parseNumber(flag, value());
        break;
      case "--ping-interval":
        parsed.pingInterval = parseNumber(flag, value());
        break;
      case "--reconnect-initial":
        parsed.reconnectInitial = parseNumber(flag, value());
        break;
      case "--reconnect-max":
        parsed.reconnectMax = parseNumber(flag, value());
        break;
      case "--log-level":
        parsed.logLevel = value();
        break;
      case "--config":
        parsed.config = value();
        break;
      default:
        throw new CliUsageError(`unknown option: ${flag}`);
    }
  }
  return parsed;
}

const LOG_LEVELS: Record<string, number> = {
  debug: 10,
  info: 20,
  warn: 30,
  warning: 30,
  error: 40,
  silent: 100,
};

function makeCliLogger(levelName: string | undefined, stderr: (text: string) => void): LoggerLike | undefined {
  if (!levelName) return undefined;
  const threshold = LOG_LEVELS[levelName.toLowerCase()];
  if (threshold === undefined) {
    throw new CliUsageError(`invalid --log-level: ${levelName}`);
  }
  const logger: LoggerLike = {};
  for (const [method, level] of [
    ["debug", 10],
    ["info", 20],
    ["warn", 30],
    ["error", 40],
  ] as const) {
    if (level >= threshold) {
      logger[method] = (message: string, meta?: Record<string, unknown>) => {
        const suffix = meta && Object.keys(meta).length > 0 ? ` ${JSON.stringify(meta)}` : "";
        stderr(`${method}: ${message}${suffix}`);
      };
    }
  }
  return logger;
}

function redactedConfig(app: LevierApp, parsed: ParsedAppCli): string[] {
  const lines = [
    `app_id: ${app.appId}`,
    `app_name: ${app.appName}`,
    `server: ${app.server}`,
    "api_key: ***",
    `mcp_refs: ${JSON.stringify(app.mcpRefs ?? [])}`,
  ];
  if (parsed.credentials) lines.push(`credentials: ${parsed.credentials}`);
  if (parsed.config) lines.push(`config: ${parsed.config}`);
  if (parsed.logLevel) lines.push(`log_level: ${parsed.logLevel}`);
  return lines;
}

export async function runCli(
  register?: (app: LevierApp) => void,
  options: AppCliOptions = {},
): Promise<number> {
  const prog = options.prog ?? "levier-app";
  const stdout = options.stdout ?? ((text: string) => process.stdout.write(`${text}\n`));
  const stderr = options.stderr ?? ((text: string) => process.stderr.write(`${text}\n`));
  let parsed: ParsedAppCli;
  try {
    parsed = parseAppCliArgs(options.argv ?? process.argv.slice(2));
  } catch (error) {
    stderr(`${prog}: ${error instanceof Error ? error.message : String(error)}`);
    return 2;
  }
  if (parsed.help) {
    stdout(USAGE);
    return 0;
  }
  if (parsed.version) {
    stdout(`${prog} ${SDK_VERSION}`);
    return 0;
  }
  const environ = options.environ ?? process.env;
  try {
    const create =
      options.createApp ??
      ((credentialsPath: string | null, appOptions: LevierAppOptions) =>
        LevierApp.fromCredentials(credentialsPath, appOptions));
    const logger = makeCliLogger(parsed.logLevel, stderr);
    let profile: Record<string, string> | undefined;
    if (parsed.config !== undefined) {
      try {
        profile = parseFlatProfile(readFileSync(parsed.config, "utf8"));
      } catch (error) {
        throw new InvalidArgumentError(
          `could not read --config ${parsed.config}: ${error instanceof Error ? error.message : String(error)}`,
        );
      }
    }
    const app =
      options.existingApp ??
      create(parsed.credentials ?? null, {
        environ,
        ...(profile !== undefined ? { profile } : {}),
        ...(logger !== undefined ? { logger } : {}),
        ...(parsed.server !== undefined ? { server: parsed.server } : {}),
        ...(parsed.mcpRefs !== undefined ? { mcpRefs: parsed.mcpRefs } : {}),
      });
    if (parsed.check) {
      stdout(`app ${app.appName} / ${app.appId}`);
      return 0;
    }
    if (parsed.printConfig) {
      stdout(redactedConfig(app, parsed).join("\n"));
      return 0;
    }
    register?.(app);
    return await app.run({
      ...(options.serveOptions ?? {}),
      ...(parsed.maxCalls !== undefined ? { maxCalls: parsed.maxCalls } : {}),
      ...(parsed.idleTimeout !== undefined ? { idleTimeout: parsed.idleTimeout } : {}),
      ...(parsed.pingInterval !== undefined ? { pingInterval: parsed.pingInterval } : {}),
      ...(parsed.reconnectInitial !== undefined ? { reconnectInitial: parsed.reconnectInitial } : {}),
      ...(parsed.reconnectMax !== undefined ? { reconnectMax: parsed.reconnectMax } : {}),
    });
  } catch (error) {
    if (error instanceof CredentialsError) {
      stderr(`credentials error: ${error.message}`);
      stderr("connect this project with: levier init");
      return 3;
    }
    if (error instanceof InvalidArgumentError || error instanceof CliUsageError) {
      stderr(`${prog} config error: ${error.message}`);
      return 2;
    }
    if (error instanceof TransportError || error instanceof ProtocolError) {
      stderr(`${prog} upstream error: ${error.message}`);
      return 4;
    }
    if (error instanceof HTTPError) {
      stderr(`${prog} http error: ${error.message}`);
      return 4;
    }
    stderr(`${prog} runtime error: ${error instanceof Error ? error.message : String(error)}`);
    return 1;
  }
}

export { runCli as run_cli };
