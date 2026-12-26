import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { appsFixture, runsFixture, statusFixture } from "../test/fixtures";
import { errorResponse, installFetch, jsonResponse, never, renderWithRouter } from "../test/helpers";
import RunsPage from "./RunsPage";

function installRoutes(overrides: Record<string, (url: URL, init?: RequestInit) => Response | Promise<Response>> = {}) {
  return installFetch({
    "/status": () => jsonResponse(statusFixture),
    "/admin/apps": () => jsonResponse(appsFixture),
    "/admin/runs": () => jsonResponse(runsFixture),
    ...overrides
  });
}

describe("RunsPage", () => {
  it("shows a loading state", () => {
    installRoutes({ "/admin/runs": () => never<Response>() });
    renderWithRouter(<RunsPage />);
    expect(screen.getByText("正在加载…")).toBeInTheDocument();
  });

  it("shows an empty state when there are no runs", async () => {
    installRoutes({ "/admin/runs": () => jsonResponse({ runs: [] }) });
    renderWithRouter(<RunsPage />);
    expect(await screen.findByText("还没有 Run")).toBeInTheDocument();
  });

  it("shows the filtered empty state", async () => {
    installRoutes({
      "/admin/runs": (url) =>
        url.searchParams.get("status") === "failed,timeout"
          ? jsonResponse({ runs: [] })
          : jsonResponse(runsFixture)
    });
    renderWithRouter(<RunsPage />);
    expect(await screen.findByText("run_demo_0001")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("tab", { name: /失败/ }));
    expect(await screen.findByText("没有匹配的 Run")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "清除筛选" })).toBeInTheDocument();
  });

  it("shows an error when the run list fails", async () => {
    installRoutes({ "/admin/runs": () => errorResponse("list runs failed") });
    renderWithRouter(<RunsPage />);
    expect(await screen.findByText("加载失败")).toBeInTheDocument();
    expect(screen.getByText(/list runs failed/)).toBeInTheDocument();
  });

  it("renders run rows with status and runtime", async () => {
    installRoutes();
    renderWithRouter(<RunsPage />);
    expect(await screen.findByText("run_demo_0001")).toBeInTheDocument();
    expect(screen.getByText("echo1")).toBeInTheDocument();
    expect(screen.getAllByText("已完成").length).toBeGreaterThan(0);
  });

  it("restores and persists the selected run filters", async () => {
    window.localStorage.setItem(
      "levier-console-state:runs.statusFilter",
      JSON.stringify("failed,timeout")
    );
    const fetchMock = installRoutes();
    renderWithRouter(<RunsPage />);
    expect(await screen.findByText("run_demo_0001")).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: /失败/ })).toHaveAttribute("aria-selected", "true");
    expect(
      fetchMock.mock.calls.some(([input]) => String(input).includes("status=failed%2Ctimeout"))
    ).toBe(true);

    await userEvent.click(screen.getByRole("tab", { name: /已完成/ }));
    expect(window.localStorage.getItem("levier-console-state:runs.statusFilter")).toBe(
      JSON.stringify("completed")
    );
  });
});
