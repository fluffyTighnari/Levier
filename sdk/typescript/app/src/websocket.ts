/**
 * App Bridge WebSocket helpers for Node's built-in WebSocket.
 *
 * Copyright 2026 The Levier Authors.
 */
import { ProtocolError } from "./errors.js";

export interface WebSocketLike {
  send(data: string): void;
  close(code?: number, reason?: string): void;
  onopen: ((event: unknown) => void) | null;
  onmessage: ((event: { data?: unknown }) => void) | null;
  onerror: ((event: unknown) => void) | null;
  onclose: ((event: unknown) => void) | null;
  readyState?: number;
}

export type WebSocketFactory = (url: string) => WebSocketLike;

export function websocketUrl(
  baseUrl: string,
  wsPath: string,
  appId: string,
  token: string,
): string {
  const base = new URL(baseUrl);
  let scheme = base.protocol === "https:" || base.protocol === "wss:" ? "wss" : "ws";
  let host = base.host;
  let path = wsPath || "/";
  let query = "";
  if (wsPath.startsWith("ws://") || wsPath.startsWith("wss://")) {
    const target = new URL(wsPath);
    scheme = target.protocol === "wss:" ? "wss" : "ws";
    host = target.host;
    path = target.pathname || "/";
    query = target.search ? target.search.slice(1) : "";
  } else if (wsPath.includes("?")) {
    const index = wsPath.indexOf("?");
    path = wsPath.slice(0, index);
    query = wsPath.slice(index + 1);
  }
  const params = new URLSearchParams(query);
  params.set("app_id", appId);
  params.set("token", token);
  return `${scheme}://${host}${path}?${params.toString()}`;
}

export function defaultWebSocketFactory(url: string): WebSocketLike {
  const Impl = (globalThis as { WebSocket?: new (target: string) => unknown }).WebSocket;
  if (!Impl) {
    throw new ProtocolError("global WebSocket is unavailable; Node.js >= 22 is required");
  }
  return new Impl(url) as WebSocketLike;
}

export function createWebSocket(
  factory: WebSocketFactory,
  url: string,
  timeoutSeconds = 5.0,
): Promise<WebSocketLike> {
  return new Promise((resolve, reject) => {
    let settled = false;
    let ws: WebSocketLike;
    try {
      ws = factory(url);
    } catch (error) {
      reject(error instanceof Error ? error : new ProtocolError(String(error)));
      return;
    }
    const timer = setTimeout(() => {
      if (settled) return;
      settled = true;
      try {
        ws.close();
      } catch {
        // ignore
      }
      reject(new ProtocolError(`WebSocket connect timeout after ${timeoutSeconds}s`));
    }, timeoutSeconds * 1000);
    ws.onopen = () => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      resolve(ws);
    };
    ws.onerror = () => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      reject(new ProtocolError("WebSocket connection failed"));
    };
    ws.onclose = () => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      reject(new ProtocolError("WebSocket closed during connect"));
    };
  });
}
