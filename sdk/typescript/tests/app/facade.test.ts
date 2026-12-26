import { describe, expect, it } from "vitest";

import { App, Credentials, Secret } from "levier-app";
import { FakeAppHttp, FakeWebSocket, waitFor } from "../helpers/fakes.js";

function makeCredentials(): Credentials {
  return new Credentials({
    app_id: "app-1",
    app_name: "demo",
    api_key: new Secret("mw_secret"),
    server: "http://levier:3520",
  });
}

function makeFacade(options: { permission?: boolean; waitingOnly?: boolean; autoAck?: boolean } = {}) {
  const http = new FakeAppHttp();
  const sockets: FakeWebSocket[] = [];
  const resumes: unknown[] = [];
  let polls = 0;
  http.route("POST", "/api/v1/runs", () => ({
    status: 202,
    body: { run_id: "run-1", status: "queued" },
  }));
  http.route("GET", "/api/v1/runs/run-1", () => {
    polls += 1;
    if (options.waitingOnly) {
      return { status: 200, body: { run_id: "run-1", status: "waiting" } };
    }
    return {
      status: 200,
      body: { run_id: "run-1", status: polls === 1 ? "waiting" : "completed" },
    };
  });
  http.route("POST", "/api/v1/runs/run-1/resume", (request) => {
    resumes.push(JSON.parse(request.body ?? "{}"));
    return { status: 200, body: { run_id: "run-1", status: "queued" } };
  });
  http.route("GET", "/api/v1/runs/run-1/events", () => {
    const events = options.permission
      ? [
          {
            event_type: "TOOL_CALL_BEGIN",
            data: {
              invocation_id: "inv-1",
              tool_name: "danger",
              arguments_json: "{}",
            },
          },
          {
            event_type: "TOOL_CALL_END",
            data: {
              invocation_id: "inv-1",
              tool_name: "danger",
              error_code: "TOOL_APPROVAL_REQUIRED",
            },
          },
          { event_type: "MESSAGE_COMPLETED", data: { content: "approved" } },
        ]
      : [
          {
            event_type: "TOOL_CALL_BEGIN",
            data: {
              invocation_id: "inv-1",
              tool_name: "ask_human",
              arguments_json: '{"question":"Continue?"}',
            },
          },
          { event_type: "MESSAGE_COMPLETED", data: { content: "first" } },
          { event_type: "MESSAGE_COMPLETED", data: { content: "final answer" } },
        ];
    return { status: 200, body: { events, caught_up: true } };
  });
  const app = new App({
    credentials: makeCredentials(),
    environ: {},
    transport: http,
    runtime: "react1",
    webSocketFactory: (url: string) => {
      const ws = new FakeWebSocket(url, { autoAck: options.autoAck ?? true });
      sockets.push(ws);
      return ws;
    },
    logger: {},
  });
  return { app, http, sockets, resumes };
}

describe("High-level App facade", () => {
  it("adds tools and forwards context/run helpers", async () => {
    const { app, http, sockets } = makeFacade({ waitingOnly: true });
    const added = app.add(function lookup(query) {
      return { query };
    }, { description: "Lookup" });
    expect(added).toMatchObject({
      name: "lookup",
      description: "Lookup",
    });
    expect(app.toolsManifest()).toEqual([
      {
        name: "lookup",
        description: "Lookup",
        schema: {
          type: "object",
          properties: { query: {} },
          additionalProperties: false,
          required: ["query"],
        },
        timeout_ms: 10000,
      },
    ]);
    expect(app.appId).toBe("app-1");
    expect(app.appName).toBe("demo");
    expect(app.currentCall()).toBeNull();
    expect(app.cancelled).toBe(false);
    expect(app.progress("ignored")).toBe(false);

    http.route("POST", "/api/v1/runs", (request) => {
      expect(JSON.parse(request.body ?? "{}").runtime_name).toBe("react1");
      return { status: 202, body: { run_id: "run-1", status: "queued" } };
    });
    const submitted = await app.submitRun("hello");
    expect(submitted.run_id).toBe("run-1");
    // Avoid keeping a serve loop open for this forwarding-only check.
    app.stop();
    await waitFor(() => sockets.every((ws) => ws.closed || ws.sent.length === 0));
  });

  it("runs once, answers question and permission waits, prints final message and closes", async () => {
    const question = makeFacade();
    const printed: string[] = [];
    const errors: string[] = [];
    const result = await question.app.run("hello", {
      print: (text) => printed.push(text),
      printError: (text) => errors.push(text),
      onWait: (request) => {
        expect(request).toMatchObject({
          kind: "question",
          tool: "ask_human",
          question: "Continue?",
        });
        return "yes";
      },
    });
    expect(result).toMatchObject({ run_id: "run-1", status: "completed" });
    expect(printed).toEqual(["final answer"]);
    expect(errors).toEqual([]);
    expect(question.resumes).toEqual([{ resume: "yes" }]);
    expect(question.sockets[0]!.closed).toBe(true);

    const permission = makeFacade({ permission: true });
    const permissionPrinted: string[] = [];
    const permissionErrors: string[] = [];
    const permissionResult = await permission.app.run("danger", {
      printOutput: false,
      print: (text) => permissionPrinted.push(text),
      printError: (text) => permissionErrors.push(text),
      onWait: (request) => {
        expect(request.kind).toBe("permission");
        return true;
      },
    });
    expect(permissionResult).toMatchObject({ status: "completed" });
    expect(permission.resumes).toEqual([{ resume: { approve: true } }]);
    expect(permissionPrinted).toEqual([]);
    expect(permissionErrors).toEqual([]);

    const waiting = makeFacade({ waitingOnly: true });
    const waitingPrinted: string[] = [];
    const waitingErrors: string[] = [];
    const waitingResult = await waiting.app.run("hello", {
      print: (text) => waitingPrinted.push(text),
      printError: (text) => waitingErrors.push(text),
    });
    expect(waitingResult).toMatchObject({ status: "waiting" });
    expect(waitingPrinted).toEqual(["final answer"]);
    expect(waiting.resumes).toEqual([]);
    expect(waiting.sockets[0]!.closed).toBe(true);
  });

  it("closes the background connection when onWait throws or resume fails", async () => {
    const { app, sockets } = makeFacade();
    await expect(
      app.run("hello", {
        printOutput: false,
        onWait: () => {
          throw new Error("onWait failed");
        },
      }),
    ).rejects.toThrow("onWait failed");
    expect(sockets[0]!.closed).toBe(true);

    const resumable = makeFacade();
    resumable.http.route("POST", "/api/v1/runs/run-1/resume", () => ({
      status: 409,
      body: { error: { code: "RESUME_REJECTED", message: "no", retryable: false } },
    }));
    await expect(
      resumable.app.run("hello", {
        printOutput: false,
        onWait: () => "yes",
      }),
    ).rejects.toMatchObject({ code: "RESUME_REJECTED" });
    expect(resumable.sockets[0]!.closed).toBe(true);
  });

  it("forwards run options and cleans up after start connection failure", async () => {
    const { app, http } = makeFacade();
    let submitted: Record<string, unknown> = {};
    http.route("POST", "/api/v1/runs", (request) => {
      submitted = JSON.parse(request.body ?? "{}");
      return { status: 202, body: { run_id: "run-1", status: "queued" } };
    });
    await app.run("hello", {
      runtime: "custom-rt",
      runtimeType: "longterm",
      sessionId: "session-9",
      provider: "deepseek",
      model: "deepseek-chat",
      maxSteps: 5,
      runMs: 5000,
      toolMs: 1000,
      printOutput: false,
      onWait: () => "yes",
    });
    expect(submitted).toEqual({
      input: [{ role: "user", content: "hello" }],
      params: { max_steps: 5 },
      timeouts: { run_ms: 5000, tool_ms: 1000 },
      runtime_name: "custom-rt",
      runtime: "longterm",
      session_id: "session-9",
      model: { provider: "deepseek", model: "deepseek-chat" },
    });

    const failed = makeFacade();
    failed.http.route("GET", "/api/v1/apps/app-1", () => ({
      status: 401,
      body: { error: { code: "UNAUTHORIZED", message: "bad key", retryable: false } },
    }));
    await expect(failed.app.run("hello", { printOutput: false })).rejects.toMatchObject({
      code: "UNAUTHORIZED",
    });
    expect(failed.sockets).toHaveLength(0);

    const timedOut = makeFacade({ autoAck: false });
    await expect(
      timedOut.app.run("hello", { printOutput: false, startTimeout: 0.02 }),
    ).rejects.toMatchObject({ code: "TRANSPORT_ERROR" });
    expect(timedOut.sockets.length).toBeGreaterThanOrEqual(1);
    expect(timedOut.sockets[0]!.closed).toBe(true);
    // A failed run leaves the app reusable/closed cleanly.
    await timedOut.app.close();
  });
});
