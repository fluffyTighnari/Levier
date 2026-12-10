import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { errorResponse, installFetch, jsonResponse, never, renderWithRouter } from "../test/helpers";
import RunnersPage from "./RunnersPage";

const runnersFixture = {
  runners: [
    {
      runner_id: "host-1",
      status: "online",
      version: "0.2.0",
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

describe("RunnersPage", () => {
  it("shows a loading state", () => {
    installFetch({
      "/admin/runners": () => never<Response>(),
      "/admin/managed-processes": () => never<Response>()
    });
    renderWithRouter(<RunnersPage />);
    expect(screen.getAllByRole("status").length).toBeGreaterThan(0);
  });

  it("explains a deployment without runner storage", async () => {
    installFetch({
      "/admin/runners": () => errorResponse("runner registration is not configured", 501, "NOT_IMPLEMENTED"),
      "/admin/managed-processes": () => errorResponse("runner storage is not configured", 501, "NOT_IMPLEMENTED")
    });
    renderWithRouter(<RunnersPage />);
    expect(await screen.findByText("Runner API 未配置")).toBeInTheDocument();
  });

  it("shows runner and managed process state", async () => {
    installFetch({
      "/admin/runners": () => jsonResponse(runnersFixture),
      "/admin/managed-processes": () => jsonResponse(processesFixture)
    });
    renderWithRouter(<RunnersPage />);
    expect((await screen.findAllByText("host-1")).length).toBeGreaterThan(0);
    expect(screen.getByText("counter")).toBeInTheDocument();
    expect(screen.getByText("echo-runtime")).toBeInTheDocument();
    expect(screen.getAllByText("运行中").length).toBeGreaterThan(0);
    expect(screen.getAllByText("已停止").length).toBeGreaterThan(0);
  });

  it("starts an approved process and opens its logs", async () => {
    const fetchMock = installFetch({
      "/admin/runners": () => jsonResponse(runnersFixture),
      "/admin/managed-processes": () => jsonResponse(processesFixture),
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
});
