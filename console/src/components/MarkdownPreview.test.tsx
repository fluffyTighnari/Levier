import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { renderWithRouter } from "../test/helpers";
import MarkdownPreview from "./MarkdownPreview";

describe("MarkdownPreview", () => {
  it("renders headings, inline formatting, lists, code fences and safe links", () => {
    const { container } = renderWithRouter(
      <MarkdownPreview
        ariaLabel="Markdown preview"
        content={[
          "# Runtime Guide",
          "",
          "Use **bold**, `code`, and [docs](https://example.com/docs).",
          "",
          "- first",
          "- second",
          "",
          "```python",
          "print('hello')",
          "```",
          "",
          "[unsafe](javascript:alert(1))",
          "<script>alert('x')</script>"
        ].join("\n")}
      />
    );

    expect(screen.getByRole("heading", { name: "Runtime Guide" })).toBeInTheDocument();
    expect(screen.getByText("bold").tagName).toBe("STRONG");
    expect(screen.getByText("code").tagName).toBe("CODE");
    const link = screen.getByRole("link", { name: "docs" });
    expect(link).toHaveAttribute("href", "https://example.com/docs");
    expect(link).toHaveAttribute("target", "_blank");
    expect(screen.getByText("first")).toBeInTheDocument();
    expect(screen.getByText("second")).toBeInTheDocument();
    expect(screen.getByText("print('hello')")).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "unsafe" })).not.toBeInTheDocument();
    expect(container.querySelector("script")).toBeNull();
  });

  it("renders tables with inline content", () => {
    renderWithRouter(
      <MarkdownPreview
        content={[
          "| Name | Meaning |",
          "| --- | --- |",
          "| `checkpoint` | Save `state` |"
        ].join("\n")}
      />
    );
    expect(screen.getByRole("columnheader", { name: "Name" })).toBeInTheDocument();
    expect(screen.getByRole("cell", { name: "checkpoint" })).toBeInTheDocument();
    expect(screen.getByRole("cell", { name: "Save state" })).toBeInTheDocument();
  });
});
