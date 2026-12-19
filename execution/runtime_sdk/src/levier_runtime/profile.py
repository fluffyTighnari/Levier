"""Read the user-level Levier CLI profile.

The CLI owns the profile file; runtimes only use it as a fallback when no
explicit ``--config`` or environment variable is provided. Runtime authors do
not need to parse this file themselves.

The path and flat-YAML rules live in the shared baseline module
``_profile_resolution`` (synced from ``contracts/sdk/profile_resolution.py``).

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

from collections.abc import Mapping
from pathlib import Path

from . import _profile_resolution as _profile


def profile_path(environ: Mapping[str, str] | None = None) -> Path:
    """Return the same profile path used by the Go CLI."""
    return _profile.profile_path(environ)


def profile_values(environ: Mapping[str, str] | None = None) -> dict[str, str]:
    """Read the flat profile without adding another YAML dependency."""
    return _profile.profile_values(environ)


def default_runtime_config(environ: Mapping[str, str] | None = None) -> str:
    """Return the configured Runtime YAML path, or an empty string."""
    return _profile.default_runtime_config(environ=environ)


def default_mcp_socket(environ: Mapping[str, str] | None = None) -> str:
    """Return the configured MCP Runtime socket, or an empty string."""
    return _profile.default_mcp_socket(environ=environ)


def default_runtime_name(environ: Mapping[str, str] | None = None) -> str:
    """Return the process name used when no runtime YAML is supplied."""
    return _profile.resolve_runtime_name(environ=environ)


def resolve_runtime_name(
    override: str = "",
    *,
    environ: Mapping[str, str] | None = None,
    project: Mapping[str, object] | None = None,
) -> str:
    """Resolve runtime name: override > env > project > profile (new then legacy)."""
    return _profile.resolve_runtime_name(
        override,
        environ=environ,
        project=project,
    )


def default_runtime_token(environ: Mapping[str, str] | None = None) -> str:
    """Return the local runtime credential, if one is in the user profile."""
    return _profile.default_runtime_token(environ=environ)


def bound_runtime_token(
    address: str,
    environ: Mapping[str, str] | None = None,
    profile: Mapping[str, str] | None = None,
) -> str:
    """Return profile runtime_token only if address matches its profile binding."""
    return _profile.bound_runtime_token(address, environ=environ, profile=profile)


def default_middleware_address(environ: Mapping[str, str] | None = None) -> str:
    """Return the gRPC address derived by ``levier up``/``levier setup``."""
    return _profile.default_middleware_address(environ=environ)
