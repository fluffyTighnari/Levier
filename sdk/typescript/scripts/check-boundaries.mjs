#!/usr/bin/env node
// TypeScript SDK boundary gate: App/Runtime isolation, App dependency closure,
// Runtime root lazy imports, and testing export isolation.
import { spawnSync } from "node:child_process";
import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));
const sdkRoot = path.resolve(here, "..");
const repoRoot = path.resolve(sdkRoot, "../..");
const problems = [];

function listFiles(root, suffix) {
  if (!existsSync(root)) return [];
  const out = [];
  const visit = (dir) => {
    for (const entry of readdirSync(dir)) {
      if (["node_modules", "dist", "coverage"].includes(entry)) continue;
      const full = path.join(dir, entry);
      if (statSync(full).isDirectory()) visit(full);
      else if (full.endsWith(suffix)) out.push(full);
    }
  };
  visit(root);
  return out;
}

function staticImports(source) {
  const imports = [];
  const patterns = [
    /(?:^|\n)\s*(?:import|export)\s+(?:type\s+)?(?:\{[^}]*\}|\*(?:\s+as\s+\w+)?|\w+)\s+from\s+["']([^"']+)["']/g,
    /(?:^|\n)\s*import\s+["']([^"']+)["']/g,
  ];
  for (const regex of patterns) {
    let match;
    while ((match = regex.exec(source)) !== null) imports.push(match[1]);
  }
  return imports;
}

// 1. App and Runtime must not import each other.
for (const [side, forbidden] of [
  ["app", /^levier-runtime(\/|$)/],
  ["runtime", /^levier-app(\/|$)/],
]) foreachSourceFile(side);

function foreachSourceFile(side, inspect) {
  for (const file of listFiles(path.join(sdkRoot, side, "src"), ".ts")) {
    const imports = staticImports(readFileSync(file, "utf8"));
    for (const spec of imports) {
      if (side === "app" && /^levier-runtime(\/|$)/.test(spec)) {
        problems.push(`App source imports Runtime package: ${path.relative(sdkRoot, file)} -> ${spec}`);
      }
      if (side === "runtime" && /^levier-app(\/|$)/.test(spec)) {
        problems.push(`Runtime source imports App package: ${path.relative(sdkRoot, file)} -> ${spec}`);
      }
    }
    inspect?.(file, imports);
  }
}

// 2. App package must have zero runtime dependencies and an empty production closure.
const appPackage = JSON.parse(readFileSync(path.join(sdkRoot, "app/package.json"), "utf8"));
if (appPackage.dependencies && Object.keys(appPackage.dependencies).length > 0) {
  problems.push(`levier-app must have zero runtime dependencies: ${Object.keys(appPackage.dependencies).join(", ")}`);
}
const npmCli = path.join(path.dirname(process.execPath), "node_modules", "npm", "bin", "npm-cli.js");
const ls = existsSync(npmCli)
  ? spawnSync(process.execPath, [npmCli, "ls", "--omit=dev", "--workspace", "levier-app", "--json"], {
      cwd: sdkRoot,
      encoding: "utf8",
    })
  : spawnSync(process.platform === "win32" ? "npm.cmd" : "npm", ["ls", "--omit=dev", "--workspace", "levier-app", "--json"], {
      cwd: sdkRoot,
      encoding: "utf8",
      shell: process.platform === "win32",
    });
if (ls.error || ls.status !== 0) {
  problems.push(
    `npm ls --omit=dev --workspace levier-app failed: ${ls.error?.message || (ls.stderr || ls.stdout || "").trim()}`,
  );
} else {
  let tree;
  try {
    tree = JSON.parse(ls.stdout);
  } catch {
    tree = null;
  }
  const names = new Set();
  const walk = (node) => {
    if (!node || typeof node !== "object") return;
    for (const [name, child] of Object.entries(node.dependencies ?? {})) {
      names.add(name);
      walk(child);
    }
  };
  if (tree) walk(tree);
  const forbidden = ["@grpc/grpc-js", "@bufbuild/protobuf", "protobufjs", "yaml", "levier-runtime"];
  for (const name of names) {
    if (forbidden.includes(name)) problems.push(`levier-app production dependency closure includes ${name}`);
  }
}

// App worker build artifact must be emitted for execution: "worker" tools.
if (!existsSync(path.join(sdkRoot, "app/dist/worker.js"))) {
  problems.push("app/dist/worker.js is missing; run npm run build first");
}

// 3. Runtime built root static import graph must stay lazy.
const distIndex = path.join(sdkRoot, "runtime/dist/index.js");
if (!existsSync(distIndex)) {
  problems.push("runtime/dist/index.js is missing; run npm run build first");
} else {
  const graph = new Set();
  const collect = (file) => {
    const absolute = path.resolve(file);
    if (graph.has(absolute)) return;
    graph.add(absolute);
    const source = readFileSync(absolute, "utf8");
    for (const spec of staticImports(source)) {
      if (spec.startsWith(".")) {
        const resolved = path.resolve(path.dirname(absolute), spec);
        if (existsSync(resolved)) collect(resolved);
      } else {
        graph.add(`bare:${spec}`);
      }
    }
  };
  collect(distIndex);
  const normalized = [...graph].map((item) => item.replace(/\\/g, "/"));
  for (const item of normalized) {
    if (
      item.includes("@grpc/grpc-js") ||
      item.includes("bare:yaml") ||
      item.includes("gen/grpc") ||
      item.includes("/llm/") ||
      item.includes("/mcp/") ||
      item.includes("/human.js") ||
      item.includes("/tools/") ||
      item.includes("/react/") ||
      item.includes("/cli.js") ||
      item.includes("testing.js")
    ) {
      problems.push(`runtime root static import graph eagerly loads ${item}`);
    }
  }
  const child = spawnSync(
    process.execPath,
    [
      "--input-type=module",
      "-e",
      `const mod = await import(${JSON.stringify(pathToFileURL(distIndex).href)});
       for (const key of ["RuntimeHarness","FakeTool","ScriptedModel","HarnessResult","ReactAgent","askHuman","registerAskHuman","runCli","UnavailableToolProvider"]) {
         if (key in mod) { console.error("leaked " + key); process.exit(2); }
       }
       console.log("ok");`,
    ],
    { cwd: repoRoot, encoding: "utf8" },
  );
  if (child.status !== 0 || child.stdout.trim() !== "ok") {
    problems.push(`runtime root import isolation check failed: ${child.stderr || child.stdout}`);
  }
}

if (problems.length > 0) {
  console.error("typescript boundary check: FAIL");
  for (const problem of problems) console.error(`  ${problem}`);
  process.exit(1);
}
console.log("typescript boundary check: OK (App/Runtime isolated, App zero runtime deps, Runtime root lazy, testing isolated)");
