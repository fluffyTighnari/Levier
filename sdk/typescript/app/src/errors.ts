/**
 * Canonical Levier errors for the TypeScript App SDK.
 *
 * Copyright 2026 The Levier Authors.
 */

export interface LevierErrorOptions {
  code?: string;
  retryable?: boolean;
  details?: unknown;
  request_id?: string;
}

export class LevierError extends Error {
  code = "LEVIER_ERROR";
  retryable = false;
  details?: unknown;
  request_id?: string;

  constructor(message = "", options: LevierErrorOptions = {}) {
    super(message);
    this.name = new.target.name;
    if (options.code !== undefined) this.code = options.code;
    if (options.retryable !== undefined) this.retryable = options.retryable;
    if (options.details !== undefined) this.details = options.details;
    if (options.request_id !== undefined) this.request_id = options.request_id;
  }
}

export interface HTTPErrorOptions {
  request_id?: string;
  details?: unknown;
}

export class HTTPError extends LevierError {
  status: number;
  request_id: string;

  constructor(
    status: number,
    code: string,
    message: string,
    retryable = false,
    options: HTTPErrorOptions = {},
  ) {
    super(message, {
      code,
      retryable,
      details: options.details,
      request_id: options.request_id,
    });
    this.status = status;
    this.request_id = options.request_id ?? "";
  }
}

export class TransportError extends LevierError {
  declare code: string;
  declare retryable: boolean;

  constructor(message = "transport error", options: LevierErrorOptions = {}) {
    super(message, {
      code: options.code ?? "TRANSPORT_ERROR",
      retryable: options.retryable ?? true,
      details: options.details,
      request_id: options.request_id,
    });
  }
}

export class ProtocolError extends LevierError {
  constructor(message = "protocol error", options: LevierErrorOptions = {}) {
    super(message, {
      code: options.code ?? "PROTOCOL_ERROR",
      retryable: options.retryable ?? false,
      details: options.details,
      request_id: options.request_id,
    });
  }
}

export class AppInactiveError extends LevierError {
  constructor(message = "app is not active", options: LevierErrorOptions = {}) {
    super(message, {
      code: options.code ?? "APP_INACTIVE",
      retryable: options.retryable ?? false,
      details: options.details,
      request_id: options.request_id,
    });
  }
}

export class CredentialsError extends LevierError {
  constructor(message = "credentials error", options: LevierErrorOptions = {}) {
    super(message, {
      code: options.code ?? "CREDENTIALS_ERROR",
      retryable: options.retryable ?? false,
      details: options.details,
      request_id: options.request_id,
    });
  }
}

export class ToolExecutionError extends LevierError {
  constructor(
    code: string,
    message: string,
    retryable = false,
    options: Pick<LevierErrorOptions, "details" | "request_id"> = {},
  ) {
    super(message, {
      code,
      retryable,
      details: options.details,
      request_id: options.request_id,
    });
  }
}

export class ToolCancelledError extends ToolExecutionError {
  constructor(message = "tool call was cancelled") {
    super("TOOL_CANCELLED", message, false);
  }
}

export class WaitTimeoutError extends LevierError {
  run_id: string;
  timeout: number;

  constructor(runId: string, timeout: number) {
    super(`run ${runId} did not finish within ${timeout}s`, {
      code: "TRANSPORT_ERROR",
      retryable: true,
    });
    this.run_id = runId;
    this.timeout = timeout;
  }
}

export class InvalidArgumentError extends LevierError {
  constructor(message = "invalid argument") {
    super(message, { code: "INVALID_ARGUMENT", retryable: false });
  }
}
