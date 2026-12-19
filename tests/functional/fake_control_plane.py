"""Loopback fake Levier control plane for offline functional tests."""

from __future__ import annotations

import json
import re
import threading
import time
import urllib.parse
from dataclasses import dataclass, field
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from typing import Any, Callable, Mapping, Pattern, Sequence

from tests.functional.harness import validate_schema


@dataclass
class Response:
    status: int = 200
    body: Any = None
    headers: dict[str, str] = field(default_factory=dict)
    delay: float = 0.0
    reason: str | None = None

    def encoded(self, method: str = "GET") -> tuple[bytes, dict[str, str]]:
        headers = dict(self.headers)
        if method == "HEAD":
            return b"", headers
        if self.body is None:
            return b"", headers
        if isinstance(self.body, (bytes, bytearray)):
            data = bytes(self.body)
        elif isinstance(self.body, str):
            data = self.body.encode("utf-8")
        else:
            data = json.dumps(self.body, ensure_ascii=False).encode("utf-8")
            headers.setdefault("Content-Type", "application/json")
        return data, headers


def json_response(status: int = 200, body: Any = None, **headers: str) -> Response:
    return Response(status=status, body=body, headers={"Content-Type": "application/json", **headers})


def api_error(status: int, code: str = "ERROR", message: str = "error", **extra: Any) -> Response:
    payload = {"code": code, "message": message}
    payload.update(extra)
    return json_response(status, {"error": payload})


@dataclass
class RecordedRequest:
    method: str
    path: str
    raw_path: str
    query: dict[str, list[str]]
    headers: dict[str, str]
    body: bytes

    def __repr__(self) -> str:
        safe_headers = {
            key: ("<REDACTED>" if key.lower() in {"authorization", "cookie", "proxy-authorization"} else value)
            for key, value in self.headers.items()
        }
        return (
            f"RecordedRequest(method={self.method!r}, path={self.path!r}, "
            f"headers={safe_headers!r}, body=<{len(self.body)} bytes>)"
        )

    def header(self, name: str, default: str = "") -> str:
        return self.headers.get(name.lower(), default)

    def json(self) -> Any:
        return json.loads(self.body.decode("utf-8"))


Responder = Callable[[RecordedRequest, re.Match[str] | None], Response | tuple[int, Any] | None]


@dataclass
class Route:
    method: str | None
    matcher: str | Pattern[str]
    responder: Responder
    remaining: int | None = None


class FakeControlPlane:
    """Threaded loopback HTTP server with ordered request recording.

    A route can be an exact path string or a compiled regex. The responder
    receives the recorded request and regex match and returns a Response,
    `(status, body)`, or None (fall through to the next route/404).
    """

    def __init__(self) -> None:
        self.routes: list[Route] = []
        self.requests: list[RecordedRequest] = []
        self._lock = threading.Lock()
        plane = self

        class Handler(BaseHTTPRequestHandler):
            protocol_version = "HTTP/1.1"

            def log_message(self, format: str, *args: Any) -> None:  # noqa: A002
                return

            def _handle(self) -> None:
                try:
                    content_length = int(self.headers.get("Content-Length") or 0)
                    body = self.rfile.read(content_length) if content_length else b""
                except OSError:
                    self.close_connection = True
                    return
                parsed = urllib.parse.urlsplit(self.path)
                record = RecordedRequest(
                    method=self.command,
                    path=urllib.parse.unquote(parsed.path),
                    raw_path=self.path,
                    query=urllib.parse.parse_qs(parsed.query),
                    headers={key.lower(): value for key, value in self.headers.items()},
                    body=body,
                )
                with plane._lock:
                    plane.requests.append(record)
                response = plane._dispatch(record)
                if response is None:
                    response = Response(status=404, body={"error": {"code": "NOT_FOUND", "message": "not found"}})
                if response.delay > 0:
                    time.sleep(response.delay)
                data, headers = response.encoded(record.method)
                try:
                    self.send_response(response.status, response.reason)
                    for key, value in headers.items():
                        self.send_header(key, value)
                    self.send_header("Content-Length", str(len(data)))
                    self.send_header("Connection", "close")
                    self.end_headers()
                    if record.method != "HEAD":
                        self.wfile.write(data)
                except OSError:
                    # Client disconnected/timed out; do not spam test logs.
                    pass
                self.close_connection = True

            do_GET = _handle
            do_POST = _handle
            do_PUT = _handle
            do_PATCH = _handle
            do_DELETE = _handle
            do_HEAD = _handle
            do_OPTIONS = _handle

        self.server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self.server.daemon_threads = True
        self.server.block_on_close = False
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self._started = False
        self._closed = False

    @property
    def url(self) -> str:
        host, port = self.server.server_address[:2]
        return f"http://{host}:{port}"

    @property
    def port(self) -> int:
        return int(self.server.server_address[1])

    def __enter__(self) -> "FakeControlPlane":
        self.start()
        return self

    def __exit__(self, exc_type: Any, exc: Any, tb: Any) -> None:
        self.stop()

    def start(self) -> None:
        if self._closed:
            raise RuntimeError("fake control plane is already closed")
        if not self._started:
            self._started = True
            self.thread.start()

    def stop(self) -> None:
        if self._closed:
            return
        self._closed = True
        if self._started:
            self.server.shutdown()
            self.thread.join(timeout=5)
        self.server.server_close()

    def add_route(
        self,
        method: str | None,
        matcher: str | Pattern[str],
        responder: Responder | Response,
        *,
        times: int | None = None,
    ) -> "FakeControlPlane":
        if isinstance(responder, Response):
            static = responder

            def call(_request: RecordedRequest, _match: re.Match[str] | None) -> Response:
                return static

            responder = call
        self.routes.append(Route(method.upper() if method else None, matcher, responder, times))
        return self

    def add_json(
        self,
        method: str | None,
        matcher: str | Pattern[str],
        body: Any,
        *,
        status: int = 200,
        headers: Mapping[str, str] | None = None,
        times: int | None = None,
    ) -> "FakeControlPlane":
        return self.add_route(method, matcher, Response(status=status, body=body, headers=dict(headers or {})), times=times)

    def route_sequence(self, method: str | None, matcher: str | Pattern[str], responses: Sequence[Response]) -> "FakeControlPlane":
        remaining = list(responses)
        sequence_lock = threading.Lock()

        def next_response(_request: RecordedRequest, _match: re.Match[str] | None) -> Response:
            with sequence_lock:
                if len(remaining) > 1:
                    return remaining.pop(0)
                if remaining:
                    return remaining[0]
            return Response(status=500, body={"error": {"code": "INTERNAL", "message": "no response"}})

        return self.add_route(method, matcher, next_response)

    def _dispatch(self, request: RecordedRequest) -> Response | None:
        attempted: set[int] = set()
        while True:
            selected: Route | None = None
            match: re.Match[str] | None = None
            with self._lock:
                for route in self.routes:
                    if id(route) in attempted:
                        continue
                    if route.remaining is not None and route.remaining <= 0:
                        continue
                    if route.method is not None and route.method != request.method:
                        continue
                    if isinstance(route.matcher, str):
                        if request.path != route.matcher:
                            continue
                        match = None
                    else:
                        match = route.matcher.match(request.path)
                        if match is None:
                            continue
                    if route.remaining is not None:
                        route.remaining -= 1
                    selected = route
                    break
            if selected is None:
                return None
            attempted.add(id(selected))
            try:
                result = selected.responder(request, match)
            except Exception as exc:  # noqa: BLE001 - convert responder bugs into a safe 500
                result = Response(
                    status=500,
                    body={"error": {"code": "FAKE_RESPONDER_ERROR", "message": type(exc).__name__}},
                    headers={"Content-Type": "application/json"},
                )
            if result is None:
                if selected.remaining is not None:
                    with self._lock:
                        selected.remaining += 1
                continue
            if isinstance(result, Response):
                return result
            status, body = result
            return Response(status=status, body=body, headers={"Content-Type": "application/json"})

    def requests_for(self, method: str | None = None, path: str | None = None) -> list[RecordedRequest]:
        with self._lock:
            result = list(self.requests)
        if method is not None:
            result = [item for item in result if item.method == method.upper()]
        if path is not None:
            result = [item for item in result if item.path == path]
        return result


# Shared fixture response builders -------------------------------------------------


def meta_document(version: str = "v-test", commit: str = "abc") -> dict[str, Any]:
    return {
        "meta_version": 1,
        "service": "levier",
        "build": {"version": version, "commit": commit, "built": "unknown", "go": "go-test", "platform": "test"},
        "api": {
            "http_version": "v1",
            "http_base_path": "/api/v1",
            "ws_path": "/api/v1/ws",
            "ws_protocol": 1,
        },
        "capabilities": {
            "runtime_types": ["NORMAL"],
            "capability_names": ["stream"],
            "tool_scopes": [],
            "mcp_transports": ["stdio"],
            "features": [],
        },
        "limits": {
            "max_body_bytes": 1048576,
            "default_run_timeout_ms": 1800000,
            "default_tool_timeout_ms": 60000,
            "max_tool_timeout_ms": 240000,
            "ws_token_ttl_seconds": 600,
        },
        "auth": {
            "app": {"scheme": "bearer", "header": "Authorization"},
            "admin": {"scheme": "bearer", "header": "Authorization"},
            "websocket": {"scheme": "query", "parameter": "token"},
        },
        "endpoints": {
            "health": "/healthz",
            "ready": "/readyz",
            "metrics": "/metrics",
            "apps": "/api/v1/apps",
            "app": "/api/v1/apps/{app_id}",
            "runs": "/api/v1/runs",
            "run": "/api/v1/runs/{run_id}",
            "run_events": "/api/v1/runs/{run_id}/events",
            "run_cancel": "/api/v1/runs/{run_id}/cancel",
            "run_resume": "/api/v1/runs/{run_id}/resume",
            "ws_token": "/api/v1/ws-token",
            "websocket": "/api/v1/ws",
            "admin_apps": "/admin/apps",
            "admin_mcp": "/admin/mcp",
            "model_providers": "/admin/model-providers",
            "admin_model_providers": "/admin/model-providers",
        },
    }


def status_snapshot() -> dict[str, Any]:
    return {
        "status_version": 1,
        "service": "levier",
        "as_of": "2026-01-01T00:00:00Z",
        "uptime_seconds": 1,
        "build": {"version": "v-test", "commit": "abc"},
        "health": {"liveness": "ok", "readiness": "ok", "database": "up"},
        "daemons": {"connected": 1, "healthy": 1, "capacity": 4, "used": 0, "available": 4, "by_runtime": {}},
        "apps": {"registered": 1, "websocket_connections": 1},
        "runs": {"total": 1, "active": 0, "by_status": {"completed": 1}},
        "workflow": {
            "total": 0,
            "pending": 0,
            "leased": 0,
            "done": 0,
            "dead": 0,
            "cancelled": 0,
            "oldest_pending_seconds": 0,
        },
    }


def run_view(run_id: str = "run_1", status: str = "completed", **extra: Any) -> dict[str, Any]:
    payload = {
        "run_id": run_id,
        "app_id": "app_1",
        "runtime_name": "echo1",
        "status": status,
        "attempt": 1,
        "created_at": "2026-01-01T00:00:00Z",
        "updated_at": "2026-01-01T00:00:00Z",
    }
    payload.update(extra)
    return payload


def validate_response_schema(name: str, response: Response) -> None:
    data, _ = response.encoded("GET")
    validate_schema(name, json.loads(data.decode("utf-8")))
