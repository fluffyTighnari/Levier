import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { bindingsFixture, daemonsFixture } from "../test/fixtures";
import { errorResponse, installFetch, jsonResponse, never, renderWithRouter } from "../test/helpers";
import RuntimesPage from "./RuntimesPage";

type Routes = Parameters<typeof installFetch>[0];

function withRuntimes(routes: Routes): Routes {
  return {
    "/admin/runtimes": () => jsonResponse({ runtimes: [] }),
    ...routes
  };
}

const demoRuntime = {
  runtime_name: "demo",
  display_name: "demo",
  description: "A managed runtime",
  source_kind: "managed",
  execution_kind: "runner",
  editable: true,
  entrypoint: "runtime.py",
  active_revision_id: "rev-1",
  labels: {},
  max_concurrent_runs: 0,
  workspace_kind: "managed-root",
  workspace_status: "ready",
  created_at: "2026-12-11T00:00:00Z",
  updated_at: "2026-12-11T00:00:00Z"
};

describe("RuntimesPage", () => {
  it("shows a loading state", () => {
    installFetch(withRuntimes({ "/admin/daemons": () => never<Response>() }));
    renderWithRouter(<RuntimesPage />);
    expect(screen.getAllByText("正在加载…").length).toBeGreaterThan(0);
  });

  it("shows an empty state when no runtime is connected", async () => {
    installFetch(withRuntimes({ "/admin/daemons": () => jsonResponse({ daemons: [] }) }));
    renderWithRouter(<RuntimesPage />);
    expect(await screen.findByText("还没有 Runtime 连接")).toBeInTheDocument();
  });

  it("explains a deployment without a daemon hub", async () => {
    installFetch(
      withRuntimes({
        "/admin/daemons": () => errorResponse("daemon inventory is not configured", 501, "NOT_IMPLEMENTED")
      })
    );
    renderWithRouter(<RuntimesPage />);
    expect(await screen.findByText("当前部署没有 daemon hub")).toBeInTheDocument();
  });

  it("shows an error", async () => {
    installFetch(withRuntimes({ "/admin/daemons": () => errorResponse("list daemons failed") }));
    renderWithRouter(<RuntimesPage />);
    expect((await screen.findAllByText("加载失败")).length).toBeGreaterThan(0);
    expect(screen.getByText(/list daemons failed/)).toBeInTheDocument();
  });

  it("renders canonical runtimes", async () => {
    installFetch(
      withRuntimes({
        "/admin/daemons": () => jsonResponse({ daemons: [] }),
        "/admin/runtimes": () => jsonResponse({ runtimes: [demoRuntime] })
      })
    );
    renderWithRouter(<RuntimesPage />);
    expect(await screen.findByText("demo")).toBeInTheDocument();
    expect(screen.getByText("托管")).toBeInTheDocument();
    expect(screen.getByText("Runner")).toBeInTheDocument();
    expect(screen.getByText("managed-root")).toBeInTheDocument();
  });

  it("updates runtime metadata", async () => {
    const fetchMock = installFetch(
      withRuntimes({
        "/admin/daemons": () => jsonResponse({ daemons: [] }),
        "/admin/runtimes": () => jsonResponse({ runtimes: [demoRuntime] }),
        "/admin/runtimes/demo": () =>
          jsonResponse({ ...demoRuntime, display_name: "Demo Runtime", max_concurrent_runs: 3 })
      })
    );
    renderWithRouter(<RuntimesPage />);

    await userEvent.click(await screen.findByRole("button", { name: "编辑元数据 demo" }));
    const dialog = await screen.findByRole("dialog");
    const display = within(dialog).getByLabelText("显示名称");
    await userEvent.clear(display);
    await userEvent.type(display, "Demo Runtime");
    const maxRuns = within(dialog).getByLabelText("最大并发 Run");
    await userEvent.clear(maxRuns);
    await userEvent.type(maxRuns, "3");
    const labels = within(dialog).getByLabelText("Labels");
    await userEvent.type(labels, "tier=gold");
    await userEvent.click(within(dialog).getByRole("button", { name: "保存" }));

    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        "/admin/runtimes/demo",
        expect.objectContaining({
          method: "PATCH",
          body: JSON.stringify({
            display_name: "Demo Runtime",
            description: "A managed runtime",
            max_concurrent_runs: 3,
            labels: { tier: "gold" }
          })
        })
      )
    );
  });

  it("renders connected runtime capacity and bound apps", async () => {
    installFetch(
      withRuntimes({
        "/admin/daemons": () => jsonResponse(daemonsFixture),
        "/admin/app-bindings": () => jsonResponse(bindingsFixture)
      })
    );
    renderWithRouter(<RuntimesPage />);
    expect(await screen.findByText("echo-local-1")).toBeInTheDocument();
    expect(screen.getByText("echo1")).toBeInTheDocument();
    expect(screen.getByText("在线")).toBeInTheDocument();
    expect(screen.getAllByText("健康").length).toBeGreaterThan(0);
    expect(screen.getAllByText("3").length).toBeGreaterThan(0);
    expect(screen.getByText("counter-agent")).toBeInTheDocument();
  });

  it("shows bindings whose runtime is offline", async () => {
    installFetch(
      withRuntimes({
        "/admin/daemons": () => jsonResponse({ daemons: [] }),
        "/admin/app-bindings": () =>
          jsonResponse({
            bindings: [
              {
                app_id: "app_counter",
                app_name: "counter-agent",
                tenant_id: "default",
                runtime_name: "react1",
                updated_at: "2026-12-10T08:00:00Z"
              }
            ]
          })
      })
    );
    renderWithRouter(<RuntimesPage />);
    expect(await screen.findByText("已绑定但未连接的 Runtime")).toBeInTheDocument();
    expect(screen.getByText("react1")).toBeInTheDocument();
    expect(screen.getByText(/counter-agent/)).toBeInTheDocument();
  });

  it("checks a runtime through the probe endpoint", async () => {
    const fetchMock = installFetch(
      withRuntimes({
        "/admin/daemons": () => jsonResponse(daemonsFixture),
        "/admin/app-bindings": () => jsonResponse(bindingsFixture),
        "/admin/probes": () =>
          jsonResponse({
            ok: true,
            runtime_name: "echo1",
            runtime_source: "request",
            checks: [{ name: "runtime.online", ok: true, severity: "info", detail: "1 live instance" }],
            duration_ms: 2
          })
      })
    );
    renderWithRouter(<RuntimesPage />);

    const buttons = await screen.findAllByRole("button", { name: "检查" });
    await userEvent.click(buttons[0]);

    expect(await screen.findByText(/检查通过/)).toBeInTheDocument();
    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining("/admin/probes"),
      expect.objectContaining({ method: "POST" })
    );
  });

  it("creates a managed Runtime", async () => {
    const fetchMock = installFetch(
      withRuntimes({
        "/admin/daemons": () => jsonResponse({ daemons: [] }),
        "/admin/runtimes": (_url, init) => {
          if (init?.method === "POST") {
            return jsonResponse(demoRuntime, 201);
          }
          return jsonResponse({ runtimes: [] });
        }
      })
    );
    renderWithRouter(<RuntimesPage />);

    await userEvent.click(await screen.findByRole("button", { name: "创建 Runtime" }));
    await userEvent.type(screen.getByLabelText("Runtime 名称"), "demo");
    await userEvent.click(screen.getByRole("button", { name: "创建" }));

    expect(fetchMock).toHaveBeenCalledWith(
      "/admin/runtimes",
      expect.objectContaining({
        method: "POST",
        body: JSON.stringify({ name: "demo", description: "" })
      })
    );
  });

  it("clones a Runtime into a new managed Runtime", async () => {
    const fetchMock = installFetch(
      withRuntimes({
        "/admin/daemons": () => jsonResponse({ daemons: [] }),
        "/admin/runtimes": (_url, init) => {
          if (init?.method === "GET") {
            return jsonResponse({ runtimes: [demoRuntime] });
          }
          return jsonResponse({ ...demoRuntime, runtime_name: "demo-copy" }, 201);
        },
        "/admin/runtimes/demo/clone": () =>
          jsonResponse({ ...demoRuntime, runtime_name: "demo-copy" }, 201)
      })
    );
    renderWithRouter(<RuntimesPage />);

    await userEvent.click(await screen.findByRole("button", { name: "克隆 demo" }));
    const dialog = await screen.findByRole("dialog");
    const name = within(dialog).getByLabelText("新 Runtime 名称") as HTMLInputElement;
    expect(name.value).toBe("demo-copy");
    await userEvent.click(within(dialog).getByRole("button", { name: "克隆" }));

    expect(fetchMock).toHaveBeenCalledWith(
      "/admin/runtimes/demo/clone",
      expect.objectContaining({
        method: "POST",
        body: JSON.stringify({ new_name: "demo-copy", description: "A managed runtime" })
      })
    );
  });

  it("imports an allowlisted host directory", async () => {
    const fetchMock = installFetch(
      withRuntimes({
        "/admin/daemons": () => jsonResponse({ daemons: [] }),
        "/admin/runtimes/import": () =>
          jsonResponse(
            {
              runtime: { ...demoRuntime, runtime_name: "imported" },
              imported_files: 2,
              skipped_files: 1
            },
            201
          )
      })
    );
    renderWithRouter(<RuntimesPage />);

    await userEvent.click(await screen.findByRole("button", { name: "导入 Runtime" }));
    const dialog = await screen.findByRole("dialog");
    await userEvent.type(within(dialog).getByLabelText("Runtime 名称"), "imported");
    await userEvent.type(within(dialog).getByLabelText("源路径"), "/data/imports/repo");
    await userEvent.click(within(dialog).getByRole("button", { name: "导入" }));

    expect(fetchMock).toHaveBeenCalledWith(
      "/admin/runtimes/import",
      expect.objectContaining({
        method: "POST",
        body: JSON.stringify({
          name: "imported",
          source_path: "/data/imports/repo",
          description: ""
        })
      })
    );
  });
});
