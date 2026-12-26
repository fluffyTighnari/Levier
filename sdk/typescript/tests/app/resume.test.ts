import { describe, expect, it } from "vitest";

import { createTestApp } from "../helpers/app-harness.js";

describe("App G1 resume and pending request wrappers", () => {
  it("posts resume values, distinguishes omitted values and propagates errors", async () => {
    const { app, http } = createTestApp();
    http.route("POST", "/api/v1/runs/run-1/resume", () => ({
      status: 200,
      body: { run_id: "run-1", status: "queued" },
    }));
    expect(await app.resumeRun("run-1", { answer: "yes" })).toEqual({
      run_id: "run-1",
      status: "queued",
    });
    expect(JSON.parse(http.requests.at(-1)!.body!)).toEqual({ resume: { answer: "yes" } });
    await app.resumeRun("run-1");
    expect(http.requests.at(-1)?.body).toBeUndefined();

    http.route("POST", "/api/v1/runs/run-1/resume", () => ({
      status: 409,
      body: { error: { code: "RUN_NOT_WAITING", message: "not waiting", retryable: false } },
    }));
    await expect(app.resumeRun("run-1", true)).rejects.toMatchObject({
      status: 409,
      code: "RUN_NOT_WAITING",
      retryable: false,
    });
  });

  it("reads paginated events to answer pendingRequest", async () => {
    const { app, http } = createTestApp();
    let page = 0;
    http.route("GET", "/api/v1/runs/run-1/events", () => {
      page += 1;
      if (page === 1) {
        return {
          status: 200,
          body: {
            events: [
              {
                event_type: "TOOL_CALL_BEGIN",
                data: {
                  invocation_id: "i1",
                  tool_name: "ask_human",
                  arguments_json: '{"question":"continue?"}',
                },
              },
            ],
            caught_up: false,
            next_attempt: 0,
            next_seq: 1,
          },
        };
      }
      return { status: 200, body: { events: [], caught_up: true } };
    });
    const pending = await app.pendingRequest("run-1");
    expect(pending).toEqual({
      kind: "question",
      tool: "ask_human",
      arguments_json: '{"question":"continue?"}',
      question: "continue?",
      run_id: "run-1",
    });
    expect(page).toBe(2);
  });
});
