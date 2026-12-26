import "@testing-library/jest-dom/vitest";
import { cleanup, configure } from "@testing-library/react";
import { afterEach, vi } from "vitest";

// Existing component tests assert the Chinese UI. The browser default in jsdom
// is en-US, so pin the locale before any module imports the i18n store.
window.localStorage.setItem("levier-console-language", "zh");
const { setLocale } = await import("../i18n");
setLocale("zh");

configure({ asyncUtilTimeout: 5000 });

afterEach(() => {
  setLocale("zh");
  for (const key of Object.keys(window.localStorage)) {
    if (key.startsWith("levier-console-state:")) {
      window.localStorage.removeItem(key);
    }
  }
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

if (!window.matchMedia) {
  Object.defineProperty(window, "matchMedia", {
    writable: true,
    value: (query: string) => ({
      matches: false,
      media: query,
      onchange: null,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      dispatchEvent: vi.fn()
    })
  });
}

if (!("ResizeObserver" in window)) {
  class ResizeObserverStub {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
  Object.defineProperty(window, "ResizeObserver", {
    writable: true,
    value: ResizeObserverStub
  });
}

if (!window.scrollTo) {
  window.scrollTo = vi.fn();
}
