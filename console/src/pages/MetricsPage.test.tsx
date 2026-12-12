import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { installFetch, renderWithRouter } from "../test/helpers";
import MetricsPage from "./MetricsPage";

const metricsText = `# HELP levier_runs_total Runs by status.
# TYPE levier_runs_total counter
levier_runs_total{status="completed"} 12
levier_runs_total{status="failed"} 3
# TYPE levier_tool_invocations_total counter
levier_tool_invocations_total 42
`;

describe("MetricsPage", () => {
  it("renders metric families and samples", async () => {
    installFetch({
      "/metrics": () =>
        new Response(metricsText, {
          status: 200,
          headers: { "Content-Type": "text/plain" }
        })
    });
    renderWithRouter(<MetricsPage />);

    expect(await screen.findByText("levier_runs_total")).toBeInTheDocument();
    expect(screen.getByText("Runs completed")).toBeInTheDocument();
    expect(screen.getAllByText("12").length).toBeGreaterThan(0);
    expect(screen.getAllByText(/levier_runs_total/).length).toBeGreaterThan(1);
  });
});
