import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { appFixture, appsFixture, bindingsFixture, daemonsFixture } from "../test/fixtures";
import { installFetch, jsonResponse, renderWithRouter } from "../test/helpers";
import PairsPage from "./PairsPage";

const pair = {
  pair_id: "pair-1",
  app_id: "app_counter",
  app_name: "counter-agent",
  tenant_id: "default",
  runtime_name: "echo1",
  weight: 3,
  enabled: true,
  created_at: "2026-12-10T08:00:00Z",
  updated_at: "2026-12-10T08:00:00Z"
};

const containerRuntime = {
  runtime_name: "echo1",
  display_name: "echo1",
  description: "container runtime",
  source_kind: "managed",
  execution_kind: "container",
  editable: true,
  entrypoint: "runtime.py",
  active_revision_id: "rev-1",
  labels: {},
  max_concurrent_runs: 0,
  workspace_kind: "managed-root",
  workspace_status: "ready",
  created_at: "2026-12-10T08:00:00Z",
  updated_at: "2026-12-10T08:00:00Z"
};

function installRoutes(
  overrides: Record<string, (url: URL, init?: RequestInit) => Response | Promise<Response>> = {}
) {
  return installFetch({
    "/admin/apps": () => jsonResponse(appsFixture),
    "/admin/runtimes": () => jsonResponse({ runtimes: [containerRuntime] }),
    "/admin/pairs": () => jsonResponse({ pairs: [pair] }),
    "/admin/daemons": () => jsonResponse(daemonsFixture),
    "/admin/app-bindings": () => jsonResponse(bindingsFixture),
    ...overrides
  });
}

describe("PairsPage", () => {
  it("explains when there is nothing to connect", async () => {
    installFetch({
      "/admin/apps": () => jsonResponse({ apps: [] }),
      "/admin/runtimes": () => jsonResponse({ runtimes: [] }),
      "/admin/pairs": () => jsonResponse({ pairs: [] }),
      "/admin/daemons": () => jsonResponse({ daemons: [] }),
      "/admin/app-bindings": () => jsonResponse({ bindings: [] })
    });
    renderWithRouter(<PairsPage />);
    expect(await screen.findByText("还没有 App 或 Runtime")).toBeInTheDocument();
  });

  it("filters the graph and table to the selected app", async () => {
    const secondApp = { ...appsFixture.apps[0], app_id: "app_second", name: "second-app" };
    const secondRuntime = { ...containerRuntime, runtime_name: "react1" };
    const secondPair = {
      ...pair,
      pair_id: "pair-2",
      app_id: secondApp.app_id,
      app_name: secondApp.name,
      runtime_name: "react1"
    };
    installRoutes({
      "/admin/apps": () => jsonResponse({ apps: [appsFixture.apps[0], secondApp] }),
      "/admin/runtimes": () => jsonResponse({ runtimes: [containerRuntime, secondRuntime] }),
      "/admin/pairs": () => jsonResponse({ pairs: [pair, secondPair] })
    });
    renderWithRouter(<PairsPage />);

    const table = await screen.findByLabelText("Pair 列表");
    expect(within(table).getByText("echo1")).toBeInTheDocument();
    expect(within(table).queryByText("react1")).not.toBeInTheDocument();
    expect(await screen.findByText("w3 · 默认")).toBeInTheDocument();

    await userEvent.click(screen.getByLabelText("选择 App"));
    await userEvent.click(await screen.findByRole("option", { name: /second-app/ }));

    await waitFor(() => {
      const scoped = screen.getByLabelText("Pair 列表");
      expect(within(scoped).getByText("react1")).toBeInTheDocument();
      expect(within(scoped).queryByText("echo1")).not.toBeInTheDocument();
    });
  });

  it("updates a pair weight and enabled state", async () => {
    const fetchMock = installRoutes({
      "/admin/pairs": (_url, init) =>
        init?.method === "PUT"
          ? jsonResponse({ ...pair, weight: 5, enabled: false })
          : jsonResponse({ pairs: [pair] })
    });
    renderWithRouter(<PairsPage />);

    await userEvent.click(await screen.findByRole("button", { name: "编辑 pair counter-agent echo1" }));
    const dialog = await screen.findByRole("dialog");
    const weight = within(dialog).getByLabelText("权重");
    await userEvent.clear(weight);
    await userEvent.type(weight, "5");
    await userEvent.click(within(dialog).getByLabelText("启用该候选路由"));
    await userEvent.click(within(dialog).getByRole("button", { name: "保存" }));

    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        "/admin/pairs/pair-1",
        expect.objectContaining({
          method: "PUT",
          body: JSON.stringify({ weight: 5, enabled: false })
        })
      )
    );
  });

  it("starts a container runtime and probes the pair", async () => {
    const fetchMock = installRoutes({
      "/admin/runtimes/echo1/container/start": () =>
        jsonResponse({ runtime_name: "echo1", state: "running", running: true }),
      "/admin/runtimes/echo1/container": () =>
        jsonResponse({ runtime_name: "echo1", state: "running", running: true }),
      "/admin/pairs/pair-1/probe": () =>
        jsonResponse({
          ok: true,
          checks: [{ name: "app.connected", ok: true, severity: "info", detail: "1 live connection" }],
          duration_ms: 3
        })
    });
    renderWithRouter(<PairsPage />);

    await userEvent.click(await screen.findByRole("button", { name: "启动" }));

    expect(await screen.findByText("连接检查通过")).toBeInTheDocument();
    expect(await screen.findByRole("button", { name: "测试 Run" })).toBeEnabled();
    expect(fetchMock).toHaveBeenCalledWith(
      "/admin/runtimes/echo1/container/start",
      expect.objectContaining({ method: "POST" })
    );
    expect(fetchMock).toHaveBeenCalledWith(
      "/admin/pairs/pair-1/probe",
      expect.objectContaining({ method: "POST" })
    );
  });

  it("creates a candidate route by clicking a target runtime", async () => {
    const fetchMock = installRoutes({
      "/admin/pairs": (_url, init) =>
        init?.method === "POST"
          ? jsonResponse(
              {
                ...pair,
                pair_id: "pair-new",
                runtime_name: "echo1",
                app_id: "app_counter",
                app_name: "counter-agent"
              },
              201
            )
          : jsonResponse({ pairs: [] })
    });
    renderWithRouter(<PairsPage />);

    await userEvent.click(await screen.findByRole("button", { name: "Runtime echo1" }));

    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        "/admin/pairs",
        expect.objectContaining({
          method: "POST",
          body: JSON.stringify({ app_id: "app_counter", runtime_name: "echo1", weight: 1 })
        })
      )
    );
    expect(await screen.findByText("已连接 counter-agent → echo1")).toBeInTheDocument();
  });

  it("submits a routed test run without an explicit runtime", async () => {
    const fetchMock = installRoutes({
      "/admin/pairs/pair-1/probe": () =>
        jsonResponse({
          ok: true,
          checks: [{ name: "app.connected", ok: true, severity: "info", detail: "1 live connection" }],
          duration_ms: 2
        }),
      "/api/v1/runs": () => jsonResponse({ run_id: "run-route", status: "queued" }),
      "/api/v1/runs/run-route": () => jsonResponse({ status: "completed", runtime_name: "echo1" })
    });
    renderWithRouter(<PairsPage />);

    await userEvent.click(await screen.findByRole("button", { name: "测试" }));
    await userEvent.click(await screen.findByLabelText("按 Pair 路由选择 Runtime（不指定 runtime_name）"));
    await userEvent.click(screen.getByRole("button", { name: "提交测试 Run" }));

    const call = fetchMock.mock.calls.find(([url]) => url === "/api/v1/runs");
    const body = JSON.parse(String(call?.[1]?.body));
    expect(body.runtime_name).toBeUndefined();
    expect(await screen.findByText("Runtime: echo1", {}, { timeout: 5000 })).toBeInTheDocument();
  });

  it("blocks a test run while the App has no live connection", async () => {
    const fetchMock = installRoutes({
      "/admin/apps": () =>
        jsonResponse({ apps: [{ ...appFixture, websocket_connections: 0 }] })
    });
    renderWithRouter(<PairsPage />);

    await userEvent.click(await screen.findByRole("button", { name: "测试" }));
    expect(
      await screen.findByText("App 当前没有在线连接；请先启动 App 再测试，否则本地工具无法调用。")
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "提交测试 Run" })).toBeDisabled();
    expect(fetchMock.mock.calls.find(([url]) => url === "/api/v1/runs")).toBeUndefined();
  });
});
