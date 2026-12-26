import { describe, expect, it } from "vitest";

import { ProtocolError, createWebSocket, websocketUrl } from "levier-app";
import { FakeWebSocket, waitFor } from "../helpers/fakes.js";

describe("App WebSocket helpers", () => {
  it("builds websocket URLs from relative, absolute and secure inputs", () => {
    expect(websocketUrl("http://127.0.0.1:3520", "/api/v1/ws", "app 1", "a/b")).toBe(
      "ws://127.0.0.1:3520/api/v1/ws?app_id=app+1&token=a%2Fb",
    );
    expect(websocketUrl("https://levier.test", "wss://ws.test/socket?x=1", "app-1", "tok")).toBe(
      "wss://ws.test/socket?x=1&app_id=app-1&token=tok",
    );
    expect(websocketUrl("http://127.0.0.1:3520", "/ws?existing=1", "app-1", "tok")).toBe(
      "ws://127.0.0.1:3520/ws?existing=1&app_id=app-1&token=tok",
    );
    expect(websocketUrl("https://levier.test/base", "/api/v1/ws", "app-1", "tok")).toBe(
      "wss://levier.test/api/v1/ws?app_id=app-1&token=tok",
    );
    expect(websocketUrl("ws://127.0.0.1:3520", "/ws", "app-1", "tok")).toBe(
      "ws://127.0.0.1:3520/ws?app_id=app-1&token=tok",
    );
    expect(websocketUrl("http://127.0.0.1:3520", "ws://plain.test/ws", "app-1", "tok")).toBe(
      "ws://plain.test/ws?app_id=app-1&token=tok",
    );
  });

  it("resolves createWebSocket open, error, close and timeout paths", async () => {
    const opened = await createWebSocket((url) => new FakeWebSocket(url), "ws://fine");
    expect(opened.readyState).toBe(1);
    opened.close();

    await expect(
      createWebSocket((url) => {
        const ws = new FakeWebSocket(url, { autoOpen: false });
        queueMicrotask(() => ws.failOpen());
        return ws;
      }, "ws://fail"),
    ).rejects.toMatchObject({ code: "PROTOCOL_ERROR" });

    await expect(
      createWebSocket((url) => {
        const ws = new FakeWebSocket(url, { autoOpen: false });
        queueMicrotask(() => ws.serverClose());
        return ws;
      }, "ws://closed"),
    ).rejects.toMatchObject({ code: "PROTOCOL_ERROR" });

    await expect(
      createWebSocket((url) => new FakeWebSocket(url, { autoOpen: false }), "ws://never", 0.01),
    ).rejects.toMatchObject({ code: "PROTOCOL_ERROR" });
  });

  it("opens asynchronously, sends JSON frames and closes", async () => {
    const ws = new FakeWebSocket("ws://x");
    expect(ws.readyState).toBe(0);
    expect(() => ws.send('{"type":"ping"}')).toThrow(/not open/);
    const opened = new Promise<void>((resolve) => {
      ws.onopen = () => resolve();
    });
    await opened;
    expect(ws.readyState).toBe(1);
    ws.send('{"type":"ping"}');
    expect(ws.sent).toEqual([{ type: "ping" }]);
    let closed = false;
    ws.onclose = () => {
      closed = true;
    };
    ws.close();
    await waitFor(() => closed);
    expect(() => ws.send("{}")).toThrow(/closed/);
    expect(ProtocolError).toBeDefined();
  });
});
