/** Human-in-the-loop ask_human helper and pause signal. */
import type { RunContext } from "./context.js";
import { SuspendRun } from "./suspend.js";

export { SuspendRun };
export type { SuspendKind, SuspendRunOptions } from "./suspend.js";

export const ASK_HUMAN_TOOL = "ask_human";

export const ASK_HUMAN_DESCRIPTION =
  "Ask a person for information or a decision you cannot make yourself. " +
  "Use it when the answer changes what you do next, not to confirm obvious " +
  "things. The run pauses until someone replies, and their reply is returned " +
  "as this tool's result.";

export const ASK_HUMAN_SCHEMA: Record<string, unknown> = {
  type: "object",
  properties: {
    question: {
      type: "string",
      description: "What you need from the person. Keep it specific.",
    },
    options: {
      type: "array",
      items: { type: "string" },
      description: "Optional list of acceptable answers.",
    },
  },
  required: ["question"],
};

export function askHuman(arguments_?: Record<string, unknown>): never {
  if (arguments_ === null || arguments_ === undefined || typeof arguments_ !== "object" || Array.isArray(arguments_)) {
    throw new TypeError("ask_human arguments must be a JSON object");
  }
  const question = arguments_.question;
  if (typeof question !== "string" || !question.trim()) {
    throw new TypeError("ask_human requires a non-empty string question");
  }
  if (Object.hasOwn(arguments_, "options") && arguments_.options !== undefined) {
    const options = arguments_.options;
    if (!Array.isArray(options) || options.some((item) => typeof item !== "string")) {
      throw new TypeError("ask_human options must be an array of strings");
    }
  }
  throw new SuspendRun({ kind: "answer" });
}

export interface RegisterAskHumanOptions {
  name?: string;
  description?: string;
  schema?: Record<string, unknown> | null;
}

export function registerAskHuman(
  ctx: RunContext,
  options: RegisterAskHumanOptions = {},
): void {
  const name = options.name ?? ASK_HUMAN_TOOL;
  const existing =
    typeof ctx.runtimeTool === "function"
      ? ctx.runtimeTool(name)
      : ctx.tools.find((tool) => tool.name === name && tool.scope === "runtime") ?? null;
  if (existing !== null) return;
  ctx.registerTool(name, askHuman, {
    description: options.description ?? ASK_HUMAN_DESCRIPTION,
    schema: options.schema ?? ASK_HUMAN_SCHEMA,
  });
}

export const ask_human = askHuman;
export const register_ask_human = registerAskHuman;
