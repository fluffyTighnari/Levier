"""Levier - profile, credentials and token-resolution functional tests."""

from __future__ import annotations

import json
import os
import secrets
import sys
from pathlib import Path

from contracts.sdk.profile_resolution import parse_flat_profile
from tests.functional.fake_control_plane import FakeControlPlane, json_response, meta_document, status_snapshot
from tests.functional.harness import FunctionalTestCase, set_mode


def _write_capture_script(path: Path) -> None:
    path.write_text(
        "import json, os, pathlib, sys\n"
        "target = os.environ.get('LEVIER_TEST_CAPTURE')\n"
        "if target:\n"
        "    payload = {\n"
        "        'argv': sys.argv,\n"
        "        'env': {\n"
        "            key: os.environ.get(key)\n"
        "            for key in (\n"
        "                'LEVIER_RUNTIME_TOKEN', 'LEVIER_RUNTIME_NAME',\n"
        "                'LEVIER_MIDDLEWARE_ADDRESS', 'LEVIER_RUNTIME_CONFIG',\n"
        "                'LEVIER_APP_CREDENTIALS', 'LEVIER_CREDENTIALS',\n"
        "                'LEVIER_SERVER', 'LEVIER_APP_MCP_REFS',\n"
        "            )\n"
        "        },\n"
        "    }\n"
        "    pathlib.Path(target).write_text(json.dumps(payload), encoding='utf-8')\n"
        "print('runtime child ok')\n",
        encoding="utf-8",
    )


class ProfileAndCredentialsTest(FunctionalTestCase):
    def test_setup_writes_canonical_profile_atomically(self) -> None:
        fresh_home = self.root / "fresh-home"
        credentials = self.credentials_path("demo.json")
        runtime_config = self.root / "runtime.yaml"
        mcp_socket = self.root / "levier.sock"
        control_config = self.root / "levier.yaml"
        stack_file = self.root / "docker-compose.yml"
        values = {
            "server": "http://127.0.0.1:3520",
            "credentials": str(credentials),
            "runtime_name": "runtime-a",
            "middleware_address": "127.0.0.1:3522",
            "runtime_config": str(runtime_config),
            "mcp_socket": str(mcp_socket),
            "control_config": str(control_config),
            "stack_file": str(stack_file),
            "admin_token": "example-admin-setup-sentinel",
            "runtime_token": "example-runtime-setup-sentinel",
        }
        result = self.run_cli(
            [
                "setup",
                "--server", "http://127.0.0.1:3520/",
                "--credentials", str(credentials),
                "--runtime", "runtime-a",
                "--grpc", "127.0.0.1:3522",
                "--runtime-config", str(runtime_config),
                "--mcp-socket", str(mcp_socket),
                "--control-config", str(control_config),
                "--stack-file", str(stack_file),
                "--admin-token", "example-admin-setup-sentinel",
                "--runtime-token", "example-runtime-setup-sentinel",
                "--json",
            ],
            env={"LEVIER_HOME": str(fresh_home)},
        )
        payload = self.assert_json_success(result, "setup")
        self.assertTrue(payload["saved"])
        result.assert_no_leak("example-admin-setup-sentinel", "example-runtime-setup-sentinel")

        profile = fresh_home / "config.yaml"
        self.assertTrue(profile.is_file())
        text = profile.read_text(encoding="utf-8")
        parsed = parse_flat_profile(text)
        for key, expected in values.items():
            self.assertEqual(parsed.get(key), expected, key)
        self.assertNotIn("runtime", parsed, "writer must not persist legacy runtime")
        self.assertEqual(list(fresh_home.glob(".config-*.tmp")), [])
        if os.name != "nt":
            self.assertEqual(fresh_home.stat().st_mode & 0o777, 0o700)
            self.assertEqual(profile.stat().st_mode & 0o777, 0o600)

        show = self.run_cli(["setup", "--show", "--json"], env={"LEVIER_HOME": str(fresh_home)})
        shown = self.assert_json_success(show, "setup")
        for key in ("server", "runtime", "credentials", "middleware_address"):
            self.assertEqual(shown.get(key), values["runtime_name" if key == "runtime" else key])
        show.assert_no_leak("example-admin-setup-sentinel", "example-runtime-setup-sentinel")

    def test_setup_show_preserves_profile_and_reads_legacy_runtime(self) -> None:
        raw = (
            "server: http://127.0.0.1:3520\n"
            "runtime: legacy-runtime\n"
            "admin_token: legacy-profile-admin\n"
        )
        self.write_raw_profile(raw)
        result = self.run_cli(["setup", "--show", "--json"])
        payload = self.assert_json_success(result, "setup")
        self.assertEqual(payload["server"], "http://127.0.0.1:3520")
        self.assertEqual(payload.get("runtime"), "legacy-runtime")
        result.assert_no_leak("legacy-profile-admin")
        self.assertEqual(self.profile_path().read_text(encoding="utf-8"), raw)

        self.write_raw_profile(
            "server: http://127.0.0.1:3520\n"
            "runtime: legacy-runtime\n"
            "runtime_name: canonical-runtime\n"
        )
        preferred = self.run_cli(["setup", "--show", "--json"])
        payload = self.assert_json_success(preferred, "setup")
        self.assertEqual(payload.get("runtime"), "canonical-runtime")

    def test_setup_target_change_clears_old_bound_tokens(self) -> None:
        self.write_profile(
            server="http://127.0.0.1:3520",
            admin_token="example-local-admin-sentinel",
            runtime_token="example-local-runtime-sentinel",
            middleware_address="127.0.0.1:3522",
        )
        result = self.run_cli(["setup", "--server", "https://remote.example", "--json"])
        self.assert_json_success(result, "setup")
        result.assert_no_leak("example-local-admin-sentinel", "example-local-runtime-sentinel")
        parsed = parse_flat_profile(self.profile_path().read_text(encoding="utf-8"))
        self.assertEqual(parsed.get("server"), "https://remote.example")
        self.assertNotIn("admin_token", parsed)
        self.assertNotIn("runtime_token", parsed)

        self.write_profile(
            server="http://127.0.0.1:3520",
            admin_token="example-local-admin-sentinel",
            runtime_token="example-local-runtime-sentinel",
            middleware_address="127.0.0.1:3522",
        )
        # Changing only gRPC binding clears runtime_token but keeps admin_token.
        result = self.run_cli(["setup", "--grpc", "127.0.0.1:9999", "--json"])
        self.assert_json_success(result, "setup")
        parsed = parse_flat_profile(self.profile_path().read_text(encoding="utf-8"))
        self.assertEqual(parsed.get("admin_token"), "example-local-admin-sentinel")
        self.assertNotIn("runtime_token", parsed)

        # Explicit tokens for the new target are preserved.
        result = self.run_cli([
            "setup", "--server", "https://remote.example",
            "--admin-token", "example-remote-admin-token",
            "--runtime-token", "example-remote-runtime-token", "--json",
        ])
        self.assert_json_success(result, "setup")
        parsed = parse_flat_profile(self.profile_path().read_text(encoding="utf-8"))
        self.assertEqual(parsed.get("admin_token"), "example-remote-admin-token")
        self.assertEqual(parsed.get("runtime_token"), "example-remote-runtime-token")

        # Loopback aliases are the same origin and retain bound tokens.
        self.write_profile(
            server="http://127.0.0.1:3520",
            admin_token="example-loopback-admin-token",
            runtime_token="example-loopback-runtime-token",
            middleware_address="127.0.0.1:3522",
        )
        result = self.run_cli(["setup", "--server", "http://localhost:3520", "--json"])
        self.assert_json_success(result, "setup")
        parsed = parse_flat_profile(self.profile_path().read_text(encoding="utf-8"))
        self.assertEqual(parsed.get("admin_token"), "example-loopback-admin-token")
        self.assertEqual(parsed.get("runtime_token"), "example-loopback-runtime-token")

    def test_setup_reset_requires_confirmation_and_yes_writes_new_profile(self) -> None:
        self.write_profile(server="http://old.example:3520", admin_token="old-token")
        denied = self.run_cli(["setup", "--reset", "--server", "http://new.example:3520"])
        self.assertEqual(denied.code, 5, denied.diagnostic())
        self.assertIn("CONFIRMATION_REQUIRED", denied.stderr)
        self.assertIn("old-token", self.profile_path().read_text(encoding="utf-8"))

        reset = self.run_cli(
            ["setup", "--reset", "--yes", "--server", "http://new.example:3520", "--json"]
        )
        self.assert_json_success(reset, "setup")
        text = self.profile_path().read_text(encoding="utf-8")
        parsed = parse_flat_profile(text)
        self.assertEqual(parsed.get("server"), "http://new.example:3520")
        self.assertNotIn("old-token", text)

    def test_credentials_errors_map_to_credentials_exit_three(self) -> None:
        missing = self.run_cli(
            ["app", "show", "--credentials", str(self.credentials_path("missing.json")), "--json"]
        )
        self.assert_json_error(missing, exit_code=3, code="CREDENTIALS_ERROR")

        malformed = self.credentials_path("malformed.json")
        self.write_credentials(malformed, raw="{not json")
        result = self.run_cli(["app", "show", "--credentials", str(malformed), "--json"])
        self.assert_json_error(result, exit_code=3, code="CREDENTIALS_ERROR")

        unsupported = self.credentials_path("unsupported.json")
        self.write_credentials(unsupported, credential_version=2)
        result = self.run_cli(["app", "show", "--credentials", str(unsupported), "--json"])
        self.assert_json_error(result, exit_code=3, code="CREDENTIALS_ERROR")

        missing_key = self.credentials_path("missing-key.json")
        self.write_credentials(missing_key, raw={"credential_version": 1, "app_id": "app_1", "api_key": ""})
        result = self.run_cli(["app", "show", "--credentials", str(missing_key), "--json"])
        self.assert_json_error(result, exit_code=3, code="CREDENTIALS_ERROR")

        if os.name != "nt":
            loose = self.credentials_path("loose.json")
            self.write_credentials(loose, mode=0o644)
            result = self.run_cli(["app", "show", "--credentials", str(loose), "--json"])
            self.assert_json_error(result, exit_code=3, code="CREDENTIALS_ERROR")
            self.assertIn("permissions", result.json()["error"]["message"].lower())

    def test_token_file_errors_are_usage_config_errors(self) -> None:
        missing = self.root / "missing.token"
        runtime_file = self.work / "runtime.py"
        _write_capture_script(runtime_file)
        for command, args in (
            ("runtime start", ["runtime", "start", "--file", str(runtime_file), "--python", sys.executable, "--token-file", str(missing)]),
            ("console", ["console", "--admin-token-file", str(missing)]),
            ("model list", ["model", "list", "--admin-token", "x", "--admin-token-file", str(self.write_token_file("t.token", "y"))]),
            ("runner", ["runner", "--config", str(self.write_runner_config()), "--token-file", str(missing)]),
        ):
            with self.subTest(command=command):
                result = self.run_cli(args)
                self.assertEqual(result.code, 2, result.diagnostic())
                self.assertTrue(result.stderr.strip(), result.diagnostic())

        empty = self.write_token_file("empty.token", " \n")
        result = self.run_cli(["console", "--admin-token-file", str(empty)])
        self.assertEqual(result.code, 2, result.diagnostic())
        self.assertIn("empty", result.stderr.lower())

        if os.name != "nt":
            loose = self.write_token_file("loose.token", "secret-value", mode=0o644)
            result = self.run_cli(["console", "--admin-token-file", str(loose)])
            self.assertEqual(result.code, 2, result.diagnostic())
            self.assertNotIn("secret-value", result.output)

    def write_runner_config(self) -> Path:
        path = self.root / "runner.yaml"
        path.write_text(
            "runner_id: test-runner\n"
            "server: http://127.0.0.1:3520\n"
            "specs:\n"
            "  - name: demo\n"
            "    kind: process\n"
            "    command: [\"echo\", \"hi\"]\n"
            "    cwd: .\n",
            encoding="utf-8",
        )
        return path


class AdminTokenResolutionTest(FunctionalTestCase):
    def setUp(self) -> None:
        super().setUp()
        self.plane = FakeControlPlane()
        self.addCleanup(self.plane.stop)
        self.plane.add_json("GET", "/admin/model-providers", {"providers": []})
        self.plane.start()

    def _list(self, env: dict[str, str | None] | None = None, extra: list[str] | None = None):
        return self.run_cli(
            ["model", "list", "--server", self.plane.url, "--json", *(extra or [])],
            env=env,
        )

    def _auth_header(self) -> str:
        requests = self.plane.requests_for("GET", "/admin/model-providers")
        self.assertTrue(requests, "model list did not call the fake control plane")
        return requests[-1].header("Authorization")

    def test_admin_token_precedence_and_explicit_file(self) -> None:
        self.write_profile(server=self.plane.url, admin_token="profile-admin-token")
        result = self._list(
            {
                "LEVIER_ADMIN_TOKEN": "env-admin-token",
                "LEVIER_HTTP_ADMIN_TOKEN": "http-admin-token",
                "LEVIER_HTTP_ADMIN_TOKEN_FILE": str(self.write_token_file("http.token", "example-httpfile-admin-token")),
            }
        )
        self.assert_json_success(result)
        self.assertEqual(self._auth_header(), "Bearer env-admin-token")

        result = self._list({"LEVIER_HTTP_ADMIN_TOKEN": "http-admin-token"})
        self.assert_json_success(result)
        self.assertEqual(self._auth_header(), "Bearer http-admin-token")

        result = self._list(
            {"LEVIER_HTTP_ADMIN_TOKEN_FILE": str(self.write_token_file("http2.token", "example-httpfile-admin-token"))}
        )
        self.assert_json_success(result)
        self.assertEqual(self._auth_header(), "Bearer example-httpfile-admin-token")

        result = self._list(extra=["--admin-token", "flag-admin-token"])
        self.assert_json_success(result)
        self.assertEqual(self._auth_header(), "Bearer flag-admin-token")

        result = self._list(extra=["--admin-token", "example-flag-admin-token-again"])
        self.assert_json_success(result)
        self.assertEqual(self._auth_header(), "Bearer example-flag-admin-token-again")
        self.assert_no_leak(result, "file-admin-token", "env-admin-token", "profile-admin-token")

    def test_profile_admin_token_is_bound_to_origin(self) -> None:
        self.write_profile(server="http://localhost:3520", admin_token="profile-bound-token")
        with FakeControlPlane() as plane:
            plane.add_json("GET", "/admin/model-providers", {"providers": []})
            # A profile token bound to a different port must not be sent.
            denied = self.run_cli(["model", "list", "--server", plane.url, "--json"])
            self.assert_json_error(denied, exit_code=3, code="AUTH_REQUIRED")
            self.assertFalse(plane.requests_for("GET", "/admin/model-providers"))
            self.assert_no_leak(denied, "profile-bound-token")

        # A loopback alias for the same origin may use the profile token.
        self.write_profile(server=f"http://localhost:{self.plane.port}", admin_token="example-loopback-admin-token")
        result = self._list()
        self.assert_json_success(result)
        self.assertEqual(self._auth_header(), "Bearer example-loopback-admin-token")
        result.assert_no_leak("example-loopback-admin-token")

        self.write_profile(server=f"http://127.0.0.1:{self.plane.port}", admin_token="example-loopback-alias-token")
        result = self._list(extra=["--server", f"http://LOCALHOST:{self.plane.port}"])
        self.assert_json_success(result)
        self.assertEqual(self._auth_header(), "Bearer example-loopback-alias-token")

    def test_explicit_admin_token_wins_over_bad_profile_and_missing_token_is_exit_three(self) -> None:
        self.write_profile(server=self.plane.url, admin_token="profile-token")
        result = self._list({"LEVIER_ADMIN_TOKEN": None}, extra=["--admin-token", "explicit-token"])
        self.assert_json_success(result)
        self.assertEqual(self._auth_header(), "Bearer explicit-token")

        # Remove the profile token and all env tokens: exit 3 without a new request.
        before = len(self.plane.requests_for("GET", "/admin/model-providers"))
        self.profile_path().unlink()
        denied = self._list({"LEVIER_ADMIN_TOKEN": ""})
        self.assert_json_error(denied, exit_code=3, code="AUTH_REQUIRED")
        self.assertEqual(len(self.plane.requests_for("GET", "/admin/model-providers")), before)
        self.assertNotIn("explicit-token", denied.output)

    def test_admin_token_fallback_from_control_config(self) -> None:
        config = self.write_control_config(admin_token="config-admin-token")
        with FakeControlPlane() as plane:
            plane.add_json("GET", "/healthz", "ok")
            plane.add_json("GET", "/readyz", "ok")
            plane.add_json("GET", "/meta", meta_document())
            plane.add_json("GET", "/admin/mcp", {"servers": []})
            result = self.run_cli(
                [
                    "doctor", "--config", str(config), "--server", plane.url,
                    "--json", "--timeout", "1s",
                ]
            )
            admin_requests = plane.requests_for("GET", "/admin/mcp")
            self.assertTrue(admin_requests, result.diagnostic())
            self.assertEqual(admin_requests[-1].header("Authorization"), "Bearer config-admin-token")
            # The fake database is unreachable, so doctor must fail with a
            # structured exit-4 envelope rather than silently passing.
            payload = self.assert_json_error(result, exit_code=4)
            self.assertEqual(payload["error"]["code"], "UPSTREAM_ERROR")
            self.assertNotIn("AUTH_REQUIRED", result.stdout + result.stderr)
            self.assert_no_leak(result, "config-admin-token")

    def test_explicit_admin_token_file_precedence_via_selfcheck(self) -> None:
        token_file = self.write_token_file("explicit-admin.token", "example-explicit-file-token-8f1c\n")
        with FakeControlPlane() as plane:
            plane.add_route("GET", "/healthz", json_response(200, "ok"))
            plane.add_route("GET", "/readyz", json_response(200, "ok"))
            plane.add_route("GET", "/meta", json_response(200, meta_document()))
            plane.add_route("GET", "/status", json_response(200, status_snapshot()))
            plane.add_json("GET", "/admin/mcp", {"servers": []})
            config = self.write_control_config(database_url="postgres://example-user:example-pass@127.0.0.1:1/levier")
            result = self.run_cli(
                [
                    "admin", "selfcheck",
                    "--server", plane.url,
                    "--config", str(config),
                    "--admin-token-file", str(token_file),
                    "--json",
                    "--timeout", "1s",
                ],
                env={"LEVIER_ADMIN_TOKEN": "example-env-admin-token-8f1c"},
            )
            requests = plane.requests_for("GET", "/admin/mcp")
            self.assertTrue(requests, result.diagnostic())
            self.assertEqual(requests[-1].header("Authorization"), "Bearer example-explicit-file-token-8f1c")
            # The offline selfcheck still fails auth-dependent hops (DB/app
            # credentials), but the admin hop itself must have passed.
            payload = self.assert_json_error(result, exit_code=3, code="AUTH_REQUIRED")
            failed = payload["error"].get("details", {}).get("failed", [])
            self.assertNotIn("admin auth", failed)
            self.assert_no_leak(result, "example-explicit-file-token-8f1c")

    def test_model_key_precedence_and_redaction(self) -> None:
        provider = {
            "name": "demo",
            "adapter": "openai_compatible",
            "base_url": "https://api.example.com",
            "default_model": "demo-model",
            "models": ["demo-model"],
            "secret_ref": "demo_api_key",
            "secret_configured": True,
            "enabled": True,
            "default": True,
        }
        with FakeControlPlane() as plane:
            plane.add_json("POST", "/admin/model-providers", provider)
            plane.add_json("PUT", "/admin/model-providers/demo/secret", provider)
            plane.add_json("POST", "/admin/model-providers/demo/check", provider)
            result = self.run_cli(
                [
                    "model", "connect",
                    "--name", "demo",
                    "--url", "https://api.example.com",
                    "--model", "demo-model",
                    "--key", "example-flag-model-key-8f1c",
                    "--server", plane.url,
                    "--admin-token", "example-admin-token-8f1c",
                    "--json",
                ],
                env={"LEVIER_MODEL_API_KEY": "example-env-model-key-8f1c", "LEVIER_API_KEY": "example-api-key-8f1c"},
            )
            self.assert_json_success(result, "model-provider")
            put_requests = plane.requests_for("PUT", "/admin/model-providers/demo/secret")
            self.assertEqual(len(put_requests), 1)
            self.assertEqual(put_requests[0].json()["api_key"], "example-flag-model-key-8f1c")
            self.assert_no_leak(result, "example-flag-model-key-8f1c", "example-env-model-key-8f1c", "example-api-key-8f1c")

            model_env_key = f"example-model-env-{secrets.token_hex(8)}"
            api_env_key = f"example-api-env-{secrets.token_hex(8)}"
            self.register_secret(model_env_key)
            self.register_secret(api_env_key)
            env_result = self.run_cli(
                [
                    "model", "connect", "--name", "demo", "--url", "https://api.example.com",
                    "--model", "demo-model", "--server", plane.url, "--admin-token", "example-admin-token", "--json",
                ],
                env={"LEVIER_MODEL_API_KEY": model_env_key, "LEVIER_API_KEY": api_env_key},
            )
            self.assert_json_success(env_result, "model-provider")
            put_requests = plane.requests_for("PUT", "/admin/model-providers/demo/secret")
            self.assertEqual(put_requests[-1].json()["api_key"], model_env_key)
            self.assert_no_leak(env_result, model_env_key, api_env_key)

            api_only_result = self.run_cli(
                [
                    "model", "connect", "--name", "demo", "--url", "https://api.example.com",
                    "--model", "demo-model", "--server", plane.url, "--admin-token", "example-admin-token", "--json",
                ],
                env={"LEVIER_MODEL_API_KEY": None, "LEVIER_API_KEY": api_env_key},
            )
            self.assert_json_success(api_only_result, "model-provider")
            put_requests = plane.requests_for("PUT", "/admin/model-providers/demo/secret")
            self.assertEqual(put_requests[-1].json()["api_key"], api_env_key)
            self.assert_no_leak(api_only_result, api_env_key)

            check_result = self.run_cli(
                [
                    "model", "check", "--name", "demo", "--server", plane.url,
                    "--admin-token", "example-admin-token", "--json",
                ],
                env={"LEVIER_MODEL_API_KEY": model_env_key},
            )
            self.assert_json_success(check_result, "model-provider")
            self.assert_no_leak(check_result, model_env_key, api_env_key)

            for root in (self.home, self.work):
                for path in root.rglob("*"):
                    if path.is_file():
                        try:
                            content = path.read_text(encoding="utf-8")
                        except (OSError, UnicodeDecodeError):
                            continue
                        self.assertNotIn(model_env_key, content, path)
                        self.assertNotIn(api_env_key, content, path)

        missing = self.run_cli(
            [
                "model", "connect", "--name", "demo", "--url", "https://api.example.com",
                "--model", "demo-model", "--server", "http://127.0.0.1:1", "--json",
            ]
        )
        self.assert_json_error(missing, exit_code=3, code="CREDENTIALS_ERROR")

    def write_runner_config(self) -> Path:
        path = self.root / "runner.yaml"
        path.write_text(
            "runner_id: test-runner\n"
            "server: http://127.0.0.1:3520\n"
            "specs:\n"
            "  - name: demo\n"
            "    kind: process\n"
            "    command: [\"echo\", \"hi\"]\n"
            "    cwd: .\n",
            encoding="utf-8",
        )
        return path

    def test_runner_and_daemon_missing_token_exit_three(self) -> None:
        runner_config = self.write_runner_config()
        runner = self.run_cli(["runner", "--config", str(runner_config)])
        self.assertEqual(runner.code, 3, runner.diagnostic())
        self.assertIn("token is required", runner.stderr)

        daemon = self.run_cli(["admin", "daemon", "check", "--admin-token", "example-admin-token", "--json"])
        self.assert_json_error(daemon, exit_code=3, code="AUTH_REQUIRED")

        config = self.write_control_config(daemon_token="example-daemon-config-token")
        configured = self.run_cli(
            [
                "admin", "daemon", "check",
                "--config", str(config),
                "--admin-token", "example-admin-token",
                "--grpc", "127.0.0.1:1",
                "--timeout", "300ms",
                "--json",
            ],
            timeout=10,
        )
        self.assertEqual(configured.code, 4, configured.diagnostic())
        payload = self.assert_json_error(configured, exit_code=4, code="UPSTREAM_ERROR")
        self.assertNotIn("daemon token is required", configured.stdout + configured.stderr)
        self.assert_no_leak(configured, "example-daemon-config-token")

        conflict = self.run_cli(
            [
                "admin", "daemon", "check",
                "--admin-token", "example-admin-token",
                "--token", "example-daemon-token",
                "--daemon-token-file", str(self.write_token_file("daemon.token", "example-file-daemon-token")),
                "--json",
            ]
        )
        self.assert_json_error(conflict, exit_code=2)


class RuntimeTokenResolutionTest(FunctionalTestCase):
    def setUp(self) -> None:
        super().setUp()
        self.capture = self.root / "capture.json"
        self.runtime_file = self.work / "runtime.py"
        _write_capture_script(self.runtime_file)

    def _start(self, extra: list[str] | None = None, *, extra_env: dict[str, str | None] | None = None):
        env = {"LEVIER_TEST_CAPTURE": str(self.capture)}
        if extra_env:
            env.update(extra_env)
        extra_args = list(extra or [])
        command = [
            "runtime",
            "start",
            "--file", str(self.runtime_file),
            "--python", sys.executable,
        ]
        if "--grpc" not in extra_args:
            command += ["--grpc", "127.0.0.1:3522"]
        command += extra_args
        return self.run_cli(command, env=env)

    def _captured_token(self) -> str:
        self.assertTrue(self.capture.is_file(), "runtime child did not run")
        payload = json.loads(self.capture.read_text(encoding="utf-8"))
        return payload["env"]["LEVIER_RUNTIME_TOKEN"]

    def test_runtime_token_precedence_and_binding(self) -> None:
        self.write_profile(
            server="http://127.0.0.1:3520",
            runtime_token="example-profile-runtime-token",
            middleware_address="127.0.0.1:3522",
        )

        result = self._start()
        self.assertEqual(result.code, 0, result.diagnostic())
        self.assertEqual(self._captured_token(), "example-profile-runtime-token")
        self.assert_no_leak(result, "example-profile-runtime-token")

        self.capture.unlink(missing_ok=True)
        result = self._start(["--grpc", "localhost:3522"])
        self.assertEqual(result.code, 0, result.diagnostic())
        self.assertEqual(self._captured_token(), "example-profile-runtime-token")

        self.capture.unlink(missing_ok=True)
        result = self._start(["--grpc", "127.0.0.1:9999"])
        self.assertEqual(result.code, 3, result.diagnostic())
        self.assertIn("AUTH_REQUIRED", result.stderr)
        self.assertFalse(self.capture.exists())

        # Explicit token and environment override a matching profile token.
        result = self._start(["--token", "explicit-runtime-token"])
        self.assertEqual(result.code, 0, result.diagnostic())
        self.assertEqual(self._captured_token(), "explicit-runtime-token")

        self.capture.unlink(missing_ok=True)
        result = self._start(extra_env={"LEVIER_RUNTIME_TOKEN": "env-runtime-token"})
        self.assertEqual(result.code, 0, result.diagnostic())
        self.assertEqual(self._captured_token(), "env-runtime-token")

        self.capture.unlink(missing_ok=True)
        token_file = self.write_token_file("explicit-runtime.token", "  file-runtime-token  \n")
        result = self._start(["--token-file", str(token_file)])
        self.assertEqual(result.code, 0, result.diagnostic())
        self.assertEqual(self._captured_token(), "file-runtime-token")

        self.capture.unlink(missing_ok=True)
        result = self._start(
            extra_env={"LEVIER_RUNTIME_TOKEN": None, "LEVIER_RUNTIME_TOKEN_FILE": str(token_file)}
        )
        self.assertEqual(result.code, 0, result.diagnostic())
        self.assertEqual(self._captured_token(), "file-runtime-token")

    def test_runtime_config_precedence_and_preflight(self) -> None:
        self.write_profile(
            server="http://127.0.0.1:3520",
            runtime_token="example-profile-runtime-token",
            middleware_address="127.0.0.1:3522",
        )
        config = self.write_runtime_yaml(auth_token="example-config-runtime-token")
        result = self._start(["--config", str(config)])
        self.assertEqual(result.code, 0, result.diagnostic())
        self.assertEqual(self._captured_token(), "example-config-runtime-token")

        self.capture.unlink(missing_ok=True)
        relative = config.parent / "relative.yaml"
        token_file = config.parent / "runtime-auth.token"
        token_file.write_text("relative-config-token\n", encoding="utf-8")
        if os.name != "nt":
            token_file.chmod(0o600)
        relative.write_text("middleware:\n  auth_token_file: runtime-auth.token\n", encoding="utf-8")
        result = self._start(["--config", str(relative)])
        self.assertEqual(result.code, 0, result.diagnostic())
        self.assertEqual(self._captured_token(), "relative-config-token")

        self.capture.unlink(missing_ok=True)
        missing = self.root / "missing-runtime.yaml"
        result = self._start(["--config", str(missing), "--token", "explicit-token"])
        self.assertEqual(result.code, 2, result.diagnostic())
        self.assertFalse(self.capture.exists())

        invalid = self.root / "invalid-runtime.yaml"
        invalid.write_text("middleware: [\n", encoding="utf-8")
        result = self._start(["--config", str(invalid), "--token", "explicit-token"])
        self.assertEqual(result.code, 2, result.diagnostic())

        result = self._start(
            ["--token", "x", "--token-file", str(self.write_token_file("rt.token", "y"))]
        )
        self.assertEqual(result.code, 2, result.diagnostic())
        self.assertIn("mutually exclusive", result.stderr.lower())

    def test_runtime_child_environment_injection(self) -> None:
        self.write_profile(
            server="http://127.0.0.1:3520",
            runtime_token="example-profile-runtime-token",
            middleware_address="127.0.0.1:3522",
            mcp_socket="/tmp/profile-mcp.sock",
        )
        config = self.write_runtime_yaml(auth_token="config-token")
        result = self._start(
            ["--name", "demo-runtime", "--config", str(config), "--log-level", "debug"],
            extra_env={"LEVIER_RUNTIME_TOKEN": None, "LEVIER_RUNTIME_TOKEN_FILE": None},
        )
        self.assertEqual(result.code, 0, result.diagnostic())
        payload = json.loads(self.capture.read_text(encoding="utf-8"))
        env = payload["env"]
        self.assertEqual(env["LEVIER_RUNTIME_NAME"], "demo-runtime")
        self.assertEqual(env["LEVIER_RUNTIME_TOKEN"], "config-token")
        self.assertEqual(env["LEVIER_MIDDLEWARE_ADDRESS"], "127.0.0.1:3522")
        self.assertEqual(env["LEVIER_RUNTIME_CONFIG"], str(config))
        self.assertNotIn("config-token", result.output)
