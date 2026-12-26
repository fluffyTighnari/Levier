#!/usr/bin/env node
// Generate the App SDK's OpenAPI types from docs/api/openapi.yaml.
// With --check, regenerate into a temp file and fail if the checked-in file is stale.
import { spawnSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(here, "../../..");
const cliPath = path.join(repoRoot, "sdk/typescript/node_modules/openapi-typescript/bin/cli.js");
const input = "docs/api/openapi.yaml";
const outputRelative = "sdk/typescript/app/src/generated/openapi.ts";
const outputPath = path.join(repoRoot, outputRelative);
const check = process.argv.includes("--check");

const tmpDir = mkdtempSync(path.join(os.tmpdir(), "levier-openapi-"));
let exitCode = 0;

function generate(targetAbsolute) {
  mkdirSync(path.dirname(targetAbsolute), { recursive: true });
  const targetRelative = path.relative(repoRoot, targetAbsolute).split(path.sep).join("/");
  const run = spawnSync(process.execPath, [cliPath, input, "-o", targetRelative], {
    cwd: repoRoot,
    encoding: "utf8",
  });
  if (run.error) throw new Error(`failed to run openapi-typescript: ${run.error.message}`);
  if (run.status !== 0) throw new Error(run.stderr || run.stdout || "openapi-typescript failed");
  return readFileSync(targetAbsolute, "utf8").replace(/\r\n/g, "\n");
}

try {
  if (check) {
    const expected = generate(path.join(tmpDir, "openapi.ts"));
    if (!existsSync(outputPath)) {
      process.stderr.write(`check-generated: missing ${outputRelative}; run npm run generate:api\n`);
      exitCode = 1;
    } else {
      const actual = readFileSync(outputPath, "utf8").replace(/\r\n/g, "\n");
      if (actual !== expected) {
        process.stderr.write(`check-generated: ${outputRelative} is stale; run npm run generate:api\n`);
        exitCode = 1;
      } else {
        console.log(`check-generated: ${outputRelative} is up to date`);
      }
    }
  } else {
    const content = generate(outputPath);
    writeFileSync(outputPath, content, "utf8");
    console.log(`generate:api: wrote ${outputRelative}`);
  }
} catch (error) {
  process.stderr.write(`${error instanceof Error ? error.message : String(error)}\n`);
  exitCode = 1;
} finally {
  rmSync(tmpDir, { recursive: true, force: true });
}

process.exit(exitCode);
