"""Canonical Runtime SDK error types.

The concrete error classes live alongside the operations that raise them so
that importing a narrow module does not pull in the whole SDK. This module is
the stable import point for runtime authors who want to catch or inspect the
canonical ``code`` / ``message`` / ``retryable`` fields.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

from .config import ConfigError
from .context import RuntimeUsageError
from .runtime import RuntimeStartupError
from .session import SessionStateError, SessionUnavailableError
from .types import ToolCallError

__all__ = [
    "ConfigError",
    "RuntimeStartupError",
    "RuntimeUsageError",
    "SessionStateError",
    "SessionUnavailableError",
    "ToolCallError",
]
