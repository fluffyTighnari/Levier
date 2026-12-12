import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { installFetch, jsonResponse, renderWithRouter } from "../test/helpers";
import ModelsPage from "./ModelsPage";

describe("ModelsPage", () => {
  it("shows an empty provider catalog", async () => {
    installFetch({
      "/admin/model-providers": () => jsonResponse({ providers: [] })
    });
    renderWithRouter(<ModelsPage />);
    expect(await screen.findByText("还没有 provider")).toBeInTheDocument();
  });
});
