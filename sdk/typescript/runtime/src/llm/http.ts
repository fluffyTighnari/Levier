/** Minimal HTTP transport abstraction for LLM providers (built on fetch). */
export interface LLMHttpRequest {
  url: string;
  headers: Record<string, string>;
  body: string;
  timeout_s?: number;
}

export interface LLMHttpResponse {
  status: number;
  headers: Record<string, string>;
  body: AsyncIterable<Uint8Array | string>;
}

export interface LLMHttpTransport {
  open(request: LLMHttpRequest): Promise<LLMHttpResponse>;
}

export class HTTPTransportError extends Error {
  timeout: boolean;

  constructor(message: string, options: { timeout?: boolean } = {}) {
    super(message);
    this.name = "HTTPTransportError";
    this.timeout = options.timeout ?? false;
  }
}

export async function collectBody(body: AsyncIterable<Uint8Array | string>): Promise<string> {
  const decoder = new TextDecoder("utf-8");
  let text = "";
  for await (const chunk of body) {
    text += typeof chunk === "string" ? chunk : decoder.decode(chunk, { stream: true });
  }
  text += decoder.decode();
  return text;
}

export class FetchTransport implements LLMHttpTransport {
  async open(request: LLMHttpRequest): Promise<LLMHttpResponse> {
    const timeoutMs = (request.timeout_s ?? 120) * 1000;
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), timeoutMs);
    let response: Response;
    try {
      response = await fetch(request.url, {
        method: "POST",
        headers: request.headers,
        body: request.body,
        signal: controller.signal,
      });
    } catch (error) {
      if (controller.signal.aborted) {
        throw new HTTPTransportError(`request timed out after ${request.timeout_s ?? 120}s`, {
          timeout: true,
        });
      }
      throw new HTTPTransportError(error instanceof Error ? error.message : String(error));
    } finally {
      clearTimeout(timer);
    }
    const headers: Record<string, string> = {};
    response.headers.forEach((value, key) => {
      headers[key.toLowerCase()] = value;
    });
    const stream = response.body;
    async function* body(): AsyncGenerator<Uint8Array> {
      if (!stream) return;
      const reader = stream.getReader();
      try {
        for (;;) {
          const { done, value } = await reader.read();
          if (done) break;
          if (value) yield value;
        }
      } finally {
        reader.releaseLock();
      }
    }
    return { status: response.status, headers, body: body() };
  }
}
