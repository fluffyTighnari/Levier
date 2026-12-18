"""Per-run event sequencing for the Runtime SDK.

The SDK owns sequence numbers. A runtime only emits event names and data.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

import asyncio

from typing import Any, Protocol

from google.protobuf import struct_pb2
from middleware.runtime.v1 import runtime_pb2

from .channel.envelope import new_envelope


class EventSender(Protocol):
    """Minimal sender interface used by EventWriter."""

    async def send(self, envelope: runtime_pb2.Envelope) -> None:
        """Send one envelope."""


# Deltas are coalesced into one message per this much time, or this many
# characters, whichever comes first.
_DELTA_FLUSH_SECONDS = 0.05
_DELTA_FLUSH_CHARS = 256


class EventWriter:
    """Write persistent and ephemeral events for one run attempt."""

    def __init__(
        self,
        sender: EventSender,
        run_id: str,
        attempt: int,
        lease_epoch: int,
    ) -> None:
        self.sender = sender
        self.run_id = run_id
        self.attempt = attempt
        self.lease_epoch = lease_epoch
        self.seq = 0
        # Consecutive MESSAGE_DELTA chunks are coalesced: one message per ~50ms of
        # generation instead of one per provider chunk. The finished message is
        # still the authoritative record, so a slower view costs nothing.
        self._delta_parts: list[str] = []
        self._delta_meta: dict[str, Any] = {}
        self._delta_timer: asyncio.Task[None] | None = None

    async def emit(
        self,
        event_type: str | int,
        data: dict[str, Any],
        *,
        ephemeral: bool = False,
        name: str = "",
        schema_version: str = "",
    ) -> None:
        """Emit one event; only persistent events consume a sequence number.

        ``name`` and ``schema_version`` are required for ``CUSTOM`` events.
        Fixed event types keep their existing wire shape.
        """
        if isinstance(event_type, str):
            try:
                wire_type = runtime_pb2.EventType.Value(event_type)
            except ValueError as exc:
                raise ValueError(f"unknown runtime event type {event_type!r}") from exc
        else:
            wire_type = event_type
        if wire_type == runtime_pb2.EventType.CUSTOM:
            if not str(name or "").strip():
                raise ValueError("custom event name is required")
            if not str(schema_version or "").strip():
                raise ValueError("custom event schema_version is required")
        elif name or schema_version:
            raise ValueError("event name and schema_version are only valid for CUSTOM events")

        if ephemeral and wire_type == runtime_pb2.EventType.MESSAGE_DELTA:
            await self._buffer_delta(data)
            return
        # Anything else flushes first, so a completed message can never overtake the
        # chunks that spell it out.
        await self.flush_deltas()

        seq = 0
        if not ephemeral:
            self.seq += 1
            seq = self.seq
        await self._send_event(wire_type, data, seq, ephemeral, name, schema_version)

    async def _buffer_delta(self, data: dict[str, Any]) -> None:
        text = str((data or {}).get("delta") or "")
        if text:
            self._delta_parts.append(text)
        for key in ("message_id", "step"):
            if key in (data or {}):
                self._delta_meta[key] = data[key]
        if sum(len(part) for part in self._delta_parts) >= _DELTA_FLUSH_CHARS:
            await self.flush_deltas()
            return
        if self._delta_timer is None or self._delta_timer.done():
            self._delta_timer = asyncio.create_task(self._flush_after_delay())

    async def _flush_after_delay(self) -> None:
        try:
            await asyncio.sleep(_DELTA_FLUSH_SECONDS)
        except asyncio.CancelledError:
            raise
        await self.flush_deltas()

    async def flush_deltas(self) -> None:
        """Send whatever chunks have accumulated, if any."""
        timer = self._delta_timer
        self._delta_timer = None
        if timer is not None and not timer.done():
            timer.cancel()
        if not self._delta_parts:
            return
        text = "".join(self._delta_parts)
        self._delta_parts.clear()
        await self._send_event(
            runtime_pb2.EventType.MESSAGE_DELTA,
            {**self._delta_meta, "delta": text},
            0,
            True,
            "",
            "",
        )

    async def _send_event(
        self,
        wire_type: int,
        data: dict[str, Any],
        seq: int,
        ephemeral: bool,
        name: str,
        schema_version: str,
    ) -> None:
        payload = struct_pb2.Struct()
        payload.update(data or {})
        event = runtime_pb2.Event(
            seq=seq,
            type=wire_type,
            ephemeral=ephemeral,
            source="daemon",
            data=payload,
            name=name,
            schema_version=schema_version,
        )
        await self.sender.send(new_envelope(
            event,
            "event",
            run_id=self.run_id,
            attempt=self.attempt,
            lease_epoch=self.lease_epoch,
        ))

    async def emit_checkpoint(
        self,
        session_id: str,
        state: bytes,
        *,
        watermark: int | None = None,
    ) -> int:
        """Send one checkpoint covering the current persistent event sequence."""
        covered = self.seq if watermark is None else watermark
        checkpoint = runtime_pb2.Checkpoint(
            session_id=session_id,
            event_seq_watermark=covered,
            state=state,
        )
        await self.sender.send(new_envelope(
            checkpoint,
            "checkpoint",
            run_id=self.run_id,
            attempt=self.attempt,
            lease_epoch=self.lease_epoch,
        ))
        return covered
