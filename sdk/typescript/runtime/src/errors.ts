/** Canonical Runtime SDK errors. */
import type { ToolResult } from "./types.js";

export interface LevierRuntimeErrorOptions {
  details?: unknown;
  request_id?: string;
}

export class LevierRuntimeError extends Error {
  code = "RUNTIME_ERROR";
  retryable = false;
  details?: unknown;
  request_id?: string;

  constructor(
    message = "",
    code?: string,
    retryable?: boolean,
    options: LevierRuntimeErrorOptions = {},
  ) {
    super(message);
    this.name = new.target.name;
    if (code !== undefined) this.code = code;
    if (retryable !== undefined) this.retryable = retryable;
    if (options.details !== undefined) this.details = options.details;
    if (options.request_id !== undefined) this.request_id = options.request_id;
  }
}

export class InvalidArgumentError extends LevierRuntimeError {
  constructor(message = "invalid argument", options: LevierRuntimeErrorOptions = {}) {
    super(message, "INVALID_ARGUMENT", false, options);
  }
}

export class ConfigError extends LevierRuntimeError {
  constructor(message = "invalid runtime configuration", options: LevierRuntimeErrorOptions = {}) {
    super(message, "CONFIG_ERROR", false, options);
  }
}

export class MissingCredentialError extends ConfigError {
  constructor(message = "missing runtime credential", options: LevierRuntimeErrorOptions = {}) {
    super(message, options);
    this.code = "CREDENTIALS_ERROR";
  }
}

export class RuntimeStartupError extends ConfigError {}

export class TransportError extends LevierRuntimeError {
  constructor(message = "transport error", options: LevierRuntimeErrorOptions = {}) {
    super(message, "TRANSPORT_ERROR", true, options);
  }
}

export class ProtocolError extends LevierRuntimeError {
  constructor(message = "protocol error", options: LevierRuntimeErrorOptions = {}) {
    super(message, "PROTOCOL_ERROR", false, options);
  }
}

export class RuntimeUsageError extends LevierRuntimeError {
  constructor(message = "runtime usage error", options: LevierRuntimeErrorOptions = {}) {
    super(message, "RUNTIME_USAGE", false, options);
  }
}

export class SessionUnavailableError extends LevierRuntimeError {
  constructor(message = "session is unavailable", options: LevierRuntimeErrorOptions = {}) {
    super(message, "SESSION_UNAVAILABLE", false, options);
  }
}

export class SessionStateError extends LevierRuntimeError {
  constructor(message = "session state is invalid", options: LevierRuntimeErrorOptions = {}) {
    super(message, "SESSION_STATE", false, options);
  }
}

export class SessionStoreError extends LevierRuntimeError {
  constructor(message = "session store failed", options: LevierRuntimeErrorOptions = {}) {
    super(message, "SESSION_STORE_ERROR", false, options);
  }
}

export interface ToolCallErrorInit {
  tool_name?: string;
  error_code: string;
  error_message: string;
  retryable?: boolean;
  result?: ToolResult;
}

export class ToolCallError extends Error {
  tool_name: string;
  error_code: string;
  error_message: string;
  retryable: boolean;
  result?: ToolResult;

  constructor(init: ToolCallErrorInit) {
    const prefix = init.tool_name ? `tool '${init.tool_name}' ` : "tool ";
    super(`${prefix}failed: ${init.error_code}: ${init.error_message}`);
    this.name = "ToolCallError";
    this.tool_name = init.tool_name ?? "";
    this.error_code = init.error_code;
    this.error_message = init.error_message;
    this.retryable = init.retryable ?? false;
    this.result = init.result;
  }

  get code(): string {
    return this.error_code;
  }

  static fromResult(result: ToolResult, toolName = ""): ToolCallError {
    return new ToolCallError({
      tool_name: toolName,
      error_code: result.error_code || "TOOL_EXEC_ERROR",
      error_message: result.error_message || "tool call failed",
      retryable: result.retryable,
      result,
    });
  }
}

export class McpRuntimeError extends LevierRuntimeError {
  constructor(
    code: string,
    message: string,
    retryable = false,
    options: LevierRuntimeErrorOptions = {},
  ) {
    super(message, code, retryable, options);
  }
}

export class LLMError extends LevierRuntimeError {
  status?: number;

  constructor(
    code: string,
    message: string,
    retryable = false,
    status?: number,
    options: LevierRuntimeErrorOptions = {},
  ) {
    super(message, code, retryable, options);
    this.status = status;
  }
}
