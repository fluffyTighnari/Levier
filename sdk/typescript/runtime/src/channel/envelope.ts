/** RuntimeChannel envelope helpers built on generated message types. */
import type { Envelope } from "../gen/messages/middleware/runtime/v1/runtime.js";
import { newUlid } from "../ids.js";

export interface EnvelopeMeta {
  msg_id?: string;
  ts_ms?: number;
  run_id?: string;
  attempt?: number;
  lease_epoch?: number | string;
  correlation_id?: string;
}

export function newEnvelope(
  payload: unknown,
  field: string,
  meta: EnvelopeMeta = {},
): Envelope {
  const envelope: Record<string, unknown> = {
    msg_id: meta.msg_id ?? newUlid(),
    correlation_id: meta.correlation_id ?? "",
    run_id: meta.run_id ?? "",
    ts_ms: String(meta.ts_ms ?? Date.now()),
    attempt: meta.attempt ?? 0,
    lease_epoch: String(meta.lease_epoch ?? 0),
    [field]: payload,
  };
  return envelope as unknown as Envelope;
}

export function responseEnvelope(
  request: Envelope,
  payload: unknown,
  field: string,
  meta: EnvelopeMeta = {},
): Envelope {
  return newEnvelope(payload, field, {
    ...meta,
    run_id: meta.run_id ?? request.run_id,
    attempt: meta.attempt ?? request.attempt,
    lease_epoch: meta.lease_epoch ?? request.lease_epoch,
    correlation_id: meta.correlation_id ?? request.msg_id,
  });
}
