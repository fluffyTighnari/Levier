#!/usr/bin/env python3
"""Local OpenAI-compatible stub for the fault matrix.

It answers /v1/chat/completions with a deterministic sequence of counter tool
calls, so the single-node fault matrix can run without a real model key.

Usage:
    python tests/e2e/stub_provider.py --port 18081

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

import argparse
import json
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

TOOL_SEQUENCE = [
    ("counter_add", '{"delta": 2}'),
    ("counter_add", '{"delta": 3}'),
    ("counter_get", "{}"),
]


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, fmt: str, *args: object) -> None:
        print(fmt % args, flush=True)

    def do_GET(self) -> None:  # noqa: N802 (stdlib naming)
        if self.path == "/healthz":
            self.send_response(200)
            self.send_header("Content-Length", "2")
            self.end_headers()
            self.wfile.write(b"ok")
            return
        self.send_error(404)

    def do_POST(self) -> None:  # noqa: N802 (stdlib naming)
        if self.path != "/v1/chat/completions":
            self.send_error(404)
            return
        length = int(self.headers.get("Content-Length", "0"))
        raw = self.rfile.read(length)
        try:
            payload = json.loads(raw.decode("utf-8"))
        except Exception:
            payload = {}
        messages = payload.get("messages") or []
        tool_messages = [m for m in messages if m.get("role") == "tool"]
        index = len(tool_messages)
        time.sleep(self.server.delay)  # type: ignore[attr-defined]

        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.send_header("Cache-Control", "no-cache")
        self.send_header("Connection", "close")
        self.end_headers()
        self.close_connection = True

        def send(event: dict[str, object]) -> None:
            data = json.dumps(event, ensure_ascii=False)
            try:
                self.wfile.write(f"data: {data}\n\n".encode("utf-8"))
                self.wfile.flush()
            except (BrokenPipeError, ConnectionResetError):
                # The run was killed or timed out; the client is gone.
                self.close_connection = True

        model = payload.get("model", "deepseek-flash")
        if index < len(TOOL_SEQUENCE):
            name, arguments = TOOL_SEQUENCE[index]
            send({
                "id": f"chatcmpl-{index}",
                "object": "chat.completion.chunk",
                "created": int(time.time()),
                "model": model,
                "choices": [{
                    "index": 0,
                    "delta": {
                        "role": "assistant",
                        "content": None,
                        "tool_calls": [{
                            "index": 0,
                            "id": f"call_{index}",
                            "type": "function",
                            "function": {"name": name, "arguments": arguments},
                        }],
                    },
                    "finish_reason": None,
                }],
            })
            send({
                "id": f"chatcmpl-{index}",
                "object": "chat.completion.chunk",
                "created": int(time.time()),
                "model": model,
                "choices": [{"index": 0, "delta": {}, "finish_reason": "tool_calls"}],
            })
        else:
            send({
                "id": "chatcmpl-final",
                "object": "chat.completion.chunk",
                "created": int(time.time()),
                "model": model,
                "choices": [{"index": 0, "delta": {"content": "done"}, "finish_reason": None}],
            })
            send({
                "id": "chatcmpl-final",
                "object": "chat.completion.chunk",
                "created": int(time.time()),
                "model": model,
                "choices": [{"index": 0, "delta": {}, "finish_reason": "stop"}],
            })
        try:
            self.wfile.write(b"data: [DONE]\n\n")
            self.wfile.flush()
        except (BrokenPipeError, ConnectionResetError):
            self.close_connection = True


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--port", type=int, default=18081)
    parser.add_argument("--delay", type=float, default=0.8)
    args = parser.parse_args()
    server = ThreadingHTTPServer(("127.0.0.1", args.port), Handler)
    server.delay = args.delay  # type: ignore[attr-defined]
    print(f"stub provider listening on 127.0.0.1:{args.port}", flush=True)
    server.serve_forever()
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
