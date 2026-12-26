import { deepStrictEqual } from "node:assert";
import { isDeepStrictEqual } from "node:util";

export interface CanonicalErrorLike extends Error {
  code?: string;
  retryable?: boolean;
}

export function canonicalCode(error: unknown): string | undefined {
  if (error && typeof error === "object" && "code" in error) {
    const code = (error as { code?: unknown }).code;
    return typeof code === "string" ? code : undefined;
  }
  return undefined;
}

export function canonicalRetryable(error: unknown): boolean | undefined {
  if (error && typeof error === "object" && "retryable" in error) {
    const retryable = (error as { retryable?: unknown }).retryable;
    return typeof retryable === "boolean" ? retryable : undefined;
  }
  return undefined;
}

/** Assert a canonical error code and retryable flag (default false per §4.3). */
export function assertCanonicalError(
  error: unknown,
  expectedCode: string,
  expectedRetryable = false,
): void {
  if (!error || typeof error !== "object") {
    throw new Error(`expected canonical error ${expectedCode}, got ${String(error)}`);
  }
  const code = canonicalCode(error);
  const retryable = canonicalRetryable(error);
  if (code !== expectedCode) {
    throw new Error(`expected error code ${expectedCode}, got ${String(code)} (${String(error)})`);
  }
  if (retryable !== expectedRetryable) {
    throw new Error(
      `expected retryable=${String(expectedRetryable)} for ${expectedCode}, got ${String(retryable)}`,
    );
  }
}

export function assertDeepEqual(actual: unknown, expected: unknown, label = "value"): void {
  try {
    deepStrictEqual(actual, expected);
  } catch (error) {
    throw new Error(`${label} mismatch: ${error instanceof Error ? error.message : String(error)}`);
  }
}

/** Assert that every expected key/value is present in the actual object. */
export function assertObjectSubset(actual: unknown, expected: Record<string, unknown>, label = "object"): void {
  if (!actual || typeof actual !== "object" || Array.isArray(actual)) {
    throw new Error(`${label} must be an object, got ${JSON.stringify(actual)}`);
  }
  for (const [key, value] of Object.entries(expected)) {
    const found = (actual as Record<string, unknown>)[key];
    if (!isDeepStrictEqual(found, value)) {
      throw new Error(
        `${label}.${key} mismatch: expected ${JSON.stringify(value)}, got ${JSON.stringify(found)}`,
      );
    }
  }
}

export function assertNonNegativeInt(value: unknown, label: string): void {
  if (typeof value !== "number" || !Number.isInteger(value) || value < 0) {
    throw new Error(`${label} must be a non-negative integer`);
  }
}

export function assertLimit(value: unknown, maximum: number, label = "limit"): void {
  if (typeof value !== "number" || !Number.isInteger(value) || value < 1 || value > maximum) {
    throw new Error(`${label} must be an integer in 1..${maximum}`);
  }
}
