/** Shared LLM provider contract and response model. */
import { LLMError } from "../errors.js";
import type { Message, ModelConfig, ToolCall, ToolSpec } from "../types.js";

export { LLMError };
export type { Message, ModelConfig, ToolCall, ToolSpec };

export type DeltaCallback = (text: string) => void | Promise<void>;

export interface LLMResponseInit {
  content?: string;
  tool_calls?: ToolCall[];
  usage?: Record<string, number>;
  model?: string;
}

export class LLMResponse {
  content: string;
  tool_calls: ToolCall[];
  usage: Record<string, number>;
  model: string;

  constructor(init: LLMResponseInit = {}) {
    this.content = init.content ?? "";
    this.tool_calls = [...(init.tool_calls ?? [])];
    this.usage = { ...(init.usage ?? {}) };
    this.model = init.model ?? "";
  }

  get hasOutput(): boolean {
    return Boolean(this.content || this.tool_calls.length > 0);
  }
}

export interface LLMProvider {
  complete(
    messages: Message[],
    tools: ToolSpec[],
    model: ModelConfig,
    options?: { on_delta?: DeltaCallback },
  ): Promise<LLMResponse>;
}
