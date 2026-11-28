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
    """Raised by a tool that needs something from outside the run.

    A suspension is not a failure and not a cancellation: the loop stops, keeps
    the pending call, and the adapter turns it into a paused run. It derives
    from ``BaseException`` on purpose, because the tool-call boundary around it
    converts every ``Exception`` into a failed tool result.

    ``kind`` tells the adapter what the reply means:

    ``answer``
        The reply is the tool's result; do not execute anything.
    ``permission``
        The reply is a decision; executing the call is what happens next.
    """

    def __init__(self, kind: str = "answer") -> None:
        super().__init__(kind)
        self.kind = kind
