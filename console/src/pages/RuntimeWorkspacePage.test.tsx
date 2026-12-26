import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { errorResponse, installFetch, jsonResponse, renderWithRouter } from "../test/helpers";
import RuntimeWorkspacePage from "./RuntimeWorkspacePage";

vi.mock("../components/RuntimeTerminal", () => ({
  default: () => <div data-testid="runtime-terminal" />
}));

const treeFixture = {
  runtime_name: "echo1",
  files: [
    {
      path: "app.py",
      size: 13,
      hash: "hash-one",
      modified_at: "2026-12-11T08:00:00Z"
    },
    {
      path: "util.py",
      size: 19,
      hash: "hash-util",
      modified_at: "2026-12-11T08:00:00Z"
    }
  ],
  total_bytes: 32,
  max_file_bytes: 524288,
  max_total_bytes: 16777216,
  max_files: 2000,
  active_revision_id: "rev-2"
};

const revisionsFixture = {
  revisions: [
    {
      revision_id: "rev-2",
      runtime_name: "echo1",
      parent_id: "rev-1",
      source_hash: "b".repeat(64),
      source_path: "revisions/" + "b".repeat(64),
      message: "second",
      file_count: 2,
      total_bytes: 32,
      status: "active",
      created_at: "2026-12-11T08:01:00Z",
      created_by: "alice",
      applied_at: "2026-12-11T08:02:00Z",
      applied_by: "alice"
    },
    {
      revision_id: "rev-1",
      runtime_name: "echo1",
      source_hash: "a".repeat(64),
      source_path: "revisions/" + "a".repeat(64),
      message: "first",
      file_count: 2,
      total_bytes: 28,
      status: "superseded",
      created_at: "2026-12-11T08:00:00Z",
      created_by: "bob"
    }
  ],
  active_revision_id: "rev-2"
};

const fileFixture = {
  path: "app.py",
  content: "print('one')\n",
  hash: "hash-one",
  size: 13,
  modified_at: "2026-12-11T08:00:00Z"
};

function renderWorkspace() {
  return renderWithRouter(<RuntimeWorkspacePage />, {
    route: "/runtimes/echo1",
    path: "/runtimes/:runtimeName"
  });
}

describe("RuntimeWorkspacePage", () => {
  beforeEach(() => {
    for (const key of [
      "levier-runtime-terminal-dock-open",
      "levier-runtime-terminal-dock-height",
      "levier-runtime-dock-tab",
      "levier-runtime-ai-open",
      "levier-runtime-ai-width",
      "levier-runtime-explorer-open",
      "levier-runtime-explorer-width",
      "levier-runtime-file-filter",
      "levier-runtime-selected-file:echo1",
      "levier-runtime-terminal-theme"
    ]) {
      window.localStorage.removeItem(key);
    }
  });

  it("loads a file and saves it with the optimistic-lock hash", async () => {
    const fetchMock = installFetch({
      "/admin/runtimes/echo1/workspace": () => jsonResponse(treeFixture),
      "/admin/runtimes/echo1/revisions": () => jsonResponse(revisionsFixture),
      "/admin/runtimes/echo1/workspace/file": (_url, init) => {
        if (init?.method === "PUT") {
          return jsonResponse({ ...fileFixture, content: "print('two')\n", hash: "hash-two" });
        }
        return jsonResponse(fileFixture);
      }
    });
    renderWorkspace();

    const editor = (await screen.findByLabelText("文件内容")) as HTMLTextAreaElement;
    expect(editor.value).toBe("print('one')\n");
    expect(screen.getAllByText("app.py").length).toBeGreaterThan(0);
    expect(screen.getAllByText("rev-2").length).toBeGreaterThan(0);

    await userEvent.clear(editor);
    await userEvent.type(editor, "print('two')\n");
    await userEvent.click(screen.getByRole("button", { name: "保存" }));

    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining("/admin/runtimes/echo1/workspace/file?path=app.py"),
      expect.objectContaining({
        method: "PUT",
        body: JSON.stringify({ content: "print('two')\n", base_hash: "hash-one" })
      })
    );
    expect(await screen.findByText("已保存 app.py")).toBeInTheDocument();
  });

  it("explains a concurrent edit conflict", async () => {
    installFetch({
      "/admin/runtimes/echo1/workspace": () => jsonResponse(treeFixture),
      "/admin/runtimes/echo1/revisions": () => jsonResponse(revisionsFixture),
      "/admin/runtimes/echo1/workspace/file": (_url, init) => {
        if (init?.method === "PUT") {
          return errorResponse("content hash does not match", 409, "WORKSPACE_CONFLICT");
        }
        return jsonResponse(fileFixture);
      }
    });
    renderWorkspace();

    const editor = await screen.findByLabelText("文件内容");
    await userEvent.type(editor, "# edited\n");
    await userEvent.click(screen.getByRole("button", { name: "保存" }));

    expect(
      await screen.findByText("文件已经被其他编辑修改。请先刷新文件，再重新应用你的改动。")
    ).toBeInTheDocument();
  });

  it("queues a sandbox test and polls its result", async () => {
    const fetchMock = installFetch({
      "/admin/runtimes/echo1/workspace": () => jsonResponse(treeFixture),
      "/admin/runtimes/echo1/revisions": () => jsonResponse(revisionsFixture),
      "/admin/runtimes/echo1/workspace/file": () => jsonResponse(fileFixture),
      "/admin/runtimes/echo1/revisions/rev-2/test": () =>
        jsonResponse(
          {
            task_id: "sbx-1",
            runtime_name: "echo1",
            revision_id: "rev-2",
            source_hash: revisionsFixture.revisions[0].source_hash,
            status: "queued",
            duration_ms: 0,
            created_at: "2026-12-11T08:03:00Z"
          },
          202
        ),
      "/admin/sandbox-tasks/sbx-1": () =>
        jsonResponse({
          task_id: "sbx-1",
          runtime_name: "echo1",
          revision_id: "rev-2",
          source_hash: revisionsFixture.revisions[0].source_hash,
          runner_id: "runner-1",
          status: "completed",
          mode: "static",
          exit_code: 0,
          logs: "hello sandbox",
          duration_ms: 12,
          created_at: "2026-12-11T08:03:00Z",
          completed_at: "2026-12-11T08:03:01Z"
        })
    });
    renderWorkspace();

    await screen.findByLabelText("文件内容");
    await userEvent.click(screen.getByRole("tab", { name: "版本" }));
    const testButtons = screen.getAllByRole("button", { name: "测试" });
    await userEvent.click(testButtons[0]);
    const dialog = await screen.findByRole("dialog");
    await userEvent.click(within(dialog).getByRole("button", { name: "开始测试" }));

    expect(fetchMock).toHaveBeenCalledWith(
      "/admin/runtimes/echo1/revisions/rev-2/test",
      expect.objectContaining({
        method: "POST",
        body: expect.stringContaining('"mode":"static"')
      })
    );
    expect(await screen.findByText("hello sandbox", {}, { timeout: 4000 })).toBeInTheDocument();
    expect(screen.getByText("exit 0")).toBeInTheDocument();
  });

  it("applies and restarts an approved revision", async () => {
    const approvedRevision = {
      ...revisionsFixture.revisions[0],
      revision_id: "rev-3",
      status: "draft",
      approved: true,
      approved_at: "2026-12-11T08:05:00Z",
      approved_by: "alice"
    };
    const fetchMock = installFetch({
      "/admin/runtimes/echo1/workspace": () => jsonResponse(treeFixture),
      "/admin/runtimes/echo1/revisions": () =>
        jsonResponse({ revisions: [approvedRevision], active_revision_id: "rev-2" }),
      "/admin/runtimes/echo1/workspace/file": () => jsonResponse(fileFixture),
      "/admin/runtimes/echo1/revisions/rev-3/apply": () =>
        jsonResponse({
          revision: { ...approvedRevision, status: "active", applied_at: "2026-12-11T08:06:00Z" },
          previous_revision_id: "rev-2",
          restarted: true,
          process: {
            process_id: "proc-echo",
            runner_id: "runner-1",
            kind: "runtime",
            name: "echo-runtime",
            runtime_name: "echo1",
            desired_state: "running",
            actual_state: "running",
            pid: 1234,
            updated_at: "2026-12-11T08:06:00Z"
          }
        })
    });
    const confirm = vi.spyOn(window, "confirm").mockReturnValue(true);
    renderWorkspace();
    expect(screen.queryByRole("complementary", { name: "AI 助手" })).not.toBeInTheDocument();

    await screen.findByLabelText("文件内容");
    await userEvent.click(screen.getByRole("tab", { name: "版本" }));
    expect(screen.getAllByText("本机已批准").length).toBeGreaterThan(0);
    await userEvent.click(screen.getByRole("button", { name: "应用并重启" }));

    expect(fetchMock).toHaveBeenCalledWith(
      "/admin/runtimes/echo1/revisions/rev-3/apply?restart=true",
      expect.objectContaining({ method: "POST" })
    );
    expect(await screen.findByText("已应用并重启 rev-3")).toBeInTheDocument();
    confirm.mockRestore();
  });

  it("creates a revision with a message", async () => {
    const fetchMock = installFetch({
      "/admin/runtimes/echo1/workspace": () => jsonResponse(treeFixture),
      "/admin/runtimes/echo1/revisions": (_url, init) => {
        if (init?.method === "POST") {
          return jsonResponse({
            ...revisionsFixture.revisions[0],
            revision_id: "rev-3",
            status: "draft",
            message: "third"
          });
        }
        return jsonResponse(revisionsFixture);
      },
      "/admin/runtimes/echo1/workspace/file": () => jsonResponse(fileFixture)
    });
    renderWorkspace();

    await screen.findByLabelText("文件内容");
    const buttons = screen.getAllByRole("button", { name: "创建版本" });
    await userEvent.click(buttons[0]);
    const dialog = await screen.findByRole("dialog");
    await userEvent.type(within(dialog).getByLabelText("版本说明（可选）"), "third");
    await userEvent.click(within(dialog).getByRole("button", { name: "创建" }));

    expect(fetchMock).toHaveBeenCalledWith(
      "/admin/runtimes/echo1/revisions",
      expect.objectContaining({
        method: "POST",
        body: JSON.stringify({ message: "third" })
      })
    );
    expect(await screen.findByText("已创建版本 rev-3")).toBeInTheDocument();
  });

  it("shows an AI proposal and saves it", async () => {
    const proposalContent = "print('ai')\n";
    const fetchMock = installFetch({
      "/admin/runtimes/echo1/workspace": () => jsonResponse(treeFixture),
      "/admin/runtimes/echo1/revisions": () => jsonResponse(revisionsFixture),
      "/admin/runtimes/echo1/workspace/file": (_url, init) => {
        if (init?.method === "PUT") {
          return jsonResponse({ ...fileFixture, content: proposalContent, hash: "hash-ai" });
        }
        return jsonResponse(fileFixture);
      },
      "/admin/runtimes/echo1/assist": () =>
        jsonResponse({
          path: "app.py",
          content: proposalContent,
          diff: "--- a/app.py\n+++ b/app.py\n@@ -1 +1 @@\n-print('one')\n+print('ai')\n",
          provider: "openai",
          model: "test-model"
        })
    });
    renderWorkspace();

    await screen.findByLabelText("文件内容");
    await userEvent.click(screen.getByRole("button", { name: "AI 助手" }));
    await userEvent.type(await screen.findByLabelText("目标逻辑"), "replace the output");
    await userEvent.click(screen.getByRole("button", { name: "AI 生成 / 修改" }));

    expect(await screen.findByText("test-model")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "应用并保存" }));

    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining("/admin/runtimes/echo1/assist"),
      expect.objectContaining({ method: "POST" })
    );
    expect(await screen.findByText("AI 修改已保存")).toBeInTheDocument();
  });

  it("opens and closes the AI panel from the fixed right-side button", async () => {
    installFetch({
      "/admin/runtimes/echo1/workspace": () => jsonResponse(treeFixture),
      "/admin/runtimes/echo1/revisions": () => jsonResponse(revisionsFixture),
      "/admin/runtimes/echo1/workspace/file": () => jsonResponse(fileFixture)
    });
    renderWorkspace();
    await screen.findByLabelText("文件内容");
    expect(screen.queryByRole("complementary", { name: "AI 助手" })).not.toBeInTheDocument();

    const floatingButton = screen.getByRole("button", { name: "展开 AI 面板" });
    // Centering must live on a wrapper; MuiButton's :active transform would
    // otherwise replace translateY(-50%) and move the control while pressed.
    expect(floatingButton.style.transform).toBe("");
    await userEvent.click(floatingButton);
    expect(await screen.findByRole("complementary", { name: "AI 助手" })).toBeInTheDocument();
    expect(screen.getByText("快捷目标")).toBeInTheDocument();

    await userEvent.click(screen.getByRole("button", { name: "隐藏 AI 面板" }));
    expect(screen.queryByRole("complementary", { name: "AI 助手" })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "展开 AI 面板" })).toBeInTheDocument();
  });

  it("fills the goal from a quick prompt and links to model configuration on assistant errors", async () => {
    installFetch({
      "/admin/runtimes/echo1/workspace": () => jsonResponse(treeFixture),
      "/admin/runtimes/echo1/revisions": () => jsonResponse(revisionsFixture),
      "/admin/runtimes/echo1/workspace/file": () => jsonResponse(fileFixture),
      "/admin/runtimes/echo1/assist": () =>
        errorResponse("configure a default model provider and secret to use Runtime AI", 503, "ASSISTANT_NOT_CONFIGURED")
    });
    renderWorkspace();
    await screen.findByLabelText("文件内容");
    await userEvent.click(screen.getByRole("button", { name: "AI 助手" }));

    await userEvent.click(await screen.findByRole("button", { name: "补充注释" }));
    const goalInput = screen.getByLabelText("目标逻辑") as HTMLTextAreaElement;
    expect(goalInput.value).toContain("类型注解");

    await userEvent.click(screen.getByRole("button", { name: "AI 生成 / 修改" }));
    expect(await screen.findByText(/configure a default model provider/)).toBeInTheDocument();
    const configLinks = screen.getAllByRole("link", { name: "模型配置" });
    expect(configLinks.some((link) => link.getAttribute("href") === "/models")).toBe(true);
    expect(screen.getByRole("button", { name: "清空对话" })).toBeEnabled();
  });

  it("shows container controls for a container-backed runtime", async () => {
    const fetchMock = installFetch({
      "/admin/runtimes/echo1": () =>
        jsonResponse({
          runtime_name: "echo1",
          display_name: "echo1",
          source_kind: "managed",
          execution_kind: "container",
          editable: true,
          entrypoint: "app.py",
          workspace_kind: "managed-root",
          workspace_status: "ready",
          created_at: "2026-12-11T08:00:00Z",
          updated_at: "2026-12-11T08:00:00Z"
        }),
      "/admin/runtimes/echo1/workspace": () => jsonResponse(treeFixture),
      "/admin/runtimes/echo1/revisions": () => jsonResponse(revisionsFixture),
      "/admin/runtimes/echo1/workspace/file": () => jsonResponse(fileFixture),
      "/admin/runtimes/echo1/container": () =>
        jsonResponse({
          runtime_name: "echo1",
          container_id: "container-1",
          state: "running",
          running: true,
          revision_id: "rev-2"
        }),
      "/admin/runtimes/echo1/container/restart": () =>
        jsonResponse({
          runtime_name: "echo1",
          container_id: "container-2",
          state: "running",
          running: true,
          revision_id: "rev-2"
        })
    });
    // Persisted open flags restore AI and dock state after reload.
    window.localStorage.setItem("levier-runtime-ai-open", "true");
    window.localStorage.setItem("levier-runtime-terminal-dock-open", "true");
    window.localStorage.setItem("levier-runtime-dock-tab", "container");
    window.localStorage.setItem("levier-runtime-selected-file:echo1", "util.py");
    renderWorkspace();

    expect(await screen.findByText("容器")).toBeInTheDocument();
    expect(await screen.findByRole("complementary", { name: "AI 助手" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "收起面板" })).toBeInTheDocument();
    expect((await screen.findAllByText("util.py")).length).toBeGreaterThan(0);
    await userEvent.click(screen.getByRole("button", { name: "收起面板" }));
    expect(screen.getByRole("button", { name: "展开面板" })).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "展开面板" }));
    expect(screen.getByRole("button", { name: "收起面板" })).toBeInTheDocument();
    expect(screen.getByTestId("runtime-terminal")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("tab", { name: "容器" }));
    await userEvent.click(screen.getByRole("button", { name: "重启" }));
    expect(fetchMock).toHaveBeenCalledWith(
      "/admin/runtimes/echo1/container/restart",
      expect.objectContaining({ method: "POST" })
    );
    expect(await screen.findByText("容器已重启")).toBeInTheDocument();
  });

  it("renders markdown files in preview mode and can switch to source", async () => {
    const tree = {
      ...treeFixture,
      files: [
        ...treeFixture.files,
        {
          path: "README.md",
          size: 24,
          hash: "hash-readme",
          modified_at: "2026-12-11T08:00:00Z"
        }
      ]
    };
    installFetch({
      "/admin/runtimes/echo1/workspace": () => jsonResponse(tree),
      "/admin/runtimes/echo1/revisions": () => jsonResponse(revisionsFixture),
      "/admin/runtimes/echo1/workspace/file": (url) => {
        if (url.searchParams.get("path") === "README.md") {
          return jsonResponse({
            ...fileFixture,
            path: "README.md",
            content: "# Runtime Guide\n\nSome **bold** text.\n",
            hash: "hash-readme"
          });
        }
        return jsonResponse(fileFixture);
      }
    });
    renderWorkspace();

    await screen.findByLabelText("文件内容");
    await userEvent.click(screen.getByRole("button", { name: "README.md" }));
    expect(await screen.findByTestId("markdown-preview")).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Runtime Guide" })).toBeInTheDocument();
    expect(screen.queryByLabelText("文件内容")).not.toBeInTheDocument();

    await userEvent.click(screen.getByRole("button", { name: "源码" }));
    const editor = (await screen.findByLabelText("文件内容")) as HTMLTextAreaElement;
    expect(editor.value).toContain("Some **bold** text.");
  });

  it("deletes files and directories from the explorer", async () => {
    const tree = {
      ...treeFixture,
      files: [
        ...treeFixture.files,
        {
          path: "pkg/tool.py",
          size: 18,
          hash: "hash-tool",
          modified_at: "2026-12-11T08:00:00Z"
        }
      ]
    };
    const fetchMock = installFetch({
      "/admin/runtimes/echo1/workspace": () => jsonResponse(tree),
      "/admin/runtimes/echo1/revisions": () => jsonResponse(revisionsFixture),
      "/admin/runtimes/echo1/workspace/file": (url, init) => {
        if (init?.method === "DELETE") {
          return new Response(null, { status: 204 });
        }
        if (url.searchParams.get("path") === "pkg/tool.py") {
          return jsonResponse({ ...fileFixture, path: "pkg/tool.py", content: "print('tool')\n" });
        }
        return jsonResponse(fileFixture);
      }
    });
    const confirm = vi.spyOn(window, "confirm").mockReturnValue(true);
    renderWorkspace();

    await screen.findByLabelText("文件内容");
    await userEvent.click(screen.getByRole("button", { name: "删除文件 util.py" }));
    expect(confirm).toHaveBeenCalledWith("删除文件 util.py？");
    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining("/admin/runtimes/echo1/workspace/file?path=util.py"),
      expect.objectContaining({ method: "DELETE" })
    );
    expect(await screen.findByText("已删除文件 util.py")).toBeInTheDocument();

    await userEvent.click(screen.getByRole("button", { name: "删除目录 pkg" }));
    expect(confirm).toHaveBeenCalledWith("删除目录 pkg 及其中的所有文件？");
    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining("/admin/runtimes/echo1/workspace/file?path=pkg&recursive=true"),
      expect.objectContaining({ method: "DELETE" })
    );
    expect(await screen.findByText("已删除目录 pkg")).toBeInTheDocument();
    confirm.mockRestore();
  });
});
