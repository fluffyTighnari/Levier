import { describe, expect, it } from "vitest";

import { waitFor } from "../helpers/fakes.js";
import { createTestApp, startAndConnect } from "../helpers/app-harness.js";

describe("App G1 context operations", () => {
  it("delegates context wrappers and respects attach/open submit semantics", async () => {
    const { app, http, sockets } = createTestApp();
    http.route("GET", "/api/v1/sessions", () => ({
      status: 200,
      body: { sessions: [{ session_id: "s1", status: "active" }] },
    }));
    http.route("GET", "/api/v1/sessions/s1", () => ({
      status: 200,
      body: { session_id: "s1", status: "active" },
    }));
    http.route("GET", "/api/v1/sessions/s1/events", () => ({
      status: 200,
      body: { events: [{ event_type: "RUN_STATUS" }], caught_up: true },
    }));
    http.route("POST", "/api/v1/sessions/s1/close", () => ({
      status: 200,
      body: { session_id: "s1", status: "expired" },
    }));
    http.route("POST", "/api/v1/runs", () => ({
      status: 202,
      body: { run_id: "run-1", status: "queued", session_id: "s-from-server" },
    }));

    expect(await app.listSessions({ limit: 10 })).toEqual([{ session_id: "s1", status: "active" }]);
    expect(await app.getSession("s1")).toEqual({ session_id: "s1", status: "active" });
    expect(await app.listSessionEvents("s1", { limit: 20 })).toEqual({
      events: [{ event_type: "RUN_STATUS" }],
      caught_up: true,
    });
    expect(await app.getSessionEvents("s1", { limit: 20 })).toEqual([{ event_type: "RUN_STATUS" }]);
    expect(await app.closeSession("s1")).toEqual({ session_id: "s1", status: "expired" });

    const attached = await app.submitRun("hello", { runtime: "react1", sessionId: " s1 " });
    expect(attached.session_id).toBe("s-from-server");
    const attachBody = JSON.parse(http.requests.at(-1)!.body!) as Record<string, unknown>;
    expect(attachBody.session_id).toBe("s1");
    expect(attachBody.runtime_name).toBe("react1");

    await app.submitRun("hello", { runtimeType: "longterm" });
    const openBody = JSON.parse(http.requests.at(-1)!.body!) as Record<string, unknown>;
    expect(openBody.runtime).toBe("longterm");
    expect(openBody).not.toHaveProperty("session_id");

    await app.submitRun("hello", { sessionId: "   " });
    const openBody2 = JSON.parse(http.requests.at(-1)!.body!) as Record<string, unknown>;
    expect(openBody2).not.toHaveProperty("session_id");

    await expect(
      app.submitRun("hello", { sessionId: 9 as unknown as string }),
    ).rejects.toMatchObject({ code: "INVALID_ARGUMENT" });
    expect(sockets).toHaveLength(0);

    const fresh = await app.rotateSession("s1");
    expect(fresh).toMatch(/^[0-9a-f]{32}$/);
    expect(http.requests.at(-1)?.url).toBe("http://levier:3520/api/v1/sessions/s1/close");
    const freshWithoutClose = await app.rotateSession("s1", false);
    expect(freshWithoutClose).toMatch(/^[0-9a-f]{32}$/);
    expect(http.requests.at(-1)?.url).toBe("http://levier:3520/api/v1/sessions/s1/close");
  });

  it("submits runs and subscribes when the bridge is connected", async () => {
    const { app, http, sockets } = createTestApp();
    http.route("POST", "/api/v1/runs", () => ({
      status: 202,
      body: { run_id: "run-live", status: "queued", session_id: "s-live" },
    }));
    const { ws, servePromise } = await startAndConnect(app, sockets);
    const result = await app.submitRun("live", { runtime: "react1" });
    expect(result.run_id).toBe("run-live");
    await waitFor(() => ws.sent.some((m) => m.type === "subscribe"));
    expect(ws.sent.find((m) => m.type === "subscribe")).toEqual({
      type: "subscribe",
      run_id: "run-live",
      last_attempt: 0,
      last_seq: 0,
    });
    app.stop();
    await expect(servePromise).resolves.toBe(0);
  });
});
