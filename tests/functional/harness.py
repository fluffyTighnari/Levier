"""Levier - offline functional test harness.

Builds the real `levier` binary once per process, isolates every test in a
temporary HOME/work directory, and provides process, profile, credential,
schema and JSON-envelope assertions for black-box functional tests.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

import functools
import json
import os
import shutil
import signal
import stat
import subprocess
import sys
import tempfile
import time
import unittest
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any, Iterable, Mapping, Sequence

ROOT = Path(__file__).resolve().parents[2]
SCHEMA_DIR = ROOT / "contracts" / "cli" / "schemas"
COMMANDS_FILE = ROOT / "contracts" / "cli" / "commands.yaml"
PROFILE_FIXTURES = ROOT / "contracts" / "cli" / "profile-fixtures" / "profile_cases.json"

CLEAR_ENV_PREFIXES = (
    "LEVIER_",
    "MCP_",
    "RUNNER_",
    "MIDDLEWARE_",
    "MW_",
)
PRESERVE_ENV_KEYS = {
    "LEVIER_BIN",
    "LEVIER_FUNCTIONAL_BIN",
    "LEVIER_FUNCTIONAL_REPORT",
    "LEVIER_FUNCTIONAL_PATTERN",
    "LEVIER_TEST_POSTGRES",
    "LEVIER_DOCKER_E2E",
}
CLEAR_ENV_KEYS = (
    "DATABASE_URL",
    "DEEPSEEK_API_KEY",
    "OPENAI_API_KEY",
    "ANTHROPIC_API_KEY",
    "HTTP_PROXY",
    "HTTPS_PROXY",
    "ALL_PROXY",
    "http_proxy",
    "https_proxy",
    "all_proxy",
)

_BINARY_CACHE: Path | None = None
_BINARY_TEMP_DIR: tempfile.TemporaryDirectory[str] | None = None


def _build_binary() -> Path:
    global _BINARY_CACHE, _BINARY_TEMP_DIR
    if _BINARY_CACHE is not None and _BINARY_CACHE.is_file():
        return _BINARY_CACHE

    explicit = (
        os.environ.get("LEVIER_FUNCTIONAL_BIN", "").strip()
        or os.environ.get("LEVIER_BIN", "").strip()
    )
    if explicit:
        candidate = Path(explicit).expanduser().resolve()
        if not candidate.is_file():
            raise RuntimeError(f"LEVIER_FUNCTIONAL_BIN/LEVIER_BIN does not exist: {candidate}")
        _BINARY_CACHE = candidate
        return candidate

    _BINARY_TEMP_DIR = tempfile.TemporaryDirectory(prefix="levier-functional-bin-")
    suffix = ".exe" if os.name == "nt" else ""
    candidate = Path(_BINARY_TEMP_DIR.name) / f"levier{suffix}"
    go = shutil.which("go")
    if not go:
        raise RuntimeError("go executable is required to build bin/levier for functional tests")
    completed = subprocess.run(
        [go, "build", "-o", str(candidate), "./cmd/levier"],
        cwd=ROOT,
        capture_output=True,
        text=True,
        check=False,
    )
    if completed.returncode != 0:
        raise RuntimeError(
            "build bin/levier failed:\n"
            + completed.stdout
            + "\n"
            + completed.stderr
        )
    _BINARY_CACHE = candidate
    return candidate


def levier_binary() -> Path:
    return _build_binary()


def clean_environment(base: Mapping[str, str] | None = None) -> dict[str, str]:
    source = dict(os.environ if base is None else base)
    for key in list(source):
        if key in PRESERVE_ENV_KEYS:
            continue
        if key.startswith(CLEAR_ENV_PREFIXES) or key in CLEAR_ENV_KEYS:
            del source[key]
    for key in list(source):
        if key.lower() == "path":
            source["PATH"] = source.pop(key)
            break
    source["NO_COLOR"] = "1"
    source["TERM"] = "dumb"
    source["TZ"] = "UTC"
    source["PYTHONIOENCODING"] = "utf-8"
    source["LC_ALL"] = "C.UTF-8"
    source["LANG"] = "C.UTF-8"
    source["LANGUAGE"] = "C"
    return source


def set_mode(path: Path, mode: int) -> None:
    if os.name == "nt":
        return
    path.chmod(mode)


SECRET_FLAG_NAMES = {
    "--token",
    "--admin-token",
    "--runtime-token",
    "--daemon-token",
    "--console-token",
    "--key",
    "--token-file",
    "--admin-token-file",
    "--runtime-token-file",
    "--daemon-token-file",
    "--console-token-file",
}
SECRET_ENV_HINTS = ("TOKEN", "SECRET", "PASSWORD", "API_KEY", "DATABASE_URL", "CREDENTIAL")


def redact_payload(value: Any) -> Any:
    sensitive_keys = {"token", "api_key", "apikey", "key", "password", "secret", "authorization", "dsn"}
    if isinstance(value, dict):
        result: dict[str, Any] = {}
        for key, item in value.items():
            lowered = str(key).lower()
            if any(part in lowered for part in sensitive_keys):
                result[key] = "<REDACTED>"
            else:
                result[key] = redact_payload(item)
        return result
    if isinstance(value, list):
        return [redact_payload(item) for item in value]
    return value


@dataclass
class CliResult:
    argv: list[str]
    code: int
    stdout: str
    stderr: str
    duration: float
    cwd: str
    env: dict[str, str] = field(default_factory=dict, repr=False)
    secrets: tuple[str, ...] = field(default_factory=tuple, repr=False)

    @property
    def output(self) -> str:
        return self.stdout + self.stderr

    def _redact(self, text: str) -> str:
        for secret in sorted(self.secrets, key=len, reverse=True):
            if secret:
                text = text.replace(secret, "<REDACTED>")
        return text

    def json(self) -> Any:
        try:
            return json.loads(self.stdout)
        except json.JSONDecodeError as exc:
            raise AssertionError(
                f"stdout is not a single JSON document for {self.command_line()}: {exc}\n"
                f"{self.diagnostic()}"
            ) from exc

    def command_line(self) -> str:
        return self._redact(" ".join(self.argv))

    def diagnostic(self) -> str:
        return (
            f"command: {self.command_line()}\n"
            f"exit: {self.code}\n"
            f"cwd: {self._redact(self.cwd)}\n"
            f"stdout:\n{self._redact(self.stdout)}\n"
            f"stderr:\n{self._redact(self.stderr)}"
        )

    def assert_exit(self, expected: int, message: str = "") -> "CliResult":
        if self.code != expected:
            raise AssertionError(
                f"{message + ': ' if message else ''}expected exit {expected}, got {self.code}\n"
                + self.diagnostic()
            )
        return self

    def assert_ok(self) -> "CliResult":
        return self.assert_exit(0)

    def assert_output_contains(self, *needles: str) -> "CliResult":
        for needle in needles:
            if needle not in self.output:
                raise AssertionError(
                    f"missing {needle!r} in output\n" + self.diagnostic()
                )
        return self

    def assert_stdout_contains(self, *needles: str) -> "CliResult":
        for needle in needles:
            if needle not in self.stdout:
                raise AssertionError(
                    f"missing {needle!r} in stdout\n" + self.diagnostic()
                )
        return self

    def assert_stderr_contains(self, *needles: str) -> "CliResult":
        for needle in needles:
            if needle not in self.stderr:
                raise AssertionError(
                    f"missing {needle!r} in stderr\n" + self.diagnostic()
                )
        return self

    def assert_no_leak(self, *secrets: str) -> "CliResult":
        all_secrets = tuple(dict.fromkeys([*self.secrets, *(secret for secret in secrets if secret)]))
        for secret in all_secrets:
            if secret in self.stdout or secret in self.stderr:
                original = CliResult(
                    argv=self.argv,
                    code=self.code,
                    stdout=self.stdout,
                    stderr=self.stderr,
                    duration=self.duration,
                    cwd=self.cwd,
                    env={},
                    secrets=tuple(sorted(all_secrets, key=len, reverse=True)),
                )
                raise AssertionError(
                    "secret value leaked into output (value redacted)\n" + original.diagnostic()
                )
        return self

    def assert_json_envelope(self, code: str | None = None) -> dict[str, Any]:
        payload = self.json()
        if not isinstance(payload, dict) or payload.get("ok") is not False:
            raise AssertionError(
                f"expected JSON error envelope (ok=false)\n" + self.diagnostic()
            )
        error = payload.get("error")
        if not isinstance(error, dict):
            raise AssertionError(f"missing error object\n" + self.diagnostic())
        if not isinstance(error.get("code"), str) or not isinstance(error.get("message"), str):
            raise AssertionError(f"malformed error fields\n" + self.diagnostic())
        if not isinstance(error.get("retryable"), bool):
            raise AssertionError(f"retryable must be boolean\n" + self.diagnostic())
        if code is not None and error.get("code") != code:
            raise AssertionError(
                f"expected error code {code}, got {error.get('code')}\n" + self.diagnostic()
            )
        validate_schema("error-envelope", payload)
        return payload


# ---------------------------------------------------------------------------
# Registries and schemas


@functools.lru_cache(maxsize=1)
def command_registry() -> dict[str, Any]:
    import yaml

    return yaml.safe_load(COMMANDS_FILE.read_text(encoding="utf-8"))


@functools.lru_cache(maxsize=1)
def registry_commands() -> list[dict[str, Any]]:
    return list(command_registry().get("commands", []))


def registry_command(path: str) -> dict[str, Any]:
    for command in registry_commands():
        if command["path"] == path:
            return command
    raise KeyError(path)


def alias_target(command: Mapping[str, Any], commands: Sequence[Mapping[str, Any]] | None = None) -> str | None:
    if command.get("role") != "alias":
        return None
    target = str(command.get("target") or "")
    by_path = {item["path"]: item for item in (commands or registry_commands())}
    seen: set[str] = set()
    while target and target not in seen and target in by_path:
        seen.add(target)
        current = by_path[target]
        if current.get("role") != "alias":
            return target
        target = str(current.get("target") or "")
    return target or None


@functools.lru_cache(maxsize=None)
def _schema_validator(name: str):
    import jsonschema

    path = SCHEMA_DIR / f"{name}.schema.json"
    if not path.is_file():
        raise FileNotFoundError(f"missing CLI JSON schema: {path}")
    schema = json.loads(path.read_text(encoding="utf-8"))
    validator_cls = jsonschema.validators.validator_for(schema)
    try:
        validator_cls.check_schema(schema)
    except Exception as exc:  # noqa: BLE001 - invalid repository schema must fail loudly
        raise RuntimeError(f"invalid CLI JSON schema {name}.schema.json: {exc}") from exc
    return validator_cls(schema)


def validate_schema(name: str, payload: Any) -> None:
    validator = _schema_validator(name)
    errors = sorted(validator.iter_errors(payload), key=lambda error: list(error.path))
    if errors:
        location = ".".join(str(part) for part in errors[0].path) or "<root>"
        raise AssertionError(
            f"JSON does not match schema {name}.schema.json at {location}: {errors[0].message}\n"
            f"payload={json.dumps(redact_payload(payload), ensure_ascii=False, indent=2)}"
        )


# ---------------------------------------------------------------------------
# Test case and fixtures


class FunctionalTestCase(unittest.TestCase):
    """Base class with temp workspace, isolated environment and helpers."""

    maxDiff = None

    def setUp(self) -> None:
        super().setUp()
        self._temp = tempfile.TemporaryDirectory(prefix="levier-functional-")
        self.addCleanup(self._temp.cleanup)
        self.root = Path(self._temp.name)
        self.home = self.root / "home"
        self.work = self.root / "work"
        self.user_home = self.root / "user-home"
        for directory in (self.home, self.work, self.user_home):
            directory.mkdir(mode=0o700, parents=True, exist_ok=True)
            set_mode(directory, 0o700)
        self.base_env = clean_environment()
        self.base_env["HOME"] = str(self.user_home)
        self.base_env["USERPROFILE"] = str(self.user_home)
        self.base_env["APPDATA"] = str(self.user_home / "AppData" / "Roaming")
        self.base_env["LOCALAPPDATA"] = str(self.user_home / "AppData" / "Local")
        self.base_env["XDG_CONFIG_HOME"] = str(self.user_home / ".config")
        self.base_env["XDG_DATA_HOME"] = str(self.user_home / ".local" / "share")
        self.base_env["LEVIER_HOME"] = str(self.home)
        self._known_secrets: set[str] = set()
        self._process_env_backup = dict(os.environ)
        self.addCleanup(self._restore_process_env)

    def register_secret(self, value: str | None) -> None:
        if value and len(str(value)) >= 4:
            self._known_secrets.add(str(value))

    def _restore_process_env(self) -> None:
        for key in list(os.environ):
            if key not in self._process_env_backup:
                del os.environ[key]
        for key, value in self._process_env_backup.items():
            if os.environ.get(key) != value:
                os.environ[key] = value

    @property
    def bin_path(self) -> Path:
        return levier_binary()

    def env(self, overrides: Mapping[str, str | None] | None = None, base: Mapping[str, str] | None = None) -> dict[str, str]:
        env = dict(base or self.base_env)
        for key, value in (overrides or {}).items():
            if key.lower() == "path":
                for existing in list(env):
                    if existing.lower() == "path":
                        env.pop(existing, None)
            if value is None:
                env.pop(key, None)
            else:
                env[key] = str(value)
        return env

    def run_command(
        self,
        argv: Sequence[str | os.PathLike[str]],
        *,
        env: Mapping[str, str | None] | None = None,
        base_env: Mapping[str, str] | None = None,
        cwd: Path | None = None,
        stdin: str | bytes | None = None,
        timeout: float = 30.0,
        merge_env: bool = True,
    ) -> CliResult:
        argv_list = [str(item) for item in argv]
        if merge_env:
            process_env = self.env(env, base=base_env)
        else:
            process_env = dict(base_env or {})
            for key, value in (env or {}).items():
                if value is None:
                    process_env.pop(key, None)
                else:
                    process_env[key] = str(value)
        input_bytes = stdin.encode("utf-8") if isinstance(stdin, str) else stdin
        secrets = set(self._known_secrets)
        for index, token in enumerate(argv_list):
            for flag_name in SECRET_FLAG_NAMES:
                if token == flag_name and index + 1 < len(argv_list):
                    secrets.add(argv_list[index + 1])
                elif token.startswith(flag_name + "="):
                    secrets.add(token.split("=", 1)[1])
        for key, value in process_env.items():
            if value and len(value) >= 4 and any(hint in key.upper() for hint in SECRET_ENV_HINTS):
                secrets.add(value)
        secret_tuple = tuple(sorted((item for item in secrets if len(item) >= 4), key=len, reverse=True))
        start = time.monotonic()
        popen_kwargs: dict[str, Any] = {
            "cwd": str(cwd or self.work),
            "env": process_env,
            "stdout": subprocess.PIPE,
            "stderr": subprocess.PIPE,
            "stdin": subprocess.PIPE if input_bytes is not None else subprocess.DEVNULL,
        }
        if os.name == "nt":
            creationflags = getattr(subprocess, "CREATE_NEW_PROCESS_GROUP", 0)
            if creationflags:
                popen_kwargs["creationflags"] = creationflags
        else:
            popen_kwargs["start_new_session"] = True
        process = subprocess.Popen(argv_list, **popen_kwargs)
        timed_out = False
        try:
            stdout_bytes, stderr_bytes = process.communicate(input=input_bytes, timeout=timeout)
            code = process.returncode
        except subprocess.TimeoutExpired as exc:
            timed_out = True
            _terminate_process_tree(process)
            try:
                partial_out, partial_err = process.communicate(timeout=5)
            except Exception:  # noqa: BLE001 - last-resort cleanup
                partial_out, partial_err = b"", b""
            stdout_bytes = partial_out or exc.stdout or b""
            stderr_bytes = partial_err or exc.stderr or b""
            if isinstance(stdout_bytes, str):
                stdout_bytes = stdout_bytes.encode("utf-8", errors="replace")
            if isinstance(stderr_bytes, str):
                stderr_bytes = stderr_bytes.encode("utf-8", errors="replace")
            code = 124
        duration = time.monotonic() - start
        stdout_text = stdout_bytes.decode("utf-8", errors="replace").replace("\r\n", "\n")
        stderr_text = stderr_bytes.decode("utf-8", errors="replace").replace("\r\n", "\n")
        if timed_out:
            stderr_text += f"\n[harness] command timed out after {timeout}s"
        return CliResult(
            argv=argv_list,
            code=code,
            stdout=stdout_text,
            stderr=stderr_text,
            duration=duration,
            cwd=str(cwd or self.work),
            env=process_env,
            secrets=secret_tuple,
        )

    def run_cli(
        self,
        args: Sequence[str | os.PathLike[str]],
        *,
        env: Mapping[str, str | None] | None = None,
        cwd: Path | None = None,
        stdin: str | bytes | None = None,
        timeout: float = 30.0,
        binary: Path | None = None,
    ) -> CliResult:
        return self.run_command(
            [binary or self.bin_path, *args],
            env=env,
            cwd=cwd,
            stdin=stdin,
            timeout=timeout,
        )

    def run_shell_wrapper(
        self,
        wrapper: Path,
        args: Sequence[str],
        *,
        env: Mapping[str, str | None] | None = None,
        cwd: Path | None = None,
        timeout: float = 30.0,
    ) -> CliResult:
        if wrapper.suffix.lower() == ".ps1":
            shell = shutil.which("pwsh") or shutil.which("powershell")
            if not shell:
                self.skipTest("PowerShell is not available")
            argv = [shell, "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", str(wrapper), *args]
        else:
            shell = shutil.which("sh")
            if not shell:
                self.skipTest("POSIX sh is not available")
            argv = [shell, str(wrapper), *args]
        return self.run_command(argv, env=env, cwd=cwd, timeout=timeout)

    # -- filesystem fixtures -------------------------------------------------

    def profile_path(self) -> Path:
        return self.home / "config.yaml"

    def write_raw_profile(self, text: str, path: Path | None = None, mode: int = 0o600) -> Path:
        path = path or self.profile_path()
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text, encoding="utf-8")
        set_mode(path, mode)
        return path

    def write_profile(self, path: Path | None = None, **values: Any) -> Path:
        lines: list[str] = []
        for key, value in values.items():
            if value is None:
                continue
            if any(part in key.lower() for part in ("token", "secret", "key", "password")):
                self.register_secret(str(value))
            if isinstance(value, bool):
                rendered = "true" if value else "false"
            elif isinstance(value, (int, float)):
                rendered = str(value)
            else:
                rendered = json.dumps(str(value))
            lines.append(f"{key}: {rendered}")
        return self.write_raw_profile("\n".join(lines) + "\n", path=path)

    def credentials_path(self, name: str = "demo.json") -> Path:
        return self.home / "credentials" / name

    def write_credentials(
        self,
        path: Path | None = None,
        *,
        app_id: str = "app_1",
        app_name: str = "demo",
        api_key: str = "app-key-sentinel",
        server: str | None = None,
        credential_version: int | None = 1,
        raw: Any = None,
        mode: int = 0o600,
    ) -> Path:
        path = path or self.credentials_path(app_name + ".json")
        path.parent.mkdir(parents=True, exist_ok=True)
        self.register_secret(api_key)
        if raw is not None:
            if isinstance(raw, str):
                text = raw
            else:
                text = json.dumps(raw, ensure_ascii=False, indent=2)
        else:
            payload: dict[str, Any] = {
                "app_id": app_id,
                "app_name": app_name,
                "api_key": api_key,
                "created_at": "2026-01-01T00:00:00Z",
                "updated_at": "2026-01-01T00:00:00Z",
            }
            if credential_version is not None:
                payload["credential_version"] = credential_version
            if server:
                payload["server"] = server
            text = json.dumps(payload, ensure_ascii=False, indent=2)
        path.write_text(text, encoding="utf-8")
        set_mode(path, mode)
        return path

    def write_token_file(self, name: str, value: str, *, mode: int = 0o600) -> Path:
        path = self.root / name if not Path(name).is_absolute() else Path(name)
        path.parent.mkdir(parents=True, exist_ok=True)
        self.register_secret(value.strip())
        path.write_text(value, encoding="utf-8")
        set_mode(path, mode)
        return path

    def write_control_config(
        self,
        path: Path | None = None,
        *,
        environment: str = "development",
        admin_token: str = "admin-config-sentinel",
        daemon_token: str = "daemon-config-sentinel",
        database_url: str = "postgres://example-user:example-pass@127.0.0.1:1/levier",
        retention_enabled: bool = True,
        extra: str = "",
    ) -> Path:
        path = path or self.root / "levier.yaml"
        self.register_secret(admin_token)
        self.register_secret(daemon_token)
        import urllib.parse

        parsed_db = urllib.parse.urlsplit(database_url)
        if parsed_db.password:
            self.register_secret(parsed_db.password)
        text = (
            "config_version: 1\n"
            f"environment: {environment}\n"
            "http:\n"
            f"  admin_token: {json.dumps(admin_token)}\n"
            "grpc:\n"
            "  daemon_tokens:\n"
            f"    daemon-local-1: {json.dumps(daemon_token)}\n"
            "database:\n"
            f"  url: {json.dumps(database_url)}\n"
            "retention:\n"
            f"  enabled: {'true' if retention_enabled else 'false'}\n"
            "  run_days: 30\n"
            "  session_days: 7\n"
            "  batch_size: 100\n"
            + extra
        )
        path.write_text(text, encoding="utf-8")
        set_mode(path, 0o600)
        return path

    def write_runtime_yaml(
        self,
        path: Path | None = None,
        *,
        auth_token: str | None = None,
        auth_token_file: str | None = None,
        middleware_address: str = "127.0.0.1:3522",
    ) -> Path:
        path = path or self.root / "runtime.yaml"
        lines = [
            "middleware:",
            f"  address: {json.dumps(middleware_address)}",
        ]
        if auth_token is not None:
            self.register_secret(auth_token)
            lines.append(f"  auth_token: {json.dumps(auth_token)}")
        if auth_token_file is not None:
            lines.append(f"  auth_token_file: {json.dumps(auth_token_file)}")
        lines += [
            "runtime:",
            "  name: demo-runtime",
            "  instance_id: demo-runtime-local",
            "  type: longterm",
            "  max_concurrent_runs: 4",
            "logging:",
            "  level: info",
        ]
        path.write_text("\n".join(lines) + "\n", encoding="utf-8")
        set_mode(path, 0o600)
        return path

    def write_compose_file(self, path: Path | None = None) -> Path:
        path = path or self.work / "docker-compose.yml"
        path.write_text("services: {}\n", encoding="utf-8")
        return path

    # -- assertions ----------------------------------------------------------

    def assert_no_leak(self, result: "CliResult", *secrets: str) -> None:
        if isinstance(result, CliResult):
            result.assert_no_leak(*secrets)
            return
        text = str(result)
        for secret in secrets:
            if secret and str(secret) in text:
                text = text.replace(str(secret), "<REDACTED>")
        if text != str(result):
            raise AssertionError("secret leaked into value (value redacted)")

    def assert_help_ok(
        self,
        result: CliResult,
        *,
        canonical_path: str | None = None,
        allow_stderr: bool = False,
    ) -> None:
        result.assert_ok()
        if not result.stdout.strip():
            raise AssertionError("help wrote nothing to stdout\n" + result.diagnostic())
        if "usage" not in result.stdout.lower():
            raise AssertionError("help stdout missing usage\n" + result.diagnostic())
        if canonical_path:
            expected = f"usage: levier {canonical_path}"
            if expected not in result.stdout:
                raise AssertionError(
                    f"help missing canonical usage {expected!r}\n" + result.diagnostic()
                )
        if not allow_stderr and result.stderr.strip():
            raise AssertionError(f"help wrote unexpected stderr\n" + result.diagnostic())

    def assert_usage_error(self, result: CliResult, *, code: int = 2) -> None:
        result.assert_exit(code)
        if result.stdout.strip() and "{" not in result.stdout:
            raise AssertionError(
                f"usage error unexpectedly wrote human stdout\n" + result.diagnostic()
            )
        if not result.stderr.strip() and not result.stdout.strip():
            raise AssertionError("usage error wrote no diagnostics\n" + result.diagnostic())

    def assert_json_success(self, result: CliResult, schema: str | None = None) -> dict[str, Any]:
        result.assert_ok()
        payload = result.json()
        if not isinstance(payload, dict) or payload.get("ok") is not True:
            raise AssertionError("expected JSON success with ok=true\n" + result.diagnostic())
        if schema:
            validate_schema(schema, payload)
        return payload

    def assert_json_error(
        self,
        result: CliResult,
        *,
        exit_code: int | None = None,
        code: str | None = None,
    ) -> dict[str, Any]:
        if exit_code is not None:
            result.assert_exit(exit_code)
        payload = result.assert_json_envelope(code)
        if exit_code is not None and result.code == 0:
            raise AssertionError("error envelope returned exit 0\n" + result.diagnostic())
        return payload


def _terminate_process_tree(process: subprocess.Popen[bytes]) -> None:
    if process.poll() is not None:
        return
    try:
        if os.name == "nt":
            subprocess.run(
                ["taskkill", "/F", "/T", "/PID", str(process.pid)],
                stdout=subprocess.DEVNULL,
                stderr=subprocess.DEVNULL,
                timeout=5,
                check=False,
            )
        else:
            os.killpg(os.getpgid(process.pid), signal.SIGKILL)
    except Exception:  # noqa: BLE001 - fall back to direct kill
        try:
            process.kill()
        except Exception:  # noqa: BLE001
            pass
