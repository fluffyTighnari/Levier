/** Runtime capabilities and driver helpers. */
import { InvalidArgumentError } from "./errors.js";

export const CAPABILITY_NAMES = [
  "checkpoint",
  "custom_events",
  "runtime_tools",
  "providers",
  "waiting",
  "sandbox",
  "session",
] as const;

export type CapabilityName = (typeof CAPABILITY_NAMES)[number];

const KNOWN = new Set<string>(CAPABILITY_NAMES);

export class RuntimeCapabilities {
  checkpoint = false;
  custom_events = false;
  runtime_tools = false;
  providers = false;
  waiting = false;
  sandbox = false;
  session = false;

  constructor(init: Partial<Record<CapabilityName, boolean>> = {}) {
    for (const name of CAPABILITY_NAMES) {
      (this as Record<string, unknown>)[name] = Boolean(init[name]);
    }
  }

  asDict(): Record<CapabilityName, boolean> {
    return {
      checkpoint: this.checkpoint || this.waiting,
      custom_events: this.custom_events,
      runtime_tools: this.runtime_tools,
      providers: this.providers,
      waiting: this.waiting,
      sandbox: this.sandbox,
      session: this.session,
    };
  }

  asLabels(): Record<string, string> {
    const labels: Record<string, string> = {};
    for (const [name, enabled] of Object.entries(this.asDict())) {
      if (enabled) labels[name] = "true";
    }
    return labels;
  }

  static fromNames(names: Iterable<string>): RuntimeCapabilities {
    const enabled = new Set(Array.from(names, (name) => String(name)));
    const unknown = [...enabled].filter((name) => !KNOWN.has(name)).sort();
    if (unknown.length > 0) {
      throw new InvalidArgumentError(
        `unknown runtime capabilities [${unknown.join(", ")}]; known: [${CAPABILITY_NAMES.join(", ")}]`,
      );
    }
    const init: Partial<Record<CapabilityName, boolean>> = {};
    for (const name of CAPABILITY_NAMES) init[name] = enabled.has(name);
    return new RuntimeCapabilities(init);
  }
}

export interface RuntimeDriver {
  run(ctx: unknown): Promise<string>;
  capabilities?: RuntimeCapabilities | (() => unknown);
  on_start?(runtime: unknown): void | Promise<void>;
  on_shutdown?(runtime: unknown): void | Promise<void>;
  session_store?: unknown;
}

export type CapabilityDeclaration =
  | RuntimeCapabilities
  | Iterable<string>
  | Record<string, unknown>
  | null
  | undefined;

function capabilitiesFromMapping(mapping: Record<string, unknown>): RuntimeCapabilities {
  const names: string[] = [];
  for (const [name, value] of Object.entries(mapping)) {
    if (!KNOWN.has(name)) {
      throw new InvalidArgumentError(
        `unknown runtime capabilities [${name}]; known: [${CAPABILITY_NAMES.join(", ")}]`,
      );
    }
    if (value === true || String(value).trim().toLowerCase() === "true") names.push(name);
  }
  return RuntimeCapabilities.fromNames(names);
}

function isStringIterable(value: unknown): value is Iterable<unknown> {
  return (
    value !== null &&
    typeof value === "object" &&
    typeof (value as { [Symbol.iterator]?: unknown })[Symbol.iterator] === "function"
  );
}

/** Normalize a declaration to the effective enabled-name set. undefined=legacy permissive. */
export function normalizeCapabilities(declared: CapabilityDeclaration): Set<string> | undefined {
  if (declared === undefined || declared === null) return undefined;
  let capabilities: RuntimeCapabilities;
  if (declared instanceof RuntimeCapabilities) capabilities = declared;
  else if (isStringIterable(declared)) {
    capabilities = RuntimeCapabilities.fromNames(Array.from(declared, String));
  } else if (typeof declared === "object") {
    capabilities = capabilitiesFromMapping(declared as Record<string, unknown>);
  } else throw new InvalidArgumentError("unsupported runtime capabilities declaration");
  return new Set(
    Object.entries(capabilities.asDict())
      .filter(([, enabled]) => enabled)
      .map(([name]) => name),
  );
}

export function driverCapabilities(value: unknown): RuntimeCapabilities {
  if (value instanceof RuntimeCapabilities) return value;
  const hasCapabilities =
    value !== null && (typeof value === "object" || typeof value === "function") && "capabilities" in value;
  if (hasCapabilities) {
    let found: unknown = (value as { capabilities?: unknown }).capabilities;
    if (typeof found === "function" && !(found instanceof RuntimeCapabilities)) {
      found = (found as () => unknown).call(value);
    }
    if (found instanceof RuntimeCapabilities) return found;
    if (isStringIterable(found) && typeof found !== "string") {
      return RuntimeCapabilities.fromNames(Array.from(found, String));
    }
    if (found !== null && typeof found === "object") {
      return capabilitiesFromMapping(found as Record<string, unknown>);
    }
  }
  if (isStringIterable(value) && typeof value !== "string" && !(value instanceof Uint8Array)) {
    return RuntimeCapabilities.fromNames(Array.from(value, String));
  }
  if (value !== null && typeof value === "object" && !("run" in value)) {
    return capabilitiesFromMapping(value as Record<string, unknown>);
  }
  return new RuntimeCapabilities();
}

export function driverRunFunction<T extends (ctx: any) => any>(
  value: unknown,
): T {
  if (value !== null && typeof value === "object" && typeof (value as { run?: unknown }).run === "function") {
    return (value as { run: T }).run.bind(value) as unknown as T;
  }
  if (typeof value === "function") return value as unknown as T;
  throw new InvalidArgumentError("runtime driver must be callable or expose run(ctx)");
}
