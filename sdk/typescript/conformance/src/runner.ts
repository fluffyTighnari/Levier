import { assertDeepEqual, assertObjectSubset } from "./assertions.js";
import type { ConformanceTier } from "./fixtures.js";

export type Side = "app" | "runtime";

export interface RecordedRequest {
  method: string;
  url: string;
  headers?: Record<string, string>;
  body?: unknown;
}

export interface FakeResponse {
  status: number;
  body: unknown;
  headers?: Record<string, string>;
}

/**
 * Fake HTTP transport used by App conformance tests. It records requests and
 * returns queued (or a single repeated) JSON response.
 */
export class FakeTransport {
  readonly requests: RecordedRequest[] = [];
  private readonly responses: FakeResponse[] = [];
  private fallback: FakeResponse = { status: 200, body: {} };

  setResponse(body: unknown, status = 200): this {
    this.fallback = { status, body };
    return this;
  }

  queueResponse(body: unknown, status = 200): this {
    this.responses.push({ status, body });
    return this;
  }

  async request(method: string, url: string, options: { headers?: Record<string, string>; body?: unknown } = {}): Promise<FakeResponse> {
    this.requests.push({ method, url, headers: options.headers, body: options.body });
    return this.responses.shift() ?? this.fallback;
  }

  get lastRequest(): RecordedRequest | undefined {
    return this.requests[this.requests.length - 1];
  }

  requestLines(baseUrl: string): string[] {
    const base = baseUrl.replace(/\/$/, "");
    return this.requests.map((request) => `${request.method} ${request.url.startsWith(base) ? request.url.slice(base.length) : request.url}`);
  }
}

export interface AssertHttpOptions {
  baseUrl: string;
  expectedLines: string[];
  expectBody?: Record<string, unknown>;
}

export function assertHttpRequests(transport: FakeTransport, options: AssertHttpOptions): void {
  assertDeepEqual(transport.requestLines(options.baseUrl), options.expectedLines, "HTTP requests");
  if (options.expectBody) {
    const first = transport.requests[0];
    let body: unknown = first?.body;
    if (typeof body === "string") {
      body = JSON.parse(body);
    }
    assertObjectSubset(body, options.expectBody, "request body");
  }
}

export interface AssertResultOptions {
  kind?: string;
  expected?: Record<string, unknown>;
  actual: unknown;
  response?: Record<string, unknown>;
  input?: Record<string, unknown>;
  caseName?: string;
}

export function assertContextResult(options: AssertResultOptions): void {
  const { kind, expected = {}, actual, response, input = {}, caseName } = options;
  if (kind === "sessions") {
    assertDeepEqual(actual, response?.sessions, `${caseName}: sessions`);
  } else if (kind === "session") {
    assertDeepEqual(actual, response, `${caseName}: session`);
  } else if (kind === "events") {
    assertDeepEqual(actual, response, `${caseName}: events`);
  } else if (kind === "fresh_session_id") {
    if (typeof actual !== "string" || actual.length !== 32) {
      throw new Error(`${caseName}: fresh session id must be 32 characters, got ${String(actual)}`);
    }
    if (actual === input.session_id) {
      throw new Error(`${caseName}: fresh session id must differ from old session id`);
    }
  } else if (kind === "run") {
    assertDeepEqual(actual, response, `${caseName}: run`);
  } else if (expected.kind || expected.tool || expected.question) {
    assertObjectSubset(actual, expected, `${caseName}: pending request`);
  } else if (kind) {
    throw new Error(`${caseName}: unknown expected result kind ${kind}`);
  }
}

export type CaseStatus = "passed" | "failed" | "skipped";

export interface CaseResult {
  side: Side;
  group: string;
  name: string;
  tier: ConformanceTier;
  status: CaseStatus;
  message?: string;
}

export interface RunnerOptions {
  side?: Side | "all";
  tier?: ConformanceTier | "all";
  /** Declared G1 skips, keyed by `${side}:${group}:${caseName}`. G0 skips are rejected. */
  declaredSkips?: Record<string, string>;
}

export class ConformanceRunner {
  readonly results: CaseResult[] = [];
  readonly side: Side | "all";
  readonly tier: ConformanceTier | "all";
  private readonly declaredSkips: Record<string, string>;

  constructor(options: RunnerOptions = {}) {
    this.side = options.side ?? "all";
    this.tier = options.tier ?? "all";
    this.declaredSkips = options.declaredSkips ?? {};
  }

  shouldRun(side: Side, tier: ConformanceTier): boolean {
    if (this.side !== "all" && this.side !== side) return false;
    if (this.tier !== "all" && this.tier !== tier) return false;
    return true;
  }

  pass(side: Side, group: string, name: string, tier: ConformanceTier): void {
    this.results.push({ side, group, name, tier, status: "passed" });
  }

  fail(side: Side, group: string, name: string, tier: ConformanceTier, error: unknown): void {
    this.results.push({
      side,
      group,
      name,
      tier,
      status: "failed",
      message: error instanceof Error ? error.message : String(error),
    });
  }

  skip(side: Side, group: string, name: string, tier: ConformanceTier): void {
    const key = `${side}:${group}:${name}`;
    if (tier === "G0") {
      throw new Error(`G0 conformance case cannot be skipped: ${key}`);
    }
    if (!(key in this.declaredSkips)) {
      throw new Error(`G1 conformance case must be declared in README before skipping: ${key}`);
    }
    this.results.push({
      side,
      group,
      name,
      tier,
      status: "skipped",
      message: this.declaredSkips[key],
    });
  }

  async runCase(
    side: Side,
    group: string,
    name: string,
    tier: ConformanceTier,
    body: () => void | Promise<void>,
  ): Promise<void> {
    if (!this.shouldRun(side, tier)) return;
    try {
      await body();
      this.pass(side, group, name, tier);
    } catch (error) {
      this.fail(side, group, name, tier, error);
    }
  }

  summary(): { passed: number; failed: number; skipped: number; total: number } {
    const passed = this.results.filter((item) => item.status === "passed").length;
    const failed = this.results.filter((item) => item.status === "failed").length;
    const skipped = this.results.filter((item) => item.status === "skipped").length;
    return { passed, failed, skipped, total: this.results.length };
  }

  format(): string {
    const lines: string[] = [];
    for (const item of this.results) {
      const marker = item.status === "passed" ? "PASS" : item.status === "failed" ? "FAIL" : "SKIP";
      const detail = item.message ? ` - ${item.message}` : "";
      lines.push(`[${marker}] ${item.side}/${item.tier} ${item.group}:${item.name}${detail}`);
    }
    const counts = this.summary();
    lines.push(
      `conformance summary: passed=${counts.passed} failed=${counts.failed} skipped=${counts.skipped} total=${counts.total}`,
    );
    return lines.join("\n");
  }
}

export interface ParsedCliArgs {
  help: boolean;
  side: Side | "all";
  tier: ConformanceTier | "all";
}

export function parseConformanceArgs(argv: string[]): ParsedCliArgs {
  const parsed: ParsedCliArgs = { help: false, side: "all", tier: "all" };
  for (let index = 0; index < argv.length; index += 1) {
    const arg = argv[index];
    if (arg === "--help" || arg === "-h") {
      parsed.help = true;
      continue;
    }
    if (arg === "--side") {
      const value = argv[++index];
      if (value !== "app" && value !== "runtime" && value !== "all") {
        throw new Error(`--side expects app|runtime|all, got ${String(value)}`);
      }
      parsed.side = value;
      continue;
    }
    if (arg === "--tier") {
      const value = argv[++index];
      if (value !== "G0" && value !== "G1" && value !== "all") {
        throw new Error(`--tier expects G0|G1|all, got ${String(value)}`);
      }
      parsed.tier = value;
      continue;
    }
    throw new Error(`unknown conformance argument: ${String(arg)}`);
  }
  return parsed;
}

export const CONFORMANCE_HELP = `Usage: levier-conformance [--side app|runtime|all] [--tier G0|G1|all] [--help]

Runs the language-neutral SDK conformance fixtures from contracts/sdk/conformance.
Defaults: side=all, tier=all (G0 + G1).`;
