/** High-level App facade over LevierApp. */
import {
  LevierApp,
  type LevierAppOptions,
  type LoggerLike,
  type ServeOptions,
  type ToolHandler,
  type ToolOptions,
  type ToolSpecInit,
} from "./app.js";
import type {
  ListEventsOptions,
  ListSessionsOptions,
  SubmitRunOptions,
  WaitRunOptions,
} from "./types.js";
import type { PendingRequest } from "./pending.js";
import { Credentials } from "./credentials.js";
import { InvalidArgumentError } from "./errors.js";
import { Tool, tool as makeTool, type ToolDefinitionOptions } from "./tools.js";

export interface AppOptions extends LevierAppOptions {
  credentials?: string | Credentials | null;
  tools?: ReadonlyArray<Tool | ToolHandler>;
  mcp?: string | ReadonlyArray<string> | null;
  runtime?: string;
}

export interface AppRunOptions {
  runtime?: string;
  runtimeType?: string;
  sessionId?: string;
  provider?: string;
  model?: string;
  maxSteps?: number;
  runMs?: number;
  toolMs?: number;
  timeout?: number;
  printOutput?: boolean;
  onWait?: (request: PendingRequest) => unknown | Promise<unknown>;
  serveOptions?: ServeOptions;
  startTimeout?: number;
  print?: (text: string) => void;
  printError?: (text: string) => void;
}

function normalizeMcpRefs(value: string | ReadonlyArray<string> | null | undefined): readonly string[] | null | undefined {
  if (value === undefined) return undefined;
  if (value === null) return null;
  const items = typeof value === "string" ? value.split(",") : [...value];
  return items.map((item) => String(item).trim()).filter(Boolean);
}

function finalMessage(events: Array<Record<string, unknown>>): string {
  let final = "";
  for (const event of events) {
    if (event.event_type !== "MESSAGE_COMPLETED") continue;
    const data = event.data;
    if (data && typeof data === "object" && !Array.isArray(data)) {
      const content = (data as Record<string, unknown>).content;
      if (typeof content === "string") final = content;
    }
  }
  return final;
}

export class App {
  readonly lowLevel: LevierApp;
  readonly runtime: string;

  constructor(options: AppOptions = {}) {
    const { credentials, tools, mcp, runtime, ...rest } = options;
    const mcpRefs = rest.mcpRefs !== undefined ? rest.mcpRefs : normalizeMcpRefs(mcp);
    const appOptions: LevierAppOptions = {
      ...rest,
      ...(mcpRefs !== undefined ? { mcpRefs } : {}),
    };
    this.lowLevel =
      credentials instanceof Credentials
        ? new LevierApp(credentials, appOptions)
        : LevierApp.fromCredentials(credentials ?? null, appOptions);
    this.runtime = runtime ?? "";
    for (const item of tools ?? []) this.add(item);
  }

  static fromCredentials(path?: string | Credentials | null, options: AppOptions = {}): App {
    if (path instanceof Credentials) return new App({ ...options, credentials: path });
    return new App({ ...options, credentials: path ?? options.credentials });
  }

  get appId(): string {
    return this.lowLevel.appId;
  }

  get appName(): string {
    return this.lowLevel.appName;
  }

  get logger(): LoggerLike {
    return this.lowLevel.logger;
  }

  add(item: Tool | ToolHandler, options: ToolDefinitionOptions = {}): Tool {
    const value = item instanceof Tool ? item : makeTool(item, options);
    this.lowLevel.tool(value.name, {
      description: value.description,
      schema: value.schema,
      timeout_ms: value.timeout_ms,
      execution: value.execution,
    })(value.handler);
    return value;
  }

  tool(handler: ToolHandler, options?: ToolDefinitionOptions): Tool;
  tool(name: string, handler: ToolHandler, options?: ToolDefinitionOptions): Tool;
  tool(name: string, options?: ToolDefinitionOptions): (handler: ToolHandler) => Tool;
  tool(options: ToolDefinitionOptions): (handler: ToolHandler) => Tool;
  tool(
    first?: string | ToolHandler | ToolDefinitionOptions,
    second?: ToolHandler | ToolDefinitionOptions,
    third?: ToolDefinitionOptions,
  ): Tool | ((handler: ToolHandler) => Tool) {
    if (typeof first === "function") {
      return this.add(makeTool(first, (second as ToolDefinitionOptions | undefined) ?? {}));
    }
    if (typeof first === "string") {
      if (typeof second === "function") {
        return this.add(makeTool(first, second, third));
      }
      const options = (second as ToolDefinitionOptions | undefined) ?? {};
      return (handler: ToolHandler) => this.add(makeTool(first, handler, options));
    }
    if (first === undefined || (typeof first === "object" && first !== null)) {
      const options = (first as ToolDefinitionOptions | undefined) ?? {};
      return (handler: ToolHandler) => this.add(makeTool(handler, options));
    }
    throw new InvalidArgumentError("app.tool() expects a function, a name, or options");
  }

  async serve(options: ServeOptions = {}): Promise<number> {
    return this.lowLevel.serve(options);
  }

  async start(timeout = 15.0, options: ServeOptions = {}): Promise<void> {
    return this.lowLevel.start(timeout, options);
  }

  async close(): Promise<void> {
    return this.lowLevel.close();
  }

  stop(): void {
    this.lowLevel.stop();
  }

  async waitConnected(timeout = 10.0): Promise<boolean> {
    return this.lowLevel.waitConnected(timeout);
  }

  wait_connected(timeout = 10.0): Promise<boolean> {
    return this.waitConnected(timeout);
  }

  async run(
    prompt?: string | null,
    options: AppRunOptions = {},
  ): Promise<number | Record<string, unknown>> {
    if (prompt === undefined || prompt === null) {
      return this.lowLevel.serve(options.serveOptions ?? {});
    }
    const print = options.print ?? ((text: string) => console.log(text));
    const printError = options.printError ?? ((text: string) => console.error(text));
    const timeout = options.timeout ?? 300;
    try {
      await this.lowLevel.start(options.startTimeout ?? 15);
      const submitted = await this.lowLevel.submitRun(prompt, {
        runtime: options.runtime ?? this.runtime,
        runtimeType: options.runtimeType ?? "",
        sessionId: options.sessionId ?? "",
        provider: options.provider ?? "",
        model: options.model ?? "",
        maxSteps: options.maxSteps ?? 8,
        runMs: options.runMs ?? 60000,
        toolMs: options.toolMs ?? 10000,
      });
      const runId = String(submitted.run_id ?? "");
      if (!runId) throw new InvalidArgumentError("run.submit response did not include run_id");
      let result: Record<string, unknown> = {};
      for (;;) {
        result = await this.lowLevel.waitRun(runId, { timeout });
        if (result.status !== "waiting" || options.onWait === undefined) break;
        const request = await this.lowLevel.pendingRequest(runId);
        const answer = await options.onWait(request);
        const resume =
          request.kind === "permission" && typeof answer === "boolean"
            ? { approve: answer }
            : answer;
        await this.lowLevel.resumeRun(runId, resume);
      }
      const events = await this.lowLevel.getEvents(runId);
      const final = finalMessage(events);
      if (options.printOutput !== false) {
        if (final) print(final);
        else if (result.status === "waiting") {
          printError(`run ${runId} is waiting for an answer; resume it with resumeRun(...)`);
        } else if (result.status !== "completed") {
          printError(`run ${String(result.status ?? "failed")}`);
        }
      }
      return result;
    } finally {
      await this.lowLevel.close();
    }
  }

  async submitRun(
    prompt: string | null | undefined = null,
    options: SubmitRunOptions = {},
  ): Promise<Record<string, unknown>> {
    return this.lowLevel.submitRun(prompt, {
      ...options,
      ...(options.runtime === undefined ? { runtime: this.runtime } : {}),
    });
  }

  submit_run(prompt: string | null | undefined = null, options: SubmitRunOptions = {}) {
    return this.submitRun(prompt, options);
  }

  async waitRun(runId: string, options: WaitRunOptions = {}): Promise<Record<string, unknown>> {
    return this.lowLevel.waitRun(runId, options);
  }

  wait_run(runId: string, options: WaitRunOptions = {}) {
    return this.waitRun(runId, options);
  }

  async getRun(runId: string): Promise<Record<string, unknown>> {
    return this.lowLevel.getRun(runId);
  }

  get_run(runId: string) {
    return this.getRun(runId);
  }

  async getEvents(runId: string, options: ListEventsOptions = {}): Promise<Array<Record<string, unknown>>> {
    return this.lowLevel.getEvents(runId, options);
  }

  get_events(runId: string, options: ListEventsOptions = {}) {
    return this.getEvents(runId, options);
  }

  async listEvents(runId: string, options: ListEventsOptions = {}): Promise<Record<string, unknown>> {
    return this.lowLevel.listEvents(runId, options);
  }

  list_events(runId: string, options: ListEventsOptions = {}) {
    return this.listEvents(runId, options);
  }

  async cancelRun(runId: string): Promise<Record<string, unknown>> {
    return this.lowLevel.cancelRun(runId);
  }

  cancel_run(runId: string) {
    return this.cancelRun(runId);
  }

  async resumeRun(runId: string, resume?: unknown): Promise<Record<string, unknown>> {
    return this.lowLevel.resumeRun(runId, resume);
  }

  resume_run(runId: string, resume?: unknown) {
    return this.resumeRun(runId, resume);
  }

  async listModelProviders(): Promise<Array<Record<string, unknown>>> {
    return this.lowLevel.listModelProviders();
  }

  list_model_providers() {
    return this.listModelProviders();
  }

  toolsManifest(): Array<Record<string, unknown>> {
    return this.lowLevel.toolsManifest();
  }

  tools_manifest() {
    return this.toolsManifest();
  }

  async pendingRequest(runId: string): Promise<PendingRequest> {
    return this.lowLevel.pendingRequest(runId);
  }

  pending_request(runId: string) {
    return this.pendingRequest(runId);
  }

  async listSessions(options: ListSessionsOptions = {}): Promise<Array<Record<string, unknown>>> {
    return this.lowLevel.listSessions(options);
  }

  list_sessions(options: ListSessionsOptions = {}) {
    return this.listSessions(options);
  }

  async getSession(sessionId: string): Promise<Record<string, unknown>> {
    return this.lowLevel.getSession(sessionId);
  }

  get_session(sessionId: string) {
    return this.getSession(sessionId);
  }

  async listSessionEvents(
    sessionId: string,
    options: ListEventsOptions = {},
  ): Promise<Record<string, unknown>> {
    return this.lowLevel.listSessionEvents(sessionId, options);
  }

  list_session_events(sessionId: string, options: ListEventsOptions = {}) {
    return this.listSessionEvents(sessionId, options);
  }

  async getSessionEvents(
    sessionId: string,
    options: ListEventsOptions = {},
  ): Promise<Array<Record<string, unknown>>> {
    return this.lowLevel.getSessionEvents(sessionId, options);
  }

  get_session_events(sessionId: string, options: ListEventsOptions = {}) {
    return this.getSessionEvents(sessionId, options);
  }

  async closeSession(sessionId: string): Promise<Record<string, unknown>> {
    return this.lowLevel.closeSession(sessionId);
  }

  close_session(sessionId: string) {
    return this.closeSession(sessionId);
  }

  async rotateSession(sessionId = "", close = true): Promise<string> {
    return this.lowLevel.rotateSession(sessionId, close);
  }

  rotate_session(sessionId = "", close = true): Promise<string> {
    return this.rotateSession(sessionId, close);
  }

  currentCall() {
    return this.lowLevel.currentCall();
  }

  current_call() {
    return this.currentCall();
  }

  get cancelled(): boolean {
    return this.lowLevel.cancelled;
  }

  progress(value: unknown): boolean {
    return this.lowLevel.progress(value);
  }

  async runCli(
    register?: (app: App) => void,
    options: import("./cli.js").AppCliOptions = {},
  ): Promise<number> {
    return this.lowLevel.runCli(register ? () => register(this) : undefined, options);
  }

  run_cli(
    register?: (app: App) => void,
    options: import("./cli.js").AppCliOptions = {},
  ): Promise<number> {
    return this.runCli(register, options);
  }
}

// Keep this import referenced for API parity checks that inspect ToolSpec shape.
export type { ToolSpecInit, ToolOptions };
