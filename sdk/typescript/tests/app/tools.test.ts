import { existsSync } from "node:fs";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

import { describe, expect, it } from "vitest";

import { App, Credentials, InvalidArgumentError, Secret, Tool, schemaFromFunction, tool } from "levier-app";

describe("App high-level Tool and schema inference", () => {
  it("infers parameters/defaults from JS function source and supports explicit overrides", () => {
    const sourceFn = function lookup(
      query: unknown,
      limit = 10,
      verbose = false,
      tags: unknown[] = [],
    ) {
      return null;
    };
    const schema = schemaFromFunction(sourceFn as unknown as (args: Record<string, unknown>) => unknown);
    expect(schema).toEqual({
      type: "object",
      properties: {
        query: {},
        limit: { type: "integer", default: 10 },
        verbose: { type: "boolean", default: false },
        tags: { type: "array" },
      },
      additionalProperties: false,
      required: ["query"],
    });

    const handler = (args: Record<string, unknown>) => ({ ...args });
    const value = tool(handler, {
      name: "lookup",
      description: "Lookup things",
      timeout_ms: 2500,
      schema: {
        type: "object",
        properties: { query: { type: "string" } },
        required: ["query"],
      },
    });
    expect(value).toBeInstanceOf(Tool);
    expect(value).toMatchObject({
      name: "lookup",
      description: "Lookup things",
      timeout_ms: 2500,
      execution: "inline",
    });
    expect(value.schema).toEqual({
      type: "object",
      properties: { query: { type: "string" } },
      required: ["query"],
    });
    expect(value.invoke({ query: "x", limit: 2, verbose: true, tags: [] })).toEqual({
      query: "x",
      limit: 2,
      verbose: true,
      tags: [],
    });
  });

  it("supports tool overloads and rejects invalid definitions", () => {
    const named = tool("named")((args) => args);
    expect(named.name).toBe("named");
    const direct = tool("direct", (args) => args, { description: "direct" });
    expect(direct).toMatchObject({ name: "direct", description: "direct" });
    expect(() => tool(() => ({}))).toThrow(InvalidArgumentError);
    expect(() => tool("bad name", () => ({}))).toThrow(InvalidArgumentError);
    expect(() => tool(() => ({}), { timeout_ms: 0 })).toThrow(InvalidArgumentError);
    expect(() =>
      tool(() => ({}), { schema: { value: Number.NaN } as unknown as Record<string, unknown> }),
    ).toThrow(InvalidArgumentError);
    expect(() =>
      tool(() => ({}), { execution: "bad" as unknown as "inline" }),
    ).toThrow(InvalidArgumentError);
  });

  it("covers string/number defaults, enums, optional/required and unsupported inference", () => {
    const sourceFn = function sample(
      name = "world",
      ratio = 0.5,
      count: number,
      options: { mode: string } = { mode: "x" },
      ...rest: unknown[]
    ) {
      return null;
    };
    const inferred = schemaFromFunction(
      sourceFn as unknown as (args: Record<string, unknown>) => unknown,
    );
    expect(inferred).toEqual({
      type: "object",
      properties: {
        name: { type: "string", default: "world" },
        ratio: { type: "number", default: 0.5 },
        count: {},
        options: { type: "object" },
      },
      additionalProperties: false,
      required: ["count"],
    });
    const destructured = function destructured({ a = 1 } = {}) {
      return a;
    };
    expect(
      schemaFromFunction(destructured as unknown as (args: Record<string, unknown>) => unknown),
    ).toEqual({
      type: "object",
      properties: {},
      additionalProperties: false,
    });
    const enumTool = tool(
      (args) => args,
      {
        name: "enumtool",
        schema: {
          type: "object",
          properties: { mode: { type: "string", enum: ["fast", "slow"] } },
          required: ["mode"],
          additionalProperties: false,
        },
      },
    );
    expect(enumTool.schema).toMatchObject({
      properties: { mode: { enum: ["fast", "slow"] } },
      required: ["mode"],
    });

    const app = new App({
      credentials: new Credentials({
        app_id: "app-1",
        app_name: "demo",
        api_key: new Secret("mw_secret"),
        server: "http://levier:3520",
      }),
      environ: {},
      logger: {},
    });
    app.tool("dup")((args) => args);
    expect(() => app.tool("dup", (args) => args)).toThrow(/already registered/);
  });

  it("reads JSDoc from the function header when present and lets explicit description override it", () => {
    const documented = function /** Lookup first line. */ lookup(args: Record<string, unknown>) {
      return args;
    };
    const inferred = tool(documented as unknown as (args: Record<string, unknown>) => unknown);
    expect(inferred.description).toBe("Lookup first line.");
    const overridden = tool(
      documented as unknown as (args: Record<string, unknown>) => unknown,
      { description: "Explicit description" },
    );
    expect(overridden.description).toBe("Explicit description");
  });

  it("exposes schema inference through the built dist artifact", async () => {
    const here = path.dirname(fileURLToPath(import.meta.url));
    const dist = path.resolve(here, "../../app/dist/index.js");
    expect(existsSync(dist)).toBe(true);
    const built = (await import(pathToFileURL(dist).href)) as {
      schemaFromFunction: (handler: (args: Record<string, unknown>) => unknown) => unknown;
    };
    const builtSchema = built.schemaFromFunction(function builtLookup(query: unknown, limit = 3) {
      return query;
    } as unknown as (args: Record<string, unknown>) => unknown);
    expect(builtSchema).toMatchObject({
      type: "object",
      properties: { query: {}, limit: { type: "integer", default: 3 } },
      required: ["query"],
    });
  });
});
