import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { logsFixture } from "../test/fixtures";
import { errorResponse, installFetch, jsonResponse, never, renderWithRouter } from "../test/helpers";
import LogsPage from "./LogsPage";

describe("LogsPage", () => {
  it("shows a loading state", () => {
    installFetch({ "/admin/logs": () => never<Response>() });
    renderWithRouter(<LogsPage />);
    expect(screen.getByText("正在加载…")).toBeInTheDocument();
  });

  it("shows an empty state", async () => {
    installFetch({ "/admin/logs": () => jsonResponse({ logs: [] }) });
    renderWithRouter(<LogsPage />);
    expect(await screen.findByText("还没有日志")).toBeInTheDocument();
  });

  it("explains a deployment without a log ring", async () => {
    installFetch({
      "/admin/logs": () => errorResponse("platform log ring is not configured", 501, "NOT_IMPLEMENTED")
    });
    renderWithRouter(<LogsPage />);
    expect(await screen.findByText("当前部署没有平台日志环")).toBeInTheDocument();
  });

  it("shows an error", async () => {
    installFetch({ "/admin/logs": () => errorResponse("list logs failed") });
    renderWithRouter(<LogsPage />);
    expect(await screen.findByText("加载失败")).toBeInTheDocument();
    expect(screen.getByText(/list logs failed/)).toBeInTheDocument();
  });

  it("renders log entries newest first", async () => {
    installFetch({ "/admin/logs": () => jsonResponse(logsFixture) });
    renderWithRouter(<LogsPage />);
    expect(await screen.findByText("tool invocation failed")).toBeInTheDocument();
    expect(screen.getByText("levier ready")).toBeInTheDocument();
    expect(screen.getAllByText("run_id=run_demo_0001").length).toBeGreaterThan(0);
    expect(screen.getAllByText("error").length).toBeGreaterThan(0);
  });
});
