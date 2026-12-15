import { defineConfig } from "vitest/config";
import react from "@vitejs/plugin-react";

// The dev server forwards API paths to `levier console` (not directly to the
// control plane), so the browser still exercises the same same-origin proxy.
// Start that process with:
//
//   levier console --allow-origin http://localhost:5173
//
const consoleTarget = process.env.LEVIER_CONSOLE_DEV_URL ?? "http://127.0.0.1:3521";

const proxyPaths = ["/admin", "/api", "/status", "/healthz", "/readyz", "/metrics", "/meta"];
const proxy = Object.fromEntries(
  proxyPaths.map((path) => [path, { target: consoleTarget, changeOrigin: false, ws: true }])
);

export default defineConfig({
  plugins: [react()],
  base: "/",
  build: {
    outDir: "../internal/console/dist",
    emptyOutDir: true,
    sourcemap: false
  },
  server: {
    host: "127.0.0.1",
    port: 5173,
    strictPort: true,
    proxy
  },
  test: {
    environment: "jsdom",
    setupFiles: "./src/test/setup.ts",
    css: true,
    globals: true,
    restoreMocks: true,
    clearMocks: true,
    testTimeout: 30000
  }
});
