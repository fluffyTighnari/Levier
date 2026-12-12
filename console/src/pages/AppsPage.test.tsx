import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { appsFixture, bindingsFixture, daemonsFixture } from "../test/fixtures";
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
    expect(screen.getByText("活跃")).toBeInTheDocument();
    expect(screen.getAllByText("echo1").length).toBeGreaterThan(0);
    expect(screen.getByText("在线 1")).toBeInTheDocument();
    expect(screen.getByText("App → Runtime 关系")).toBeInTheDocument();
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

  it("registers an app and shows the one-time API key", async () => {
    const fetchMock = installRoutes({
      "/admin/apps": (_url, init) =>
        init?.method === "POST"
          ? jsonResponse(
              {
                app: { ...appsFixture.apps[0], app_id: "app_new", name: "new-app" },
                api_key: "secret-key-once"
              },
              201
            )
          : jsonResponse(appsFixture)
    });
    renderWithRouter(<AppsPage />);

    await userEvent.click(await screen.findByRole("button", { name: "注册 App" }));
    const dialog = await screen.findByRole("dialog");
    await userEvent.type(within(dialog).getByLabelText("App 名称"), "new-app");
    await userEvent.click(within(dialog).getByRole("button", { name: "注册" }));

    expect(fetchMock).toHaveBeenCalledWith(
      "/admin/apps",
      expect.objectContaining({
        method: "POST",
        body: JSON.stringify({ name: "new-app", multiagent: false })
      })
    );
    expect(await screen.findByText("secret-key-once")).toBeInTheDocument();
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
