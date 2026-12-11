import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { bindingsFixture, daemonsFixture } from "../test/fixtures";
import { errorResponse, installFetch, jsonResponse, never, renderWithRouter } from "../test/helpers";
import RuntimesPage from "./RuntimesPage";

type Routes = Parameters<typeof installFetch>[0];

function withProjects(routes: Routes): Routes {
  return {
    "/admin/runtime-projects": () => jsonResponse({ projects: [] }),
    ...routes
  };
}

describe("RuntimesPage", () => {
  it("shows a loading state", () => {
    installFetch(withProjects({ "/admin/daemons": () => never<Response>() }));
    renderWithRouter(<RuntimesPage />);
    expect(screen.getAllByText("正在加载…").length).toBeGreaterThan(0);
  });

  it("shows an empty state when no runtime is connected", async () => {
    installFetch(withProjects({ "/admin/daemons": () => jsonResponse({ daemons: [] }) }));
    renderWithRouter(<RuntimesPage />);
    expect(await screen.findByText("还没有 Runtime 连接")).toBeInTheDocument();
  });

  it("explains a deployment without a daemon hub", async () => {
    installFetch(
      withProjects({
        "/admin/daemons": () => errorResponse("daemon inventory is not configured", 501, "NOT_IMPLEMENTED")
      })
    );
    renderWithRouter(<RuntimesPage />);
    expect(await screen.findByText("当前部署没有 daemon hub")).toBeInTheDocument();
  });

  it("shows an error", async () => {
    installFetch(withProjects({ "/admin/daemons": () => errorResponse("list daemons failed") }));
    renderWithRouter(<RuntimesPage />);
    expect((await screen.findAllByText("加载失败")).length).toBeGreaterThan(0);
    expect(screen.getByText(/list daemons failed/)).toBeInTheDocument();
  });

  it("renders connected runtime capacity and bound apps", async () => {
    installFetch(
      withProjects({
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
      withProjects({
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
      withProjects({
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

  it("creates a virtual Runtime project", async () => {
    const fetchMock = installFetch(
      withProjects({
        "/admin/daemons": () => jsonResponse({ daemons: [] }),
        "/admin/runtime-projects": (_url, init) => {
          if (init?.method === "POST") {
            return jsonResponse(
              {
                runtime_name: "demo",
                display_name: "demo",
                template: "python",
                entrypoint: "runtime.py",
                file_count: 1,
                total_bytes: 100,
                created_at: "2026-12-11T00:00:00Z",
                updated_at: "2026-12-11T00:00:00Z"
              },
              201
            );
          }
          return jsonResponse({ projects: [] });
        }
      })
    );
    renderWithRouter(<RuntimesPage />);

    await userEvent.click(await screen.findByRole("button", { name: "创建 Runtime" }));
    await userEvent.type(screen.getByLabelText("Runtime 名称"), "demo");
    await userEvent.click(screen.getByRole("button", { name: "创建" }));

    expect(fetchMock).toHaveBeenCalledWith(
      "/admin/runtime-projects",
      expect.objectContaining({
        method: "POST",
        body: JSON.stringify({ name: "demo", description: "" })
      })
    );
  });
});

