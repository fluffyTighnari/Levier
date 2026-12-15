import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { errorResponse, installFetch, jsonResponse, never, renderWithRouter } from "../test/helpers";
import RunnersPage from "./RunnersPage";

const runnersFixture = {
  runners: [
    {
      runner_id: "host-1",
      status: "online",
      version: "1.0.0",
      hostname: "localhost",
      online: true,
      process_count: 2,
      running_processes: 1,
      registered_at: "2026-12-10T08:00:00Z",
      last_seen_at: "2026-12-10T08:01:00Z",
      lease_expires_at: "2026-12-10T08:02:00Z",
      updated_at: "2026-12-10T08:01:00Z"
    }
  ]
};

const processesFixture = {
  processes: [
    {
      process_id: "proc-counter",
      runner_id: "host-1",
      kind: "app",
      name: "counter",
      app_id: "app-1",
      app_name: "counter-agent",
      desired_state: "running",
      actual_state: "running",
      pid: 4321,
      updated_at: "2026-12-10T08:01:00Z"
    },
    {
      process_id: "proc-echo",
      runner_id: "host-1",
      kind: "runtime",
      name: "echo-runtime",
      desired_state: "stopped",
      actual_state: "stopped",
      pid: 0,
      updated_at: "2026-12-10T08:01:00Z"
    }
  ]
};

const appsFixture = {
  apps: [
    {
      app_id: "app-1",
      tenant_id: "default",
      name: "counter-agent",
      multiagent: false,
      status: "active",
      websocket_connections: 1,
      connections: [
        {
          connection_id: "conn-1",
          runner_id: "host-1",
          spec_name: "counter",
          connected_at: "2026-12-10T08:01:00Z"
        }
      ],
      created_at: "2026-12-10T08:00:00Z",
      updated_at: "2026-12-10T08:01:00Z"
    }
  ]
};

describe("RunnersPage", () => {
  it("shows a loading state", () => {
    installFetch({
      "/admin/runners": () => never<Response>(),
      "/admin/managed-processes": () => never<Response>(),
      "/admin/apps": () => never<Response>()
    });
    renderWithRouter(<RunnersPage />);
    expect(screen.getAllByRole("status").length).toBeGreaterThan(0);
  });

  it("explains a deployment without runner storage", async () => {
    installFetch({
      "/admin/runners": () => errorResponse("runner registration is not configured", 501, "NOT_IMPLEMENTED"),
      "/admin/managed-processes": () => errorResponse("runner storage is not configured", 501, "NOT_IMPLEMENTED"),
      "/admin/apps": () => errorResponse("app storage is not configured", 501, "NOT_IMPLEMENTED")
    });
    renderWithRouter(<RunnersPage />);
    expect(await screen.findByText("Runner API 未配置")).toBeInTheDocument();
  });

  it("shows runner and managed process state", async () => {
    installFetch({
      "/admin/runners": () => jsonResponse(runnersFixture),
      "/admin/managed-processes": () => jsonResponse(processesFixture),
      "/admin/apps": () => jsonResponse(appsFixture)
    });
    renderWithRouter(<RunnersPage />);
    expect((await screen.findAllByText("host-1")).length).toBeGreaterThan(0);
    expect(screen.getByText("counter")).toBeInTheDocument();
    expect(screen.getByText("echo-runtime")).toBeInTheDocument();
    expect(screen.getAllByText("运行中").length).toBeGreaterThan(0);
    expect(screen.getAllByText("已停止").length).toBeGreaterThan(0);
    expect(screen.getByText("App 已连接")).toBeInTheDocument();
  });

  it("generates a runner.yaml with embedded tokens", async () => {
    installFetch({
      "/admin/runners": () => jsonResponse({ runners: [] }),
      "/admin/managed-processes": () => jsonResponse({ processes: [] }),
      "/admin/apps": () => jsonResponse({ apps: [] }),
      "/admin/runner/setup": () =>
        jsonResponse({ runner_token: "runner-secret", runtime_token: "runtime-secret" })
    });
    renderWithRouter(<RunnersPage />);

    expect(await screen.findByText("托管宿主路径")).toBeInTheDocument();
    await userEvent.type(screen.getByLabelText("宿主路径"), "D:\\Workspace\\my-app");
    const preview = await screen.findByText(
      (_, element) => element?.tagName === "PRE" && element.textContent?.includes("specs:") === true
    );
    await waitFor(() => expect(preview.textContent).toContain('token: "••••••••"'));
    expect(preview.textContent).toContain("kind: app");
    expect(preview.textContent).toContain('cwd: "D:\\\\Workspace\\\\my-app"');
    expect(preview.textContent).not.toContain("app_roots");
    expect(preview.textContent).not.toContain("runner-secret");
  });

  it("starts an approved process and opens its logs", async () => {
    const fetchMock = installFetch({
      "/admin/runners": () => jsonResponse(runnersFixture),
      "/admin/managed-processes": () => jsonResponse(processesFixture),
      "/admin/apps": () => jsonResponse(appsFixture),
      "/admin/managed-processes/echo-runtime/start": () =>
        jsonResponse({
          process: {
            ...processesFixture.processes[1],
            desired_state: "running"
          }
        }),
      "/admin/managed-processes/counter/logs": () =>
        jsonResponse({
          runner_id: "host-1",
          name: "counter",
          logs: [
            {
              seq: 1,
              runner_id: "host-1",
              name: "counter",
              stream: "stdout",
              line: "hello from counter",
              ts: "2026-12-10T08:01:00Z"
            }
          ]
        })
    });
    renderWithRouter(<RunnersPage />);

    await screen.findByText("echo-runtime");
    const startButtons = screen.getAllByRole("button", { name: "启动" });
    await userEvent.click(startButtons[0]);
    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining("/admin/managed-processes/echo-runtime/start"),
      expect.objectContaining({ method: "POST" })
    );

    await userEvent.click(await screen.findByRole("button", { name: "查看日志：counter" }));
    expect(await screen.findByText("hello from counter")).toBeInTheDocument();
  });

  it("does not link a kind: process spec to an App source", async () => {
    installFetch({
      "/admin/runners": () => jsonResponse(runnersFixture),
      "/admin/managed-processes": () =>
        jsonResponse({
          processes: [
            {
              process_id: "proc-worker",
              runner_id: "host-1",
              kind: "process",
              name: "worker",
              desired_state: "running",
              actual_state: "running",
              pid: 99,
              updated_at: "2026-12-10T08:01:00Z"
            }
          ]
        }),
      "/admin/apps": () =>
        jsonResponse({
          apps: [
            {
              app_id: "app-1",
              tenant_id: "default",
              name: "counter-agent",
              multiagent: false,
              status: "active",
              websocket_connections: 1,
              connections: [
                {
                  connection_id: "conn-1",
                  runner_id: "host-1",
                  spec_name: "worker",
                  connected_at: "2026-12-10T08:01:00Z"
                }
              ],
              created_at: "2026-12-10T08:00:00Z",
              updated_at: "2026-12-10T08:01:00Z"
            }
          ]
        })
    });
    renderWithRouter(<RunnersPage />);
    expect(await screen.findByText("worker")).toBeInTheDocument();
    expect(screen.getByText("Process")).toBeInTheDocument();
    expect(screen.queryByText("App 已连接")).not.toBeInTheDocument();
    expect(screen.queryByText("App 未连接")).not.toBeInTheDocument();
  });
});
