import { screen, within } from "@testing-library/react";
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

  it("creates an MCP server", async () => {
    const fetchMock = installFetch({
      "/admin/mcp": (_url, init) =>
        init?.method === "POST"
          ? jsonResponse({
              name: "new-mcp",
              transport: "stdio",
              allowed_tools: [],
              secret_refs: []
            })
          : jsonResponse({ servers: [] })
    });
    renderWithRouter(<McpPage />);

    await userEvent.click(await screen.findByRole("button", { name: "添加 MCP" }));
    const dialog = await screen.findByRole("dialog");
    await userEvent.type(within(dialog).getByLabelText("名称"), "new-mcp");
    await userEvent.click(within(dialog).getByRole("button", { name: "保存" }));

    expect(fetchMock).toHaveBeenCalledWith(
      "/admin/mcp",
      expect.objectContaining({
        method: "POST",
        body: JSON.stringify({
          name: "new-mcp",
          transport: "stdio",
          config: { command: "" },
          allowed_tools: []
        })
      })
    );
  });

  it("explains a deployment without MCP checks", async () => {    installFetch({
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
