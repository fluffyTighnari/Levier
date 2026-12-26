import path from "node:path";
import { fileURLToPath } from "node:url";
import { defineConfig } from "vitest/config";

const root = path.dirname(fileURLToPath(import.meta.url));

export default defineConfig({
  test: {
    environment: "node",
    include: ["tests/**/*.test.ts"],
    passWithNoTests: true,
  },
  resolve: {
    alias: [
      { find: /^levier-app$/, replacement: path.join(root, "app/src/index.ts") },
      { find: /^levier-runtime$/, replacement: path.join(root, "runtime/src/index.ts") },
      { find: /^levier-runtime\/session$/, replacement: path.join(root, "runtime/src/session.ts") },
      { find: /^levier-runtime\/mcp$/, replacement: path.join(root, "runtime/src/mcp/index.ts") },
      { find: /^levier-runtime\/llm$/, replacement: path.join(root, "runtime/src/llm/index.ts") },
      { find: /^levier-runtime\/testing$/, replacement: path.join(root, "runtime/src/testing.ts") },
      { find: /^levier-runtime\/human$/, replacement: path.join(root, "runtime/src/human.ts") },
      { find: /^levier-runtime\/tools$/, replacement: path.join(root, "runtime/src/tools/index.ts") },
      { find: /^levier-runtime\/react$/, replacement: path.join(root, "runtime/src/react/index.ts") },
      { find: /^levier-runtime\/cli$/, replacement: path.join(root, "runtime/src/cli.ts") },
      { find: /^levier-conformance$/, replacement: path.join(root, "conformance/src/index.ts") },
    ],
  },
});
