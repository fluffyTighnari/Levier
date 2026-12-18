import { describe, expect, it } from "vitest";

import { languageForPath, tokenizeCode } from "./CodeEditor";

describe("CodeEditor", () => {
  it("detects common runtime file languages", () => {
    expect(languageForPath("runtime.py")).toBe("python");
    expect(languageForPath("web/app.tsx")).toBe("typescript");
    expect(languageForPath("config.yaml")).toBe("yaml");
    expect(languageForPath("README.md")).toBe("text");
  });

  it("highlights python keywords, names, comments and numbers", () => {
    const tokens = tokenizeCode(
      "def foo():\n  # note\n  return 42\n",
      "python"
    );
    const has = (type: string, value: string) =>
      tokens.some((token) => token.type === type && token.value === value);
    expect(has("keyword", "def")).toBe(true);
    expect(has("function", "foo")).toBe(true);
    expect(has("comment", "# note")).toBe(true);
    expect(has("keyword", "return")).toBe(true);
    expect(has("number", "42")).toBe(true);
    expect(tokens.map((token) => token.value).join("")).toBe(
      "def foo():\n  # note\n  return 42\n"
    );
  });
});
