import { readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

export type ConformanceTier = "G0" | "G1";

export interface MessageCase {
  name: string;
  prompt?: string | null;
  messages?: unknown;
  expect_input?: unknown[];
  expect_error?: string;
}

export interface CapabilityCase {
  name: string;
  declared: string[];
  operation: string;
  expect_error: string | null;
}

export interface ContextOperationCase {
  name: string;
  operation: string;
  input: Record<string, unknown>;
  response?: Record<string, unknown>;
  status?: number;
  expect: Record<string, unknown>;
}

export interface FixtureDocument<T> {
  version: string;
  tier?: ConformanceTier;
  description?: string;
  cases: T[];
}

export interface ConformanceFixtures {
  messages: FixtureDocument<MessageCase>;
  capabilities: FixtureDocument<CapabilityCase>;
  contextOperations: FixtureDocument<ContextOperationCase>;
}

const here = path.dirname(fileURLToPath(import.meta.url));
export const REPO_ROOT = path.resolve(here, "../../../..");
const conformanceDir = path.join(REPO_ROOT, "contracts", "sdk", "conformance");

function loadJson<T>(file: string): T {
  return JSON.parse(readFileSync(file, "utf8")) as T;
}

export function loadConformanceFixtures(): ConformanceFixtures {
  return {
    messages: loadJson<FixtureDocument<MessageCase>>(path.join(conformanceDir, "messages.json")),
    capabilities: loadJson<FixtureDocument<CapabilityCase>>(
      path.join(conformanceDir, "capabilities.json"),
    ),
    contextOperations: loadJson<FixtureDocument<ContextOperationCase>>(
      path.join(conformanceDir, "context_operations.json"),
    ),
  };
}

/** Context operations except run.submit are G1 per contracts/sdk/conformance/README.md. */
export function tierForContextCase(testCase: ContextOperationCase): ConformanceTier {
  return testCase.operation === "run.submit" ? "G0" : "G1";
}

export function loadAppWsSchema(): Record<string, unknown> {
  return loadJson<Record<string, unknown>>(
    path.join(REPO_ROOT, "contracts", "app-ws.schema.json"),
  );
}

export function loadEnvelopesFixture(): { messages: Record<string, unknown>[] } {
  return loadJson<{ messages: Record<string, unknown>[] }>(
    path.join(REPO_ROOT, "tests", "contract", "envelopes.json"),
  );
}
