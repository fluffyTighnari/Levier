"""A tiny HTTP endpoint that tells the outside world whether this runtime is usable.

A runtime has no listening port of its own: it dials the control plane and serves
runs on that outbound stream. That is good for deployment, because nothing has to
reach into the container, but it leaves the outside world with nothing to check. A
process that lost its stream looks perfectly healthy from the outside, so nothing
ever notices it stopped working.

This server answers the two questions probes actually ask:

    GET /healthz   the process is alive
    GET /readyz     the stream to the control plane is established

Deliberately hand-rolled over asyncio streams: two endpoints do not justify a web
framework in a runtime dependency set.

    health = HealthServer("0.0.0.0:8081", is_ready=channel.connected)
    await health.start()

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

import asyncio
import logging
from collections.abc import Callable
from typing import Any

_READY_BODY = b'{"status":"ready"}'
_NOT_READY_BODY = b'{"status":"starting","reason":"control plane not connected"}'
_LIVE_BODY = b'{"status":"ok"}'
_NOT_FOUND_BODY = b'{"error":"not found"}'

_MAX_REQUEST_LINE = 8 * 1024


def parse_address(address: str) -> tuple[str, int]:
    """Split ``host:port``; ``:8081`` means every interface."""
    if not address:
        raise ValueError("health address is required")
    host, _, port = address.rpartition(":")
    if not _:
        raise ValueError(f"health address {address!r} must look like host:port")
    try:
        number = int(port)
    except ValueError as exc:
        raise ValueError(f"health address {address!r} has a non-numeric port") from exc
    if not 0 <= number < 65536:
        raise ValueError(f"health address {address!r} has an out-of-range port")
    return (host or "0.0.0.0"), number


class HealthServer:
    """Serve /healthz and /readyz for one runtime process."""

    def __init__(
        self,
        address: str,
        *,
        is_ready: Callable[[], bool],
        logger: logging.Logger | None = None,
    ) -> None:
        self.address = address
        self._is_ready = is_ready
        self.logger = logger or logging.getLogger("levier_runtime.health")
        self._server: asyncio.AbstractServer | None = None
        self._bound: tuple[str, int] | None = None

    @property
    def bound(self) -> tuple[str, int] | None:
        """The address actually bound, or None when the server is not running."""
        return self._bound

    async def start(self) -> None:
        """Bind and serve. A failure is logged, not raised.

        Losing the health endpoint must not take the runtime down with it: runs are
        still served, and a probe that cannot connect is a deployment problem to
        fix, not a reason to stop executing work.
        """
        host, port = parse_address(self.address)
        try:
            self._server = await asyncio.start_server(
                self._handle, host=host, port=port, limit=_MAX_REQUEST_LINE
            )
        except OSError as exc:
            self.logger.warning(
                "health endpoint not started; probes will not work", extra={"err": str(exc)}
            )
            return
        sockets = self._server.sockets or ()
        if sockets:
            self._bound = sockets[0].getsockname()[:2]
        self.logger.info("health endpoint listening", extra={"address": self.address})

    async def stop(self) -> None:
        if self._server is None:
            return
        self._server.close()
        try:
            await self._server.wait_closed()
        except Exception:  # closing is best effort
            pass
        self._server = None
        self._bound = None

    async def _handle(self, reader: asyncio.StreamReader, writer: asyncio.StreamWriter) -> None:
        try:
            request = await asyncio.wait_for(reader.readline(), timeout=5.0)
            path = _request_path(request)
            status, body = self._answer(path)
            await self._respond(writer, status, body)
        except (asyncio.TimeoutError, ConnectionError):
            pass
        except Exception as exc:  # never let a probe kill the loop
            self.logger.debug("health request failed", extra={"err": str(exc)})
        finally:
            try:
                writer.close()
            except Exception:
                pass

    def _answer(self, path: str) -> tuple[str, bytes]:
        if path in ("/healthz", "/health", "/livez"):
            return "200 OK", _LIVE_BODY
        if path in ("/readyz", "/ready"):
            if self._is_ready():
                return "200 OK", _READY_BODY
            return "503 Service Unavailable", _NOT_READY_BODY
        return "404 Not Found", _NOT_FOUND_BODY

    async def _respond(
        self, writer: asyncio.StreamWriter, status: str, body: bytes
    ) -> None:
        head = (
            f"HTTP/1.1 {status}\r\n"
            "Content-Type: application/json\r\n"
            f"Content-Length: {len(body)}\r\n"
            "Connection: close\r\n"
            "\r\n"
        ).encode("ascii")
        writer.write(head + body)
        await writer.drain()


def _request_path(request: bytes) -> str:
    """Extract the path from a request line, tolerating garbage."""
    try:
        line = request.decode("latin-1").strip()
    except Exception:
        return ""
    parts = line.split()
    if len(parts) < 2:
        return ""
    target = parts[1]
    return target.split("?", 1)[0]


def optional_server(
    address: str, *, is_ready: Callable[[], bool], logger: Any = None
) -> HealthServer | None:
    """Build a server for a configured address, or None when disabled."""
    if not address or not address.strip():
        return None
    return HealthServer(address.strip(), is_ready=is_ready, logger=logger)
