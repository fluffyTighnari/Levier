/** High-level Tool object and lightweight JSON Schema inference for TypeScript Apps. */
import { InvalidArgumentError } from "./errors.js";
import { strictJsonStringify } from "./http.js";
import type {
  ToolExecutionMode,
  ToolHandler,
  ToolSpec as LowLevelToolSpec,
} from "./app.js";

export type { ToolExecutionMode, ToolHandler, ToolSpec } from "./app.js";

export interface ToolDefinitionOptions {
  name?: string;
  description?: string;
  schema?: Record<string, unknown>;
  timeout_ms?: number;
  execution?: ToolExecutionMode;
}

export interface ToolInit extends ToolDefinitionOptions {
  handler: ToolHandler;
}

function splitTopLevel(value: string): string[] {
  const parts: string[] = [];
  let current = "";
  let depth = 0;
  let quote = "";
  for (let index = 0; index < value.length; index += 1) {
    const char = value[index]!;
    if (quote) {
      current += char;
      if (char === quote && value[index - 1] !== "\\") quote = "";
      continue;
    }
    if (char === '"' || char === "'" || char === "`") {
      quote = char;
      current += char;
      continue;
    }
    if (char === "(" || char === "[" || char === "{" || char === "<") depth += 1;
    if (char === ")" || char === "]" || char === "}" || char === ">") depth -= 1;
    if (char === "," && depth === 0) {
      parts.push(current);
      current = "";
    } else {
      current += char;
    }
  }
  if (current.trim()) parts.push(current);
  return parts;
}

function findTopLevel(value: string, needle: string): number {
  let depth = 0;
  let quote = "";
  for (let index = 0; index < value.length; index += 1) {
    const char = value[index]!;
    if (quote) {
      if (char === quote && value[index - 1] !== "\\") quote = "";
      continue;
    }
    if (char === '"' || char === "'" || char === "`") {
      quote = char;
      continue;
    }
    if (char === "(" || char === "[" || char === "{" || char === "<") depth += 1;
    if (char === ")" || char === "]" || char === "}" || char === ">") depth -= 1;
    if (char === needle && depth === 0) return index;
  }
  return -1;
}

function inferLiteralSchema(raw: string): { schema: Record<string, unknown>; value?: unknown } {
  const text = raw.trim();
  if ((text.startsWith('"') && text.endsWith('"')) || (text.startsWith("'") && text.endsWith("'"))) {
    let value: string;
    if (text.startsWith('"')) {
      try {
        value = JSON.parse(text) as string;
      } catch {
        value = text.slice(1, -1);
      }
    } else {
      value = text.slice(1, -1).replace(/\\'/g, "'");
    }
    return { schema: { type: "string", default: value }, value };
  }
  if (text === "true" || text === "false") {
    const value = text === "true";
    return { schema: { type: "boolean", default: value }, value };
  }
  if (/^-?\d+$/.test(text)) {
    const value = Number(text);
    return { schema: { type: "integer", default: value }, value };
  }
  if (/^-?(?:\d+\.\d*|\.\d+|\d+e[+-]?\d+)$/i.test(text)) {
    const value = Number(text);
    return { schema: { type: "number", default: value }, value };
  }
  if (text.startsWith("[")) return { schema: { type: "array" } };
  if (text.startsWith("{")) return { schema: { type: "object" } };
  return { schema: {} };
}

/** Best-effort JSON Schema inference from runtime JS function source/defaults. */
export function schemaFromFunction(handler: ToolHandler): Record<string, unknown> {
  const source = Function.prototype.toString.call(handler).trim();
  let parametersText = "";
  const singleArrow = /^(?:async\s*)?([A-Za-z_$][\w$]*)\s*=>/.exec(source);
  if (singleArrow) {
    parametersText = singleArrow[1]!;
  } else {
    const match = /^[^(]*\(([\s\S]*?)\)/.exec(source);
    if (match) parametersText = match[1] ?? "";
  }
  const properties: Record<string, unknown> = {};
  const required: string[] = [];
  if (parametersText.trim()) {
    for (const rawParameter of splitTopLevel(parametersText)) {
      const token = rawParameter.trim();
      if (!token || token.startsWith("...")) continue;
      const equalsIndex = findTopLevel(token, "=");
      let left = (equalsIndex >= 0 ? token.slice(0, equalsIndex) : token).trim();
      const defaultValue = equalsIndex >= 0 ? token.slice(equalsIndex + 1).trim() : undefined;
      const colonIndex = findTopLevel(left, ":");
      if (colonIndex >= 0) left = left.slice(0, colonIndex).trim();
      if (!/^[A-Za-z_$][\w$]*$/.test(left)) continue;
      let field: Record<string, unknown> = {};
      if (defaultValue !== undefined) {
        field = { ...inferLiteralSchema(defaultValue).schema };
      }
      properties[left] = field;
      if (defaultValue === undefined) required.push(left);
    }
  }
  const schema: Record<string, unknown> = {
    type: "object",
    properties,
    additionalProperties: false,
  };
  if (required.length > 0) schema.required = required;
  return schema;
}

function inferDescription(handler: ToolHandler): string {
  const source = Function.prototype.toString.call(handler);
  const bodyStart = source.indexOf("{");
  const header = bodyStart >= 0 ? source.slice(0, bodyStart) : source;
  const doc = /\/\*\*?([\s\S]*?)\*\//.exec(header)?.[1] ?? "";
  if (!doc) return "";
  const lines = doc
    .split(/\r?\n/)
    .map((line) => line.replace(/^\s*\*\s?/, "").trim())
    .filter(Boolean);
  return lines[0] ?? "";
}

export class Tool {
  readonly name: string;
  readonly handler: ToolHandler;
  readonly description: string;
  readonly schema: Record<string, unknown>;
  readonly timeout_ms: number;
  readonly execution: ToolExecutionMode;

  constructor(init: ToolInit) {
    if (typeof init.handler !== "function") {
      throw new InvalidArgumentError("tool handler must be a function");
    }
    const rawName = (init.name ?? init.handler.name ?? "").trim();
    if (!rawName) throw new InvalidArgumentError("tool name is required");
    if (/\s/.test(rawName)) throw new InvalidArgumentError("tool name must not contain spaces");
    const timeout = init.timeout_ms ?? 10000;
    if (!Number.isInteger(timeout) || timeout <= 0) {
      throw new InvalidArgumentError("tool timeout_ms must be positive");
    }
    const execution = init.execution ?? "inline";
    if (execution !== "inline" && execution !== "worker") {
      throw new InvalidArgumentError("tool execution must be 'inline' or 'worker'");
    }
    const schema = init.schema ?? schemaFromFunction(init.handler);
    if (schema === null || typeof schema !== "object" || Array.isArray(schema)) {
      throw new InvalidArgumentError("tool schema must be a mapping");
    }
    try {
      strictJsonStringify(schema);
    } catch (error) {
      throw new InvalidArgumentError(
        `tool schema must be valid JSON: ${error instanceof Error ? error.message : String(error)}`,
      );
    }
    this.name = rawName;
    this.handler = init.handler;
    this.description = init.description ?? inferDescription(init.handler);
    this.schema = { ...schema };
    this.timeout_ms = timeout;
    this.execution = execution;
  }

  invoke(arguments_: Record<string, unknown> = {}): unknown | Promise<unknown> {
    return this.handler({ ...arguments_ });
  }
}

export function tool(handler: ToolHandler, options?: ToolDefinitionOptions): Tool;
export function tool(
  name: string,
  handler: ToolHandler,
  options?: ToolDefinitionOptions,
): Tool;
export function tool(
  name: string,
  options?: ToolDefinitionOptions,
): (handler: ToolHandler) => Tool;
export function tool(
  first: string | ToolHandler,
  second?: ToolHandler | ToolDefinitionOptions,
  third?: ToolDefinitionOptions,
): Tool | ((handler: ToolHandler) => Tool) {
  if (typeof first === "function") {
    const options = (second as ToolDefinitionOptions | undefined) ?? {};
    return new Tool({ ...options, name: options.name ?? first.name, handler: first });
  }
  if (typeof first === "string") {
    if (typeof second === "function") {
      return new Tool({ ...(third ?? {}), name: first, handler: second });
    }
    const options = (second as ToolDefinitionOptions | undefined) ?? {};
    return (handler: ToolHandler) => new Tool({ ...options, name: options.name ?? first, handler });
  }
  throw new InvalidArgumentError("tool() expects a function, a name, or options");
}

export type { LowLevelToolSpec };
