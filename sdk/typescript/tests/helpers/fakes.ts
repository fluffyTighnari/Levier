import type { HttpRequest, HttpResponse, HttpTransport, WebSocketLike } from "levier-app";

export class FakeWebSocket implements WebSocketLike {
  readonly url: string;
  readonly sent: Array<Record<string, unknown>> = [];
  onopen: ((event: unknown) => void) | null = null;
  onmessage: ((event: { data?: unknown }) => void) | null = null;
  onerror: ((event: unknown) => void) | null = null;
  onclose: ((event: unknown) => void) | null = null;
  readyState = 0;
  closed = false;
  readonly autoAck: boolean;

  constructor(url: string, options: { autoAck?: boolean; autoOpen?: boolean } = {}) {
    this.url = url;
    this.autoAck = options.autoAck ?? false;
    if (options.autoOpen !== false) {
      queueMicrotask(() => {
        if (this.closed) return;
        this.readyState = 1;
        this.onopen?.({});
      });
    }
  }

  send(data: string): void {
    if (this.closed) throw new Error("WebSocket is closed");
    if (this.readyState !== 1) throw new Error("WebSocket is not open");
    const message = JSON.parse(data) as Record<string, unknown>;
    this.sent.push(message);
    if (this.autoAck && message.type === "hello") {
      queueMicrotask(() => {
        if (!this.closed) {
          this.emit({
            type: "hello_ack",
            protocol: 2,
            connection_id: "conn-auto",
            capabilities: ["tool_call_v2"],
            heartbeat_interval_ms: 20000,
          });
        }
      });
    }
  }

  close(): void {
    if (this.closed) return;
    this.closed = true;
    this.readyState = 3;
    queueMicrotask(() => this.onclose?.({}));
  }

  emit(message: Record<string, unknown>): void {
    if (this.closed) return;
    this.onmessage?.({ data: JSON.stringify(message) });
  }

  emitRaw(data: unknown): void {
    if (!this.closed) this.onmessage?.({ data });
  }

  serverClose(): void {
    if (this.closed) return;
    this.closed = true;
    this.readyState = 3;
    this.onclose?.({});
  }

  failOpen(): void {
    if (this.closed) return;
    this.closed = true;
    this.readyState = 3;
    this.onerror?.({});
  }
}

export class FakeAppHttp implements HttpTransport {
  readonly requests: HttpRequest[] = [];
  routes = new Map<string, (request: HttpRequest) => { status: number; body: unknown }>();

  constructor() {
    this.route("GET", "/api/v1/apps/app-1", () => ({
      status: 200,
      body: { app_id: "app-1", app_name: "demo", status: "active" },
    }));
    this.route("POST", "/api/v1/apps", () => ({ status: 200, body: { app_id: "app-1" } }));
    this.route("POST", "/api/v1/ws-token", () => ({
      status: 200,
      body: { ws_url: "/api/v1/ws", ws_token: "ws-secret-token", expires_in: 60 },
    }));
  }

  route(method: string, path: string, handler: (request: HttpRequest) => { status: number; body: unknown }): this {
    this.routes.set(`${method} ${path}`, handler);
    return this;
  }

  async send(request: HttpRequest): Promise<HttpResponse> {
    this.requests.push(request);
    const url = new URL(request.url);
    const handler = this.routes.get(`${request.method} ${url.pathname}`);
    if (!handler) {
      return {
        status: 404,
        headers: {},
        body: JSON.stringify({ error: { code: "NOT_FOUND", message: "not found", retryable: false } }),
      };
    }
    const response = handler(request);
    return { status: response.status, headers: {}, body: JSON.stringify(response.body) };
  }
}

export async function waitFor(
  predicate: () => boolean,
  timeoutMs = 1000,
  intervalMs = 5,
): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  while (!predicate()) {
    if (Date.now() >= deadline) throw new Error("waitFor timed out");
    await new Promise((resolve) => setTimeout(resolve, intervalMs));
  }
}
