"""Runtime configuration loading for the Levier Runtime SDK.

The public config is intentionally small: middleware connection, one runtime
identity, capacity, labels, declared capabilities, and logging.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

import dataclasses
import os
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any, Mapping


class ConfigError(ValueError):
    """Raised when a runtime configuration file is invalid."""

    code = "CONFIG_ERROR"
    retryable = False

    @property
    def message(self) -> str:
        return str(self)


class MissingCredentialError(ConfigError):
    """Raised when no required runtime credential is configured."""

    code = "CREDENTIALS_ERROR"


@dataclass(frozen=True)
class MiddlewareConfig:
    """Levier RuntimeChannel connection settings."""

    address: str
    auth_token: str = field(default="", repr=False)
    auth_token_file: str = ""
    tls: bool = False


@dataclass(frozen=True)
class RuntimeConfig:
    """Identity and capacity for one runtime process."""

    runtime_name: str
    instance_id: str
    middleware: MiddlewareConfig
    runtime_type: str = "normal"
    max_concurrent_runs: int = 4
    labels: Mapping[str, str] = field(default_factory=dict)
    log_level: str = "info"
    capabilities: Mapping[str, str] = field(default_factory=dict)
    # How this runtime stores a session's conversation: none, memory, or file.
    session_store: str = "none"
    session_path: str = ""
    # Where the health endpoint listens. A runtime has no port of its own, so this
    # is what a health check can talk to; empty disables it.
    health_address: str = "0.0.0.0:8081"
    # Whether this process is running inside a sandbox container. It is an
    # implementation setting, not a free-form capability: when true the runtime
    # adds `sandbox` to the capabilities it derives from its driver, without
    # replacing checkpoint/waiting/session.
    sandbox_enabled: bool = False


# _LEGACY_TYPE_CAPABILITIES maps the retired single-value placement type onto
# the capability names that replaced it. Any combination of capabilities is
# valid; runtime.type survives only as a shorthand.
_LEGACY_TYPE_CAPABILITIES: dict[str, tuple[str, ...]] = {
    "normal": (),
    "sandbox": ("sandbox",),
    "longterm": ("session",),
}


def load_runtime_config(
    path: str | os.PathLike[str] | None = None,
    *,
    environ: Mapping[str, str] | None = None,
) -> RuntimeConfig:
    """Load `runtime.yaml`, then apply `LEVIER_RUNTIME_*` overrides.

    A runtime can start with no YAML at all. In that case the SDK derives the
    server address, runtime name, and local runtime credential from the user
    profile written by ``levier up``/``levier init``.
    """
    env = os.environ if environ is None else environ
    # Imported here so a runtime that never reads YAML does not need PyYAML.
    import yaml

    from .profile import default_runtime_config

    configured = path or env.get("LEVIER_RUNTIME_CONFIG", "") or default_runtime_config(
        environ=env
    )
    data: dict[str, Any] = {}
    label = "defaults"
    use_profile_defaults = True
    config_dir: Path | None = None
    if configured and str(configured) != ".":
        config_path = (
            configured.expanduser()
            if isinstance(configured, Path)
            else Path(str(configured)).expanduser()
        )
        config_dir = config_path.resolve().parent
        label = str(config_path)
        try:
            raw = yaml.safe_load(config_path.read_text(encoding="utf-8"))
        except OSError as exc:
            raise ConfigError(f"read config {config_path}: {exc}") from exc
        except yaml.YAMLError as exc:
            raise ConfigError(f"parse config {config_path}: {exc}") from exc
        if raw is None:
            raw = {}
        if not isinstance(raw, dict):
            raise ConfigError(f"config {config_path} must be a mapping")
        data = _deep_copy(raw)
        # An empty placeholder file is the no-config case. A non-empty file is
        # explicit and keeps strict field validation.
        use_profile_defaults = not bool(data)

    _apply_env(data, env)
    if use_profile_defaults:
        try:
            _apply_profile_defaults(data, env)
        except ConfigError:
            raise
        except ValueError as exc:
            raise ConfigError(f"validate config defaults: {exc}") from exc
    try:
        config = _parse_config(
            data,
            env,
            allow_local_defaults=use_profile_defaults,
            base_dir=config_dir,
            auth_token_file_from_env=bool(str(env.get("LEVIER_RUNTIME_TOKEN_FILE") or "").strip()),
        )
    except MissingCredentialError as exc:
        raise MissingCredentialError(f"validate config {label}: {exc}") from exc
    except ConfigError as exc:
        raise ConfigError(f"validate config {label}: {exc}") from exc
    # A relative file-session path in runtime.yaml is relative to that file, not
    # to whatever working directory happened to start the process. The env
    # override stays cwd-relative because it is usually set by a launcher.
    if (
        config.session_store == "file"
        and config.session_path
        and not Path(config.session_path).is_absolute()
        and config_dir is not None
        and not env.get("LEVIER_SESSION_PATH")
    ):
        config = dataclasses.replace(
            config,
            session_path=str((config_dir / config.session_path).resolve()),
        )
    return config


def _apply_profile_defaults(data: dict[str, Any], env: Mapping[str, str]) -> None:
    from .profile import (
        bound_runtime_token,
        default_middleware_address,
        default_runtime_name,
    )

    middleware = data.get("middleware")
    if not isinstance(middleware, dict):
        middleware = {}
        data["middleware"] = middleware
    if not middleware.get("address") and not env.get("LEVIER_MIDDLEWARE_ADDRESS"):
        address = default_middleware_address(environ=env) or "127.0.0.1:3522"
        middleware["address"] = address
    if not middleware.get("auth_token") and not middleware.get("auth_token_file"):
        token = str(env.get("LEVIER_RUNTIME_TOKEN") or "").strip()
        if not token:
            # A profile runtime_token is bound to the profile gRPC target and
            # must not be sent to a target the caller explicitly changed.
            token = bound_runtime_token(str(middleware.get("address") or ""), environ=env)
        if token:
            middleware["auth_token"] = token

    runtime = data.get("runtime")
    if not isinstance(runtime, dict):
        runtime = {}
        data["runtime"] = runtime
    if not runtime.get("name"):
        runtime["name"] = env.get("LEVIER_RUNTIME_NAME") or default_runtime_name(
            environ=env
        ) or "local"
    if not runtime.get("instance_id"):
        import socket

        runtime["instance_id"] = f"{runtime['name']}-{socket.gethostname()}-{os.getpid()}"
    if not runtime.get("type") and not runtime.get("capabilities"):
        runtime["type"] = "normal"
    if not runtime.get("max_concurrent_runs"):
        runtime["max_concurrent_runs"] = 4
    if not data.get("logging"):
        data["logging"] = {"level": "info"}


def _parse_config(
    data: dict[str, Any],
    env: Mapping[str, str],
    *,
    allow_local_defaults: bool = False,
    base_dir: Path | None = None,
    auth_token_file_from_env: bool = False,
) -> RuntimeConfig:
    _reject_unknown(data, {"middleware", "runtime", "logging"}, "top-level")
    middleware_data = _section(data, "middleware", required=True)
    runtime_data = _section(data, "runtime", required=True)
    _reject_unknown(
        middleware_data,
        {"address", "tls", "auth_token", "auth_token_file"},
        "middleware",
    )
    address = _string(middleware_data, "middleware.address", "127.0.0.1:3522")
    if not address.strip():
        raise ConfigError("middleware.address is required")
    auth_token = _string(middleware_data, "middleware.auth_token", "")
    auth_token_file = _string(middleware_data, "middleware.auth_token_file", "")
    if auth_token_file:
        token_path = Path(auth_token_file).expanduser()
        if not token_path.is_absolute() and base_dir is not None and not auth_token_file_from_env:
            token_path = base_dir / token_path
        auth_token_file = str(token_path)
    if not auth_token and auth_token_file:
        auth_token = _read_secret_file(auth_token_file)
    if not auth_token and allow_local_defaults and _is_local_address(address):
        # The local Compose stack ships with this development credential.
        auth_token = env.get("LEVIER_RUNTIME_TOKEN") or "change-me"
    if not auth_token:
        raise MissingCredentialError(
            "middleware.auth_token or middleware.auth_token_file is required "
            "(or run `levier up`, which records the local runtime credential)"
        )

    runtime_name = _string(runtime_data, "runtime.name", "", required=True)
    instance_id = _string(runtime_data, "runtime.instance_id", "", required=True)
    if "capabilities" in runtime_data:
        # Capabilities are a property of the runtime code, not of the deployment.
        # Two sources meant a YAML line could add an ability the code cannot
        # retract — and a hand-written "session" with no store produces a chat
        # that silently forgets. The code derives them; the config only says how.
        raise ConfigError(
            "runtime.capabilities is no longer read: declare capabilities in the "
            "runtime code (e.g. ReactAgent.capabilities()) and keep only their "
            "implementation settings here, such as runtime.session.store"
        )
    _reject_unknown(
        runtime_data,
        {
            "name",
            "instance_id",
            "type",
            "max_concurrent_runs",
            "labels",
            "session",
            "sandbox",
            "health_address",
            # Read by the optional LangGraph helper from the same runtime.yaml.
            "graph",
            "final",
        },
        "runtime",
    )
    runtime_type = _string(runtime_data, "runtime.type", "normal")
    if runtime_type not in _LEGACY_TYPE_CAPABILITIES:
        raise ConfigError("runtime.type must be normal, sandbox, or longterm")
    # The deployment contributes no capabilities: they come from the runtime code
    # (see RuntimeCapabilities in the entry point). `runtime.type` survives only as
    # the compatibility label the control plane still records.
    capabilities: dict[str, str] = {}
    max_concurrent_runs = _positive_int(runtime_data, "runtime.max_concurrent_runs", 4)
    labels = _string_map(runtime_data, "runtime.labels")
    # Where this runtime keeps a session's conversation. The control plane never
    # holds it, so a runtime that declares `session` must choose a real store.
    session_raw = runtime_data.get("session")
    if session_raw is None:
        session_data: dict[str, Any] = {}
    elif not isinstance(session_raw, dict):
        raise ConfigError("runtime.session must be a mapping")
    else:
        session_data = session_raw
    _reject_unknown(session_data, {"store", "path"}, "runtime.session")
    session_store = _string(session_data, "runtime.session.store", "none").strip().lower()
    if session_store == "":
        session_store = "none"
    session_path = _string(session_data, "runtime.session.path", "").strip()
    if session_store not in {"none", "memory", "file"}:
        raise ConfigError(
            f"runtime.session.store must be none, memory, or file, got {session_store!r}"
        )
    if session_store == "file" and not session_path:
        raise ConfigError("runtime.session.path is required for the file store")
    health_address = _string(runtime_data, "runtime.health_address", "0.0.0.0:8081").strip()
    if health_address:
        from .health import parse_address

        try:
            parse_address(health_address)
        except ValueError as exc:
            raise ConfigError(
                f"runtime.health_address is invalid: {exc}"
            ) from exc
    sandbox_raw = runtime_data.get("sandbox")
    if sandbox_raw is None:
        sandbox_data: dict[str, Any] = {}
    elif not isinstance(sandbox_raw, dict):
        raise ConfigError("runtime.sandbox must be a mapping")
    else:
        sandbox_data = sandbox_raw
    _reject_unknown(sandbox_data, {"enabled"}, "runtime.sandbox")
    sandbox_enabled = _boolean(sandbox_data, "runtime.sandbox.enabled", False)
    logging_data = _section(data, "logging", required=False)
    _reject_unknown(logging_data, {"level"}, "logging")
    log_level = _string(logging_data, "logging.level", "info")

    tls = _boolean(middleware_data, "middleware.tls", False)
    middleware = MiddlewareConfig(
        address=address,
        auth_token=auth_token,
        auth_token_file=auth_token_file,
        tls=tls,
    )
    return RuntimeConfig(
        runtime_name=runtime_name,
        instance_id=instance_id,
        middleware=middleware,
        runtime_type=runtime_type,
        max_concurrent_runs=max_concurrent_runs,
        labels=labels,
        log_level=log_level,
        capabilities=capabilities,
        session_store=session_store,
        session_path=session_path,
        health_address=health_address,
        sandbox_enabled=sandbox_enabled,
    )


def _apply_env(data: dict[str, Any], env: Mapping[str, str]) -> None:
    _set(data, "middleware", "address", env.get("LEVIER_MIDDLEWARE_ADDRESS"))
    _set(data, "middleware", "tls", env.get("LEVIER_MIDDLEWARE_TLS"))
    _set(data, "middleware", "auth_token", env.get("LEVIER_RUNTIME_TOKEN"))
    _set(data, "middleware", "auth_token_file", env.get("LEVIER_RUNTIME_TOKEN_FILE"))
    _set(data, "runtime", "name", env.get("LEVIER_RUNTIME_NAME"))
    _set(data, "runtime", "instance_id", env.get("LEVIER_RUNTIME_INSTANCE_ID"))
    _set_session(data, "store", env.get("LEVIER_SESSION_STORE"))
    _set_session(data, "path", env.get("LEVIER_SESSION_PATH"))
    _set(data, "runtime", "type", env.get("LEVIER_RUNTIME_TYPE"))
    _set(data, "runtime", "max_concurrent_runs", env.get("LEVIER_RUNTIME_MAX_CONCURRENT_RUNS"))
    _set(data, "runtime", "health_address", env.get("LEVIER_HEALTH_ADDRESS"))
    _set_sandbox(data, "enabled", env.get("LEVIER_RUNTIME_SANDBOX"))
    if "LEVIER_RUNTIME_CAPABILITIES" in env:
        # Same rule as the YAML: abilities belong to the code, not the
        # environment. Even an explicitly empty value is rejected.
        capability_names = env.get("LEVIER_RUNTIME_CAPABILITIES") or ""
        _section(data, "runtime", required=True)["capabilities"] = [
            name.strip() for name in capability_names.split(",") if name.strip()
        ]
    labels = env.get("LEVIER_RUNTIME_LABELS")
    if labels is not None:
        _section(data, "runtime", required=True)["labels"] = _parse_labels(labels)
    _set(data, "logging", "level", env.get("LEVIER_RUNTIME_LOG_LEVEL"))


def _section(data: dict[str, Any], name: str, *, required: bool) -> dict[str, Any]:
    value = data.get(name)
    if value is None:
        if required:
            raise ConfigError(f"{name} is required")
        return {}
    if not isinstance(value, dict):
        raise ConfigError(f"{name} must be a mapping")
    return value


def _string(
    section: dict[str, Any],
    name: str,
    default: str,
    *,
    required: bool = False,
) -> str:
    value = section.get(name.rsplit(".", 1)[-1], default)
    if not isinstance(value, str):
        raise ConfigError(f"{name} must be a string")
    if required and not value:
        raise ConfigError(f"{name} is required")
    return value


def _positive_int(section: dict[str, Any], name: str, default: int) -> int:
    value = section.get(name.rsplit(".", 1)[-1], default)
    if isinstance(value, str) and value.strip().isdigit():
        value = int(value.strip())
    if isinstance(value, bool) or not isinstance(value, int) or value <= 0:
        raise ConfigError(f"{name} must be a positive integer")
    return value


def _boolean(section: dict[str, Any], name: str, default: bool) -> bool:
    value = section.get(name.rsplit(".", 1)[-1], default)
    if isinstance(value, bool):
        return value
    if isinstance(value, str):
        lowered = value.lower()
        if lowered in {"true", "1", "yes"}:
            return True
        if lowered in {"false", "0", "no"}:
            return False
    raise ConfigError(f"{name} must be a boolean")


def _string_map(section: dict[str, Any], name: str) -> dict[str, str]:
    value = section.get(name.rsplit(".", 1)[-1], {})
    if not isinstance(value, dict):
        raise ConfigError(f"{name} must be a mapping")
    result: dict[str, str] = {}
    for key, item in value.items():
        if not isinstance(key, str) or not isinstance(item, str):
            raise ConfigError(f"{name} keys and values must be strings")
        result[key] = item
    return result


def _string_list(section: dict[str, Any], name: str) -> list[str]:
    value = section.get(name.rsplit(".", 1)[-1], [])
    if value is None:
        return []
    if isinstance(value, str):
        return [item.strip() for item in value.split(",") if item.strip()]
    if not isinstance(value, (list, tuple)):
        raise ConfigError(f"{name} must be a list of strings")
    result: list[str] = []
    for item in value:
        if not isinstance(item, str):
            raise ConfigError(f"{name} must be a list of strings")
        if item.strip():
            result.append(item.strip())
    return result


def _is_local_address(address: str) -> bool:
    host = address.strip()
    if host.startswith("["):
        host = host[1:].split("]", 1)[0]
    elif ":" in host:
        host = host.rsplit(":", 1)[0]
    return host in {"127.0.0.1", "localhost", "::1", "0.0.0.0", ""}


def _read_secret_file(path: str) -> str:
    try:
        return Path(path).expanduser().read_text(encoding="utf-8").strip()
    except OSError as exc:
        raise ConfigError(f"read secret file {path}: {exc}") from exc


def _parse_labels(value: str) -> dict[str, str]:
    labels: dict[str, str] = {}
    for item in value.split(","):
        key, separator, label_value = item.partition("=")
        if not separator or not key.strip():
            raise ConfigError("LEVIER_RUNTIME_LABELS must use key=value,key=value")
        labels[key.strip()] = label_value.strip()
    return labels


def _set(data: dict[str, Any], section: str, key: str, value: str | None) -> None:
    if value is None:
        return
    target = data.get(section)
    if target is None:
        target = {}
        data[section] = target
    if not isinstance(target, dict):
        raise ConfigError(f"{section} must be a mapping")
    target[key] = value


def _set_sandbox(data: dict[str, Any], key: str, value: str | None) -> None:
    """Set one runtime.sandbox.* value, creating the section when absent."""
    if value is None:
        return
    runtime = _section(data, "runtime", required=True)
    sandbox = runtime.get("sandbox")
    if sandbox is None:
        sandbox = {}
        runtime["sandbox"] = sandbox
    elif not isinstance(sandbox, dict):
        raise ConfigError("runtime.sandbox must be a mapping")
    sandbox[key] = value


def _set_session(data: dict[str, Any], key: str, value: str | None) -> None:
    """Set one runtime.session.* value, creating the section when absent."""
    if value is None:
        return
    runtime = _section(data, "runtime", required=True)
    session = runtime.get("session")
    if session is None:
        session = {}
        runtime["session"] = session
    elif not isinstance(session, dict):
        raise ConfigError("runtime.session must be a mapping")
    session[key] = value


def _deep_copy(value: Any) -> Any:
    if isinstance(value, dict):
        return {key: _deep_copy(item) for key, item in value.items()}
    if isinstance(value, list):
        return [_deep_copy(item) for item in value]
    return value


def _reject_unknown(section: dict[str, Any], allowed: set[str], label: str) -> None:
    unknown = sorted(str(key) for key in section if key not in allowed)
    if unknown:
        raise ConfigError(
            f"unknown {label} field(s): {', '.join(unknown)}"
        )
