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
import json
import os
from pathlib import Path
from typing import Protocol, runtime_checkable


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
    kind = (store or "").strip().lower()
    if kind in {"", "none"}:
        return None
    if kind == "memory":
        return MemorySessionStore()
    if kind == "file":
        if not path:
            raise ValueError("runtime.session.path is required for the file store")
        return FileSessionStore(path)
    raise ValueError(f"unknown session store {store!r}; use memory, file, or none")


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
def encode_state(payload: dict[str, object]) -> bytes:
    return json.dumps(payload, ensure_ascii=False, separators=(",", ":")).encode("utf-8")


def decode_state(state: bytes) -> dict[str, object]:
    payload = json.loads(state.decode("utf-8"))
    if not isinstance(payload, dict):
        raise ValueError("session state must be a JSON object")
    return payload
