import http from "node:http";
import net from "node:net";

import { describe, expect, it } from "vitest";

import { HealthServer, optionalServer, parseAddress } from "levier-runtime";

describe("Runtime health server", () => {
  it("parses addresses and handles optional disabling", () => {
    expect(parseAddress(":8081")).toEqual(["0.0.0.0", 8081]);
    expect(parseAddress("127.0.0.1:0")).toEqual(["127.0.0.1", 0]);
    expect(parseAddress("[::1]:8081")).toEqual(["::1", 8081]);
    expect(() => parseAddress("")).toThrow(/required/);
    expect(() => parseAddress("localhost")).toThrow(/host:port/);
    expect(() => parseAddress("host:abc")).toThrow(/non-numeric/);
    expect(() => parseAddress("host:70000")).toThrow(/out-of-range/);
    expect(optionalServer("", { is_ready: () => true })).toBeNull();
    expect(optionalServer("  ", { is_ready: () => true })).toBeNull();
    expect(optionalServer("127.0.0.1:0", { is_ready: () => true })).toBeInstanceOf(HealthServer);
  });

  it("serves /healthz, /readyz and 404 responses", async () => {
    let ready = false;
    const server = new HealthServer("127.0.0.1:0", { is_ready: () => ready });
    await server.start();
    expect(server.bound?.host).toBeTruthy();
    const port = server.bound!.port;
    const base = `http://127.0.0.1:${port}`;

    const live = await fetch(`${base}/healthz`);
    expect(live.status).toBe(200);
    expect(await live.json()).toEqual({ status: "ok" });
    expect((await fetch(`${base}/livez`)).status).toBe(200);

    const notReady = await fetch(`${base}/readyz`);
    expect(notReady.status).toBe(503);
    expect(await notReady.json()).toEqual({
      status: "starting",
      reason: "control plane not connected",
    });

    ready = true;
    const readyResponse = await fetch(`${base}/readyz`);
    expect(readyResponse.status).toBe(200);
    expect(await readyResponse.json()).toEqual({ status: "ready" });

    const missing = await fetch(`${base}/nope?x=1`);
    expect(missing.status).toBe(404);
    expect(await missing.json()).toEqual({ error: "not found" });

    await server.stop();
    await expect(fetch(`${base}/healthz`)).rejects.toBeTruthy();
  });

  it("integrates with Runtime.serve readiness and stop lifecycle", async () => {
    const probe = net.createServer();
    await new Promise<void>((resolve) => probe.listen(0, "127.0.0.1", resolve));
    const port = (probe.address() as net.AddressInfo).port;
    await new Promise<void>((resolve) => probe.close(() => resolve()));

    let resolveConnect: (() => void) | undefined;
    const streamFactory = async () => {
      await new Promise<void>((resolve) => {
        resolveConnect = resolve;
      });
      const listeners = new Map<string, Array<(value: any) => void>>();
      return {
        writes: [] as unknown[],
        write(envelope: unknown) {
          this.writes.push(envelope);
          return true;
        },
        end() {},
        cancel() {},
        on(event: "data" | "error" | "end" | "status", listener: (value: any) => void) {
          const list = listeners.get(event) ?? [];
          list.push(listener);
          listeners.set(event, list);
        },
      };
    };
    const { Runtime } = await import("levier-runtime");
    const runtime = new Runtime(
      {
        runtime_name: "health-rt",
        instance_id: "health-inst",
        middleware: { address: "127.0.0.1:3522", auth_token: "t", auth_token_file: "", tls: false },
        runtime_type: "normal",
        max_concurrent_runs: 1,
        labels: {},
        log_level: "info",
        capabilities: {},
        session_store: "none",
        session_path: "",
        health_address: `127.0.0.1:${port}`,
        sandbox_enabled: false,
      },
      { streamFactory },
    );
    const servePromise = runtime.serve(async () => "completed", { handleSignals: false });
    const base = `http://127.0.0.1:${port}`;
    const deadline = Date.now() + 1000;
    let live = 0;
    while (Date.now() < deadline) {
      try {
        live = (await fetch(`${base}/healthz`)).status;
        if (live === 200) break;
      } catch {
        // not bound yet
      }
      await new Promise((resolve) => setTimeout(resolve, 10));
    }
    expect(live).toBe(200);
    expect((await fetch(`${base}/readyz`)).status).toBe(503);
    resolveConnect?.();
    const readyDeadline = Date.now() + 1000;
    let readyStatus = 0;
    while (Date.now() < readyDeadline) {
      readyStatus = (await fetch(`${base}/readyz`)).status;
      if (readyStatus === 200) break;
      await new Promise((resolve) => setTimeout(resolve, 10));
    }
    expect(readyStatus).toBe(200);
    runtime.stop();
    await expect(servePromise).resolves.toBeUndefined();
    await expect(fetch(`${base}/healthz`)).rejects.toBeTruthy();
  });

  it("logs a warning instead of failing when the address cannot bind", async () => {
    const blocker = http.createServer();
    await new Promise<void>((resolve) => blocker.listen(0, "127.0.0.1", resolve));
    const port = (blocker.address() as net.AddressInfo).port;
    const warnings: string[] = [];
    const server = new HealthServer(`127.0.0.1:${port}`, {
      is_ready: () => true,
      logger: { warn: (message: string) => warnings.push(message) },
    });
    await expect(server.start()).resolves.toBeUndefined();
    expect(server.bound).toBeNull();
    expect(warnings.some((message) => message.includes("health endpoint not started"))).toBe(true);
    await server.stop();
    await new Promise<void>((resolve) => blocker.close(() => resolve()));
  });
});
