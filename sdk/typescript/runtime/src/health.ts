/** Tiny HTTP health endpoint for runtimes (/healthz and /readyz). */
import http from "node:http";

import type { RuntimeLogger } from "./context.js";

export function parseAddress(address: string): [string, number] {
  if (!address) throw new Error("health address is required");
  const index = address.lastIndexOf(":");
  if (index < 0) throw new Error(`health address '${address}' must look like host:port`);
  let host = address.slice(0, index);
  const portText = address.slice(index + 1);
  const port = Number(portText);
  if (!/^\d+$/.test(portText)) {
    throw new Error(`health address '${address}' has a non-numeric port`);
  }
  if (!Number.isInteger(port) || port < 0 || port > 65535) {
    throw new Error(`health address '${address}' has an out-of-range port`);
  }
  if (host.startsWith("[") && host.endsWith("]")) host = host.slice(1, -1);
  return [host || "0.0.0.0", port];
}

const LIVE_BODY = JSON.stringify({ status: "ok" });
const READY_BODY = JSON.stringify({ status: "ready" });
const NOT_READY_BODY = JSON.stringify({
  status: "starting",
  reason: "control plane not connected",
});
const NOT_FOUND_BODY = JSON.stringify({ error: "not found" });

export class HealthServer {
  readonly address: string;
  private readonly isReady: () => boolean;
  private readonly logger: RuntimeLogger;
  private server: http.Server | null = null;
  bound: { host: string; port: number } | null = null;

  constructor(
    address: string,
    options: { is_ready: () => boolean; logger?: RuntimeLogger },
  ) {
    this.address = address;
    this.isReady = options.is_ready;
    this.logger = options.logger ?? {};
  }

  private answer(path: string): { status: number; body: string } {
    if (["/healthz", "/health", "/livez"].includes(path)) return { status: 200, body: LIVE_BODY };
    if (["/readyz", "/ready"].includes(path)) {
      return this.isReady()
        ? { status: 200, body: READY_BODY }
        : { status: 503, body: NOT_READY_BODY };
    }
    return { status: 404, body: NOT_FOUND_BODY };
  }

  async start(): Promise<void> {
    const [host, port] = parseAddress(this.address);
    await new Promise<void>((resolve) => {
      const server = http.createServer((request, response) => {
        const path = (request.url ?? "").split("?", 1)[0] ?? "";
        const result = this.answer(path);
        const body = Buffer.from(result.body, "utf8");
        response.writeHead(result.status, {
          "Content-Type": "application/json",
          "Content-Length": body.length,
          Connection: "close",
        });
        response.end(body);
      });
      server.once("error", (error) => {
        this.logger.warn?.("health endpoint not started; probes will not work", {
          error: error.message,
        });
        this.server = null;
        this.bound = null;
        resolve();
      });
      server.listen(port, host, () => {
        this.server = server;
        const address = server.address();
        if (address && typeof address === "object") {
          this.bound = { host: address.address, port: address.port };
        }
        this.logger.info?.("health endpoint listening", { address: this.address });
        resolve();
      });
    });
  }

  async stop(): Promise<void> {
    const server = this.server;
    this.server = null;
    this.bound = null;
    if (!server) return;
    await new Promise<void>((resolve) => {
      server.close(() => resolve());
    });
  }
}

export function optionalServer(
  address: string,
  options: { is_ready: () => boolean; logger?: RuntimeLogger },
): HealthServer | null {
  if (!address || !address.trim()) return null;
  return new HealthServer(address.trim(), options);
}
