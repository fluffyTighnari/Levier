import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { installFetch, jsonResponse, renderWithRouter } from "../test/helpers";
import PairsPage from "./PairsPage";

describe("PairsPage", () => {
  it("explains when there is nothing to connect", async () => {
    installFetch({
      "/admin/apps": () => jsonResponse({ apps: [] }),
      "/admin/runtimes": () => jsonResponse({ runtimes: [] }),
      "/admin/pairs": () => jsonResponse({ pairs: [] }),
      "/admin/daemons": () => jsonResponse({ daemons: [] }),
      "/admin/app-bindings": () => jsonResponse({ bindings: [] })
    });
    renderWithRouter(<PairsPage />);
    expect(await screen.findByText("还没有 App 或 Runtime")).toBeInTheDocument();
  });
});
