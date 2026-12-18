"""Exceptions raised by the Levier Python adapter.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations


class LevierError(RuntimeError):
    """Base error for adapter failures.

    Subclasses expose the canonical ``code`` / ``message`` / ``retryable``
    fields so callers can branch on one error contract across transports.
    """

    code = "LEVIER_ERROR"
    retryable = False

    def __init__(
        self,
        message: str = "",
        *,
        code: str | None = None,
        retryable: bool | None = None,
    ) -> None:
        super().__init__(message)
        self.message = message
        if code is not None:
            self.code = code
        if retryable is not None:
            self.retryable = retryable


class HTTPError(LevierError):
    """A non-success Levier HTTP response, normalized."""

    def __init__(
        self,
        status: int,
        code: str,
        message: str,
        retryable: bool = False,
        *,
        request_id: str = "",
        details: object | None = None,
    ) -> None:
        super().__init__(
            f"HTTP {status}: {code}: {message}",
            code=code,
            retryable=retryable,
        )
        self.status = status
        self.message = message
        self.request_id = request_id
        self.details = details


class TransportError(LevierError):
    """A network failure before an HTTP response was received."""

    code = "TRANSPORT_ERROR"
    retryable = True


class ProtocolError(LevierError):
    """A WebSocket handshake, frame, or message violated the adapter contract."""

    code = "PROTOCOL_ERROR"


class AppInactiveError(LevierError):
    """The App exists but is not active; retrying cannot fix it."""

    code = "APP_INACTIVE"


class ToolExecutionError(LevierError):
    """A local tool handler failed with a stable error code."""

    def __init__(self, code: str, message: str, retryable: bool = False) -> None:
        super().__init__(message, code=code, retryable=retryable)


class ToolCancelledError(ToolExecutionError):
    """A local tool handler observed cancellation and stopped voluntarily."""

    def __init__(self, message: str = "tool call was cancelled") -> None:
        super().__init__("TOOL_CANCELLED", message)
