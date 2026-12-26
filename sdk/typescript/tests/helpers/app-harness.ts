import { Credentials, LevierApp, Secret } from "levier-app";
import { FakeAppHttp, FakeWebSocket, waitFor } from "./fakes.js";

export function testCredentials(): Credentials {
  return new Credentials({
    app_id: "app-1",
    app_name: "demo",
    api_key: new Secret("mw_secret"),
    server: "http://levier:3520",
  });
}

export function createTestApp(options: {
  autoAck?: boolean;
  onEvent?: (message: Record<string, unknown>) => void;
} = {}) {
  const http = new FakeAppHttp();
  const sockets: FakeWebSocket[] = [];
  const app = new LevierApp(testCredentials(), {
    environ: {},
    transport: http,
    webSocketFactory: (url) => {
      const ws = new FakeWebSocket(url, { autoAck: options.autoAck });
      sockets.push(ws);
      return ws;
    },
    onEvent: options.onEvent,
    logger: {},
  });
  return { app, http, sockets };
}

export async function startAndConnect(
  app: LevierApp,
  sockets: FakeWebSocket[],
  options: { pingInterval?: number; reconnectInitial?: number; maxCalls?: number } = {},
) {
  const servePromise = app.serve({
    handleSignals: false,
    pingInterval: options.pingInterval ?? 5,
    reconnectInitial: options.reconnectInitial ?? 0.001,
    reconnectMax: 0.002,
    maxCalls: options.maxCalls ?? 0,
  });
  await waitFor(() => sockets.length === 1 && sockets[0]!.sent.some((m) => m.type === "hello"));
  const ws = sockets[0]!;
  ws.emit({
    type: "hello_ack",
    protocol: 2,
    connection_id: "conn-1",
    capabilities: ["tool_call_v2"],
    heartbeat_interval_ms: 20000,
  });
  await waitFor(() => app.connectionId === "conn-1");
  return { ws, servePromise };
}
