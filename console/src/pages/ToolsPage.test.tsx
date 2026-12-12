import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { appsFixture } from "../test/fixtures";
import { errorResponse, installFetch, jsonResponse, renderWithRouter } from "../test/helpers";
import ToolsPage from "./ToolsPage";

const localTool = {
  tool_id: "tool-1",
  scope: "local",
  app_id: "app_counter",
  app_name: "counter-agent",
  name: "counter_add",
  description: "add a number",
  schema: { type: "object", properties: { value: { type: "number" } } },
  timeout_ms: 5000,
  approval: "auto",
  version: 2,
  created_at: "2026-12-12T10:00:00Z",
  updated_at: "2026-12-12T10:00:00Z"
};

const globalTool = {
  tool_id: "tool-2",
  scope: "global",
  name: "global_search",
  description: "search",
  schema: { type: "object" },
  executor_ref: "http",
  timeout_ms: 10000,
  approval: "human",
  version: 1,
  created_at: "2026-12-12T10:00:00Z",
  updated_at: "2026-12-12T10:00:00Z"
};

function installRoutes() {
  return installFetch({
    "/admin/apps": () => jsonResponse(appsFixture),
    "/admin/tools": (url) =>
      jsonResponse({
        tools: url.searchParams.get("scope") === "local" ? [localTool] : [localTool, globalTool]
      })
  });
}

describe("ToolsPage", () => {
  it("renders local tools with schema disclosure", async () => {
    installRoutes();
    renderWithRouter(<ToolsPage />);

    expect(await screen.findByText("counter_add")).toBeInTheDocument();
    expect(screen.getByText("add a number")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "查看 schema" }));
    expect(screen.getByText(/"type": "object"/)).toBeInTheDocument();
  });

  it("explains a deployment without a tool catalog", async () => {
    installFetch({
      "/admin/apps": () => jsonResponse(appsFixture),
      "/admin/tools": () => errorResponse("tool catalog is not configured", 501, "NOT_IMPLEMENTED")
    });
    renderWithRouter(<ToolsPage />);
    expect(await screen.findByText("工具目录未配置")).toBeInTheDocument();
  });
});
