"""Framework-agnostic Levier App bridge template.

Keep the project's business tools in ``levier.App`` and expose one ``chat``
method to a web framework. The bridge owns the reusable SDK glue:

- starting the App connection in the background while the web server serves;
- submitting one Run per user message, with session/attachments/params;
- waiting for the Run and reading its ``MESSAGE_COMPLETED`` / ``CUSTOM`` events;
- forwarding the final turn to an optional project callback for UI history.

Framework example (FastAPI):

    from fastapi import FastAPI
    from levier import App
    from levier_bridge import LevierBridge
    from my_tools import TOOLS

    app = App(tools=TOOLS, runtime="my-runtime")
    bridge = LevierBridge(app, on_turn=save_turn)
    api = FastAPI()

    @api.on_event("startup")
    def startup() -> None:
        bridge.start()

    @api.on_event("shutdown")
    def shutdown() -> None:
        bridge.close()

    @api.post("/chat")
    def chat(request: dict) -> dict:
        return bridge.chat(
            request["user_input"],
            mode=request.get("mode") or "direct",
            attachments=request.get("attachments") or [],
            params=request.get("params") or {},
        )

See ``levier_bridge.py`` next to the project APP_GUIDE.md for this template.
"""
from __future__ import annotations

import threading
from typing import Any, Callable, Mapping, Sequence


class LevierBridge:
    """Thin adapter between a web endpoint and ``levier.App``."""

    def __init__(
        self,
        app: Any,
        *,
        runtime: str | None = None,
        on_turn: Callable[[dict[str, Any]], None] | None = None,
    ) -> None:
        self.app = app
        self.runtime = runtime
        self.on_turn = on_turn
        self._started = False
        self._lock = threading.Lock()

    def start(self, *, timeout: float = 15.0) -> None:
        """Start the background App connection once; safe to call repeatedly."""
        with self._lock:
            if self._started:
                return
            self.app.start(timeout=timeout)
            self._started = True

    def close(self) -> None:
        """Stop the background connection opened by :meth:`start`."""
        with self._lock:
            if self._started:
                self.app.close()
                self._started = False

    def chat(
        self,
        user_input: str,
        *,
        mode: str = "direct",
        session_id: str = "",
        attachments: Sequence[Mapping[str, Any]] | None = None,
        situation: str = "",
        params: Mapping[str, Any] | None = None,
        runtime: str | None = None,
        runtime_type: str = "",
        provider: str = "",
        model: str = "",
        max_steps: int = 8,
        run_ms: int = 60_000,
        tool_ms: int = 10_000,
        timeout: float = 300.0,
    ) -> dict[str, Any]:
        """Submit one user message and return ``{intent_type, reply, ended}``.

        On a failed or empty Run, return ``intent_type="error"`` with an
        ``error`` field and do not call ``on_turn``.
        """
        text = str(user_input or "").strip()
        if not text:
            raise ValueError("user_input is required")
        self.start()

        run_params = dict(params or {})
        run_params.setdefault("user_input", text)
        run_params.setdefault("mode", mode)
        if situation:
            run_params.setdefault("situation", situation)
        if attachments:
            run_params.setdefault("attachments", list(attachments))

        options: dict[str, Any] = {
            "runtime": runtime or self.runtime,
            "runtime_type": runtime_type,
            "session_id": session_id,
            "provider": provider,
            "model": model,
            "max_steps": max_steps,
            "run_ms": run_ms,
            "tool_ms": tool_ms,
            "params": run_params,
        }
        submitted = self.app.submit_run(
            text,
            **{key: value for key, value in options.items() if value not in (None, "")},
        )
        run_id = str(submitted.get("run_id") or "")
        result = self.app.wait_run(run_id, timeout=timeout)
        events = self.app.get_events(run_id)
        reply, intent_type, ended, error = _parse_events(events)

        if not reply or result.get("status") not in ("completed", None):
            reason = error or str(result.get("status") or "run produced no reply")
            return {
                "intent_type": "error",
                "reply": "",
                "ended": False,
                "run_id": run_id,
                "error": reason,
            }

        outcome = {
            "intent_type": intent_type,
            "reply": reply,
            "ended": ended,
            "run_id": run_id,
        }
        if self.on_turn is not None:
            self.on_turn({
                "user_input": text,
                "reply": reply,
                "intent_type": intent_type,
                "ended": ended,
                "session_id": session_id,
            })
        return outcome


def _parse_events(events: Sequence[Mapping[str, Any]]) -> tuple[str, str, bool, str]:
    """Extract the final reply, intent, ended marker, and first error."""
    reply = ""
    intent = ""
    ended = False
    error = ""
    for event in events:
        event_type = event.get("event_type")
        data = event.get("data")
        if not isinstance(data, Mapping):
            continue
        if event_type == "MESSAGE_COMPLETED":
            content = data.get("content")
            if isinstance(content, str) and content:
                reply = content
        elif event_type == "CUSTOM":
            name = event.get("name") or data.get("name")
            if name == "intent":
                intent = str(data.get("intent_type") or data.get("intent") or "")
                ended = bool(data.get("ended", False))
        elif event_type == "ERROR" and not error:
            error = str(data.get("message") or data.get("code") or "run failed")
    return reply, intent, ended, error


__all__ = ["LevierBridge"]
