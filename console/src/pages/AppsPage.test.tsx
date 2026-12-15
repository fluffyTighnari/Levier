import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { appFixture, appsFixture, bindingsFixture, daemonsFixture } from "../test/fixtures";
import { errorResponse, installFetch, jsonResponse, never, renderWithRouter } from "../test/helpers";
import AppsPage from "./AppsPage";

function installRoutes(overrides: Record<string, (url: URL, init?: RequestInit) => Response | Promise<Response>> = {}) {
  return installFetch({
    "/admin/apps": () => jsonResponse(appsFixture),
    "/admin/app-bindings": () => jsonResponse(bindingsFixture),
    "/admin/daemons": () => jsonResponse(daemonsFixture),
    ...overrides
  });
}

describe("AppsPage", () => {
  it("shows a loading state", () => {
    installRoutes({
      "/admin/apps": () => never<Response>(),
      "/admin/app-bindings": () => never<Response>(),
      "/admin/daemons": () => never<Response>()
    });
    renderWithRouter(<AppsPage />);
    expect(screen.getByText("正在加载…")).toBeInTheDocument();
  });

  it("shows an empty state", async () => {
    installRoutes({
      "/admin/apps": () => jsonResponse({ apps: [] }),
      "/admin/app-bindings": () => jsonResponse({ bindings: [] }),
      "/admin/daemons": () => jsonResponse({ daemons: [] })
    });
    renderWithRouter(<AppsPage />);
    expect(await screen.findByText("还没有 App")).toBeInTheDocument();
  });

  it("shows an error", async () => {
    installRoutes({ "/admin/apps": () => errorResponse("list apps failed") });
    renderWithRouter(<AppsPage />);
    expect(await screen.findByText("加载失败")).toBeInTheDocument();
    expect(screen.getByText(/list apps failed/)).toBeInTheDocument();
  });

  it("renders the app registry with its default runtime", async () => {
    installRoutes();
    renderWithRouter(<AppsPage />);
    expect((await screen.findAllByText("counter-agent")).length).toBeGreaterThan(0);
    expect(screen.getAllByText("app_counter").length).toBeGreaterThan(0);
    expect(screen.getAllByText("活跃").length).toBeGreaterThan(0);
    expect(screen.getAllByText("echo1").length).toBeGreaterThan(0);
    expect(screen.getAllByText("在线 1").length).toBeGreaterThan(0);
    expect(screen.getByText("Default runtime")).toBeInTheDocument();
  });

  it("saves a default runtime binding", async () => {
    const fetchMock = installRoutes({
      "/admin/app-bindings": () => jsonResponse({ bindings: [] }),
      "/admin/apps/app_counter/binding": (_url, init) =>
        init?.method === "PUT"
          ? jsonResponse({
              app_id: "app_counter",
              app_name: "counter-agent",
              tenant_id: "default",
              runtime_name: "echo1",
              updated_at: "2026-12-10T08:00:00Z"
            })
          : jsonResponse({ error: { code: "NOT_FOUND", message: "binding not found" } }, 404)
    });
    renderWithRouter(<AppsPage />);

    const select = await screen.findByRole("combobox", { name: "counter-agent 默认 Runtime" });
    await userEvent.click(select);
    await userEvent.click(await screen.findByRole("option", { name: "echo1" }));
    expect(await screen.findByText("已绑定默认 Runtime：echo1")).toBeInTheDocument();
    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining("/admin/apps/app_counter/binding"),
      expect.objectContaining({ method: "PUT" })
    );
  });

  it("warns about duplicate app connections", async () => {
    installRoutes({
      "/admin/apps": () =>
        jsonResponse({
          apps: [
            {
              ...appFixture,
              websocket_connections: 2,
              connections: [
                {
                  connection_id: "conn-1",
                  runner_id: "host-1",
                  spec_name: "counter",
                  connected_at: "2026-12-10T08:01:00Z"
                },
                {
                  connection_id: "conn-2",
                  connected_at: "2026-12-10T08:02:00Z"
                }
              ]
            }
          ]
        })
    });
    renderWithRouter(<AppsPage />);
    expect(await screen.findByText("重复连接：2")).toBeInTheDocument();
    expect(screen.getByText(/host-1\/counter/)).toBeInTheDocument();
  });

  it("runs a connectivity probe without creating a run", async () => {
    const fetchMock = installRoutes({
      "/admin/probes": () =>
        jsonResponse({
          ok: true,
          app_id: "app_counter",
          runtime_name: "echo1",
          runtime_source: "app_binding",
          checks: [
            { name: "app.connected", ok: true, severity: "info", detail: "1 live connection" },
            { name: "runtime.online", ok: true, severity: "info", detail: "1 live instance" }
          ],
          duration_ms: 3
        })
    });
    renderWithRouter(<AppsPage />);

    await userEvent.click(await screen.findByRole("button", { name: /检查连接：counter-agent/ }));

    expect(await screen.findByText(/检查通过/)).toBeInTheDocument();
    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining("/admin/probes"),
      expect.objectContaining({ method: "POST" })
    );
  });

  it("connects an app through the CLI handoff", async () => {
    const fetchMock = installRoutes();
    renderWithRouter(<AppsPage />);

    await userEvent.click(await screen.findByRole("button", { name: "接入 App" }));
    const dialog = await screen.findByRole("dialog");
    await userEvent.type(within(dialog).getByLabelText("App 名称"), "counter-agent");
    expect(within(dialog).getByText(/levier init --name counter-agent/)).toBeInTheDocument();
    await userEvent.click(within(dialog).getByRole("button", { name: "我已运行，开始等待" }));

    expect(await screen.findByText("已接入 counter-agent")).toBeInTheDocument();
    expect(fetchMock).toHaveBeenCalledWith(
      "/admin/apps",
      expect.objectContaining({ method: "GET" })
    );
  });

  it("initializes an app through a runner without writing app.py", async () => {
    const completedTask = {
      task_id: "task-1",
      runner_id: "host-1",
      app_name: "new-app",
      project_dir: "D:/apps/new-app",
      status: "completed",
      app_id: "app_new",
      credentials_path: "D:/apps/new-app/.levier/credentials.json",
      project_config_path: "D:/apps/new-app/.levier.json",
      created_at: "2026-12-10T08:00:00Z",
      updated_at: "2026-12-10T08:00:01Z"
    };
    const fetchMock = installRoutes({
      "/admin/runners": () =>
        jsonResponse({
          runners: [
            {
              runner_id: "host-1",
              status: "online",
              online: true,
              hostname: "localhost",
              process_count: 0,
              running_processes: 0
            }
          ]
        }),
      "/admin/app-init-tasks": (_url, init) =>
        init?.method === "POST"
          ? jsonResponse({ ...completedTask, status: "queued" }, 202)
          : jsonResponse(completedTask),
      "/admin/app-init-tasks/task-1": () => jsonResponse(completedTask)
    });
    renderWithRouter(<AppsPage />);

    await userEvent.click(await screen.findByRole("button", { name: "接入 App" }));
    const dialog = await screen.findByRole("dialog");
    await userEvent.click(within(dialog).getByRole("tab", { name: "Runner 初始化" }));
    await userEvent.type(within(dialog).getByLabelText("项目目录"), "D:/apps/new-app");
    await userEvent.type(within(dialog).getByLabelText("App 名称"), "new-app");
    await userEvent.click(within(dialog).getByRole("button", { name: "在 Runner 上初始化" }));

    expect(fetchMock).toHaveBeenCalledWith(
      "/admin/app-init-tasks",
      expect.objectContaining({
        method: "POST",
        body: JSON.stringify({
          runner_id: "host-1",
          app_name: "new-app",
          project_dir: "D:/apps/new-app",
          runtime_name: "",
          mcp_refs: ""
        })
      })
    );
    expect(await screen.findByText("Runner 已完成初始化。")).toBeInTheDocument();
    expect(screen.getAllByText(/credentials.json/).length).toBeGreaterThan(0);
  });

  it("rotates an app key and shows the one-time replacement", async () => {
    vi.spyOn(window, "confirm").mockReturnValue(true);
    const fetchMock = installRoutes({
      "/admin/apps/app_counter/rotate-key": () => jsonResponse({ api_key: "secret-rotated" })
    });
    renderWithRouter(<AppsPage />);

    await userEvent.click(
      await screen.findByRole("button", { name: "轮换 counter-agent 的 API key" })
    );

    expect(fetchMock).toHaveBeenCalledWith(
      "/admin/apps/app_counter/rotate-key",
      expect.objectContaining({ method: "POST" })
    );
    await userEvent.click(await screen.findByRole("button", { name: "显示" }));
    expect(await screen.findByText("secret-rotated")).toBeInTheDocument();
  });

  it("disables an app", async () => {
    const fetchMock = installRoutes({
      "/admin/apps/app_counter/status": () =>
        jsonResponse({ ...appsFixture.apps[0], status: "disabled" })
    });
    renderWithRouter(<AppsPage />);

    await userEvent.click(await screen.findByRole("button", { name: "禁用" }));

    expect(fetchMock).toHaveBeenCalledWith(
      "/admin/apps/app_counter/status",
      expect.objectContaining({
        method: "PUT",
        body: JSON.stringify({ status: "disabled" })
      })
    );
  });
});
