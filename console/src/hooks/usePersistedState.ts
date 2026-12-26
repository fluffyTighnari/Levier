import { useEffect, useState } from "react";
import type { Dispatch, SetStateAction } from "react";

const STORAGE_PREFIX = "levier-console-state:";

export function persistedKey(key: string): string {
  return `${STORAGE_PREFIX}${key}`;
}

export function readPersistedState<T>(
  key: string,
  fallback: T,
  validate?: (value: unknown) => value is T
): T {
  if (typeof window === "undefined") {
    return fallback;
  }
  try {
    const raw = window.localStorage.getItem(persistedKey(key));
    if (raw === null) {
      return fallback;
    }
    const parsed = JSON.parse(raw) as unknown;
    if (validate) {
      if (!validate(parsed)) {
        return fallback;
      }
    } else if (fallback !== null && typeof parsed !== typeof fallback) {
      return fallback;
    }
    return parsed as T;
  } catch {
    return fallback;
  }
}

export function writePersistedState<T>(key: string, value: T): void {
  if (typeof window === "undefined") {
    return;
  }
  try {
    window.localStorage.setItem(persistedKey(key), JSON.stringify(value));
  } catch {
    // Local persistence is optional (privacy modes or full storage quota).
  }
}

/**
 * React state backed by localStorage so page filters, tabs and selections
 * survive navigation and page reloads. Malformed or legacy values fall back to
 * the supplied default instead of breaking the page.
 */
export function usePersistedState<T>(
  key: string,
  initialValue: T | (() => T),
  validate?: (value: unknown) => value is T
): [T, Dispatch<SetStateAction<T>>] {
  const fallback = typeof initialValue === "function" ? (initialValue as () => T)() : initialValue;
  const [value, setValue] = useState<T>(() => readPersistedState(key, fallback, validate));

  useEffect(() => {
    writePersistedState(key, value);
  }, [key, value]);

  return [value, setValue];
}
