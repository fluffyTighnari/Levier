"""Runtime process lifecycle.

The public entry point is `Runtime.from_config(...).run(your_run_function)`.
The SDK owns channel setup, reconnects, heartbeats, acknowledgements, event
sequencing, cancellation, and graceful shutdown.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

import asyncio
import inspect
import logging
import signal
from collections.abc import Mapping, Sequence
from pathlib import Path
from typing import Any, Awaitable, Callable, Union

from . import __version__
from .channel.client import ChannelClient, ChannelConfig
from .config import RuntimeConfig, load_runtime_config
from .context import RunContext
from .driver import RuntimeCapabilities, RuntimeDriver, driver_capabilities, driver_run_function
from .health import optional_server
from .manager import ManagerConfig, RunManager

RunFunction = Callable[[RunContext], Awaitable[str]]

# A runtime may declare capabilities as names (`["waiting", "session"]`) or as
# an already-built map (`{"waiting": "true"}`).
CapabilityDeclaration = Union[Sequence[str], Mapping[str, str]]


class RuntimeStartupError(RuntimeError):
    """Raised when a runtime cannot start with its declared wiring."""

    code = "CONFIG_ERROR"
    retryable = False

    @property
    def message(self) -> str:
        return str(self)


class Runtime:
    """One runtime process serving one `runtime_name`."""

    def __init__(
        self,
        config: RuntimeConfig | None = None,
        *,
        logger: logging.Logger | None = None,
        session_store: Any | None = None,
    ) -> None:
        self.config = config or load_runtime_config()
        self.logger = logger or logging.getLogger("levier_runtime")
        self._stop_event: asyncio.Event | None = None
        # An explicit store wins; otherwise serve() builds one from
        # runtime.session.store / runtime.session.path when configured.
        self._session_store = session_store
        self._session_store_explicit = session_store is not None
        self._resolved_session_store: Any | None = None
        self._resolved_session_store_set = False

    def session_store(self) -> Any | None:
        """Return the store backing ``ctx.session`` for this process.

        The store is built lazily from ``runtime.session.*`` and cached, so
        custom runtimes and embedding callers share the same store instance.
        """
        if self._session_store_explicit:
            return self._session_store
        if not self._resolved_session_store_set:
            from .session import from_config

            self._resolved_session_store = from_config(
                self.config.session_store, self.config.session_path
            )
            self._resolved_session_store_set = True
        return self._resolved_session_store

    @classmethod
    def from_config(
        cls,
        path: str | Path | None = None,
        *,
        environ: dict[str, str] | None = None,
        logger: logging.Logger | None = None,
    ) -> "Runtime":
        """Build a runtime from `runtime.yaml`, the user profile, or defaults."""
        return cls(load_runtime_config(path, environ=environ), logger=logger)

    @classmethod
    def start(
        cls,
        run: RunFunction,
        *,
        capabilities: CapabilityDeclaration | None = None,
        config: RuntimeConfig | str | Path | None = None,
        environ: dict[str, str] | None = None,
        handle_signals: bool = True,
    ) -> int:
        """Load defaults (no YAML required) and serve one `run(ctx)`."""
        if isinstance(config, RuntimeConfig):
            runtime = cls(config)
        else:
            runtime = cls.from_config(config, environ=environ)
        return runtime.run(
            run, capabilities=capabilities, handle_signals=handle_signals
        )

    @classmethod
    def start_driver(
        cls,
        driver: RuntimeDriver | RunFunction,
        *,
        config: RuntimeConfig | str | Path | None = None,
        environ: dict[str, str] | None = None,
        handle_signals: bool = True,
    ) -> int:
        """Load defaults and serve a driver or a simple run function."""
        if isinstance(config, RuntimeConfig):
            runtime = cls(config)
        else:
            runtime = cls.from_config(config, environ=environ)
        return runtime.run_driver(driver, handle_signals=handle_signals)

    def run(
        self,
        run: RunFunction,
        *,
        capabilities: CapabilityDeclaration | None = None,
        handle_signals: bool = True,
        has_session_store: bool | None = None,
    ) -> int:
        """Run until SIGINT/SIGTERM or `stop()` is called."""
        _configure_logging(self.config.log_level)
        try:
            asyncio.run(
                self.serve(
                    run,
                    capabilities=capabilities,
                    handle_signals=handle_signals,
                    has_session_store=has_session_store,
                )
            )
        except KeyboardInterrupt:
            pass
        return 0

    def run_driver(
        self,
        driver: RuntimeDriver | RunFunction,
        *,
        handle_signals: bool = True,
    ) -> int:
        """Run until shutdown using an optional Runtime Driver."""
        _configure_logging(self.config.log_level)
        try:
            asyncio.run(self.serve_driver(driver, handle_signals=handle_signals))
        except KeyboardInterrupt:
            pass
        return 0

    async def serve(
        self,
        run: RunFunction,
        *,
        handle_signals: bool = True,
        capabilities: CapabilityDeclaration | None = None,
        has_session_store: bool | None = None,
    ) -> None:
        """Async variant used by tests and embedding callers.

        ``has_session_store`` says whether this process can actually keep a
        conversation. When it is omitted the configured store decides. A runtime
        that advertises ``session`` without one is refused here, because the
        alternative is a chat that silently forgets everything after each run.
        """
        labels = _capability_labels(capabilities, self.config.capabilities)
        # An explicit declaration (including an empty one) enables strict
        # admission checks; legacy Runtime.start(run) without capabilities
        # stays permissive. Configuration capabilities are intentionally empty
        # in normal use, but a hand-built RuntimeConfig may still carry them.
        strict_admission = capabilities is not None or bool(labels)
        if self.config.sandbox_enabled:
            labels["sandbox"] = "true"
        store = self.session_store()
        store_ready = store is not None if has_session_store is None else has_session_store
        if _enabled(labels.get("session", "")) and not store_ready:
            raise RuntimeStartupError(
                "this runtime declares the session capability but has no session "
                "store; give it one (runtime.session.store) or stop declaring it"
            )
        channel = ChannelClient(
            ChannelConfig(
                address=self.config.middleware.address,
                daemon_id=self.config.instance_id,
                runtime_name=self.config.runtime_name,
                auth_token=self.config.middleware.auth_token,
                runtime_type=self.config.runtime_type,
                max_concurrent_runs=self.config.max_concurrent_runs,
                version=__version__,
                labels=dict(self.config.labels),
                capabilities=labels,
                tls=self.config.middleware.tls,
            ),
            logger=logging.getLogger("levier_runtime.channel"),
        )
        manager = RunManager(
            channel,
            ManagerConfig(
                runtime_name=self.config.runtime_name,
                max_concurrent_runs=self.config.max_concurrent_runs,
                capabilities=frozenset(labels) if strict_admission else None,
            ),
            run,
            logger=logging.getLogger("levier_runtime.manager"),
            session_store=store,
        )
        channel.on_message = manager.handle
        channel.running_runs = manager.running_runs
        channel.running_count = manager.running_count

        self._stop_event = asyncio.Event()
        removers = _install_signal_handlers(self._stop_event) if handle_signals else []
        self.logger.info(
            "runtime starting name=%s instance=%s",
            self.config.runtime_name,
            self.config.instance_id,
        )
        # Probes need a port: this process has none otherwise, because it only dials
        # out. Readiness follows the stream, so a runtime cut off from the control
        # plane stops being Ready instead of looking healthy forever.
        health = optional_server(
            self.config.health_address,
            is_ready=lambda: channel.connected,
            logger=self.logger,
        )
        if health is not None:
            await health.start()
        await channel.start()
        try:
            await self._stop_event.wait()
        finally:
            for remove in removers:
                remove()
            await manager.close()
            await channel.stop()
            if health is not None:
                await health.stop()
            self.logger.info("runtime stopped name=%s", self.config.runtime_name)

    async def serve_driver(
        self,
        driver: RuntimeDriver | RunFunction,
        *,
        handle_signals: bool = True,
    ) -> None:
        """Serve a driver while keeping the simple callable path compatible."""
        await _call_driver_hook(driver, "on_start", self)
        driver_store = getattr(driver, "session_store", None)
        if driver_store is not None and not callable(driver_store) and self._session_store is None:
            # Let a driver that owns a session store (for example ReactAgent)
            # back ctx.session and the session-capability startup check with
            # the same store instance.
            self._session_store = driver_store
            self._session_store_explicit = True
        elif driver_store is None and hasattr(driver, "session_store"):
            # A driver that derives its session capability from session_store
            # (ReactAgent) shares the runtime's configured store instead of
            # silently advertising no session capability.
            configured_store = self.session_store()
            if configured_store is not None:
                try:
                    setattr(driver, "session_store", configured_store)
                except (AttributeError, TypeError):
                    pass
        declared = getattr(driver, "capabilities", None) is not None
        capabilities = (
            {**dict(self.config.capabilities), **driver_capabilities(driver).as_labels()}
            if declared
            else {}
        )
        try:
            await self.serve(
                driver_run_function(driver),
                handle_signals=handle_signals,
                capabilities=capabilities if declared else None,
            )
        finally:
            await _call_driver_hook(driver, "on_shutdown")

    def stop(self) -> None:
        """Request a graceful stop."""
        if self._stop_event is not None:
            self._stop_event.set()


def _capability_labels(
    declared: CapabilityDeclaration | RuntimeCapabilities | None,
    configured: Mapping[str, str],
) -> dict[str, str]:
    """Merge an explicit declaration with the configuration.

    A declaration extends what the configuration already enables. That ordering is
    why capabilities are no longer read from config: an additive merge cannot take
    an ability back, so a YAML line would be able to promise something the code
    does not implement.
    """
    if declared is None:
        return dict(configured)
    if isinstance(declared, RuntimeCapabilities):
        declared = declared.as_labels()
    if isinstance(declared, Mapping):
        merged = {**dict(configured), **dict(declared)}
        names = [name for name, value in merged.items() if _enabled(value)]
    else:
        names = [name for name, value in configured.items() if _enabled(value)]
        names.extend(declared)
    # One normalization path, so `waiting` implies `checkpoint` either way.
    return RuntimeCapabilities.from_names(names).as_labels()


def _enabled(value: object) -> bool:
    return str(value).strip().lower() == "true"


async def _call_driver_hook(driver: RuntimeDriver | RunFunction, name: str, *args: Any) -> None:
    hook = getattr(driver, name, None)
    if not callable(hook):
        return
    result = hook(*args)
    if inspect.isawaitable(result):
        await result


def _install_signal_handlers(stop: asyncio.Event) -> list[Callable[[], None]]:
    loop = asyncio.get_running_loop()
    removers: list[Callable[[], None]] = []
    for signum in (signal.SIGINT, signal.SIGTERM):
        try:
            loop.add_signal_handler(signum, stop.set)
        except (NotImplementedError, RuntimeError):
            continue
        removers.append(lambda signum=signum: loop.remove_signal_handler(signum))
    return removers


def _configure_logging(level: str) -> None:
    logging.basicConfig(
        level=level.upper(),
        format="%(asctime)s %(levelname)s %(name)s %(message)s",
    )
