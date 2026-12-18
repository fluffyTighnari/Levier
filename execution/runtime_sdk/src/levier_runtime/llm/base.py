"""Levier — LLM provider interface.

Defines the provider contract consumed by the ReAct runtime, including
per-run model configuration, streaming deltas, and normalized provider
errors.

The data models (``Message``, ``ModelConfig``, ``ToolSpec``, ``ToolCall``)
are the canonical Runtime SDK types re-exported here so optional LLM helpers
and core runtime code share one definition.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

from dataclasses import dataclass, field
from typing import Protocol, Sequence

from ..types import Message, ModelConfig, ToolCall, ToolSpec

__all__ = [
    "DeltaCallback",
    "LLMError",
    "LLMProvider",
    "LLMResponse",
    "Message",
    "ModelConfig",
    "ToolCall",
    "ToolSpec",
]


@dataclass
class LLMResponse:
    """One provider completion."""

    content: str = ""
    tool_calls: list[ToolCall] = field(default_factory=list)
    usage: dict[str, int] = field(default_factory=dict)
    model: str = ""

    @property
    def has_output(self) -> bool:
        """Whether the response contains text or tool calls."""
        return bool(self.content or self.tool_calls)


class LLMError(RuntimeError):
    """Normalized provider error."""

    def __init__(
        self,
        code: str,
        message: str,
        *,
        retryable: bool,
        status: int = 0,
    ) -> None:
        super().__init__(message)
        self.code = code
        self.message = message
        self.retryable = retryable
        self.status = status


class DeltaCallback(Protocol):
    """Receives streamed text increments."""

    async def __call__(self, text: str) -> None:
        """Handle one text delta."""


class LLMProvider(Protocol):
    """Provider contract consumed by the ReAct runtime."""

    async def complete(
        self,
        messages: Sequence[Message],
        tools: Sequence[ToolSpec],
        model: ModelConfig,
        *,
        on_delta: DeltaCallback | None = None,
    ) -> LLMResponse:
        """Return one completion, optionally streaming text deltas."""
