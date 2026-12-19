"""Canonical Levier profile / project / credential resolution rules.

This module is the single Python reference implementation; identical copies are
vendored into ``levier_app/_profile_resolution.py``,
``levier_runtime/_profile_resolution.py`` and
``levier_mcp_runtime/_profile_resolution.py`` (checked by tests/contract). Other
language SDKs implement the rules documented in ``contracts/sdk/profile.md``.

Only the standard library is used.
"""

from __future__ import annotations

import json
import os
import sys
from pathlib import Path
from typing import Any, Mapping
from urllib.parse import urlparse

DEFAULT_SERVER = "http://127.0.0.1:3520"
DEFAULT_CREDENTIAL_VERSION = 1

APP_CREDENTIALS_ENVS = ("LEVIER_APP_CREDENTIALS", "LEVIER_CREDENTIALS")
APP_SERVER_ENVS = ("LEVIER_SERVER", "LEVIER_APP_URL", "LEVIER_URL")
APP_MCP_REFS_ENV = "LEVIER_APP_MCP_REFS"
RUNTIME_CONFIG_ENV = "LEVIER_RUNTIME_CONFIG"
MCP_SOCKET_ENV = "LEVIER_MCP_RUNTIME_SOCKET"


def _env(environ: Mapping[str, str] | None) -> Mapping[str, str]:
    return os.environ if environ is None else environ


def profile_path(environ: Mapping[str, str] | None = None) -> Path:
    """Return the same profile path used by the Go CLI."""
    env = _env(environ)
    value = env.get("LEVIER_HOME")
    if value:
        return Path(value).expanduser() / "config.yaml"
    if os.name == "nt":
        base = env.get("APPDATA")
        if base:
            return Path(base) / "levier" / "config.yaml"
    elif sys.platform == "darwin":
        return Path.home() / "Library" / "Application Support" / "levier" / "config.yaml"
    else:
        base = env.get("XDG_CONFIG_HOME")
        if base:
            return Path(base) / "levier" / "config.yaml"
    return Path.home() / ".config" / "levier" / "config.yaml"


def parse_flat_profile(text: str) -> dict[str, str]:
    """Parse the small flat YAML profile without adding a PyYAML dependency."""
    if text.startswith("\ufeff"):
        text = text[1:]
    values: dict[str, str] = {}
    for raw in text.splitlines():
        line = raw.strip()
        if not line or line.startswith("#") or ":" not in line:
            continue
        key, value = line.split(":", 1)
        key = key.strip()
        value = value.strip()
        if not key:
            continue
        if len(value) >= 2 and value[0] == '"' and value[-1] == '"':
            try:
                decoded = json.loads(value)
            except json.JSONDecodeError:
                continue
            if not isinstance(decoded, str):
                continue
            value = decoded
        elif len(value) >= 2 and value[0] == "'" and value[-1] == "'":
            value = value[1:-1].replace("''", "'")
        elif value[:1] in {'"', "'"}:
            # Unclosed quote: ignore malformed line.
            continue
        values[key] = value
    return values


def profile_values(environ: Mapping[str, str] | None = None) -> dict[str, str]:
    try:
        return parse_flat_profile(profile_path(environ).read_text(encoding="utf-8-sig"))
    except (OSError, UnicodeDecodeError):
        return {}


def project_values(start_dir: str | Path | None = None) -> dict[str, Any]:
    """Read the per-project .levier.json written by ``levier init``."""
    base = Path.cwd() if start_dir is None else Path(start_dir)
    try:
        payload = json.loads((base / ".levier.json").read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError):
        return {}
    return payload if isinstance(payload, dict) else {}


def resolve_app_credentials_path(
    app_name: str = "app",
    *,
    override: str | None = None,
    environ: Mapping[str, str] | None = None,
    project: Mapping[str, Any] | None = None,
    profile: Mapping[str, str] | None = None,
) -> Path:
    env = _env(environ)
    project_values_map = project_values() if project is None else project
    profile_map = profile_values(env) if profile is None else profile
    value = override or ""
    if value:
        return Path(value).expanduser()
    value = env.get("LEVIER_APP_CREDENTIALS") or env.get("LEVIER_CREDENTIALS")
    if value:
        return Path(value).expanduser()
    configured = project_values_map.get("credentials", "")
    if isinstance(configured, str) and configured:
        return Path(configured).expanduser()
    configured = profile_map.get("credentials", "")
    if configured:
        return Path(configured).expanduser()
    return profile_path(env).parent / f"{app_name}.json"


def resolve_app_server(
    credentials_server: str = "",
    override: str | None = None,
    *,
    environ: Mapping[str, str] | None = None,
    project: Mapping[str, Any] | None = None,
    profile: Mapping[str, str] | None = None,
) -> str:
    env = _env(environ)
    project_values_map = project_values() if project is None else project
    profile_map = profile_values(env) if profile is None else profile
    project_server = project_values_map.get("server", "")
    value = (
        override
        or next((env.get(name) for name in APP_SERVER_ENVS if env.get(name)), "")
        or (project_server if isinstance(project_server, str) else "")
        or profile_map.get("server", "")
        or credentials_server
        or DEFAULT_SERVER
    )
    return str(value).rstrip("/")


def default_mcp_refs(
    *,
    environ: Mapping[str, str] | None = None,
    project: Mapping[str, Any] | None = None,
    profile: Mapping[str, str] | None = None,
) -> list[str]:
    env = _env(environ)
    project_values_map = project_values() if project is None else project
    profile_map = profile_values(env) if profile is None else profile
    raw = env.get(APP_MCP_REFS_ENV, "")
    if not raw.strip():
        value = project_values_map.get("mcp_refs", "")
        raw = value if isinstance(value, str) else ""
    if not raw.strip():
        raw = profile_map.get("mcp_refs", "")
    return [item.strip() for item in raw.split(",") if item.strip()]


def _profile_string(
    key: str,
    *,
    environ: Mapping[str, str] | None = None,
    profile: Mapping[str, str] | None = None,
) -> str:
    env = _env(environ)
    profile_map = profile_values(env) if profile is None else profile
    return str(profile_map.get(key, ""))


def default_runtime_config(
    *,
    environ: Mapping[str, str] | None = None,
    profile: Mapping[str, str] | None = None,
) -> str:
    return _profile_string("runtime_config", environ=environ, profile=profile)


def default_mcp_socket(
    *,
    environ: Mapping[str, str] | None = None,
    profile: Mapping[str, str] | None = None,
) -> str:
    env = _env(environ)
    value = env.get(MCP_SOCKET_ENV, "").strip()
    if value:
        return value
    return _profile_string("mcp_socket", environ=env, profile=profile)


def default_runtime_name(
    *,
    environ: Mapping[str, str] | None = None,
    profile: Mapping[str, str] | None = None,
) -> str:
    profile_map = profile_values(environ) if profile is None else profile
    value = str(profile_map.get("runtime_name", "")).strip()
    if value:
        return value
    return str(profile_map.get("runtime", "")).strip()


def resolve_runtime_name(
    override: str = "",
    *,
    environ: Mapping[str, str] | None = None,
    project: Mapping[str, Any] | None = None,
    profile: Mapping[str, str] | None = None,
) -> str:
    env = _env(environ)
    project_map = project_values() if project is None else project
    profile_map = profile_values(env) if profile is None else profile
    value = (override or "").strip() or env.get("LEVIER_RUNTIME_NAME", "").strip()
    if not value:
        configured = project_map.get("runtime", "")
        value = configured.strip() if isinstance(configured, str) else ""
    if not value:
        value = str(profile_map.get("runtime_name", "")).strip()
    if not value:
        value = str(profile_map.get("runtime", "")).strip()
    return value


def resolve_app_name(
    override: str = "",
    *,
    environ: Mapping[str, str] | None = None,
    project: Mapping[str, Any] | None = None,
    profile: Mapping[str, str] | None = None,
) -> str:
    env = _env(environ)
    project_map = project_values() if project is None else project
    profile_map = profile_values(env) if profile is None else profile
    value = (override or "").strip() or env.get("LEVIER_APP_NAME", "").strip()
    if not value:
        configured = project_map.get("app_name", "")
        value = configured.strip() if isinstance(configured, str) else ""
    if not value:
        value = str(profile_map.get("app_name", "")).strip()
    return value


def default_runtime_token(
    *,
    environ: Mapping[str, str] | None = None,
    profile: Mapping[str, str] | None = None,
) -> str:
    return _profile_string("runtime_token", environ=environ, profile=profile)


def default_middleware_address(
    *,
    environ: Mapping[str, str] | None = None,
    profile: Mapping[str, str] | None = None,
) -> str:
    """Resolve the gRPC middleware address fallback (profile.md §7).

    Precedence: LEVIER_MIDDLEWARE_ADDRESS > profile middleware_address >
    host:3522 derived from profile server > 127.0.0.1:3522. An explicit YAML
    ``middleware.address`` is handled by the runtime config loader before this
    fallback is applied.
    """
    env = _env(environ)
    value = env.get("LEVIER_MIDDLEWARE_ADDRESS", "").strip()
    if value:
        return value
    profile_map = profile_values(env) if profile is None else profile
    value = str(profile_map.get("middleware_address", "")).strip()
    if value:
        return value
    server = str(profile_map.get("server", "")).strip()
    if server:
        parsed = urlparse(server if "://" in server else f"http://{server}")
        host = parsed.hostname or ""
        if host:
            return f"[{host}]:3522" if ":" in host else f"{host}:3522"
    return "127.0.0.1:3522"


def _grpc_endpoint(value: str) -> tuple[str, str] | None:
    raw = value.strip()
    if not raw:
        return None
    try:
        parsed = urlparse(raw if "://" in raw else "//" + raw)
        host = parsed.hostname
        port = parsed.port
    except ValueError:
        return None
    if not host or port is None:
        return None
    normalized = host.lower()
    if normalized in {"127.0.0.1", "localhost", "::1"}:
        normalized = "loopback"
    return normalized, str(port)


def profile_runtime_binding(profile: Mapping[str, str]) -> str:
    """Return the gRPC endpoint bound to a profile runtime_token."""
    middleware = str(profile.get("middleware_address", "")).strip()
    if middleware:
        return middleware
    server = str(profile.get("server", "")).strip()
    if not server:
        return ""
    parsed = urlparse(server if "://" in server else f"http://{server}")
    host = parsed.hostname or ""
    if not host:
        return ""
    return f"[{host}]:3522" if ":" in host else f"{host}:3522"


def bound_runtime_token(
    address: str,
    *,
    environ: Mapping[str, str] | None = None,
    profile: Mapping[str, str] | None = None,
) -> str:
    """Return profile runtime_token only when target matches its binding.

    A profile token must never be sent to an explicitly changed target
    (profile.md §2.1 and CLI-RES-028). Loopback aliases with the same port are
    equivalent.
    """
    profile_map = profile_values(environ) if profile is None else profile
    token = str(profile_map.get("runtime_token", "")).strip()
    if not token:
        return ""
    target_endpoint = _grpc_endpoint(address)
    if target_endpoint is None:
        return ""
    binding = profile_runtime_binding(profile_map)
    bound_endpoint = _grpc_endpoint(binding)
    if bound_endpoint is None or target_endpoint != bound_endpoint:
        return ""
    return token
