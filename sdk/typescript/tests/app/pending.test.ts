import { describe, expect, it } from "vitest";

import {
  LevierClient,
  describePendingRequest,
  pendingRequest,
  type HttpRequest,
  type HttpResponse,
  type HttpTransport,
} from "levier-app";

describe("pending request read model", () => {
  it("returns the latest open call as a question and extracts question keys", () => {
    const events = [
      {
        event_type: "TOOL_CALL_BEGIN",
        data: { invocation_id: "i1", tool_name: "a", arguments_json: '{"prompt":"first"}' },
      },
      {
        event_type: "TOOL_CALL_BEGIN",
        data: { invocation_id: "i2", tool_name: "ask_human", arguments_json: '{"reason":" proceed? "}' },
      },
      {
        event_type: "TOOL_CALL_END",
        data: { invocation_id: "i1", ok: true },
      },
    ];
    expect(describePendingRequest(events, "run-1")).toEqual({
      kind: "question",
      tool: "ask_human",
      arguments_json: '{"reason":" proceed? "}',
      question: "proceed?",
      run_id: "run-1",
    });
  });

  it("maps approval required closes to permission requests", () => {
    const events = [
      {
        event_type: "TOOL_CALL_BEGIN",
        data: { invocation_id: "i2", tool_name: "danger", arguments_json: "{}" },
      },
      {
        event_type: "TOOL_CALL_END",
        data: { invocation_id: "i2", ok: false, error_code: "TOOL_APPROVAL_REQUIRED" },
      },
      {
        event_type: "TOOL_CALL_BEGIN",
        data: { invocation_id: "i3", tool_name: "later", arguments_json: "{}" },
      },
    ];
    expect(describePendingRequest(events, "run-1")).toEqual({
      kind: "permission",
      tool: "danger",
      arguments_json: "{}",
      run_id: "run-1",
    });
  });

  it("returns an empty question request when no call is pending", () => {
    expect(describePendingRequest([], "run-1")).toEqual({
      kind: "question",
      tool: "",
      arguments_json: "",
      run_id: "run-1",
    });
    expect(
      describePendingRequest(
        [{ event_type: "TOOL_CALL_BEGIN", data: { invocation_id: "i1", tool_name: "x", arguments_json: "bad" } }],
        "",
      ),
    ).toMatchObject({ kind: "question", tool: "x", question: "", run_id: "" });
  });

  it("paginates persisted events until caught_up and detects pending calls", async () => {
    const requests: HttpRequest[] = [];
    const responses: Array<Record<string, unknown>> = [
      {
        events: [
          {
            event_type: "TOOL_CALL_BEGIN",
            data: { invocation_id: "i1", tool_name: "ask_human", arguments_json: '{"question":"go?"}' },
          },
        ],
        caught_up: false,
        next_attempt: 0,
        next_seq: 1,
      },
      { events: [], caught_up: true },
    ];
    const transport: HttpTransport = {
      async send(request: HttpRequest): Promise<HttpResponse> {
        requests.push(request);
        return { status: 200, headers: {}, body: JSON.stringify(responses.shift() ?? {}) };
      },
    };
    const client = new LevierClient("http://levier:3520", "app-1", "secret", transport);
    const pending = await pendingRequest(client, "run-1");
    expect(pending).toMatchObject({
      kind: "question",
      tool: "ask_human",
      question: "go?",
      run_id: "run-1",
    });
    expect(requests).toHaveLength(2);
    expect(new URL(requests[0]!.url).searchParams.get("after_seq")).toBe("0");
    expect(new URL(requests[1]!.url).searchParams.get("after_seq")).toBe("1");
  });
});
