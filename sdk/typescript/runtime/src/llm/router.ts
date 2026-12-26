/** Provider routing by model.provider. */
import {
  LLMError,
  type DeltaCallback,
  type LLMProvider,
  type Message,
  type ModelConfig,
  type ToolSpec,
  LLMResponse,
} from "./base.js";
import { AnthropicProvider } from "./anthropic.js";
import { OpenAICompatibleProvider } from "./openai.js";

export class ProviderRouter {
  anthropic: LLMProvider;
  openai: LLMProvider;

  constructor(options: { anthropic?: LLMProvider; openai?: LLMProvider } = {}) {
    this.anthropic = options.anthropic ?? new AnthropicProvider();
    this.openai = options.openai ?? new OpenAICompatibleProvider();
  }

  async complete(
    messages: Message[],
    tools: ToolSpec[],
    model: ModelConfig,
    options: { on_delta?: DeltaCallback } = {},
  ): Promise<LLMResponse> {
    const provider = String(model.provider ?? "").trim().toLowerCase();
    let target: LLMProvider;
    if (provider === "anthropic") target = this.anthropic;
    else if (provider === "deepseek" || provider === "openai") target = this.openai;
    else {
      throw new LLMError(
        "BAD_REQUEST",
        `unsupported model provider '${model.provider}'`,
        false,
      );
    }
    return target.complete(messages, tools, model, options);
  }
}
