"""Levier - MCP runtime process entry point.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

import argparse
import asyncio
import logging
import os
import signal
import sys
from typing import Sequence

from levier_mcp_runtime import __version__
from levier_mcp_runtime.profile import profile_values

_DEFAULT_SOCKET = "/tmp/levier-mcp.sock"


def _first_env(*names: str) -> str | None:
    for name in names:
        value = os.environ.get(name)
        if value:
            return value
    return None


def build_parser() -> argparse.ArgumentParser:
    """Build the CLI parser."""
    parser = argparse.ArgumentParser(prog="levier-mcp-runtime")
    parser.add_argument(
        "--socket",
        default=None,
        help="Unix socket path or tcp:// endpoint (or LEVIER_MCP_SOCKET / profile mcp_socket)",
    )
    parser.add_argument(
        "--addr",
        default=None,
        help="TCP listen address, for example 127.0.0.1:3523 (or LEVIER_MCP_ADDR / LEVIER_MCP_RUNTIME_ADDR)",
    )
    parser.add_argument(
        "--stdio",
        action="store_true",
        help="serve one client over stdin/stdout instead of a socket",
    )
    parser.add_argument(
        "--secrets-file",
        default=_first_env("LEVIER_MCP_SECRETS_FILE", "MCP_RUNTIME_SECRETS_FILE") or "",
        help="optional 0600 JSON file of secret name -> value",
    )
    parser.add_argument(
        "--log-level",
        default=_first_env("LEVIER_MCP_LOG_LEVEL", "MCP_RUNTIME_LOG_LEVEL") or "info",
        help="debug, info, warning, or error",
    )
    parser.add_argument("--version", action="version", version=f"%(prog)s {__version__}")
    return parser


def _resolve_endpoint(parser: argparse.ArgumentParser, args: argparse.Namespace) -> tuple[str, str]:
    if args.stdio and (args.socket is not None or args.addr is not None):
        parser.error("--stdio cannot be combined with --socket/--addr")
    if args.socket is not None or args.addr is not None:
        socket_value = args.socket or ""
        addr_value = args.addr or ""
    else:
        socket_value = None
        addr_value = None
        layers = (
            (_first_env("LEVIER_MCP_SOCKET"), _first_env("LEVIER_MCP_ADDR")),
            (_first_env("LEVIER_MCP_RUNTIME_SOCKET"), _first_env("LEVIER_MCP_RUNTIME_ADDR")),
            (_first_env("MCP_RUNTIME_SOCKET"), _first_env("MCP_RUNTIME_ADDR")),
        )
        for layer_socket, layer_addr in layers:
            if layer_socket is not None or layer_addr is not None:
                socket_value = layer_socket or ""
                addr_value = layer_addr or ""
                break
        if socket_value is None:
            socket_value = profile_values().get("mcp_socket", "")
            addr_value = ""
    if socket_value.startswith("tcp://"):
        if not addr_value:
            addr_value = socket_value
        socket_value = ""
    if os.name == "nt":
        if not socket_value and not addr_value:
            addr_value = "127.0.0.1:3523"
    elif not socket_value and not addr_value:
        socket_value = _DEFAULT_SOCKET
    return socket_value, addr_value


def main(argv: Sequence[str] | None = None) -> int:
    """Run the MCP runtime."""
    parser = build_parser()
    args = parser.parse_args(argv)
    socket_path, tcp_address = _resolve_endpoint(parser, args)
    from levier_mcp_runtime.secrets import ChainResolver, EnvSecretResolver, FileSecretResolver

    logging.basicConfig(
        level=getattr(logging, args.log_level.upper(), logging.INFO),
        format="%(asctime)s %(levelname)s %(name)s %(message)s",
    )
    logger = logging.getLogger("mcp_runtime")
    resolver = EnvSecretResolver()
    if args.secrets_file:
        try:
            resolver = ChainResolver([FileSecretResolver.load(args.secrets_file), resolver])
        except (OSError, ValueError) as exc:
            print(f"levier-mcp-runtime: secrets file error: {exc}", file=sys.stderr)
            return 3
    from levier_mcp_runtime.server import McpRuntimeServer, serve_stdio
    from levier_mcp_runtime.sessions import SessionManager

    manager = SessionManager(secrets=resolver)

    if args.stdio:
        try:
            asyncio.run(serve_stdio(manager, version=__version__, logger=logger))
        except KeyboardInterrupt:
            return 0
        except ValueError as exc:
            logger.error("invalid stdio configuration: %s", exc)
            return 2
        except OSError as exc:
            logger.error("mcp stdio transport failed: %s", exc)
            return 4
        except Exception as exc:  # noqa: BLE001 - clean CLI error without traceback
            logger.error("mcp runtime failed: %s", exc)
            return 1
        return 0

    server = McpRuntimeServer(
        manager,
        socket_path=socket_path,
        tcp_address=tcp_address,
        version=__version__,
        logger=logger,
    )

    async def run() -> None:
        stop = asyncio.Event()
        loop = asyncio.get_running_loop()
        for sig in (signal.SIGINT, signal.SIGTERM):
            try:
                loop.add_signal_handler(sig, stop.set)
            except NotImplementedError:
                pass
        await server.start()
        waiter = asyncio.create_task(stop.wait())
        try:
            await asyncio.wait({waiter}, timeout=None)
        finally:
            waiter.cancel()
            await server.close()

    try:
        asyncio.run(run())
    except KeyboardInterrupt:
        pass
    except ValueError as exc:
        logger.error("invalid endpoint configuration: %s", exc)
        return 2
    except OSError as exc:
        logger.error("mcp runtime bind/upstream failure: %s", exc)
        return 4
    except Exception as exc:  # noqa: BLE001 - clean CLI error without traceback
        logger.error("mcp runtime failed: %s", exc)
        return 1
    logger.info("mcp runtime stopped")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
