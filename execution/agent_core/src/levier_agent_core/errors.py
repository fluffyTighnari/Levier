"""Levier — agent core errors raised by adapters."""

from __future__ import annotations


class ProviderFailure(RuntimeError):
    """Adapter-normalized provider error.

    Adapters translate provider-specific exceptions into this shape so the
    core can emit a stable error event without importing provider code.
    """

    def __init__(self, code: str, message: str, *, retryable: bool = False) -> None:
        super().__init__(message)
        self.code = code
        self.retryable = retryable


class SuspendRun(BaseException):
    """Raised by a tool that needs an answer from outside the run.

    A suspension is not a failure and not a cancellation: the loop stops, keeps
    the pending call, and the adapter turns it into a paused run. It derives
    from ``BaseException`` on purpose, because the tool-call boundary around it
    converts every ``Exception`` into a failed tool result.
    """
