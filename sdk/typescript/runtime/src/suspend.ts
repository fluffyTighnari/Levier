/** Pause signal shared by human tools and approval guards. */
export type SuspendKind = "answer" | "permission";

export interface SuspendRunOptions {
  kind?: SuspendKind;
  pending?: Record<string, unknown>;
}

export class SuspendRun extends Error {
  readonly kind: SuspendKind;
  readonly pending?: Record<string, unknown>;

  constructor(kindOrOptions: SuspendKind | SuspendRunOptions = "answer") {
    const options: SuspendRunOptions =
      typeof kindOrOptions === "string" ? { kind: kindOrOptions } : kindOrOptions;
    const kind = options.kind ?? "answer";
    super(kind);
    this.name = "SuspendRun";
    this.kind = kind;
    this.pending = options.pending;
  }
}
