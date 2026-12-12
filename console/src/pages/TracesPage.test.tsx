import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { logsFixture, runsFixture } from "../test/fixtures";
import { installFetch, jsonResponse, renderWithRouter } from "../test/helpers";
import TracesPage from "./TracesPage";

function installRoutes() {
  return installFetch({
    "/admin/runs": () => jsonResponse(runsFixture),
    "/admin/logs": () => jsonResponse(logsFixture)
  });
}

describe("TracesPage", () => {
  it("shows recent runs and their logs", async () => {
    installRoutes();
    renderWithRouter(<TracesPage />);

    expect(await screen.findByText("最近 Run")).toBeInTheDocument();
    expect(screen.getAllByText(/run_demo_0/).length).toBeGreaterThan(0);
    expect(await screen.findByText("levier ready")).toBeInTheDocument();
  });

  it("queries runs by trace id", async () => {
    const fetchMock = installRoutes();
    renderWithRouter(<TracesPage />);

    const input = await screen.findByLabelText("trace_id");
    await userEvent.type(input, "trace-demo");
    await userEvent.click(screen.getByRole("button", { name: "查询" }));

    expect(await screen.findByText("Trace trace-demo")).toBeInTheDocument();
    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining("trace_id=trace-demo"),
      expect.objectContaining({ method: "GET" })
    );
  });
});
