import { afterEach, describe, expect, it, vi } from "vitest";

import { statusTone } from "./components/StatusBadge";
import { getLocale, setLocale, subscribeLocale, t } from "./i18n";
import { navGroups } from "./navigation";

afterEach(() => {
  setLocale("zh");
});

describe("console i18n", () => {
  it("keeps Chinese as the source locale", () => {
    expect(t("保存")).toBe("保存");
  });

  it("translates known keys after switching to English", () => {
    setLocale("en");
    expect(t("保存")).toBe("Save");
    expect(t("控制面在线")).toBe("Control plane online");
  });

  it("interpolates positional values", () => {
    setLocale("en");
    expect(t("{0} 个在线实例", [3])).toBe("online: 3");
    expect(t("{0} 已设置为 {1}", ["worker", "running"])).toBe("worker has been set to running");
  });

  it("falls back to the source string for unknown keys", () => {
    setLocale("en");
    expect(t("尚未翻译的键")).toBe("尚未翻译的键");
  });

  it("localizes derived navigation and status labels", () => {
    setLocale("en");
    expect(navGroups()[0]?.label).toBe("Workbench");
    expect(statusTone("running").label).toBe("Running");
    setLocale("zh");
    expect(navGroups()[0]?.label).toBe("工作台");
    expect(statusTone("running").label).toBe("运行中");
  });

  it("persists the choice and notifies subscribers", () => {
    const listener = vi.fn();
    const unsubscribe = subscribeLocale(listener);
    setLocale("en");
    expect(getLocale()).toBe("en");
    expect(window.localStorage.getItem("levier-console-language")).toBe("en");
    expect(listener).toHaveBeenCalledTimes(1);
    unsubscribe();
  });
});
