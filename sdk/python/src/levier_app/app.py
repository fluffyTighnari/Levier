"""The reusable Levier App adapter.

The App owns tool handlers and business state. This adapter owns credentials,
HTTP calls, tool registration, WebSocket lifecycle, reconnects, and the
local_tool_call/local_tool_result contract.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

import json
import logging
import os
import signal
import socket
import threading
import time
from dataclasses import dataclass, field
from typing import Any, Callable, Mapping, Sequence

from .credentials import Credentials, CredentialsError, default_mcp_refs, load_credentials, resolve_server
from .errors import (
    AppInactiveError,
    HTTPError,
    ProtocolError,
    ToolExecutionError,
    TransportError,
)
from .http import LevierClient, Transport
from .websocket import WebSocketClient, websocket_url

SDK_VERSION = "1.0.0"
PROTOCOL_VERSION = 2

FEATURE_TOOL_CALL_V2 = "tool_call_v2"
FEATURE_PROGRESS = "tool_progress"
FEATURE_CANCEL = "tool_cancel"
FEATURE_IDEMPOTENT_RESULT = "idempotent_result"
FEATURE_RESUME_CURSOR = "resume_cursor"

CLIENT_CAPABILITIES = [
    FEATURE_TOOL_CALL_V2,
    FEATURE_PROGRESS,
    FEATURE_CANCEL,
    FEATURE_IDEMPOTENT_RESULT,
    FEATURE_RESUME_CURSOR,
]

Handler = Callable[[dict[str, Any]], Any]
EventCallback = Callable[[dict[str, Any]], None]


def hello_message(
    resume_cursor: dict[str, Any] | None = None,
    tools: list[dict[str, Any]] | None = None,
) -> dict[str, Any]:
    """Return the App Bridge v2 handshake sent immediately after connect.

    Declaring tools here (rather than in a separate call before connecting) is
    what keeps the catalog honest: the tools the platform advertises are exactly
    the ones this process can execute.
    """
    message: dict[str, Any] = {
        "type": "hello",
        "protocol": PROTOCOL_VERSION,
        "protocol_version": PROTOCOL_VERSION,
        "client": "levier-app-python",
        "version": SDK_VERSION,
        "capabilities": list(CLIENT_CAPABILITIES),
    }
    runner_id = os.environ.get("LEVIER_RUNNER_ID", "").strip()
    spec_name = os.environ.get("LEVIER_SPEC_NAME", "").strip()
    if runner_id and spec_name:
        message["runner_id"] = runner_id
        message["spec_name"] = spec_name
    if resume_cursor:
        message["resume_cursor"] = resume_cursor
    if tools:
        message["tools"] = tools
    return message


@dataclass(frozen=True)
class ToolSpec:
    """One App-local tool and its JSON schema."""

    name: str
    handler: Handler
    description: str = ""
    schema: dict[str, Any] = field(
        default_factory=lambda: {
            "type": "object",
            "properties": {},
            "additionalProperties": False,
        }
    )
    timeout_ms: int = 10000

    def manifest(self) -> dict[str, Any]:
        return {
            "name": self.name,
            "description": self.description,
            "schema": self.schema,
            "timeout_ms": self.timeout_ms,
        }


class LevierApp:
    """One App connected to Levier through the Python adapter."""

    def __init__(
        self,
        credentials: Credentials,
        *,
        server: str | None = None,
        transport: Transport | None = None,
        logger: logging.Logger | None = None,
        on_event: EventCallback | None = None,
        mcp_refs: Sequence[str] | None = None,
    ) -> None:
        expected_app_id = os.environ.get("LEVIER_APP_ID", "").strip()
        if expected_app_id and expected_app_id != credentials.app_id:
            raise CredentialsError(
                f"LEVIER_APP_ID {expected_app_id} does not match credentials app_id {credentials.app_id}"
            )
        self.credentials = credentials
        self.server = resolve_server(credentials, server)
        self._client = LevierClient(
            self.server,
            credentials.app_id,
            credentials.api_key.reveal(),
            transport,
        )
        self.logger = logger or logging.getLogger("levier_app")
        self.on_event = on_event
        self.mcp_refs = _parse_mcp_refs(mcp_refs)
        self._tools: dict[str, ToolSpec] = {}
        self._stop_requested = False
        self._active_ws: WebSocketClient | None = None
        self._connected_event = threading.Event()
        self._protocol = PROTOCOL_VERSION
        self._server_capabilities: set[str] = set()
        self._connection_id = ""
        self._resume_cursor: dict[str, Any] | None = None
        self._current_invocation: dict[str, Any] | None = None
        self._hello_acked = False
        self._pending_subscriptions: set[str] = set()

    @classmethod
    def from_credentials(
        cls,
        path: str | None = None,
        *,
        server: str | None = None,
        transport: Transport | None = None,
        logger: logging.Logger | None = None,
        on_event: EventCallback | None = None,
        mcp_refs: Sequence[str] | None = None,
    ) -> "LevierApp":
        return cls(
            load_credentials(path),
            server=server,
            transport=transport,
            logger=logger,
            on_event=on_event,
            mcp_refs=mcp_refs,
        )

    def tool(
        self,
        name: str,
        *,
        description: str = "",
        schema: Mapping[str, Any] | None = None,
        timeout_ms: int = 10000,
    ) -> Callable[[Handler], Handler]:
        """Register a handler invoked as handler(arguments: dict) -> JSON value."""
        normalized = name.strip()
        if not normalized:
            raise ValueError("tool name is required")
        if normalized in self._tools:
            raise ValueError(f"tool already registered: {normalized}")

        tool_schema = dict(schema) if schema is not None else {
            "type": "object",
            "properties": {},
            "additionalProperties": False,
        }
        if timeout_ms <= 0:
            raise ValueError("tool timeout_ms must be positive")

        def decorator(handler: Handler) -> Handler:
            self._tools[normalized] = ToolSpec(
                name=normalized,
                handler=handler,
                description=description,
                schema=tool_schema,
                timeout_ms=timeout_ms,
            )
            return handler

        return decorator

    def register(self, tool: Any) -> Any:
        """Register a ``levier.Tool`` without repeating its schema by hand."""
        self.tool(
            str(tool.name),
            description=str(getattr(tool, "description", "")),
            schema=dict(getattr(tool, "schema", {})),
            timeout_ms=int(getattr(tool, "timeout_ms", 10000)),
        )(tool.invoke)
        return tool

    def tools_manifest(self) -> list[dict[str, Any]]:
        return [spec.manifest() for spec in self._tools.values()]

    def list_model_providers(self) -> list[dict[str, Any]]:
        """Return the control-plane provider catalog for this App."""
        return self._client.list_model_providers()

    def submit_run(
        self,
        prompt: str,
        *,
        runtime: str = "",
        runtime_type: str = "",
        session_id: str = "",
        provider: str = "",
        model: str = "",
        max_steps: int = 8,
        run_ms: int = 60000,
        tool_ms: int = 10000,
        idempotency_key: str = "",
        params: Mapping[str, Any] | None = None,
    ) -> dict[str, Any]:
        """Submit a Run and subscribe this connection to its live events.

        v2 Apps receive events over the WebSocket; v1 Apps keep using HTTP
        polling. Subscription is retained across reconnects and re-sent after
        the next hello acknowledgement.
        """
        submitted = self._client.submit_run(
            prompt,
            runtime=runtime,
            runtime_type=runtime_type,
            session_id=session_id,
            provider=provider,
            model=model,
            max_steps=max_steps,
            run_ms=run_ms,
            tool_ms=tool_ms,
            idempotency_key=idempotency_key,
            params=params,
        )
        run_id = str(submitted.get("run_id") or "")
        if run_id:
            self.subscribe_run(run_id)
        return submitted

    def subscribe_run(self, run_id: str) -> bool:
        """Subscribe the active WebSocket to one Run's event stream."""
        run_id = str(run_id or "").strip()
        if not run_id:
            return False
        self._pending_subscriptions.add(run_id)
        ws = self._active_ws
        if ws is None or not self._hello_acked or self._protocol < 2:
            return False
        try:
            ws.send_json(_subscription_message(run_id, self._resume_cursor))
        except (OSError, ProtocolError):
            return False
        return True

    def wait_run(self, run_id: str, *, timeout: float = 300.0, interval: float = 0.5) -> dict[str, Any]:
        """Wait for one of this App's Runs to finish or enter waiting."""
        return self._client.wait_run(run_id, timeout=timeout, interval=interval)

    def get_run(self, run_id: str) -> dict[str, Any]:
        """Return one of this App's Runs."""
        return self._client.get_run(run_id)

    def get_events(self, run_id: str, *, after_seq: int = 0, limit: int = 1000) -> list[dict[str, Any]]:
        """Return events for one of this App's Runs."""
        return self._client.get_events(run_id, after_seq=after_seq, limit=limit)

    def cancel_run(self, run_id: str) -> dict[str, Any]:
        """Cancel one of this App's Runs."""
        return self._client.cancel_run(run_id)

    def resume_run(self, run_id: str, resume: Any = None) -> dict[str, Any]:
        """Resume one of this App's waiting Runs with optional external input."""
        return self._client.resume_run(run_id, resume)

    def list_sessions(self, *, limit: int = 50) -> list[dict[str, Any]]:
        """List this App's longterm sessions."""
        return self._client.list_sessions(limit=limit)

    def close_session(self, session_id: str) -> dict[str, Any]:
        """Close one of this App's sessions that has no active Runs."""
        return self._client.close_session(session_id)

    def stop(self) -> None:
        """Request a graceful stop; safe to call from a signal handler."""
        self._stop_requested = True
        active = self._active_ws
        if active is not None:
            active.close()

    def wait_connected(self, timeout: float = 10.0) -> bool:
        """Wait until this App has completed its first WebSocket handshake."""
        return self._connected_event.wait(timeout)

    def progress(self, value: Any) -> bool:
        """Report progress for the local tool call currently executing.

        Tool handlers may call this from inside their synchronous handler. The
        message is advisory; a disconnected App keeps executing the tool so the
        final result remains the source of truth.
        """
        invocation = self._current_invocation
        ws = self._active_ws
        if invocation is None or ws is None:
            return False
        try:
            progress_json = json.dumps(value, separators=(",", ":"), allow_nan=False)
        except (TypeError, ValueError):
            return False
        try:
            ws.send_json(
                {
                    "type": "local_tool_progress",
                    "correlation_id": invocation["correlation_id"],
                    "invocation_id": invocation["invocation_id"],
                    "run_id": invocation.get("run_id", ""),
                    "progress_json": progress_json,
                }
            )
        except (OSError, ProtocolError):
            return False
        return True

    @classmethod
    def run_cli(
        cls,
        register: "Callable[[LevierApp], None] | None" = None,
        *,
        argv: list[str] | None = None,
        prog: str = "levier-app",
    ) -> int:
        """Run the standard App CLI; the only user hook is tool registration."""
        from .cli import run_app

        return run_app(register, argv=argv, prog=prog)

    def run(
        self,
        *,
        max_calls: int = 0,
        idle_timeout: float = 0.0,
        ping_interval: float = 20.0,
        reconnect_initial: float = 0.5,
        reconnect_max: float = 30.0,
        handle_signals: bool = True,
    ) -> int:
        """Serve local tool calls until stopped or max_calls is reached."""
        if not self._tools:
            self.logger.warning("no local tools registered")

        old_handlers: list[tuple[int, Any]] = []
        if handle_signals and threading.current_thread() is threading.main_thread():
            for signum in (signal.SIGINT, signal.SIGTERM):
                old_handlers.append((signum, signal.getsignal(signum)))
                signal.signal(signum, lambda _signum, _frame: self.stop())

        ws: WebSocketClient | None = None
        calls = 0
        last_activity = time.monotonic()
        backoff = reconnect_initial
        try:
            while not self._stop_requested:
                if ws is None:
                    try:
                        ws = self._connect()
                        self._active_ws = ws
                        last_activity = time.monotonic()
                        backoff = reconnect_initial
                    except HTTPError as exc:
                        if exc.status in (400, 401, 403, 404, 409):
                            self.logger.error("app setup rejected: %s", exc)
                            return 1
                        self.logger.warning("connect failed: %s", exc)
                        if self._sleep_backoff(backoff):
                            return 0
                        backoff = min(backoff * 2, reconnect_max)
                        continue
                    except AppInactiveError as exc:
                        self.logger.error("app is not active: %s", exc)
                        return 1
                    except (TransportError, ProtocolError, OSError) as exc:
                        self.logger.warning("connect failed: %s", exc)
                        if self._sleep_backoff(backoff):
                            return 0
                        backoff = min(backoff * 2, reconnect_max)
                        continue

                timeout = ping_interval if ping_interval > 0 else None
                if idle_timeout > 0:
                    timeout = min(timeout or idle_timeout, idle_timeout)
                try:
                    message = ws.recv_json(timeout=timeout)
                except socket.timeout:
                    if idle_timeout > 0 and time.monotonic() - last_activity >= idle_timeout:
                        return 0
                    if ping_interval > 0:
                        try:
                            ws.send_json({"type": "ping"})
                        except OSError:
                            ws.close()
                            ws = None
                            self._active_ws = None
                            self._hello_acked = False
                    continue
                except (OSError, ProtocolError) as exc:
                    self.logger.warning("websocket lost: %s", exc)
                    ws.close()
                    ws = None
                    self._active_ws = None
                    self._hello_acked = False
                    if not self._stop_requested and self._sleep_backoff(backoff):
                        return 0
                    backoff = min(backoff * 2, reconnect_max)
                    continue

                last_activity = time.monotonic()
                try:
                    handled = self._handle_message(ws, message)
                except (OSError, ProtocolError) as exc:
                    self.logger.warning("websocket write failed: %s", exc)
                    ws.close()
                    ws = None
                    self._active_ws = None
                    self._hello_acked = False
                    if not self._stop_requested and self._sleep_backoff(backoff):
                        return 0
                    backoff = min(backoff * 2, reconnect_max)
                    continue
                if handled:
                    calls += 1
                    if max_calls > 0 and calls >= max_calls:
                        return 0
            return 0
        finally:
            if ws is not None:
                ws.close()
            self._active_ws = None
            self._hello_acked = False
            self._connected_event.clear()
            for signum, previous in old_handlers:
                signal.signal(signum, previous)

    def _connect(self) -> WebSocketClient:
        app = self._client.get_app()
        status = str(app.get("status") or "")
        if status != "active":
            raise AppInactiveError(f"app status is {status!r}, want active")
        self._client.update_tools(
            self.credentials.app_name,
            self.tools_manifest(),
            mcp_refs=self.mcp_refs,
        )
        token = self._client.create_ws_token()
        url = websocket_url(
            self.server,
            token.ws_url,
            self.credentials.app_id,
            token.token.reveal(),
        )
        ws = WebSocketClient.connect(url)
        try:
            ws.send_json(hello_message(self._resume_cursor, self.tools_manifest()))
        except Exception:
            ws.close()
            raise
        self._hello_acked = False
        self._connected_event.set()
        self.logger.info("connected", extra={"app_id": self.credentials.app_id})
        return ws

    def _handle_message(self, ws: WebSocketClient, message: dict[str, Any]) -> bool:
        kind = message.get("type")
        if kind == "hello_ack":
            self._handle_hello_ack(message)
            return False
        if kind == "local_tool_call":
            result = self._dispatch_local_tool(message)
            if result is not None:
                ws.send_json(result)
            return result is not None
        if kind == "cancel":
            self.logger.warning(
                "server cancelled local tool invocation %s: %s",
                message.get("invocation_id", ""),
                message.get("reason", ""),
            )
            return False
        if kind == "event":
            self._remember_cursor(message)
        elif kind == "run_completed":
            cursor = self._resume_cursor
            if cursor and cursor.get("run_id") == message.get("run_id"):
                self._resume_cursor = None
        if kind == "ping":
            ws.send_json({"type": "pong"})
            return False
        if kind == "pong":
            return False
        if self.on_event is not None:
            try:
                self.on_event(message)
            except Exception:
                self.logger.exception("event callback failed")
        return False

    def _handle_hello_ack(self, message: dict[str, Any]) -> None:
        self._protocol = int(message.get("protocol") or PROTOCOL_VERSION)
        self._connection_id = str(message.get("connection_id") or "")
        capabilities = message.get("capabilities")
        if isinstance(capabilities, list):
            self._server_capabilities = {str(item) for item in capabilities}
        self._hello_acked = True
        ws = self._active_ws
        if ws is not None and self._protocol >= 2:
            for run_id in sorted(self._pending_subscriptions):
                try:
                    ws.send_json(_subscription_message(run_id, self._resume_cursor))
                except (OSError, ProtocolError):
                    break
        self.logger.info(
            "app bridge negotiated",
            extra={
                "protocol": self._protocol,
                "connection_id": self._connection_id,
                "capabilities": sorted(self._server_capabilities),
            },
        )

    def _remember_cursor(self, message: dict[str, Any]) -> None:
        run_id = str(message.get("run_id") or "")
        if not run_id:
            return
        attempt = int(message.get("attempt") or 0)
        seq = int(message.get("seq") or 0)
        if seq <= 0:
            return
        self._resume_cursor = {
            "run_id": run_id,
            "last_attempt": attempt,
            "last_seq": seq,
        }

    def _dispatch_local_tool(self, message: dict[str, Any]) -> dict[str, Any] | None:
        correlation_id = str(message.get("msg_id") or "")
        invocation_id = str(message.get("invocation_id") or "")
        if not correlation_id or not invocation_id:
            self.logger.warning("ignored local_tool_call without correlation ids")
            return None
        name = str(message.get("tool_name") or "")
        arguments_json = message.get("arguments_json")
        try:
            arguments = _parse_arguments(arguments_json)
        except (TypeError, ValueError) as exc:
            return _tool_error(correlation_id, invocation_id, "TOOL_EXEC_ERROR", str(exc))

        spec = self._tools.get(name)
        if spec is None:
            return _tool_error(
                correlation_id, invocation_id, "TOOL_NOT_FOUND", f"unknown tool {name}"
            )
        run_id = str(message.get("run_id") or "")
        self._current_invocation = {
            "correlation_id": correlation_id,
            "invocation_id": invocation_id,
            "run_id": run_id,
        }
        try:
            result = spec.handler(arguments)
            result_json = json.dumps(result, separators=(",", ":"), allow_nan=False)
        except ToolExecutionError as exc:
            return _tool_error(
                correlation_id,
                invocation_id,
                exc.code,
                exc.message,
                exc.retryable,
                run_id=run_id,
            )
        except Exception as exc:  # Handler failures must become tool results.
            self.logger.error(
                "local tool failed",
                extra={
                    "tool": name,
                    "error_code": "TOOL_EXEC_ERROR",
                    "error_type": type(exc).__name__,
                    "correlation_id": correlation_id,
                    "invocation_id": invocation_id,
                },
            )
            return _tool_error(
                correlation_id,
                invocation_id,
                "TOOL_EXEC_ERROR",
                str(exc),
                run_id=run_id,
            )
        finally:
            self._current_invocation = None
        return {
            "type": "local_tool_result",
            "correlation_id": correlation_id,
            "invocation_id": invocation_id,
            "run_id": run_id,
            "ok": True,
            "result_json": result_json,
            "idempotent": self._protocol >= 2,
        }

    def _sleep_backoff(self, seconds: float) -> bool:
        deadline = time.monotonic() + seconds
        while not self._stop_requested and time.monotonic() < deadline:
            time.sleep(min(0.1, deadline - time.monotonic()))
        return self._stop_requested


def _subscription_message(run_id: str, cursor: dict[str, Any] | None) -> dict[str, Any]:
    message: dict[str, Any] = {
        "type": "subscribe",
        "run_id": run_id,
        "last_attempt": 0,
        "last_seq": 0,
    }
    if cursor and cursor.get("run_id") == run_id:
        message["last_attempt"] = int(cursor.get("last_attempt") or 0)
        message["last_seq"] = int(cursor.get("last_seq") or 0)
    return message


def _parse_arguments(value: Any) -> dict[str, Any]:
    if value is None or value == "":
        return {}
    if not isinstance(value, str):
        raise TypeError("arguments_json must be a string")
    parsed = json.loads(value)
    if not isinstance(parsed, dict):
        raise TypeError("arguments_json must be a JSON object")
    return parsed


def _tool_error(
    correlation_id: str,
    invocation_id: str,
    code: str,
    message: str,
    retryable: bool = False,
    *,
    run_id: str = "",
) -> dict[str, Any]:
    return {
        "type": "local_tool_result",
        "correlation_id": correlation_id,
        "invocation_id": invocation_id,
        "run_id": run_id,
        "ok": False,
        "idempotent": True,
        "error": {
            "code": code,
            "message": message,
            "retryable": retryable,
        },
    }


def _parse_mcp_refs(value: Sequence[str] | None) -> list[str] | None:
    if value is None:
        refs = default_mcp_refs()
        return refs or None
    result: list[str] = []
    for item in value:
        name = str(item).strip()
        if name and name not in result:
            result.append(name)
    return result or None
