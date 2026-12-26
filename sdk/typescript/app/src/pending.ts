/**
 * Language-neutral read model for a waiting Run's pending human interaction.
 *
 * Copyright 2026 The Levier Authors.
 */
import type { LevierClient } from "./http.js";

export interface PendingRequest {
  kind: "question" | "permission";
  tool: string;
  arguments_json: string;
  run_id: string;
  question?: string;
}

interface OpenCall {
  kind: "question" | "permission";
  tool: string;
  arguments_json: string;
}

function questionFrom(argumentsJson: string): string {
  try {
    const parsed: unknown = argumentsJson ? JSON.parse(argumentsJson) : {};
    if (parsed === null || typeof parsed !== "object" || Array.isArray(parsed)) return "";
    const args = parsed as Record<string, unknown>;
    for (const key of ["question", "prompt", "reason", "message"]) {
      const value = args[key];
      if (typeof value === "string" && value.trim()) return value.trim();
    }
    return "";
  } catch {
    return "";
  }
}

export function describePendingRequest(
  events: readonly unknown[],
  runId = "",
): PendingRequest {
  const openCalls = new Map<string, OpenCall>();
  const order: string[] = [];
  let approval: OpenCall | null = null;
  for (const event of events) {
    if (event === null || typeof event !== "object" || Array.isArray(event)) continue;
    const record = event as Record<string, unknown>;
    const data = record.data;
    if (data === null || typeof data !== "object" || Array.isArray(data)) continue;
    const payload = data as Record<string, unknown>;
    const invocationId = String(payload.invocation_id ?? "");
    if (record.event_type === "TOOL_CALL_BEGIN") {
      openCalls.set(invocationId, {
        kind: "question",
        tool: String(payload.tool_name ?? ""),
        arguments_json: String(payload.arguments_json ?? ""),
      });
      order.push(invocationId);
    } else if (record.event_type === "TOOL_CALL_END") {
      const call = openCalls.get(invocationId);
      openCalls.delete(invocationId);
      if (call && payload.error_code === "TOOL_APPROVAL_REQUIRED") {
        call.kind = "permission";
        approval = call;
      }
    }
  }
  if (approval !== null) {
    return { ...approval, run_id: runId };
  }
  for (let index = order.length - 1; index >= 0; index -= 1) {
    const invocationId = order[index];
    if (!openCalls.has(invocationId)) continue;
    const request = openCalls.get(invocationId)!;
    return {
      ...request,
      question: questionFrom(request.arguments_json),
      run_id: runId,
    };
  }
  return { kind: "question", tool: "", arguments_json: "", run_id: runId };
}

/** Replay every persisted event page for one Run. */
export async function fetchRunEventHistory(
  client: LevierClient,
  runId: string,
): Promise<Array<Record<string, unknown>>> {
  const events: Array<Record<string, unknown>> = [];
  let afterAttempt = 0;
  let afterSeq = 0;
  for (let page = 0; page < 1000; page += 1) {
    const payload = await client.listEvents(runId, {
      afterAttempt,
      afterSeq,
      limit: 1000,
    });
    const batch = Array.isArray(payload.events) ? payload.events : [];
    for (const event of batch) {
      if (event !== null && typeof event === "object" && !Array.isArray(event)) {
        events.push(event as Record<string, unknown>);
      }
    }
    if (payload.caught_up !== false || !Array.isArray(payload.events) || batch.length === 0) {
      break;
    }
    const rawAttempt = payload.next_attempt;
    const rawSeq = payload.next_seq;
    if (rawAttempt === undefined || rawAttempt === null || rawSeq === undefined || rawSeq === null) {
      break;
    }
    const nextAttempt = Number(rawAttempt);
    const nextSeq = Number(rawSeq);
    if (!Number.isInteger(nextAttempt) || !Number.isInteger(nextSeq)) break;
    if (nextAttempt === afterAttempt && nextSeq === afterSeq) break;
    afterAttempt = nextAttempt;
    afterSeq = nextSeq;
  }
  return events;
}

export async function pendingRequest(
  client: LevierClient,
  runId: string,
): Promise<PendingRequest> {
  return describePendingRequest(await fetchRunEventHistory(client, runId), runId);
}
