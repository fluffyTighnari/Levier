import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { errorResponse, installFetch, jsonResponse, renderWithRouter } from "../test/helpers";
import RuntimeStudioPage from "./RuntimeStudioPage";

const projectFixture = {
  runtime_name: "demo",
  display_name: "Demo Runtime",
  description: "A simple runtime",
  template: "python",
  entrypoint: "runtime.py",
  file_count: 1,
  total_bytes: 120,
  created_at: "2026-12-11T00:00:00Z",
  updated_at: "2026-12-11T00:00:00Z"
};

const fileContent = "from levier import Context, Runtime\n\nasync def run(ctx: Context) -> str:\n    return 'completed'\n";
const proposalContent = "from levier import Context, Runtime\n\nasync def run(ctx: Context) -> str:\n    await ctx.reply('hi')\n    return 'completed'\n";

function renderStudio() {
  return renderWithRouter(<RuntimeStudioPage />, {
    route: "/runtimes/projects/demo",
    path: "/runtimes/projects/:runtimeName"
  });
}

describe("RuntimeStudioPage", () => {
  it("loads and saves a virtual runtime.py", async () => {
    const fetchMock = installFetch({
      "/admin/runtime-projects/demo/files": () =>
        jsonResponse({
          project: projectFixture,
          files: [{ path: "runtime.py", size: fileContent.length, hash: "hash-one", updated_at: "2026-12-11T00:00:00Z" }],
          max_file_bytes: 524288,
          max_total_bytes: 4194304,
          max_files: 200
        }),
      "/admin/runtime-projects/demo/files/file": (_url, init) => {
        if (init?.method === "PUT") {
          return jsonResponse({
            path: "runtime.py",
            content: "print('saved')\n",
            size: 15,
            hash: "hash-two",
            updated_at: "2026-12-11T00:01:00Z"
          });
        }
        return jsonResponse({
          path: "runtime.py",
          content: fileContent,
          size: fileContent.length,
          hash: "hash-one",
          updated_at: "2026-12-11T00:00:00Z"
        });
      }
    });
    renderStudio();

    const editor = (await screen.findByLabelText("Runtime 文件内容")) as HTMLTextAreaElement;
    expect(editor.value).toContain("async def run");
    await userEvent.clear(editor);
    await userEvent.type(editor, "print('saved')\n");
    await userEvent.click(screen.getByRole("button", { name: "保存" }));

    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining("/admin/runtime-projects/demo/files/file?path=runtime.py"),
      expect.objectContaining({
        method: "PUT",
        body: JSON.stringify({ content: "print('saved')\n", base_hash: "hash-one" })
      })
    );
    expect(await screen.findByText("已保存 runtime.py")).toBeInTheDocument();
  });

  it("shows an AI proposal and applies it", async () => {
    const fetchMock = installFetch({
      "/admin/runtime-projects/demo/files": () =>
        jsonResponse({
          project: projectFixture,
          files: [{ path: "runtime.py", size: fileContent.length, hash: "hash-one", updated_at: "2026-12-11T00:00:00Z" }],
          max_file_bytes: 524288,
          max_total_bytes: 4194304,
          max_files: 200
        }),
      "/admin/runtime-projects/demo/files/file": (_url, init) => {
        if (init?.method === "PUT") {
          return jsonResponse({
            path: "runtime.py",
            content: proposalContent,
            size: proposalContent.length,
            hash: "hash-ai",
            updated_at: "2026-12-11T00:02:00Z"
          });
        }
        return jsonResponse({
          path: "runtime.py",
          content: fileContent,
          size: fileContent.length,
          hash: "hash-one",
          updated_at: "2026-12-11T00:00:00Z"
        });
      },
      "/admin/runtime-projects/demo/assist": () =>
        jsonResponse({
          path: "runtime.py",
          content: proposalContent,
          diff: "--- a/runtime.py\n+++ b/runtime.py\n@@ -1,4 +1,5 @@\n+    await ctx.reply('hi')\n",
          provider: "openai",
          model: "test-model"
        })
    });
    renderStudio();

    await screen.findByLabelText("Runtime 文件内容");
    await userEvent.type(
      screen.getByLabelText("目标逻辑"),
      "Reply with a short greeting before completing."
    );
    await userEvent.click(screen.getByRole("button", { name: "AI 生成 / 修改" }));

    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText("test-model")).toBeInTheDocument();
    await userEvent.click(within(dialog).getByRole("button", { name: "应用并保存" }));

    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining("/admin/runtime-projects/demo/assist"),
      expect.objectContaining({ method: "POST" })
    );
    expect(await screen.findByText("AI 修改已保存")).toBeInTheDocument();
  });

  it("explains a missing project", async () => {
    installFetch({
      "/admin/runtime-projects/demo/files": () =>
        errorResponse("runtime project not found", 404, "RUNTIME_PROJECT_NOT_FOUND")
    });
    renderStudio();
    expect(await screen.findByText("加载失败")).toBeInTheDocument();
  });
});
