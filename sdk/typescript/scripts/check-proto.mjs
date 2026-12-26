#!/usr/bin/env node
// Regenerate the TypeScript protobuf output in a temp directory and compare it
// byte-for-byte (ignoring CRLF differences) with the checked-in output.
import { spawnSync } from "node:child_process";
import { existsSync, mkdtempSync, readFileSync, readdirSync, rmSync, statSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(here, "../../..");
const relativeGen = "sdk/typescript/runtime/src/gen";
const actualDir = path.join(repoRoot, relativeGen);
const tmpRoot = mkdtempSync(path.join(os.tmpdir(), "levier-ts-proto-"));
let exitCode = 0;

function listFiles(base, current = base) {
  if (!existsSync(current)) return [];
  const out = [];
  for (const entry of readdirSync(current)) {
    const full = path.join(current, entry);
    if (statSync(full).isDirectory()) out.push(...listFiles(base, full));
    else out.push(path.relative(base, full).split(path.sep).join("/"));
  }
  return out.sort();
}

function normalize(buffer) {
  return buffer.toString("utf8").replace(/\r\n/g, "\n");
}

function fail(message) {
  process.stderr.write(message);
  exitCode = 1;
}

try {
  const run = spawnSync(
    "buf",
    [
      "generate",
      "--template",
      "buf.gen.ts.yaml",
      "--path",
      "proto/middleware/runtime/v1",
      "-o",
      tmpRoot,
    ],
    { cwd: repoRoot, encoding: "utf8" },
  );
  if (run.error) {
    fail(`proto-check: failed to run buf: ${run.error.message}\n`);
  } else if (run.status !== 0) {
    fail(run.stderr || run.stdout || "buf generate failed\n");
  } else {
    const expectedDir = path.join(tmpRoot, relativeGen);
    const expectedFiles = listFiles(expectedDir);
    const actualFiles = listFiles(actualDir);
    const problems = [];

    if (expectedFiles.join("\n") !== actualFiles.join("\n")) {
      problems.push(
        `generated file set differs:\nexpected:\n  ${expectedFiles.join("\n  ")}\nactual:\n  ${actualFiles.join("\n  ")}`,
      );
    }

    for (const relative of expectedFiles) {
      const expectedPath = path.join(expectedDir, relative);
      const actualPath = path.join(actualDir, relative);
      if (!existsSync(actualPath)) {
        problems.push(`missing generated file: ${relative}`);
        continue;
      }
      if (normalize(readFileSync(expectedPath)) !== normalize(readFileSync(actualPath))) {
        problems.push(`stale generated file: ${relative}`);
      }
    }

    if (problems.length > 0) {
      fail(`proto-check: TypeScript generated files are stale\n`);
      for (const problem of problems) process.stderr.write(`  ${problem}\n`);
    } else {
      console.log(`proto-check: TypeScript generated files match (${expectedFiles.length} files)`);
    }
  }
} finally {
  rmSync(tmpRoot, { recursive: true, force: true });
}

process.exit(exitCode);
