import { spawnSync } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

import { describe, expect, it } from "vitest";

const here = path.dirname(fileURLToPath(import.meta.url));
const sdkRoot = path.resolve(here, "../..");
const runtimeRoot = path.join(sdkRoot, "runtime");
const distEntry = path.join(runtimeRoot, "dist/index.js");
const tscPath = path.join(sdkRoot, "node_modules/typescript/bin/tsc");

function ensureRuntimeBuild(): void {
  const result = spawnSync(process.execPath, [tscPath, "-p", path.join(runtimeRoot, "tsconfig.json")], {
    cwd: sdkRoot,
    encoding: "utf8",
  });
  if (result.status !== 0) {
    throw new Error(result.stderr || result.stdout || "runtime build failed");
  }
}

function collectStaticImports(file: string, seen = new Set<string>()): Set<string> {
  const absolute = path.resolve(file);
  if (seen.has(absolute)) return seen;
  seen.add(absolute);
  const source = readFileSync(absolute, "utf8");
  const patterns = [
    /(?:^|\n)\s*(?:import|export)\s+(?:type\s+)?(?:\{[^}]*\}|\*(?:\s+as\s+\w+)?|\w+)\s+from\s+["']([^"']+)["']/g,
    /(?:^|\n)\s*import\s+["']([^"']+)["']/g,
  ];
  for (const regex of patterns) {
    let match: RegExpExecArray | null;
    while ((match = regex.exec(source)) !== null) {
      const specifier = match[1]!;
      if (specifier.startsWith(".")) {
        const resolved = path.resolve(path.dirname(absolute), specifier);
        if (existsSync(resolved)) collectStaticImports(resolved, seen);
      } else {
        seen.add(`bare:${specifier}`);
      }
    }
  }
  return seen;
}

describe("Runtime root lazy loading", () => {
  it("imports the built root without eagerly loading yaml, grpc-js or gen/grpc", () => {
    ensureRuntimeBuild();
    const graph = collectStaticImports(distEntry);
    const normalized = [...graph].map((item) => item.replace(/\\/g, "/"));
    const forbidden = normalized.filter(
      (item) =>
        item.includes("@grpc/grpc-js") ||
        item.includes("yaml") ||
        item.includes("gen/grpc") ||
        item.includes("/llm/") ||
        item.includes("/mcp/") ||
        item.includes("/human.js") ||
        item.includes("/tools/") ||
        item.includes("/react/") ||
        item.includes("/cli.js") ||
        item.includes("testing.js"),
    );
    expect(forbidden).toEqual([]);
    expect([...graph].some((item) => item.includes("/types.js") || item.includes("\\types.js"))).toBe(true);

    const child = spawnSync(
      process.execPath,
      [
        "--input-type=module",
        "-e",
        `const mod = await import(${JSON.stringify(pathToFileURL(distEntry).href)}); console.log(typeof mod.loadRuntimeConfig, typeof mod.RuntimeCapabilities);`,
      ],
      { cwd: sdkRoot, encoding: "utf8" },
    );
    expect(child.status, child.stderr).toBe(0);
    expect(child.stdout.trim()).toBe("function function");
  });
});
