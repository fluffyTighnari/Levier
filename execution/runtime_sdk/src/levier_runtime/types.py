"""Plain public data types for the Levier Runtime SDK.

Runtime authors should never need to import protobuf types directly. The SDK
maps wire messages into these small dataclasses and maps them back internally.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

import json
from dataclasses import dataclass, field
from typing import Any, Mapping

from middleware.runtime.v1 import runtime_pb2

_UNSET = object()


def _reject_json_constant(value: str) -> Any:
    raise ValueError(f"non-finite JSON number {value!r} is not allowed")


class ToolCallError(RuntimeError):
    """Raised when a JSON tool call fails or returns invalid JSON.

    The original :class:`ToolResult` is preserved in ``result`` so callers that
    want to inspect ``retryable`` or a structured error can still do so.
    """

    def __init__(
        self,
        *,
        tool_name: str,
        error_code: str,
        error_message: str,
        retryable: bool = False,
        result: "ToolResult | None" = None,
    ) -> None:
        self.tool_name = tool_name
        self.error_code = error_code
        self.error_message = error_message
        self.retryable = retryable
        self.result = result
        prefix = f"tool {tool_name!r} " if tool_name else "tool "
        super().__init__(f"{prefix}failed: {error_code}: {error_message}")

    @property
    def code(self) -> str:
        """Canonical error code alias."""
        return self.error_code

    @property
    def message(self) -> str:
        """Canonical error message alias."""
        return self.error_message

    @classmethod
    def from_result(cls, result: "ToolResult", *, tool_name: str = "") -> "ToolCallError":
        return cls(
            tool_name=tool_name,
            error_code=result.error_code or "TOOL_EXEC_ERROR",
            error_message=result.error_message or "tool call failed",
            retryable=result.retryable,
            result=result,
        )


@dataclass(frozen=True)
class ToolCall:
    """A tool invocation requested by the model."""

    call_id: str
    name: str
    arguments_json: str = ""
    invocation_id: str = ""


@dataclass(frozen=True)
class Message:
    """One conversation message supplied in a run or passed to a model.

    The same canonical message type is used for run input and model chat
    messages; an input message simply leaves ``tool_call_id`` and
    ``tool_calls`` empty.
    """

    role: str
    content: str = ""
    name: str = ""
    tool_call_id: str = ""
    tool_calls: tuple[ToolCall, ...] = ()

    @classmethod
    def from_proto(cls, value: runtime_pb2.ChatMessage) -> "Message":
        return cls(
            role=value.role,
            content=value.content,
            name=value.name,
            tool_call_id=value.tool_call_id,
            tool_calls=tuple(
                ToolCall(
                    call_id=call.call_id,
                    name=call.name,
                    arguments_json=call.arguments_json,
                    invocation_id=call.invocation_id,
                )
                for call in value.tool_calls
            ),
        )

    def to_proto(self) -> runtime_pb2.ChatMessage:
        return runtime_pb2.ChatMessage(
            role=self.role,
            content=self.content,
            name=self.name,
            tool_call_id=self.tool_call_id,
            tool_calls=[
                runtime_pb2.ToolCall(
                    call_id=call.call_id,
                    name=call.name,
                    arguments_json=call.arguments_json,
                    invocation_id=call.invocation_id,
                )
                for call in self.tool_calls
            ],
        )


@dataclass(frozen=True)
class ModelConfig:
    """Optional model settings for a runtime that calls an LLM."""

    provider: str = ""
    model: str = ""
    api_key: str = field(default="", repr=False)
    base_url: str = ""
    params: Mapping[str, str] = field(default_factory=dict)

    @classmethod
    def from_proto(cls, value: runtime_pb2.ModelProfile | None) -> "ModelConfig | None":
        if value is None or not value.provider or not value.model:
            return None
        return cls(
            provider=value.provider,
            model=value.model,
            api_key=value.api_key,
            base_url=value.base_url,
            params=dict(value.params),
        )

    @classmethod
    def from_profile(cls, value: runtime_pb2.ModelProfile) -> "ModelConfig":
        """Convert a runtime model profile (provider-facing alias)."""
        return cls(
            provider=value.provider,
            model=value.model,
            api_key=value.api_key,
            base_url=value.base_url,
            params=dict(value.params),
        )


@dataclass(frozen=True)
class ToolSpec:
    """One tool visible to the runtime, as declared by the control plane."""

    name: str
    description: str = ""
    input_schema_json: str = "{}"
    scope: str = "global"
    timeout_ms: int = 0
    approval: str = "auto"

    @classmethod
    def from_proto(cls, value: runtime_pb2.ToolManifest) -> "ToolSpec":
        scope = (
            "global"
            if value.scope == runtime_pb2.TOOL_SCOPE_UNSPECIFIED
            else runtime_pb2.ToolScope.Name(value.scope).lower()
        )
        return cls(
            name=value.name,
            description=value.description,
            input_schema_json=value.input_schema_json,
            scope=scope,
            timeout_ms=int(value.timeout_ms),
            approval=(
                "human"
                if value.approval == runtime_pb2.TOOL_APPROVAL_HUMAN
                else "auto"
            ),
        )

    @classmethod
    def from_manifest(cls, value: runtime_pb2.ToolManifest) -> "ToolSpec":
        """Convert a runtime tool manifest into a provider-facing spec."""
        return cls(
            name=value.name,
            description=value.description,
            input_schema_json=value.input_schema_json,
            timeout_ms=int(value.timeout_ms),
        )


@dataclass(frozen=True)
class McpBinding:
    """Optional MCP connection descriptor supplied by the control plane."""

    server_name: str
    transport: str
    command: str = ""
    args: tuple[str, ...] = ()
    env: Mapping[str, str] = field(default_factory=dict)
    url: str = ""
    headers: Mapping[str, str] = field(default_factory=dict)
    allowed_tools: tuple[str, ...] = ()
    namespace: str = ""

    @classmethod
    def from_proto(cls, value: runtime_pb2.McpBinding) -> "McpBinding":
        return cls(
            server_name=value.server_name,
            transport=value.transport,
            command=value.command,
            args=tuple(value.args),
            env=dict(value.env),
            url=value.url,
            headers=dict(value.headers),
            allowed_tools=tuple(value.allowed_tools),
            namespace=value.namespace,
        )


@dataclass(frozen=True)
class Timeouts:
    """Run and per-tool deadlines in milliseconds."""

    run_ms: int = 0
    tool_ms: int = 0


@dataclass(frozen=True)
class ToolResult:
    """The plain result of a `ctx.call_tool()` request."""

    ok: bool
    result_json: str = ""
    error_code: str = ""
    error_message: str = ""
    retryable: bool = False

    @classmethod
    def from_proto(cls, value: runtime_pb2.ToolCallResult) -> "ToolResult":
        error = value.error
        return cls(
            ok=value.ok,
            result_json=value.result_json,
            error_code=error.code if error is not None else "",
            error_message=error.message if error is not None else "",
            retryable=error.retryable if error is not None else False,
        )

    def json(self, default: Any = _UNSET) -> Any:
        """Parse ``result_json`` as JSON.

        If the call failed, return ``default`` when it was provided; otherwise
        raise :class:`ToolCallError` <ToolCallError> carrying the error fields
        and this result. Invalid JSON raises ``ToolCallError`` with code
        ``BAD_TOOL_RESULT``.
        """
        if not self.ok:
            if default is not _UNSET:
                return default
            raise ToolCallError.from_result(self)
        if not self.result_json.strip():
            return None
        try:
            return json.loads(
                self.result_json,
                parse_constant=_reject_json_constant,
            )
        except (json.JSONDecodeError, ValueError) as exc:
            raise ToolCallError(
                tool_name="",
                error_code="BAD_TOOL_RESULT",
                error_message=f"tool result is not valid JSON: {exc}",
                retryable=False,
                result=self,
            ) from exc


def params_from_proto(value: Any) -> dict[str, Any]:
    """Convert a protobuf Struct into a plain dictionary."""
    if value is None:
        return {}
    # Struct behaves like a mapping of field names to protobuf Values. The
    # JSON form is simpler and matches what App/Runtime authors expect.
    from google.protobuf.json_format import MessageToDict

    try:
        result = MessageToDict(value)
    except Exception:
        return {}
    return result if isinstance(result, dict) else {}
