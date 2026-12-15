import { useSyncExternalStore } from "react";

import { EN } from "./i18n.en";

export type Locale = "zh" | "en";
export type TranslationValues = Record<string, string | number> | Array<string | number>;

const STORAGE_KEY = "levier-console-language";
const listeners = new Set<() => void>();

function storedLocale(): Locale | null {
  if (typeof window === "undefined") {
    return null;
  }
  try {
    const value = window.localStorage.getItem(STORAGE_KEY);
    return value === "zh" || value === "en" ? value : null;
  } catch {
    return null;
  }
}

function browserLocale(): Locale {
  if (typeof navigator === "undefined") {
    return "zh";
  }
  const languages = navigator.languages?.length ? navigator.languages : [navigator.language];
  return languages.some((language) => /^zh(?:-|$)/i.test(language)) ? "zh" : "en";
}

let current: Locale = storedLocale() ?? browserLocale();

export function getLocale(): Locale {
  return current;
}

export function setLocale(next: Locale): void {
  if (next === current) {
    return;
  }
  current = next;
  if (typeof window !== "undefined") {
    try {
      window.localStorage.setItem(STORAGE_KEY, next);
    } catch {
      // Storage can be unavailable in privacy modes; the in-memory locale still works.
    }
  }
  for (const listener of listeners) {
    listener();
  }
}

export function subscribeLocale(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function useLocale(): Locale {
  return useSyncExternalStore(subscribeLocale, getLocale, getLocale);
}

export function t(message: string, values?: TranslationValues): string {
  const template = current === "en" ? EN[message] ?? message : message;
  if (!values) {
    return template;
  }
  return template.replace(/\{(\w+)\}/g, (match, key: string) => {
    if (Array.isArray(values)) {
      const index = Number(key);
      return Number.isInteger(index) && index >= 0 && index < values.length
        ? String(values[index])
        : match;
    }
    return key in values ? String(values[key]) : match;
  });
}
