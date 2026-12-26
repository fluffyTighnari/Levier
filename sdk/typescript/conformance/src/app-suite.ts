import {
  InvalidArgumentError,
  LevierClient,
  describePendingRequest,
  normalizeRunInput,
  type HttpRequest,
  type HttpResponse,
  type HttpTransport,
} from "levier-app";

import { assertCanonicalError, assertDeepEqual } from "./assertions.js";
import {
  loadConformanceFixtures,
  tierForContextCase,
  type ContextOperationCase,
  type MessageCase,
} from "./fixtures.js";
import {
  FakeTransport,
  assertContextResult,
  assertHttpRequests,
  type ConformanceRunner,
} from "./runner.js";

const BASE_URL = "http://levier:3520";

function wrapFakeTransport(fake: FakeTransport): HttpTransport {
  return {
    async send(request: HttpRequest): Promise<HttpResponse> {
      const response = await fake.request(request.method, request.url, {
        headers: request.headers,
        body: request.body,
      });
      return {
        status: response.status,
        headers: response.headers ?? {},
        body: JSON.stringify(response.body),
      };
    },
  };
}

async function runMessageCase(runner: ConformanceRunner, testCase: MessageCase): Promise<void> {
  await runner.runCase("app", "messages", testCase.name, "G0", () => {
    const prompt = testCase.prompt === undefined ? null : testCase.prompt;
    const messages = testCase.messages === undefined ? null : testCase.messages;
    if (testCase.expect_error) {
      let captured: unknown;
      try {
        normalizeRunInput(prompt, messages);
      } catch (error) {
        captured = error;
      }
      if (captured === undefined) {
        throw new Error(`expected ${testCase.expect_error} but normalization succeeded`);
      }
      assertCanonicalError(captured, testCase.expect_error, false);
      return;
    }
    assertDeepEqual(normalizeRunInput(prompt, messages), testCase.expect_input, "normalized input");
  });
}

async function executeContextCase(
  client: LevierClient,
  testCase: ContextOperationCase,
): Promise<unknown> {
  const input = testCase.input;
  switch (testCase.operation) {
    case "context.list":
      return client.listSessions({ limit: input.limit as number });
    case "context.get":
      return client.getSession(input.session_id as string);
    case "context.events":
      return client.listSessionEvents(input.session_id as string, {
        afterAttempt: input.after_attempt as number,
        afterSeq: input.after_seq as number,
        limit: input.limit as number,
      });
    case "context.close":
      return client.closeSession(input.session_id as string);
    case "context.rotate":
      return client.rotateSession(input.session_id as string, Boolean(input.close));
    case "run.submit":
      return client.submitRun(null, {
        messages: input.messages,
        runtime: typeof input.runtime === "string" ? input.runtime : "",
      });
    case "pending_request":
      return describePendingRequest(input.events as unknown[], String(input.run_id ?? ""));
    default:
      throw new Error(`unknown App conformance operation: ${testCase.operation}`);
  }
}

async function runContextCase(
  runner: ConformanceRunner,
  testCase: ContextOperationCase,
): Promise<void> {
  const tier = tierForContextCase(testCase);
  await runner.runCase("app", "context_operations", testCase.name, tier, async () => {
    const status = testCase.status ?? (testCase.operation === "run.submit" ? 202 : 200);
    const fake = new FakeTransport().setResponse(testCase.response ?? {}, status);
    const client = new LevierClient(BASE_URL, "app-1", "secret", wrapFakeTransport(fake));
    const expected = testCase.expect;
    let result: unknown;
    let capturedError: unknown;
    try {
      result = await executeContextCase(client, testCase);
    } catch (error) {
      capturedError = error;
    }
    assertHttpRequests(fake, {
      baseUrl: BASE_URL,
      expectedLines: (expected.http as string[] | undefined) ?? [],
      expectBody: expected.request_body as Record<string, unknown> | undefined,
    });
    if (typeof expected.error_code === "string") {
      if (capturedError === undefined) {
        throw new Error(`expected ${expected.error_code} but call succeeded`);
      }
      assertCanonicalError(capturedError, expected.error_code, Boolean(expected.retryable));
      return;
    }
    if (capturedError !== undefined) throw capturedError;
    assertContextResult({
      kind: expected.result as string | undefined,
      expected,
      actual: result,
      response: testCase.response,
      input: testCase.input,
      caseName: testCase.name,
    });
  });
}

export async function runAppSuite(runner: ConformanceRunner): Promise<void> {
  const fixtures = loadConformanceFixtures();
  for (const testCase of fixtures.messages.cases) {
    if (runner.shouldRun("app", "G0")) await runMessageCase(runner, testCase);
  }
  for (const testCase of fixtures.contextOperations.cases) {
    const tier = tierForContextCase(testCase);
    if (runner.shouldRun("app", tier)) await runContextCase(runner, testCase);
  }
}

export { InvalidArgumentError };
