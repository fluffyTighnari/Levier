"""Runtime capability declaration.

The simple `run(ctx)` function remains the primary Runtime entry point. A
runtime declares what it can do either in `runtime.yaml` or, when it needs
lifecycle hooks around the run itself, through the optional driver contract.

Capabilities are additive. Any combination is valid and none of them excludes
another: a sandbox runtime may also keep long-lived sessions, and a session
runtime may also run local tools.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

from collections.abc import Iterable, Mapping
from dataclasses import dataclass
from typing import TYPE_CHECKING, Any, Iterable, Protocol, runtime_checkable

if TYPE_CHECKING:  # pragma: no cover - typing only
    from .context import RunContext


@dataclass(frozen=True)
class RuntimeCapabilities:
    """Capabilities a Runtime may advertise to the control plane.

    ``checkpoint``
        Save opaque state so a retried run can continue where it stopped.
    ``waiting``
        Pause mid-run and resume after an external reply. Declaring it enables
        ``checkpoint`` as well, because a paused run must save state first.
    ``session``
        Keep state across runs of one session, instead of only within a run.
    ``custom_events``
        Emit runtime-defined events for observability.
    ``runtime_tools``
        Register tools that execute inside this process.
    ``providers``
        Deployment trait: the runtime may resolve its own model source instead
        of using the platform-supplied model profile. The platform still sends
        its resolved profile; a runtime that wants another model ignores it.
    ``sandbox``
        Deployment trait: the runtime runs inside an isolated execution sandbox.
    """

    checkpoint: bool = False
    custom_events: bool = False
    runtime_tools: bool = False
    providers: bool = False
    waiting: bool = False
    sandbox: bool = False
    session: bool = False

    def as_dict(self) -> dict[str, bool]:
        """Return the effective capability mapping.

        ``waiting`` implies ``checkpoint``, so a runtime never has to declare
        both.
        """
        return {
            "checkpoint": self.checkpoint or self.waiting,
            "custom_events": self.custom_events,
            "runtime_tools": self.runtime_tools,
            "providers": self.providers,
            "waiting": self.waiting,
            "sandbox": self.sandbox,
            "session": self.session,
        }

    def as_labels(self) -> dict[str, str]:
        """Return the enabled capabilities in handshake form.

        Only enabled capabilities are sent, so a config file can add to a
        driver's declaration without restating every flag.
        """
        return {name: "true" for name, enabled in self.as_dict().items() if enabled}

    @classmethod
    def from_names(cls, names: Iterable[str]) -> "RuntimeCapabilities":
        """Build capabilities from names such as ``["session", "waiting"]``."""
        enabled = set(names)
        unknown = sorted(enabled - set(CAPABILITY_NAMES))
        if unknown:
            raise ValueError(
                f"unknown runtime capabilities {unknown}; known: {list(CAPABILITY_NAMES)}"
            )
        return cls(**{name: name in enabled for name in CAPABILITY_NAMES})


# CAPABILITY_NAMES is the closed set accepted in runtime.yaml.
CAPABILITY_NAMES: tuple[str, ...] = (
    "checkpoint",
    "custom_events",
    "runtime_tools",
    "providers",
    "waiting",
    "sandbox",
    "session",
)


@runtime_checkable
class RuntimeDriver(Protocol):
    """A composable Runtime execution owner.

    A simple callable remains valid. A driver additionally exposes capability
    metadata and may provide optional `on_start` / `on_shutdown` hooks.
    """

    capabilities: RuntimeCapabilities

    async def run(self, ctx: "RunContext") -> str:
        """Execute one run and return a terminal status or ``waiting``."""
        ...


def driver_capabilities(value: Any) -> RuntimeCapabilities:
    """Return declared capabilities, or the minimal capability set.

    Accepts a ``RuntimeCapabilities`` attribute, a zero-argument method (for
    example ``ReactAgent.capabilities()``), a label mapping, or a sequence of
    capability names.
    """
    capabilities = getattr(value, "capabilities", None)
    if callable(capabilities) and not isinstance(capabilities, RuntimeCapabilities):
        capabilities = capabilities()
    if isinstance(capabilities, RuntimeCapabilities):
        return capabilities
    if isinstance(capabilities, Mapping):
        names = [
            str(name)
            for name, enabled in capabilities.items()
            if enabled is True or str(enabled).strip().lower() == "true"
        ]
        return RuntimeCapabilities.from_names(names)
    if isinstance(capabilities, Iterable) and not isinstance(capabilities, (str, bytes)):
        return RuntimeCapabilities.from_names([str(name) for name in capabilities])
    return RuntimeCapabilities()


def driver_run_function(value: Any) -> Any:
    """Return the awaitable callable a driver exposes."""
    run = getattr(value, "run", None)
    if callable(run):
        return run
    if callable(value):
        return value
    raise TypeError("runtime driver must be callable or expose run(ctx)")


__all__ = [
    "CAPABILITY_NAMES",
    "RuntimeCapabilities",
    "RuntimeDriver",
    "driver_capabilities",
    "driver_run_function",
]
