import type { ReactElement } from "react";
import { render } from "@testing-library/react";
import { ThemeProvider } from "@mui/material";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { vi } from "vitest";

import theme from "../theme";

export function jsonResponse(data: unknown, status = 200): Response {
  return new Response(JSON.stringify(data), {
    status,
    headers: { "Content-Type": "application/json" }
  });
}

export function errorResponse(message: string, status = 500, code = "INTERNAL"): Response {
  return jsonResponse({ error: { code, message, request_id: "req-test" } }, status);
}

type RouteHandler = (url: URL, init?: RequestInit) => Response | Promise<Response>;

export function installFetch(routes: Record<string, RouteHandler>) {
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), "http://localhost");
    const handler = routes[url.pathname] ?? routes["*"];
    if (!handler) {
      return errorResponse(`no mock for ${url.pathname}`, 500, "NO_MOCK");
    }
    return handler(url, init);
  });
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

export function never<T>(): Promise<T> {
  return new Promise<T>(() => {});
}

interface RenderOptions {
  route?: string;
  path?: string;
}

export function renderWithRouter(ui: ReactElement, { route = "/", path = "*" }: RenderOptions = {}) {
  return render(
    <ThemeProvider theme={theme}>
      <MemoryRouter initialEntries={[route]}>
        <Routes>
          <Route path={path} element={ui} />
        </Routes>
      </MemoryRouter>
    </ThemeProvider>
  );
}
