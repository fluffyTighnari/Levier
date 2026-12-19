"""Read the user-level Levier CLI profile for MCP defaults.

Thin wrapper over the shared profile resolver vendored as
``_profile_resolution.py`` (synced from ``contracts/sdk/profile_resolution.py``).

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

from pathlib import Path

from . import _profile_resolution as _profile


def profile_path() -> Path:
    return _profile.profile_path()


def profile_values() -> dict[str, str]:
    return _profile.profile_values()


def default_mcp_socket() -> str:
    return _profile.default_mcp_socket()
