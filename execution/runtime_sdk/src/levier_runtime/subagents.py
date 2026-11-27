"""In-memory bookkeeping for the subagents one run starts.

The registry is deliberately local: a subagent is a concurrency detail inside a
single runtime process, not a control-plane entity. Nothing here is persisted,
so a retried run starts its subagents from scratch.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

from dataclasses import dataclass, field
from datetime import datetime, timezone
from typing import Any

from .ids import new_ulid

# Statuses a subagent can be in. They mirror the parent run vocabulary so a UI
# can render both with one set of colours.
STATUS_RUNNING = "running"
STATUS_COMPLETED = "completed"
STATUS_FAILED = "failed"
STATUS_CANCELLED = "cancelled"


@dataclass
class SubagentInfo:
    """One subagent started by a run."""

    agent_id: str
    name: str
    status: str = STATUS_RUNNING
    started_at: datetime = field(default_factory=lambda: datetime.now(tz=timezone.utc))
    finished_at: datetime | None = None
    error: str = ""

    def as_dict(self) -> dict[str, Any]:
        """Return a JSON-friendly projection."""
        return {
            "agent_id": self.agent_id,
            "name": self.name,
            "status": self.status,
            "started_at": self.started_at.isoformat(),
            "finished_at": self.finished_at.isoformat() if self.finished_at else "",
            "error": self.error,
        }


class SubagentRegistry:
    """Track the subagents of one run, in memory only."""

    def __init__(self) -> None:
        self._agents: dict[str, SubagentInfo] = {}

    def start(self, name: str, *, agent_id: str | None = None) -> SubagentInfo:
        """Record a newly started subagent and return its entry."""
        normalized = str(name or "").strip()
        if not normalized:
            raise ValueError("subagent name is required")
        info = SubagentInfo(agent_id=agent_id or new_ulid(), name=normalized)
        self._agents[info.agent_id] = info
        return info

    def finish(
        self,
        agent_id: str,
        *,
        status: str = STATUS_COMPLETED,
        error: str = "",
    ) -> SubagentInfo | None:
        """Mark one subagent finished. Unknown ids are ignored."""
        info = self._agents.get(agent_id)
        if info is None:
            return None
        info.status = status
        info.error = error
        info.finished_at = datetime.now(tz=timezone.utc)
        return info

    def get(self, agent_id: str) -> SubagentInfo | None:
        """Return one subagent by id."""
        return self._agents.get(agent_id)

    def all(self) -> list[SubagentInfo]:
        """Return every tracked subagent in start order."""
        return list(self._agents.values())

    def running(self) -> list[SubagentInfo]:
        """Return the subagents that have not finished yet."""
        return [info for info in self._agents.values() if info.status == STATUS_RUNNING]

    def as_dicts(self) -> list[dict[str, Any]]:
        """Return every tracked subagent as a JSON-friendly list."""
        return [info.as_dict() for info in self._agents.values()]

    def __len__(self) -> int:
        return len(self._agents)
