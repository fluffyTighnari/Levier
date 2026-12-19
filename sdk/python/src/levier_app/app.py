"""The reusable Levier App adapter.

The App owns tool handlers and business state. This adapter owns credentials,
HTTP calls, tool registration, WebSocket lifecycle, reconnects, and the
local_tool_call/local_tool_result contract.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

import asyncio
import concurrent.futures
import contextvars
import inspect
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
    ToolCancelledError,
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


_CURRENT_INVOCATION: contextvars.ContextVar[Any] = contextvars.ContextVar(
    "levier_current_invocation",
    default=None,
)


class ToolCallContext:
    """Ambient handle for the local tool invocation currently executing.

    Handlers can inspect ``cancelled`` (or call ``wait(timeout)``) to stop
    cooperatively when the control plane sends a ``cancel`` message. Async
    handlers are also cancelled at the event-loop task boundary.
    """

    def __init__(self, invocation_id: str, run_id: str, correlation_id: str, cancel_event: threading.Event) -> None:
        self.invocation_id = invocation_id
        self.run_id = run_id
        self.correlation_id = correlation_id
        self._cancel_event = cancel_event

    @property
    def cancelled(self) -> bool:
        return self._cancel_event.is_set()

    def wait(self, timeout: float | None = None) -> bool:
        """Block until cancelled or timeout; return True when cancelled."""
        return self._cancel_event.wait(timeout)


class _Invocation:
    """Internal state for one in-flight local tool invocation."""

    def __init__(self, correlation_id: str, invocation_id: str, run_id: str, ws: WebSocketClient | None) -> None:
        self.correlation_id = correlation_id
        self.invocation_id = invocation_id
        self.run_id = run_id
        self.ws = ws
        self.cancel_event = threading.Event()
        self.future: concurrent.futures.Future[Any] | None = None

    def context(self) -> ToolCallContext:
        return ToolCallContext(
            self.invocation_id,
            self.run_id,
            self.correlation_id,
            self.cancel_event,
        )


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
        self._heartbeat_interval_ms = 0
        self._resume_cursor: dict[str, Any] | None = None
        self._hello_acked = False
        self._pending_subscriptions: set[str] = set()
        # In-flight local tool invocations keyed by invocation_id. The read
        # loop dispatches handlers on worker threads so cancel/progress/ping
        # can still be received while a tool is running.
        self._invocations_lock = threading.Lock()
        self._active_invocations: dict[str, _Invocation] = {}
        self._workers_lock = threading.Lock()
        self._workers: set[threading.Thread] = set()
        self._last_worker_activity = 0.0
        self._ws_send_lock = threading.Lock()
        # One long-lived loop for async tool handlers, so loop-bound resources
        # created by a handler stay valid across invocations.
        self._async_lock = threading.Lock()
        self._async_loop: asyncio.AbstractEventLoop | None = None
        self._async_loop_thread: threading.Thread | None = None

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

        if schema is not None and not isinstance(schema, Mapping):
            raise ValueError("tool schema must be a mapping")
        tool_schema = dict(schema) if schema is not None else {
            "type": "object",
            "properties": {},
            "additionalProperties": False,
        }
        try:
            json.dumps(tool_schema, separators=(",", ":"), allow_nan=False)
        except (TypeError, ValueError) as exc:
            raise ValueError(f"tool schema must be valid JSON: {exc}") from exc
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
        prompt: str | None = None,
        *,
        messages: Sequence[Mapping[str, Any]] | None = None,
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

        Pass either a single ``prompt`` or structured ``messages``. v2 Apps
        receive events over the WebSocket; v1 Apps keep using HTTP polling.
        Subscription is retained across reconnects and re-sent after the next
        hello acknowledgement.
        """
        submitted = self._client.submit_run(
            prompt,
            messages=messages,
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
        return self._send_json(ws, _subscription_message(run_id, self._resume_cursor))

    def wait_run(self, run_id: str, *, timeout: float = 300.0, interval: float = 0.5) -> dict[str, Any]:
        """Wait for one of this App's Runs to finish or enter waiting."""
        return self._client.wait_run(run_id, timeout=timeout, interval=interval)

    def get_run(self, run_id: str) -> dict[str, Any]:
        """Return one of this App's Runs."""
        return self._client.get_run(run_id)

    def get_events(
        self,
        run_id: str,
        *,
        after_attempt: int = 0,
        after_seq: int = 0,
        limit: int = 1000,
    ) -> list[dict[str, Any]]:
        """Return events for one of this App's Runs."""
        return self._client.get_events(
            run_id,
            after_attempt=after_attempt,
            after_seq=after_seq,
            limit=limit,
        )

    def cancel_run(self, run_id: str) -> dict[str, Any]:
        """Cancel one of this App's Runs."""
        return self._client.cancel_run(run_id)

    def resume_run(self, run_id: str, resume: Any = None) -> dict[str, Any]:
        """Resume one of this App's waiting Runs with optional external input."""
        return self._client.resume_run(run_id, resume)

    def list_sessions(self, *, limit: int = 50) -> list[dict[str, Any]]:
        """List this App's longterm sessions."""
        return self._client.list_sessions(limit=limit)

    def get_session(self, session_id: str) -> dict[str, Any]:
        """Return one session's metadata projection (no runtime content)."""
        return self._client.get_session(session_id)

    def list_session_events(
        self,
        session_id: str,
        *,
        after_attempt: int = 0,
        after_seq: int = 0,
        limit: int = 1000,
    ) -> dict[str, Any]:
        """Replay persisted events across all runs of one session."""
        return self._client.list_session_events(
            session_id,
            after_attempt=after_attempt,
            after_seq=after_seq,
            limit=limit,
        )

    def get_session_events(
        self,
        session_id: str,
        *,
        after_attempt: int = 0,
        after_seq: int = 0,
        limit: int = 1000,
    ) -> list[dict[str, Any]]:
        """Return the event list from one session's persisted event stream."""
        return self._client.get_session_events(
            session_id,
            after_attempt=after_attempt,
            after_seq=after_seq,
            limit=limit,
        )

    def close_session(self, session_id: str) -> dict[str, Any]:
        """Logically close a session that has no active Runs.

        Closing updates control-plane metadata; it does not delete bytes from
        the runtime's session store. Use :meth:`rotate_session` to move later
        runs to a fresh context.
        """
        return self._client.close_session(session_id)

    def rotate_session(self, session_id: str = "", *, close: bool = True) -> str:
        """Close the current context (optionally) and return a fresh session id.

        The returned id is a new opaque session identifier. Pass it to the next
        ``submit_run`` as ``session_id`` so the control plane attaches that Run
        to a brand-new context; the old session's Runtime store bytes are left
        to the Runtime's retention policy (closing is logical).
        """
        return self._client.rotate_session(session_id, close=close)

    def pending_request(self, run_id: str) -> dict[str, Any]:
        """Return the pending question/permission a waiting Run is paused on."""
        return describe_pending_request(
            self._run_event_history(run_id),
            run_id=run_id,
        )

    def _run_event_history(self, run_id: str) -> list[dict[str, Any]]:
        """Replay every persisted event page for one Run."""
        events: list[dict[str, Any]] = []
        after_attempt = 0
        after_seq = 0
        for _ in range(1000):
            payload = self._client.list_events(
                run_id,
                after_attempt=after_attempt,
                after_seq=after_seq,
                limit=1000,
            )
            batch = payload.get("events")
            if isinstance(batch, list):
                events.extend(
                    event for event in batch if isinstance(event, dict)
                )
            if payload.get("caught_up", True) or not isinstance(batch, list) or not batch:
                break
            next_attempt = payload.get("next_attempt")
            next_seq = payload.get("next_seq")
            if next_attempt is None or next_seq is None:
                break
            try:
                next_attempt_int = int(next_attempt)
                next_seq_int = int(next_seq)
            except (TypeError, ValueError):
                break
            if next_attempt_int == after_attempt and next_seq_int == after_seq:
                break
            after_attempt, after_seq = next_attempt_int, next_seq_int
        return events

    def stop(self) -> None:
        """Request a graceful stop; safe to call from a signal handler."""
        self._stop_requested = True
        active = self._active_ws
        if active is not None:
            self._close_ws(active)

    def wait_connected(self, timeout: float = 10.0) -> bool:
        """Wait until this App has completed its first WebSocket handshake."""
        return self._connected_event.wait(timeout)

    def current_call(self) -> ToolCallContext | None:
        """Return the ambient local tool call context, if one is active."""
        invocation = self._current_invocation()
        return invocation.context() if invocation is not None else None

    @property
    def cancelled(self) -> bool:
        """Whether the currently executing local tool call was cancelled."""
        call = self.current_call()
        return bool(call and call.cancelled)

    def _current_invocation(self) -> _Invocation | None:
        invocation = _CURRENT_INVOCATION.get()
        if isinstance(invocation, _Invocation):
            return invocation
        return None

    def _send_json(self, ws: WebSocketClient, payload: dict[str, Any]) -> bool:
        try:
            with self._ws_send_lock:
                ws.send_json(payload)
        except (OSError, ProtocolError):
            return False
        return True

    def _close_ws(self, ws: WebSocketClient) -> None:
        try:
            with self._ws_send_lock:
                ws.close()
        except Exception:
            pass

    def progress(self, value: Any) -> bool:
        """Report progress for the local tool call currently executing.

        Tool handlers may call this from inside their handler (including worker
        threads for the current invocation). The message is advisory; a
        disconnected App keeps executing the tool so the final result remains
        the source of truth.
        """
        invocation = self._current_invocation()
        ws = invocation.ws if invocation is not None else None
        if invocation is None or ws is None:
            return False
        try:
            progress_json = json.dumps(value, separators=(",", ":"), allow_nan=False)
        except (TypeError, ValueError):
            return False
        return self._send_json(
            ws,
            {
                "type": "local_tool_progress",
                "correlation_id": invocation.correlation_id,
                "invocation_id": invocation.invocation_id,
                "run_id": invocation.run_id,
                "progress_json": progress_json,
            },
        )

    def _cancel_local_tool(self, message: Mapping[str, Any]) -> None:
        invocation_id = str(message.get("invocation_id") or "")
        target: _Invocation | None = None
        with self._invocations_lock:
            if invocation_id:
                target = self._active_invocations.get(invocation_id)
            elif len(self._active_invocations) == 1:
                target = next(iter(self._active_invocations.values()))
        if target is None:
            self.logger.warning(
                "cancel for unknown local tool invocation %s",
                invocation_id,
            )
            return
        target.cancel_event.set()
        future = target.future
        if future is not None:
            future.cancel()
        self.logger.info(
            "server cancelled local tool invocation %s: %s",
            target.invocation_id,
            message.get("reason", ""),
        )

    def _cancel_all_invocations(self) -> None:
        with self._invocations_lock:
            active = list(self._active_invocations.values())
        for invocation in active:
            invocation.cancel_event.set()
            future = invocation.future
            if future is not None:
                future.cancel()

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
        self._stop_requested = False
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
        connected_once = False
        try:
            while not self._stop_requested:
                if ws is None:
                    try:
                        ws = self._connect()
                        self._active_ws = ws
                        connected_once = True
                        last_activity = time.monotonic()
                        backoff = reconnect_initial
                        if self._stop_requested:
                            self._close_ws(ws)
                            ws = None
                            self._active_ws = None
                            return 0
                    except HTTPError as exc:
                        code = _http_error_exit_code(exc)
                        self.logger.error("app setup rejected (%d): %s", code, exc)
                        return code
                    except AppInactiveError as exc:
                        self.logger.error("app is not active: %s", exc)
                        return 5
                    except (TransportError, ProtocolError, OSError) as exc:
                        if not connected_once:
                            self.logger.error("initial connection failed: %s", exc)
                            return 4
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
                    if (
                        idle_timeout > 0
                        and not self._has_active_workers()
                        and time.monotonic()
                        - max(last_activity, self._last_worker_activity)
                        >= idle_timeout
                    ):
                        return 0
                    if ping_interval > 0:
                        if not self._send_json(ws, {"type": "ping"}):
                            self._close_ws(ws)
                            ws = None
                            self._active_ws = None
                            self._hello_acked = False
                            self._cancel_all_invocations()
                    continue
                except (OSError, ProtocolError) as exc:
                    self.logger.warning("websocket lost: %s", exc)
                    self._close_ws(ws)
                    ws = None
                    self._active_ws = None
                    self._hello_acked = False
                    self._cancel_all_invocations()
                    if not self._stop_requested and self._sleep_backoff(backoff):
                        return 0
                    backoff = min(backoff * 2, reconnect_max)
                    continue

                last_activity = time.monotonic()
                try:
                    handled = self._handle_message(ws, message)
                except (OSError, ProtocolError) as exc:
                    self.logger.warning("websocket write failed: %s", exc)
                    self._close_ws(ws)
                    ws = None
                    self._active_ws = None
                    self._hello_acked = False
                    self._cancel_all_invocations()
                    if not self._stop_requested and self._sleep_backoff(backoff):
                        return 0
                    backoff = min(backoff * 2, reconnect_max)
                    continue
                if handled:
                    calls += 1
                    if max_calls > 0 and calls >= max_calls:
                        self._wait_for_workers()
                        return 0
            return 0
        finally:
            self._cancel_all_invocations()
            self._wait_for_workers(timeout=5.0)
            if ws is not None:
                self._close_ws(ws)
            self._active_ws = None
            self._hello_acked = False
            self._connected_event.clear()
            self._close_async_loop()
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
            with self._ws_send_lock:
                ws.send_json(hello_message(self._resume_cursor, self.tools_manifest()))
        except Exception:
            self._close_ws(ws)
            raise
        self._hello_acked = False
        self.logger.info("connected", extra={"app_id": self.credentials.app_id})
        return ws

    def _handle_message(self, ws: WebSocketClient, message: dict[str, Any]) -> bool:
        kind = message.get("type")
        if kind == "hello_ack":
            self._handle_hello_ack(message)
            return False
        if kind == "local_tool_call":
            return self._start_local_tool(ws, message)
        if kind == "cancel":
            self._cancel_local_tool(message)
            return False
        if kind == "event":
            self._remember_cursor(message)
        elif kind == "run_completed":
            cursor = self._resume_cursor
            if cursor and cursor.get("run_id") == message.get("run_id"):
                self._resume_cursor = None
        if kind == "ping":
            self._send_json(ws, {"type": "pong"})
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
        heartbeat = message.get("heartbeat_interval_ms")
        if (
            isinstance(heartbeat, (int, float))
            and not isinstance(heartbeat, bool)
            and heartbeat >= 0
        ):
            self._heartbeat_interval_ms = int(heartbeat)
        elif isinstance(heartbeat, str) and heartbeat.strip().isdigit():
            self._heartbeat_interval_ms = int(heartbeat.strip())
        capabilities = message.get("capabilities")
        if isinstance(capabilities, list):
            self._server_capabilities = {str(item) for item in capabilities}
        self._hello_acked = True
        self._connected_event.set()
        ws = self._active_ws
        if ws is not None and self._protocol >= 2:
            for run_id in sorted(self._pending_subscriptions):
                if not self._send_json(
                    ws, _subscription_message(run_id, self._resume_cursor)
                ):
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

    def _start_local_tool(
        self,
        ws: WebSocketClient,
        message: Mapping[str, Any],
    ) -> bool:
        """Dispatch one local tool call on a worker thread.

        Keeping the read loop free lets cancel/progress/ping messages be
        processed while a handler is still running.
        """
        correlation_id = str(message.get("msg_id") or "")
        invocation_id = str(message.get("invocation_id") or "")
        if not correlation_id or not invocation_id:
            self.logger.warning("ignored local_tool_call without correlation ids")
            return False
        invocation = _Invocation(
            correlation_id,
            invocation_id,
            str(message.get("run_id") or ""),
            ws,
        )
        with self._invocations_lock:
            existing = self._active_invocations.get(invocation_id)
            if existing is not None:
                self.logger.warning(
                    "duplicate local_tool_call invocation %s; ignoring",
                    invocation_id,
                )
                return False
            self._active_invocations[invocation_id] = invocation

        def worker() -> None:
            try:
                result = self._dispatch_local_tool(
                    message,
                    invocation=invocation,
                    cleanup=False,
                )
                if result is not None:
                    self._send_json(ws, result)
            except Exception:
                self.logger.exception(
                    "local tool worker failed",
                    extra={"invocation_id": invocation_id},
                )
            finally:
                self._finish_invocation(invocation)
                with self._workers_lock:
                    self._workers.discard(threading.current_thread())

        thread = threading.Thread(
            target=worker,
            name=f"levier-tool-{invocation_id}",
            daemon=True,
        )
        with self._workers_lock:
            self._workers.add(thread)
        thread.start()
        return True

    def _dispatch_local_tool(
        self,
        message: dict[str, Any],
        *,
        invocation: _Invocation | None = None,
        cleanup: bool = True,
    ) -> dict[str, Any] | None:
        correlation_id = str(message.get("msg_id") or "")
        invocation_id = str(message.get("invocation_id") or "")
        if not correlation_id or not invocation_id:
            self.logger.warning("ignored local_tool_call without correlation ids")
            return None
        name = str(message.get("tool_name") or "")
        arguments_json = message.get("arguments_json")
        run_id = str(message.get("run_id") or "")
        if invocation is None:
            invocation = _Invocation(correlation_id, invocation_id, run_id, None)
            with self._invocations_lock:
                self._active_invocations.setdefault(invocation_id, invocation)
            cleanup = True

        def finish() -> None:
            if cleanup:
                self._finish_invocation(invocation)

        try:
            arguments = _parse_arguments(arguments_json)
        except (TypeError, ValueError) as exc:
            finish()
            return _tool_error(
                correlation_id,
                invocation_id,
                "TOOL_EXEC_ERROR",
                str(exc),
                run_id=run_id,
            )

        spec = self._tools.get(name)
        if spec is None:
            finish()
            return _tool_error(
                correlation_id,
                invocation_id,
                "TOOL_NOT_FOUND",
                f"unknown tool {name}",
                run_id=run_id,
            )
        if invocation.cancel_event.is_set():
            finish()
            return _tool_error(
                correlation_id,
                invocation_id,
                "TOOL_CANCELLED",
                "tool call was cancelled before it started",
                run_id=run_id,
            )
        token = _CURRENT_INVOCATION.set(invocation)
        try:
            result = spec.handler(arguments)
            if inspect.isawaitable(result):
                # Support `async def` handlers on one long-lived loop so
                # loop-bound resources survive across invocations, and so an
                # embedding caller already inside a loop still works.
                result = self._run_awaitable(result, invocation)
            if invocation.cancel_event.is_set():
                return _tool_error(
                    correlation_id,
                    invocation_id,
                    "TOOL_CANCELLED",
                    "tool call was cancelled",
                    run_id=run_id,
                )
            result_json = json.dumps(result, separators=(",", ":"), allow_nan=False)
        except ToolCancelledError as exc:
            return _tool_error(
                correlation_id,
                invocation_id,
                exc.code,
                exc.message,
                exc.retryable,
                run_id=run_id,
            )
        except ToolExecutionError as exc:
            return _tool_error(
                correlation_id,
                invocation_id,
                exc.code,
                exc.message,
                exc.retryable,
                run_id=run_id,
            )
        except (asyncio.CancelledError, concurrent.futures.CancelledError):
            return _tool_error(
                correlation_id,
                invocation_id,
                "TOOL_CANCELLED",
                "tool handler was cancelled",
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
            _CURRENT_INVOCATION.reset(token)
            finish()
        return {
            "type": "local_tool_result",
            "correlation_id": correlation_id,
            "invocation_id": invocation_id,
            "run_id": run_id,
            "ok": True,
            "result_json": result_json,
            "idempotent": self._protocol >= 2,
        }

    def _finish_invocation(self, invocation: _Invocation) -> None:
        with self._invocations_lock:
            if self._active_invocations.get(invocation.invocation_id) is invocation:
                self._active_invocations.pop(invocation.invocation_id, None)
        self._last_worker_activity = time.monotonic()

    def _has_active_workers(self) -> bool:
        with self._workers_lock:
            workers = list(self._workers)
        return any(worker.is_alive() for worker in workers)

    def _wait_for_workers(self, timeout: float | None = None) -> None:
        deadline = None if timeout is None else time.monotonic() + timeout
        while True:
            with self._workers_lock:
                workers = list(self._workers)
            alive = [worker for worker in workers if worker.is_alive()]
            if not alive:
                return
            if deadline is not None and time.monotonic() >= deadline:
                return
            time.sleep(0.005)

    def _sleep_backoff(self, seconds: float) -> bool:
        deadline = time.monotonic() + seconds
        while not self._stop_requested and time.monotonic() < deadline:
            time.sleep(min(0.1, deadline - time.monotonic()))
        return self._stop_requested

    def _ensure_async_loop(self) -> asyncio.AbstractEventLoop:
        with self._async_lock:
            loop = self._async_loop
            if loop is not None and not loop.is_closed():
                return loop
            loop = asyncio.new_event_loop()
            ready = threading.Event()

            def run_loop() -> None:
                asyncio.set_event_loop(loop)
                ready.set()
                loop.run_forever()

            thread = threading.Thread(
                target=run_loop,
                name="levier-app-async",
                daemon=True,
            )
            thread.start()
            ready.wait()
            self._async_loop = loop
            self._async_loop_thread = thread
            return loop

    def _run_awaitable(self, value: Any, invocation: _Invocation | None = None) -> Any:
        if self._stop_requested:
            raise ToolCancelledError("app is stopped")
        if invocation is not None and invocation.cancel_event.is_set():
            raise ToolCancelledError()
        loop = self._ensure_async_loop()
        future = asyncio.run_coroutine_threadsafe(
            _await_value(value, invocation),
            loop,
        )
        if invocation is not None:
            invocation.future = future
            if invocation.cancel_event.is_set():
                future.cancel()
        try:
            return future.result()
        finally:
            if invocation is not None:
                invocation.future = None

    def _close_async_loop(self) -> None:
        with self._async_lock:
            loop = self._async_loop
            thread = self._async_loop_thread
            self._async_loop = None
            self._async_loop_thread = None
        if loop is None or loop.is_closed():
            return
        if loop.is_running():
            async def shutdown() -> None:
                current = asyncio.current_task(loop=loop)
                tasks = [
                    task for task in asyncio.all_tasks(loop)
                    if task is not current
                ]
                for task in tasks:
                    task.cancel()
                if tasks:
                    await asyncio.gather(*tasks, return_exceptions=True)
                await loop.shutdown_asyncgens()

            try:
                asyncio.run_coroutine_threadsafe(shutdown(), loop).result(timeout=5.0)
            except Exception:
                pass
            try:
                loop.call_soon_threadsafe(loop.stop)
            except RuntimeError:
                pass
        if thread is not None and thread.is_alive():
            thread.join(timeout=5.0)
        if (thread is None or not thread.is_alive()) and not loop.is_closed():
            loop.close()


async def _await_value(value: Any, invocation: _Invocation | None = None) -> Any:
    token = _CURRENT_INVOCATION.set(invocation)
    try:
        return await value
    finally:
        _CURRENT_INVOCATION.reset(token)


def describe_pending_request(
    events: Sequence[Mapping[str, Any]],
    *,
    run_id: str = "",
) -> dict[str, Any]:
    """Describe the tool call a waiting Run is paused on from its events.

    This is the language-neutral read-model rule: scan ``TOOL_CALL_BEGIN`` /
    ``TOOL_CALL_END`` pairs, treat an approval-required close as a permission
    request, otherwise return the latest open tool call as a question.
    """
    open_calls: dict[str, dict[str, Any]] = {}
    order: list[str] = []
    approval: dict[str, Any] | None = None
    for event in events:
        if not isinstance(event, Mapping):
            continue
        data = event.get("data")
        if not isinstance(data, Mapping):
            continue
        invocation_id = str(data.get("invocation_id") or "")
        if event.get("event_type") == "TOOL_CALL_BEGIN":
            open_calls[invocation_id] = {
                "kind": "question",
                "tool": str(data.get("tool_name") or ""),
                "arguments_json": str(data.get("arguments_json") or ""),
            }
            order.append(invocation_id)
        elif event.get("event_type") == "TOOL_CALL_END":
            call = open_calls.pop(invocation_id, None)
            if call is not None and data.get("error_code") == "TOOL_APPROVAL_REQUIRED":
                call["kind"] = "permission"
                approval = call
    if approval is not None:
        approval["run_id"] = run_id
        return approval
    for invocation_id in reversed(order):
        if invocation_id in open_calls:
            request = open_calls[invocation_id]
            request["question"] = _question_from(request["arguments_json"])
            request["run_id"] = run_id
            return request
    return {"kind": "question", "tool": "", "arguments_json": "", "run_id": run_id}


def _question_from(arguments_json: str) -> str:
    """Lift the human-readable question out of a pending tool's arguments."""
    try:
        arguments = json.loads(arguments_json) if arguments_json else {}
    except (TypeError, ValueError):
        return ""
    if not isinstance(arguments, dict):
        return ""
    for key in ("question", "prompt", "reason", "message"):
        value = arguments.get(key)
        if isinstance(value, str) and value.strip():
            return value.strip()
    return ""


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


def _http_error_exit_code(exc: HTTPError) -> int:
    """Map HTTP failures to the shared CLI exit-code table (CLI-EXIT-002/003)."""
    status = int(getattr(exc, "status", 0) or 0)
    if status in (401, 403):
        return 3
    if status in (400, 404, 422):
        return 2
    if status in (409, 412):
        return 5
    if status == 429 or 500 <= status < 600:
        return 4
    code = str(getattr(exc, "code", "") or "").upper()
    if code in {"BAD_RESPONSE", "HTTP_ERROR"}:
        return 4
    if code in {"AUTH_REQUIRED", "CREDENTIALS_ERROR", "UNAUTHORIZED", "FORBIDDEN"}:
        return 3
    if code in {"INVALID_ARGUMENT", "CONFIG_ERROR", "NOT_FOUND"}:
        return 2
    if code in {"CONFIRMATION_REQUIRED", "CONFLICT", "PRECONDITION_FAILED", "CANCELLED", "OPERATION_TIMEOUT"}:
        return 5
    if code in {"NETWORK_ERROR", "UPSTREAM_ERROR", "RATE_LIMITED", "REQUEST_TIMEOUT", "RESPONSE_TOO_LARGE"}:
        return 4
    if code in {"CHECK_FAILED", "CONFIG_VALIDATION_FAILED", "EXECUTION_FAILED", "INTERNAL"}:
        return 1
    if status < 400:
        return 4
    return 4 if 400 <= status < 500 else 1
