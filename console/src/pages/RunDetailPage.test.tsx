import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { timelineFixture } from "../test/fixtures";
import { errorResponse, installFetch, jsonResponse, never, renderWithRouter } from "../test/helpers";
import RunDetailPage from "./RunDetailPage";

const path = "/runs/:runId";
const route = "/runs/run_demo_0001";
const timelinePath = "/admin/runs/run_demo_0001/timeline";

describe("RunDetailPage", () => {
  it("shows a loading state", () => {
    installFetch({ [timelinePath]: () => never<Response>() });
    renderWithRouter(<RunDetailPage />, { path, route });
    expect(screen.getByText("正在加载 Run…")).toBeInTheDocument();
  });

  it("shows a not-found state", async () => {
    installFetch({
      [timelinePath]: () => errorResponse("run not found", 404, "RUN_NOT_FOUND")
    });
    renderWithRouter(<RunDetailPage />, { path, route });
    expect(await screen.findByText("Run 不存在")).toBeInTheDocument();
  });

  it("shows an error for a failed timeline request", async () => {
    installFetch({ [timelinePath]: () => errorResponse("get run failed") });
    renderWithRouter(<RunDetailPage />, { path, route });
    expect(await screen.findByText("加载 Run 失败")).toBeInTheDocument();
    expect(screen.getByText(/get run failed/)).toBeInTheDocument();
  });

  it("renders input, tasks, events and tool invocations", async () => {
    installFetch({ [timelinePath]: () => jsonResponse(timelineFixture) });
    renderWithRouter(<RunDetailPage />, { path, route });

    expect(await screen.findByText("add 2 and read the counter")).toBeInTheDocument();
    expect(screen.getByText("RUN_DISPATCH")).toBeInTheDocument();
    expect(screen.getAllByText("已完成").length).toBeGreaterThan(0);
    expect(screen.getByText("echo1")).toBeInTheDocument();

    await userEvent.click(screen.getByRole("tab", { name: /时间线/ }));
    expect(await screen.findByText("Tool · counter_add")).toBeInTheDocument();
    expect(screen.getByText("RUN_STATUS")).toBeInTheDocument();
  });

  it("explains a failed run with the assistant", async () => {
    const failedTimeline = {
      ...timelineFixture,
      events: [],
      tool_invocations: [],
      run: { ...timelineFixture.run, status: "failed" }
    };
    const fetchMock = installFetch({
      [timelinePath]: () => jsonResponse(failedTimeline),
      "/admin/assistant/explain": () =>
        jsonResponse({
          explanation: "The tool exceeded its timeout.",
          likely_cause: "slow tool",
          next_steps: ["raise tool_timeout_ms"],
          citations: ["event:TOOL_ERROR/timeout"],
          provider: "openai",
          model: "test-model"
        })
    });
    renderWithRouter(<RunDetailPage />, { path, route });

    await userEvent.click(await screen.findByRole("button", { name: "AI 解释" }));
    expect(await screen.findByText("slow tool")).toBeInTheDocument();
    expect(screen.getByText("raise tool_timeout_ms")).toBeInTheDocument();
    expect(fetchMock).toHaveBeenCalledWith(
      "/admin/assistant/explain",
      expect.objectContaining({
        method: "POST",
        body: JSON.stringify({ run_id: "run_demo_0001" })
      })
    );
  });

  it("confirms before cancelling a running run", async () => {
    const runningTimeline = {
      ...timelineFixture,
      events: [],
      tool_invocations: [],
      run: { ...timelineFixture.run, status: "running" }
    };
    const fetchMock = installFetch({
      [timelinePath]: () => jsonResponse(runningTimeline),
      "/admin/runs/run_demo_0001/cancel": () =>
        jsonResponse({ run_id: "run_demo_0001", status: "cancelled" })
    });
    renderWithRouter(<RunDetailPage />, { path, route });

    await userEvent.click(await screen.findByRole("button", { name: "取消 Run" }));
    expect(await screen.findByText("取消这个 Run？")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "确认取消" }));
    expect(await screen.findByText("已提交取消请求")).toBeInTheDocument();
    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining("/admin/runs/run_demo_0001/cancel"),
      expect.objectContaining({ method: "POST" })
    );
  });
});
