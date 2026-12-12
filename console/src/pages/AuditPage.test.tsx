import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { errorResponse, installFetch, jsonResponse, renderWithRouter } from "../test/helpers";
import AuditPage from "./AuditPage";

const entriesFixture = {
  entries: [
    {
      id: "audit-1",
      at: "2026-12-12T10:00:00Z",
      actor_ip: "203.0.113.9",
      actor_nickname: "alice",
      action: "app.status",
      target_type: "app",
      target_id: "app-1",
      request_id: "req-1",
      detail: { status: "disabled" }
    }
  ]
};

describe("AuditPage", () => {
  it("renders audit entries", async () => {
    installFetch({ "/admin/audit": () => jsonResponse(entriesFixture) });
    renderWithRouter(<AuditPage />);

    expect(await screen.findByText("app.status")).toBeInTheDocument();
    expect(screen.getByText("alice")).toBeInTheDocument();
    expect(screen.getByText("app-1")).toBeInTheDocument();
  });

  it("explains a deployment without an audit store", async () => {
    installFetch({
      "/admin/audit": () => errorResponse("audit log is not configured", 501, "NOT_IMPLEMENTED")
    });
    renderWithRouter(<AuditPage />);
    expect(await screen.findByText("审计日志未配置")).toBeInTheDocument();
  });
});
