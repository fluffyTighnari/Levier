import type { ErrorEnvelope } from "./types";
import { t } from "../i18n";


export class ApiError extends Error {
  readonly status: number;
  readonly code?: string;
  readonly requestId?: string;

  constructor(message: string, status: number, code?: string, requestId?: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
    this.requestId = requestId;
  }
}

export async function getJSON<T>(path: string, signal?: AbortSignal): Promise<T> {
  const response = await fetch(path, {
    method: "GET",
    headers: { Accept: "application/json" },
    credentials: "same-origin",
    signal
  });
  const text = await response.text();
  let body: unknown = undefined;
  if (text) {
    try {
      body = JSON.parse(text);
    } catch {
      body = undefined;
    }
  }
  if (!response.ok) {
    const envelope = body as ErrorEnvelope | undefined;
    throw new ApiError(
      envelope?.error?.message ?? t("请求失败（HTTP {0}）", [response.status]),
      response.status,
      envelope?.error?.code,
      envelope?.error?.request_id
    );
  }
  return body as T;
}

export async function getText(path: string, signal?: AbortSignal): Promise<string> {
  const response = await fetch(path, {
    method: "GET",
    headers: { Accept: "text/plain" },
    credentials: "same-origin",
    signal
  });
  const text = await response.text();
  if (!response.ok) {
    throw new ApiError(t("请求失败（HTTP {0}）", [response.status]), response.status);
  }
  return text;
}

async function sendJSON<T>(
  method: "POST" | "PUT" | "PATCH" | "DELETE",
  path: string,
  body?: unknown,
  signal?: AbortSignal
): Promise<T> {
  const response = await fetch(path, {
    method,
    headers: {
      Accept: "application/json",
      ...(body === undefined ? {} : { "Content-Type": "application/json" })
    },
    credentials: "same-origin",
    body: body === undefined ? undefined : JSON.stringify(body),
    signal
  });
  const text = await response.text();
  let payload: unknown = undefined;
  if (text) {
    try {
      payload = JSON.parse(text);
    } catch {
      payload = undefined;
    }
  }
  if (!response.ok) {
    const envelope = payload as ErrorEnvelope | undefined;
    throw new ApiError(
      envelope?.error?.message ?? t("请求失败（HTTP {0}）", [response.status]),
      response.status,
      envelope?.error?.code,
      envelope?.error?.request_id
    );
  }
  return payload as T;
}

export function postJSON<T>(path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  return sendJSON<T>("POST", path, body, signal);
}

export function putJSON<T>(path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  return sendJSON<T>("PUT", path, body, signal);
}

export function patchJSON<T>(path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  return sendJSON<T>("PATCH", path, body, signal);
}

export function deleteJSON<T>(path: string, signal?: AbortSignal): Promise<T> {
  return sendJSON<T>("DELETE", path, undefined, signal);
}

export function queryString(params: Record<string, string | number | undefined | null>): string {
  const search = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === null || value === "") {
      continue;
    }
    search.set(key, String(value));
  }
  const encoded = search.toString();
  return encoded ? `?${encoded}` : "";
}

export function isAbortError(error: unknown): boolean {
  return error instanceof DOMException && error.name === "AbortError";
}
