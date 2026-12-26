/** Optional L3 ToolProvider / ToolExecutor adapters. */
import type { RunContext } from "../context.js";
import { ToolResult, ToolSpec, type ToolCall } from "../types.js";

export { ToolResult, ToolSpec };
export type { ToolCall };

export interface ToolProvider {
  open(ctx: RunContext): Promise<readonly ToolSpec[]> | readonly ToolSpec[];
  call(ctx: RunContext, call: ToolCall, timeoutMs: number): Promise<ToolResult>;
  close(ctx: RunContext): Promise<void>;
}

export type ToolExecutor =
  | ((
      ctx: RunContext,
      call: ToolCall,
      timeoutMs: number,
    ) => ToolResult | Promise<ToolResult>)
  | {
      call(
        ctx: RunContext,
        call: ToolCall,
        timeoutMs: number,
      ): ToolResult | Promise<ToolResult>;
    };

function unavailableResult(): ToolResult {
  return new ToolResult({
    ok: false,
    error_code: "TOOL_NOT_AVAILABLE",
    error_message: "tool execution is not wired",
  });
}

export class UnavailableToolExecutor {
  async call(
    _ctx?: RunContext,
    _call?: ToolCall,
    _timeoutMs?: number,
  ): Promise<ToolResult> {
    return unavailableResult();
  }

  execute(
    ctx?: RunContext,
    call?: ToolCall,
    timeoutMs?: number,
  ): Promise<ToolResult> {
    return this.call(ctx, call, timeoutMs);
  }
}

export class UnavailableToolProvider implements ToolProvider {
  async open(_ctx?: RunContext): Promise<readonly ToolSpec[]> {
    return [];
  }

  async call(
    _ctx?: RunContext,
    _call?: ToolCall,
    _timeoutMs?: number,
  ): Promise<ToolResult> {
    return unavailableResult();
  }

  async close(_ctx?: RunContext): Promise<void> {}
}

export class ExecutorToolProvider implements ToolProvider {
  readonly executor: ToolExecutor;

  constructor(executor: ToolExecutor) {
    this.executor = executor;
  }

  async open(_ctx?: RunContext): Promise<readonly ToolSpec[]> {
    return [];
  }

  call(ctx: RunContext, call: ToolCall, timeoutMs: number): Promise<ToolResult> {
    if (typeof this.executor === "function") {
      return Promise.resolve(this.executor(ctx, call, timeoutMs));
    }
    return Promise.resolve(this.executor.call(ctx, call, timeoutMs));
  }

  async close(_ctx?: RunContext): Promise<void> {}
}

export function asToolProvider(value: unknown): ToolProvider {
  if (value === null || value === undefined) return new UnavailableToolProvider();
  if (typeof value === "object") {
    const candidate = value as {
      open?: unknown;
      call?: unknown;
      close?: unknown;
    };
    if (
      typeof candidate.open === "function" &&
      typeof candidate.call === "function" &&
      typeof candidate.close === "function"
    ) {
      return candidate as ToolProvider;
    }
    if (typeof candidate.call === "function") {
      return new ExecutorToolProvider(candidate as { call: ToolExecutor["call"] & object } as never);
    }
  }
  if (typeof value === "function") {
    return new ExecutorToolProvider(value as ToolExecutor);
  }
  return new UnavailableToolProvider();
}

export const as_tool_provider = asToolProvider;
