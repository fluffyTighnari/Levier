import { readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import Ajv2020Import from "ajv/dist/2020.js";
import { describe, expect, it } from "vitest";

import { messageFromProto, messageToProto, ToolSpec } from "levier-runtime";

type Validator = ((data: unknown) => boolean) & { errors?: unknown };
type AjvInstance = {
  compile(schema: object): Validator;
};
const Ajv2020 = ((Ajv2020Import as unknown as { default?: unknown }).default ??
  Ajv2020Import) as new (options?: Record<string, unknown>) => AjvInstance;

const here = path.dirname(fileURLToPath(import.meta.url));
const schemaPath = path.resolve(here, "../../../../contracts/sdk/canonical-models.schema.json");
const schema = JSON.parse(readFileSync(schemaPath, "utf8")) as {
  $schema: string;
  $defs: Record<string, object>;
};

function validator(name: string): Validator {
  const ajv = new Ajv2020({ allErrors: true, strict: false });
  return ajv.compile({
    $schema: schema.$schema,
    $defs: schema.$defs,
    $ref: `#/$defs/${name}`,
  });
}

describe("canonical L1 model schema", () => {
  it("validates Message with tool fields and proto round-trip", () => {
    const validate = validator("Message");
    const message = {
      role: "assistant" as const,
      content: "",
      name: "agent",
      tool_call_id: "call-1",
      tool_calls: [{ call_id: "call-1", name: "lookup", arguments_json: "{}" }],
    };
    expect(validate(message)).toBe(true);
    expect(validate({ ...message, role: "developer" })).toBe(false);
    expect(validate({ ...message, content: undefined })).toBe(false);
    expect(validate({ ...message, tool_calls: [{ call_id: "call-1" }] })).toBe(false);

    const proto = messageToProto(messageFromProto(messageToProto(message)));
    expect(messageFromProto(proto)).toEqual(message);
  });

  it("validates ToolSpec timeout semantics, Error request_id, Credentials, RunRef and Checkpoint", () => {
    const validateSpec = validator("ToolSpec");
    expect(validateSpec({ name: "lookup", input_schema: {}, timeout_ms: 0 })).toBe(true);
    expect(validateSpec({ name: "", input_schema: {} })).toBe(false);
    expect(
      validateSpec(ToolSpec.fromManifest({
        name: "lookup",
        description: "",
        input_schema_json: "{}",
        scope: 0,
        approval: 0,
        timeout_ms: "1500",
      })),
    ).toBe(true);

    expect(validator("Error")({
      code: "INVALID_ARGUMENT",
      message: "bad",
      retryable: false,
      details: {},
      request_id: "req-1",
    })).toBe(true);
    expect(validator("Credentials")({
      app_id: "app-1",
      app_name: "demo",
      api_key: "secret",
      server: "http://127.0.0.1:3520",
    })).toBe(true);
    const validateRunRef = validator("RunRef");
    expect(validateRunRef({ run_id: "run-1", status: "completed", attempt: 1 })).toBe(true);
    expect(validateRunRef({ run_id: "run-1", status: "queued" })).toBe(true);
    expect(validateRunRef({ run_id: "run-1", status: "unknown" })).toBe(false);
    expect(validator("Checkpoint")({
      session_id: "s1",
      event_seq_watermark: 3,
      state: "AQID",
    })).toBe(true);
  });
});
