import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { emptyStatusFixture, daemonsFixture, runsFixture, statusFixture } from "../test/fixtures";
import { errorResponse, installFetch, jsonResponse, never, renderWithRouter } from "../test/helpers";
import OverviewPage from "./OverviewPage";

describe("OverviewPage", () => {
  it("shows a loading state", () => {
    installFetch({
      "/status": () => never<Response>(),
      "/admin/runs": () => never<Response>(),
      "/admin/daemons": () => never<Response>()
    });
    renderWithRouter(<OverviewPage />);
    expect(screen.getByText("正在加载…")).toBeInTheDocument();
  });

  it("shows empty states when there is no data yet", async () => {
    installFetch({
      "/status": () => jsonResponse(emptyStatusFixture),
      "/admin/runs": () => jsonResponse({ runs: [] }),
      "/admin/daemons": () => jsonResponse({ daemons: [] })
    });
    renderWithRouter(<OverviewPage />);
    expect((await screen.findAllByText("还没有 Run")).length).toBeGreaterThan(0);
    expect(screen.getByText("还没有 Runtime 连接")).toBeInTheDocument();
  });

  it("shows an error when the status snapshot fails", async () => {
    installFetch({
      "/status": () => errorResponse("control plane unavailable"),
      "/admin/runs": () => jsonResponse({ runs: [] }),
      "/admin/daemons": () => jsonResponse({ daemons: [] })
    });
    renderWithRouter(<OverviewPage />);
    expect(await screen.findByText("加载失败")).toBeInTheDocument();
    expect(screen.getByText(/control plane unavailable/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "重试" })).toBeInTheDocument();
  });

  it("renders the live snapshot and recent runs", async () => {
    installFetch({
      "/status": () => jsonResponse(statusFixture),
      "/admin/runs": () => jsonResponse(runsFixture),
      "/admin/daemons": () => jsonResponse(daemonsFixture)
    });
    renderWithRouter(<OverviewPage />);
    expect(await screen.findByText(/控制面快照/)).toBeInTheDocument();
    expect(screen.getByText("echo1")).toBeInTheDocument();
    expect(screen.getAllByText("run_demo_0001").length).toBeGreaterThan(0);
    expect(screen.getAllByText("已完成").length).toBeGreaterThan(0);
    expect(screen.getByText("正常")).toBeInTheDocument();
  });
});
