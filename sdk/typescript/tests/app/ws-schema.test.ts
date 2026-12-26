import { readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import Ajv2020Import from "ajv/dist/2020.js";
import { describe, expect, it } from "vitest";

import { CLIENT_CAPABILITIES, helloMessage } from "levier-app";
import { REPO_ROOT, loadAppWsSchema } from "levier-conformance";

type Validator = ((data: unknown) => boolean) & { errors?: unknown };
type AjvInstance = { compile(schema: object): Validator };
const Ajv2020 = ((Ajv2020Import as unknown as { default?: unknown }).default ??
  Ajv2020Import) as new (options?: Record<string, unknown>) => AjvInstance;

const here = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(here, "../../../..");

function readJson(file: string): unknown {
  return JSON.parse(readFileSync(file, "utf8"));
}

describe("App WebSocket schema and protocol fixtures", () => {
  const schema = loadAppWsSchema();
  const ajv = new Ajv2020({ allErrors: true, strict: false });
  const validate: Validator = ajv.compile(schema as object);

  it("matches the canonical app feature names", () => {
    const capabilities = readJson(
      path.join(REPO_ROOT, "contracts/sdk/capabilities.json"),
    ) as { app_features: { names: string[] } };
    expect(CLIENT_CAPABILITIES).toEqual(capabilities.app_features.names);
  });

  it("accepts hello messages with and without optional fields", () => {
    const tools = [
      { name: "echo", description: "echo", schema: { type: "object" }, timeout_ms: 1000 },
    ];
    const samples = [
      helloMessage(undefined, tools, {}),
      helloMessage(
        { run_id: "run-1", last_attempt: 1, last_seq: 2 },
        tools,
        { LEVIER_RUNNER_ID: "runner-1", LEVIER_SPEC_NAME: "spec-1" },
      ),
    ];
    for (const sample of samples) {
      expect(validate(sample), JSON.stringify(validate.errors)).toBe(true);
    }
    expect(samples[0]!.capabilities).toEqual([
      "tool_call_v2",
      "tool_progress",
      "tool_cancel",
      "idempotent_result",
      "resume_cursor",
    ]);
  });

  it("validates the four Python protocol fixtures and v2 message samples", () => {
    const fixtureDir = path.join(REPO_ROOT, "sdk/python/tests/fixtures");
    const fixtures = [
      "hello.json",
      "local_tool_call.json",
      "local_tool_result_success.json",
      "local_tool_result_error.json",
    ];
    for (const name of fixtures) {
      const sample = readJson(path.join(fixtureDir, name));
      expect(validate(sample), `${name}: ${JSON.stringify(validate.errors)}`).toBe(true);
    }
    const samples = [
      {
        type: "hello_ack",
        protocol: 2,
        connection_id: "c1",
        app_id: "app-1",
        capabilities: ["tool_call_v2"],
        heartbeat_interval_ms: 20000,
      },
      {
        type: "local_tool_progress",
        correlation_id: "m-1",
        invocation_id: "inv-1",
        progress_json: '{"phase":"working"}',
      },
      { type: "cancel", invocation_id: "inv-1", reason: "run cancelled" },
    ];
    for (const sample of samples) {
      expect(validate(sample), JSON.stringify(validate.errors)).toBe(true);
    }
  });
});
