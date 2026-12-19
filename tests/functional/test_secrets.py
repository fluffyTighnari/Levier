"""Levier - full-entry secret leak scanning functional tests."""

from __future__ import annotations

import os
import secrets
import sys
from pathlib import Path

from tests.functional.fake_control_plane import FakeControlPlane, api_error
from tests.functional.harness import FunctionalTestCase, registry_commands, set_mode


class SecretScanTest(FunctionalTestCase):
    def setUp(self) -> None:
        super().setUp()
        self.sentinels = {
            name: self._unique(name)
            for name in (
                "profile-admin",
                "profile-runtime",
                "credential-key",
                "admin-env",
                "http-admin-env",
                "http-admin-file",
                "daemon-env",
                "runtime-env",
                "runtime-file",
                "runner-env",
                "runner-file",
                "console-env",
                "http-console-env",
                "model-env",
                "api-env",
                "secrets-file",
                "db-password",
                "mcp-secret",
                "config-admin",
                "config-daemon",
                "extra-secret",
            )
        }
        self.secret_values = list(self.sentinels.values())
        for value in self.secret_values:
            self.register_secret(value)
        self.credentials = self.write_credentials(
            self.credentials_path("sentinel.json"),
            api_key=self.sentinels["credential-key"],
        )
        self.write_profile(
            server="http://127.0.0.1:3520",
            admin_token=self.sentinels["profile-admin"],
            runtime_token=self.sentinels["profile-runtime"],
            credentials=str(self.credentials),
            runtime_name="demo-runtime",
            middleware_address="127.0.0.1:3522",
        )
        self.admin_token_file = self.write_token_file("secrets/admin.token", self.sentinels["http-admin-file"])
        self.runtime_token_file = self.write_token_file("secrets/runtime.token", self.sentinels["runtime-file"])
        self.runner_token_file = self.write_token_file("secrets/runner.token", self.sentinels["runner-file"])
        self.secrets_file = self.root / "secrets" / "secrets.yaml"
        self.secrets_file.write_text(
            f"model: {self.sentinels['secrets-file']}\nmcp: {self.sentinels['mcp-secret']}\n",
            encoding="utf-8",
        )
        set_mode(self.secrets_file, 0o600)
        self.mcp_secrets_file = self.root / "secrets" / "mcp.yaml"
        self.mcp_secrets_file.write_text(f"token: {self.sentinels['mcp-secret']}\n", encoding="utf-8")
        set_mode(self.mcp_secrets_file, 0o600)
        self.db_url_file = self.root / "secrets" / "database.url"
        self.db_url_file.write_text(
            f"postgres://example-user:{self.sentinels['db-password']}@127.0.0.1:1/example-db\n",
            encoding="utf-8",
        )
        set_mode(self.db_url_file, 0o600)
        self.secrets_write_file = self.root / "secrets" / "write-secrets.yaml"
        self.secrets_write_file.write_text(f"write: {self.sentinels['extra-secret']}\n", encoding="utf-8")
        set_mode(self.secrets_write_file, 0o600)
        self.config_file = self.write_control_config(
            path=self.root / "config-with-secrets.yaml",
            admin_token=self.sentinels["config-admin"],
            daemon_token=self.sentinels["config-daemon"],
            database_url=f"postgres://example-user:{self.sentinels['db-password']}@127.0.0.1:1/levier",
        )
        self.secret_env = {
            "LEVIER_ADMIN_TOKEN": self.sentinels["admin-env"],
            "LEVIER_HTTP_ADMIN_TOKEN": self.sentinels["http-admin-env"],
            "LEVIER_HTTP_ADMIN_TOKEN_FILE": str(self.admin_token_file),
            "LEVIER_DAEMON_TOKEN": self.sentinels["daemon-env"],
            "LEVIER_RUNTIME_TOKEN": self.sentinels["runtime-env"],
            "LEVIER_RUNTIME_TOKEN_FILE": str(self.runtime_token_file),
            "LEVIER_RUNNER_TOKEN": self.sentinels["runner-env"],
            "LEVIER_RUNNER_TOKEN_FILE": str(self.runner_token_file),
            "LEVIER_CONSOLE_TOKEN": self.sentinels["console-env"],
            "LEVIER_HTTP_CONSOLE_TOKEN": self.sentinels["http-console-env"],
            "LEVIER_MODEL_API_KEY": self.sentinels["model-env"],
            "LEVIER_API_KEY": self.sentinels["api-env"],
            "LEVIER_SECRETS_FILE": str(self.secrets_file),
            "LEVIER_SECRETS_WRITE_FILE": str(self.secrets_write_file),
            "LEVIER_DATABASE_URL": f"postgres://example-user:{self.sentinels['db-password']}@127.0.0.1:1/levier",
            "LEVIER_DATABASE_URL_FILE": str(self.db_url_file),
            "LEVIER_MCP_SECRETS_FILE": str(self.mcp_secrets_file),
            "MCP_RUNTIME_SECRETS_FILE": str(self.mcp_secrets_file),
            "LEVIER_SECRET_CUSTOM": self.sentinels["extra-secret"],
            "LEVIER_APP_CREDENTIALS": str(self.credentials),
            "LEVIER_CREDENTIALS": str(self.credentials),
        }

    @staticmethod
    def _unique(name: str) -> str:
        return f"{name}-{secrets.token_hex(12)}"

    def _assert_clean(self, context: str, result, *, failures: list[str]) -> None:
        leaked = [
            secret for secret in self.secret_values
            if secret in result.stdout or secret in result.stderr
        ]
        if leaked:
            diagnostic = result.diagnostic()
            for secret in self.secret_values:
                diagnostic = diagnostic.replace(secret, "<REDACTED>")
            failures.append(
                f"{context}: leaked {len(leaked)} secret sentinel value(s)\n{diagnostic}"
            )

    def test_all_registered_help_and_parse_errors_do_not_leak(self) -> None:
        failures: list[str] = []
        for command in registry_commands():
            path = command["path"]
            for help_flag in ("--help", "-h"):
                help_result = self.run_cli(path.split() + [help_flag], env=self.secret_env)
                if help_result.code != 0:
                    failures.append(f"{path} {help_flag} exited {help_result.code}\n{help_result.diagnostic()}")
                self._assert_clean(f"{path} {help_flag}", help_result, failures=failures)
            if command.get("role") == "group":
                continue
            bad = self.run_cli(path.split() + ["--definitely-not-a-real-flag"], env=self.secret_env)
            if bad.code != 2:
                failures.append(f"{path} unknown flag exited {bad.code}, want 2\n{bad.diagnostic()}")
            self._assert_clean(f"{path} unknown flag", bad, failures=failures)
        if failures:
            self.fail("\n\n".join(failures[:40]))

    def test_json_error_paths_do_not_leak(self) -> None:
        failures: list[str] = []
        for command in registry_commands():
            if not command.get("supports_json"):
                continue
            path = command["path"]
            result = self.run_cli(
                path.split() + ["--json", "--definitely-not-a-real-flag"],
                env=self.secret_env,
            )
            if result.code != 2:
                failures.append(f"{path} --json bad flag exited {result.code}\n{result.diagnostic()}")
            else:
                try:
                    self.assert_json_error(result, code="INVALID_ARGUMENT")
                except AssertionError as exc:
                    failures.append(f"{path}: {exc}")
            self._assert_clean(f"{path} json parse error", result, failures=failures)
        if failures:
            self.fail("\n\n".join(failures[:40]))

    def test_group_noargs_and_dry_run_paths_do_not_leak(self) -> None:
        failures: list[str] = []
        compose = self.write_compose_file(self.work / "docker-compose.yml")
        group_cases: list[list[str]] = [[]]
        for command in registry_commands():
            if command.get("role") in {"group", "dual"}:
                group_cases.append(command["path"].split())
            elif command["path"] == "stack":
                group_cases.append(["stack"])
        for args in group_cases:
            result = self.run_cli(args, env=self.secret_env)
            self._assert_clean(f"noargs {args}", result, failures=failures)

        dry_run_cases: list[list[str]] = []
        dry_credentials = self.root / "dry-run-credentials.json"
        for command in registry_commands():
            if not command.get("supports_dry_run") or command.get("role") == "group":
                continue
            path = command["path"]
            args = path.split() + ["--dry-run"]
            if path.startswith("stack") or path in {"up", "down", "logs", "ps"}:
                args += ["--file", str(compose)]
            if path == "app init":
                args += ["--name", "demo", "--credentials-out", str(dry_credentials)]
            dry_run_cases.append(args)
        for args in dry_run_cases:
            result = self.run_cli(args, env=self.secret_env, timeout=15)
            self._assert_clean(f"dry-run {args}", result, failures=failures)
        if (self.work / ".env").exists():
            failures.append("up --dry-run wrote .env")
        if (self.work / "data").exists():
            failures.append("up --dry-run wrote data/")
        if dry_credentials.exists():
            failures.append("app init --dry-run wrote credentials")
        # Scan non-secret generated files in the work directory.
        for path in self.work.rglob("*"):
            if not path.is_file():
                continue
            try:
                content = path.read_text(encoding="utf-8")
            except (OSError, UnicodeDecodeError):
                continue
            for secret in self.secret_values:
                if secret in content:
                    failures.append(f"generated file {path} contains a secret sentinel")
                    break
        profile_text = self.profile_path().read_text(encoding="utf-8")
        for forbidden in (
            self.sentinels["credential-key"],
            self.sentinels["daemon-env"],
            self.sentinels["runner-env"],
            self.sentinels["console-env"],
            self.sentinels["model-env"],
            self.sentinels["api-env"],
        ):
            if forbidden in profile_text:
                failures.append("profile contains a forbidden secret field/value")
        if failures:
            self.fail("\n\n".join(failures[:40]))

    def test_config_print_check_and_network_errors_redact_secrets(self) -> None:
        failures: list[str] = []
        commands = (
            ["setup", "--show", "--json"],
            ["admin", "config", "print", "--config", str(self.config_file), "--json"],
            ["admin", "config", "check", "--config", str(self.config_file), "--json"],
            ["admin", "config", "print", "--config", str(self.config_file)],
            ["admin", "config", "check", "--config", str(self.config_file)],
            ["doctor", "--server", "http://127.0.0.1:1", "--json", "--timeout", "1s"],
        )
        for args in commands:
            result = self.run_cli(args, env=self.secret_env, timeout=15)
            self._assert_clean(f"config/output {args}", result, failures=failures)
            if not result.stdout.strip() and not result.stderr.strip():
                failures.append(f"{args}: empty output\n{result.diagnostic()}")

        for args in (
            ["status", "--server", "http://127.0.0.1:1", "--json", "--timeout", "1s"],
            ["describe", "--server", "http://127.0.0.1:1", "--json", "--timeout", "1s"],
            ["model", "list", "--server", "http://127.0.0.1:1", "--json", "--timeout", "1s"],
            ["app", "list", "--server", "http://127.0.0.1:1", "--json", "--timeout", "1s"],
            ["admin", "config", "check", "--config", str(self.root / "missing-config.yaml"), "--json"],
        ):
            result = self.run_cli(args, env=self.secret_env, timeout=15)
            self._assert_clean(f"error path {args}", result, failures=failures)
        if failures:
            self.fail("\n\n".join(failures[:40]))

    def test_authentication_failure_does_not_leak_sentinels(self) -> None:
        failures: list[str] = []
        for status in (401, 403):
            with FakeControlPlane() as plane:
                plane.add_route(
                    "GET",
                    "/admin/model-providers",
                    api_error(status, code="UNAUTHORIZED" if status == 401 else "FORBIDDEN", message="denied"),
                )
                result = self.run_cli(
                    ["model", "list", "--server", plane.url, "--json", "--timeout", "1s"],
                    env=self.secret_env,
                )
                self.assertEqual(result.code, 3, result.diagnostic())
                self.assert_json_error(result, exit_code=3)
                self._assert_clean(f"auth failure {status}", result, failures=failures)
        if failures:
            self.fail("\n\n".join(failures[:40]))

    def test_token_file_content_never_appears_in_errors(self) -> None:
        failures: list[str] = []
        empty = self.write_token_file("secret-empty.token", "\n")
        result = self.run_cli(
            ["console", "--admin-token-file", str(empty), "--upstream", "http://127.0.0.1:1"],
            env=self.secret_env,
            timeout=10,
        )
        if result.code != 2:
            failures.append(f"empty console token file exited {result.code}, want 2\n{result.diagnostic()}")
        if "empty" not in result.stderr.lower():
            failures.append(f"empty console token file missing empty diagnostic\n{result.diagnostic()}")
        self._assert_clean("token file console empty", result, failures=failures)

        runtime_script = self.work / "runtime.py"
        runtime_script.write_text(
            "import json, os, pathlib\n"
            "payload = {key: os.environ.get(key) for key in ('LEVIER_RUNTIME_TOKEN', 'LEVIER_RUNTIME_NAME')}\n"
            "pathlib.Path(os.environ['TOKEN_DUMP']).write_text(json.dumps(payload), encoding='utf-8')\n"
            "print('runtime child ok')\n",
            encoding="utf-8",
        )
        for label, token_file in (
            ("admin", self.admin_token_file),
            ("runtime", self.runtime_token_file),
            ("runner", self.runner_token_file),
            ("empty", empty),
        ):
            for args in (
                ["admin", "selfcheck", "--admin-token-file", str(token_file), "--server", "http://127.0.0.1:1", "--json", "--timeout", "100ms"],
                [
                    "runtime", "start", "--file", str(runtime_script), "--python", sys.executable,
                    "--token-file", str(token_file),
                ],
            ):
                dump = self.root / f"token-{label}.json"
                extra_env = {"TOKEN_DUMP": str(dump)} if args[0] == "runtime" else None
                result = self.run_cli(args, env={**self.secret_env, **(extra_env or {})}, timeout=10)
                self._assert_clean(f"token file {label} {args[0]}", result, failures=failures)
                if args[0] == "runtime" and label in {"runtime", "admin", "runner"}:
                    if result.code != 0 or not dump.is_file():
                        failures.append(f"runtime token file {label} failed: {result.diagnostic()}")
        if failures:
            self.fail("\n\n".join(failures[:40]))
