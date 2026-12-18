import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { installFetch, jsonResponse, renderWithRouter } from "../test/helpers";
import ModelsPage from "./ModelsPage";

const providerFixture = {
  name: "deepseek",
  adapter: "openai_compatible",
  base_url: "https://api.deepseek.com",
  default_model: "deepseek-flash",
  models: ["deepseek-flash"],
  params: { temperature: "0.3", max_tokens: "2048" },
  secret_ref: "deepseek_api_key",
  secret_configured: true,
  enabled: true,
  default: true
};

describe("ModelsPage", () => {
  it("shows an empty provider catalog", async () => {
    installFetch({
      "/admin/model-providers": () => jsonResponse({ providers: [] })
    });
    renderWithRouter(<ModelsPage />);
    expect(await screen.findByText("还没有 provider")).toBeInTheDocument();
  });

  it("shows response strategy and live connection check results", async () => {
    const fetchMock = installFetch({
      "/admin/model-providers": () => jsonResponse({ providers: [providerFixture] }),
      "/admin/model-providers/deepseek/check": () =>
        jsonResponse({
          ...providerFixture,
          check: {
            provider: "deepseek",
            adapter: "openai_compatible",
            model: "deepseek-flash",
            latency_ms: 123,
            reply: "OK"
          }
        })
    });
    renderWithRouter(<ModelsPage />);

    expect(await screen.findByText("temp 0.3")).toBeInTheDocument();
    expect(screen.getByText("max 2048")).toBeInTheDocument();

    await userEvent.click(screen.getByRole("button", { name: "测试连接 deepseek" }));
    expect(fetchMock).toHaveBeenCalledWith(
      "/admin/model-providers/deepseek/check",
      expect.objectContaining({ method: "POST" })
    );
    expect(await screen.findByText(/连接测试通过/)).toBeInTheDocument();
    expect(screen.getByText(/回复：OK/)).toBeInTheDocument();
    expect(screen.getAllByText(/123 ms/).length).toBeGreaterThan(0);
  });

  it("saves response strategy parameters with a provider", async () => {
    let saved: Record<string, unknown> | null = null;
    installFetch({
      "/admin/model-providers": (_url, init) => {
        if (init?.method === "POST") {
          saved = JSON.parse(String(init.body)) as Record<string, unknown>;
          return jsonResponse({
            ...saved,
            secret_configured: false
          });
        }
        return jsonResponse({ providers: [] });
      }
    });
    renderWithRouter(<ModelsPage />);

    await screen.findByText("还没有 provider");
    await userEvent.click(screen.getAllByRole("button", { name: "添加 Provider" })[0]);
    const dialog = await screen.findByRole("dialog");
    await userEvent.type(within(dialog).getByLabelText("名称"), "deepseek");
    await userEvent.type(within(dialog).getByLabelText("Base URL"), "https://api.deepseek.com");
    await userEvent.type(within(dialog).getByLabelText("默认模型"), "deepseek-flash");
    await userEvent.type(within(dialog).getByLabelText("Secret Ref"), "deepseek_api_key");
    await userEvent.type(within(dialog).getByLabelText("temperature"), "0.3");
    await userEvent.type(within(dialog).getByLabelText("max_tokens"), "2048");
    await userEvent.click(within(dialog).getByRole("button", { name: "保存" }));

    await waitFor(() => expect(saved).not.toBeNull());
    expect(saved).toMatchObject({
      name: "deepseek",
      adapter: "openai_compatible",
      secret_ref: "deepseek_api_key",
      params: { temperature: "0.3", max_tokens: "2048" }
    });
    expect(await screen.findByText("Provider 已保存")).toBeInTheDocument();
  });
});
