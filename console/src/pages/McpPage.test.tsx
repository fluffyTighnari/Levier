import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { errorResponse, installFetch, jsonResponse, never, renderWithRouter } from "../test/helpers";
import McpPage from "./McpPage";

const serversFixture = {
  servers: [
    {
      name: "echo",
      transport: "stdio",
      allowed_tools: ["echo"],
      secret_refs: []
    }
  ]
};

describe("McpPage", () => {
  it("shows a loading state", () => {
    installFetch({ "/admin/mcp": () => never<Response>() });
    renderWithRouter(<McpPage />);
    expect(screen.getByRole("status")).toBeInTheDocument();
  });

  it("shows an empty state", async () => {
    installFetch({ "/admin/mcp": () => jsonResponse({ servers: [] }) });
    renderWithRouter(<McpPage />);
    expect(await screen.findByText("还没有 MCP Server")).toBeInTheDocument();
  });

  it("explains a deployment without MCP checks", async () => {
    installFetch({
      "/admin/mcp": () => errorResponse("MCP registry is not configured", 501, "NOT_IMPLEMENTED")
    });
    renderWithRouter(<McpPage />);
    expect(await screen.findByText("MCP 检查未配置")).toBeInTheDocument();
  });

  it("renders the catalog and checks one server", async () => {
    const fetchMock = installFetch({
      "/admin/mcp": () => jsonResponse(serversFixture),
      "/admin/mcp/echo/check": () =>
        jsonResponse({
          reachable: true,
          tools: [{ name: "echo", namespaced_name: "mcp__echo__echo", description: "echo input" }],
          allowed: ["echo"],
          rejected: [],
          duration_ms: 4
        })
    });
    renderWithRouter(<McpPage />);

    expect((await screen.findAllByText("echo")).length).toBeGreaterThan(0);
    expect(screen.getByText("stdio")).toBeInTheDocument();

    await userEvent.click(screen.getByRole("button", { name: "测试" }));
    expect(await screen.findByText(/握手成功/)).toBeInTheDocument();
    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining("/admin/mcp/echo/check"),
      expect.objectContaining({ method: "POST" })
    );
  });
});
