"""Where a runtime keeps one session's conversation.

Session content belongs to the runtime, not to the control plane: the platform
only routes the next run of a session back to the daemon that has it. This module
is the storage seam — the store is a keyed blob store, and the runtime owns the
format of the bytes it puts there.

    from levier_runtime.session import FileSessionStore

    store = FileSessionStore("/var/lib/levier/sessions")

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

import asyncio
import copy
import json
import os
from contextlib import asynccontextmanager
from pathlib import Path
from typing import Any, AsyncIterator, Mapping, Protocol, runtime_checkable


class SessionUnavailableError(RuntimeError):
    """Raised when a runtime uses ``ctx.session`` without a session or store."""

    code = "SESSION_UNAVAILABLE"
    retryable = False

    @property
    def message(self) -> str:
        return str(self)


class SessionStateError(ValueError):
    """Raised when session state bytes or payloads are not a JSON object."""

    code = "SESSION_STATE"
    retryable = False

    @property
    def message(self) -> str:
        return str(self)


@runtime_checkable
class SessionStore(Protocol):
    """Keyed storage for one session's opaque state."""

    async def load(self, session_id: str) -> bytes | None:
        """Return the stored state, or None when this store has never seen it."""

    async def save(self, session_id: str, state: bytes) -> None:
        """Replace the stored state."""

    async def delete(self, session_id: str) -> None:
        """Drop one session. Used when a session is closed or expired."""


def _check_id(session_id: str) -> str:
    value = str(session_id or "").strip()
    if not value:
        raise ValueError("session_id is required")
    return value


class MemorySessionStore:
    """Keeps sessions in this process. They die with the process.

    Useful for tests and for deployments where losing history on restart is
    acceptable. Everything else should use `FileSessionStore` or a store backed
    by the runtime's own database.
    """

    def __init__(self) -> None:
        self._sessions: dict[str, bytes] = {}

    async def load(self, session_id: str) -> bytes | None:
        return self._sessions.get(_check_id(session_id))

    async def save(self, session_id: str, state: bytes) -> None:
        self._sessions[_check_id(session_id)] = bytes(state)

    async def delete(self, session_id: str) -> None:
        self._sessions.pop(_check_id(session_id), None)

    def __len__(self) -> int:
        return len(self._sessions)


class FileSessionStore:
    """One file per session under a directory.

    Survives a process restart; does not survive losing the volume. The write is
    atomic (temp file + rename) so a crash mid-write cannot leave a half-written
    conversation behind.
    """

    def __init__(self, directory: str | os.PathLike[str]) -> None:
        self.directory = Path(directory)
        self.directory.mkdir(parents=True, exist_ok=True)

    def _path(self, session_id: str) -> Path:
        # Session ids are safe file names by construction (ULID); reject anything
        # that could escape the directory anyway.
        value = _check_id(session_id)
        if "/" in value or "\\" in value or value in {".", ".."}:
            raise ValueError(f"session_id {value!r} is not a safe file name")
        return self.directory / f"{value}.session"

    async def load(self, session_id: str) -> bytes | None:
        path = self._path(session_id)
        try:
            return await asyncio.to_thread(path.read_bytes)
        except FileNotFoundError:
            return None

    async def save(self, session_id: str, state: bytes) -> None:
        path = self._path(session_id)
        temp = path.with_suffix(".session.tmp")

        def write() -> None:
            temp.write_bytes(bytes(state))
            temp.replace(path)

        await asyncio.to_thread(write)

    async def delete(self, session_id: str) -> None:
        try:
            await asyncio.to_thread(self._path(session_id).unlink)
        except FileNotFoundError:
            return


def from_config(store: str, path: str) -> SessionStore | None:
    """Build the store named by `runtime.session.store`.

    ``none`` disables session storage: a session run then starts from an empty
    history, which is only correct for a runtime that does not declare `session`.
    """
    from .config import ConfigError

    kind = (store or "").strip().lower()
    if kind in {"", "none"}:
        return None
    if kind == "memory":
        return MemorySessionStore()
    if kind == "file":
        if not path:
            raise ConfigError("runtime.session.path is required for the file store")
        return FileSessionStore(path)
    raise ConfigError(
        f"unknown session store {store!r}; use memory, file, or none"
    )


def describe(store: SessionStore | None) -> dict[str, object]:
    """Small JSON-friendly summary for logs and `--print-config`."""
    if store is None:
        return {"store": "none"}
    if isinstance(store, FileSessionStore):
        return {"store": "file", "path": str(store.directory)}
    if isinstance(store, MemorySessionStore):
        return {"store": "memory"}
    return {"store": type(store).__name__}


# Keep a JSON round-trip helper here so an author writing their own store does not
# need to invent an envelope.
def _reject_json_constant(value: str) -> Any:
    raise ValueError(f"non-finite JSON number {value!r} is not allowed")


def encode_state(payload: dict[str, object]) -> bytes:
    return json.dumps(
        payload,
        ensure_ascii=False,
        separators=(",", ":"),
        allow_nan=False,
    ).encode("utf-8")


def decode_state(state: bytes) -> dict[str, object]:
    try:
        payload = json.loads(
            state.decode("utf-8"),
            parse_constant=_reject_json_constant,
        )
    except (UnicodeDecodeError, json.JSONDecodeError, ValueError) as exc:
        raise SessionStateError(f"session state is not valid JSON: {exc}") from exc
    if not isinstance(payload, dict):
        raise SessionStateError("session state must be a JSON object")
    return payload


class SessionHandle:
    """JSON session-state helper exposed as ``ctx.session``.

    It wraps the configured :class:`SessionStore` so runtime authors do not have
    to load configuration, create a store, or encode bytes themselves::

        state = await ctx.session.load(default={"messages": []})
        state["messages"].append({"role": "user", "content": text})
        await ctx.session.save(state)

        async with ctx.session.edit(default={"messages": []}) as state:
            state["messages"].append(...)

    The bytes on disk are the same compact UTF-8 JSON object produced by
    :func:`encode_state`, so existing session files stay readable and no
    control-plane or protocol behavior changes.
    """

    def __init__(
        self,
        store: SessionStore | None,
        session_id: str | None,
        *,
        enabled: bool | None = None,
    ) -> None:
        self._store = store
        self._session_id = (session_id or "").strip()
        # None keeps the legacy permissive behavior used by direct/test
        # construction; False enforces an undeclared session capability.
        self._enabled = enabled

    @property
    def session_id(self) -> str:
        """The session id for this Run, or an empty string when absent."""
        return self._session_id

    @property
    def available(self) -> bool:
        """Whether this Run can read and write its session state."""
        if self._enabled is False:
            return False
        return self._store is not None and bool(self._session_id)

    def _require(self) -> SessionStore:
        if self._enabled is False:
            raise SessionUnavailableError(
                "ctx.session requires the 'session' runtime capability; declare "
                "RuntimeCapabilities(session=True) in runtime code"
            )
        if not self._session_id:
            raise SessionUnavailableError(
                "ctx.session requires a session_id; submit the Run with "
                "session_id or runtime_type=longterm (listing/closed sessions are "
                "not available in this Run)"
            )
        if self._store is None:
            raise SessionUnavailableError(
                "ctx.session requires a runtime session store; configure "
                "runtime.session.store: file with runtime.session.path, or "
                "runtime.session.store: memory in runtime.yaml"
            )
        return self._store

    async def load_raw(self) -> bytes | None:
        """Return the raw stored bytes, or None when nothing was saved yet."""
        return await self._require().load(self._session_id)

    async def save_raw(self, state: bytes | bytearray) -> None:
        """Replace the raw stored bytes."""
        await self._require().save(self._session_id, bytes(state))

    async def load(self, default: Any = None) -> dict[str, Any]:
        """Load the session's JSON object; return ``default`` when empty.

        The default is deep-copied so callers can mutate the result without
        sharing state with later Runs. An empty default becomes ``{}``.
        """
        raw = await self.load_raw()
        if raw is None or raw == b"":
            fallback = {} if default is None else default
            if not isinstance(fallback, Mapping):
                raise SessionStateError("session state default must be a JSON object")
            try:
                encode_state(dict(fallback))
            except (TypeError, ValueError) as exc:
                raise SessionStateError(
                    f"session state default is not valid JSON: {exc}"
                ) from exc
            return copy.deepcopy(dict(fallback))
        return decode_state(raw)

    async def save(self, state: Mapping[str, Any]) -> None:
        """Replace the session's JSON object."""
        if not isinstance(state, Mapping):
            raise SessionStateError("session state must be a JSON object")
        try:
            encoded = encode_state(dict(state))
        except (TypeError, ValueError) as exc:
            raise SessionStateError(f"session state is not valid JSON: {exc}") from exc
        await self.save_raw(encoded)

    async def delete(self) -> None:
        """Drop this session's stored state."""
        await self._require().delete(self._session_id)

    @asynccontextmanager
    async def edit(self, default: Any = None) -> AsyncIterator[dict[str, Any]]:
        """Load, yield for mutation, and save the session JSON object.

        The state is saved only when the block exits normally.
        """
        state = await self.load(default)
        yield state
        await self.save(state)
