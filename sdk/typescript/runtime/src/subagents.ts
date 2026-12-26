/** In-memory subagent registry (minimal G2 gate stub). */
import { newUlid } from "./ids.js";
import { RuntimeUsageError } from "./errors.js";

export const STATUS_RUNNING = "running";
export const STATUS_COMPLETED = "completed";
export const STATUS_FAILED = "failed";
export const STATUS_CANCELLED = "cancelled";

export class SubagentInfo {
  agent_id: string;
  name: string;
  status = STATUS_RUNNING;
  started_at: string;
  finished_at: string | null = null;
  error = "";

  constructor(name: string, agentId: string, startedAt = new Date().toISOString()) {
    this.name = name;
    this.agent_id = agentId;
    this.started_at = startedAt;
  }

  asDict(): Record<string, unknown> {
    return {
      agent_id: this.agent_id,
      name: this.name,
      status: this.status,
      started_at: this.started_at,
      finished_at: this.finished_at ?? "",
      error: this.error,
    };
  }
}

export class SubagentRegistry {
  private readonly agents = new Map<string, SubagentInfo>();

  start(name: string, options: { agent_id?: string } = {}): SubagentInfo {
    const normalized = String(name ?? "").trim();
    if (!normalized) throw new RuntimeUsageError("subagent name is required");
    const info = new SubagentInfo(normalized, options.agent_id || newUlid());
    this.agents.set(info.agent_id, info);
    return info;
  }

  finish(
    agentId: string,
    options: { status?: string; error?: string } = {},
  ): SubagentInfo | null {
    const info = this.agents.get(agentId);
    if (!info) return null;
    info.status = options.status ?? STATUS_COMPLETED;
    info.error = options.error ?? "";
    info.finished_at = new Date().toISOString();
    return info;
  }

  get(agentId: string): SubagentInfo | null {
    return this.agents.get(agentId) ?? null;
  }

  all(): SubagentInfo[] {
    return [...this.agents.values()];
  }

  running(): SubagentInfo[] {
    return [...this.agents.values()].filter((info) => info.status === STATUS_RUNNING);
  }

  asDicts(): Array<Record<string, unknown>> {
    return [...this.agents.values()].map((info) => info.asDict());
  }

  get length(): number {
    return this.agents.size;
  }
}
