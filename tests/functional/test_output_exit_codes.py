"""Levier - JSON output shapes, schema compatibility and exit-code parity tests."""

from __future__ import annotations

import json

from tests.functional.fake_control_plane import (
    FakeControlPlane,
    Response,
    json_response,
    meta_document,
    run_view,
    status_snapshot,
)
from tests.functional.harness import FunctionalTestCase, registry_commands


class JsonOutputContractTest(FunctionalTestCase):
    def test_all_supports_json_parse_errors_validate_error_envelope(self) -> None:
        for command in registry_commands():
            if not command.get("supports_json"):
                continue
            path = command["path"]
            with self.subTest(path=path):
                result = self.run_cli(path.split() + ["--json", "--definitely-not-a-registered-flag"])
                self.assert_json_error(result, exit_code=2, code="INVALID_ARGUMENT")
                payload = result.json()
                self.assertEqual(json.loads(result.stdout), payload)
                self.assertNotIn("error:", result.stderr)

    def test_version_setup_and_config_success_shapes(self) -> None:
        version = self.run_cli(["version", "--json"])
        payload = self.assert_json_success(version, "version")
        self.assertEqual(payload["spec_version"], "1.0")
        self.assertEqual(payload["command_schema_version"], 1)

        self.write_profile(server="http://127.0.0.1:3520", runtime_name="r1", credentials="cred.json")
        setup = self.run_cli(["setup", "--show", "--json"])
        payload = self.assert_json_success(setup, "setup")
        self.assertEqual(payload["server"], "http://127.0.0.1:3520")
        self.assertTrue(payload["saved"] is False)

        config = self.write_control_config()
        check = self.run_cli(["admin", "config", "check", "--config", str(config), "--json"])
        payload = self.assert_json_success(check, "config-check")
        self.assertTrue(payload["ok"])
        self.assertEqual(payload["environment"], "development")
        printed = self.run_cli(["admin", "config", "print", "--config", str(config), "--json"])
        payload = self.assert_json_success(printed, "config-print")
        self.assertEqual(payload["config_version"], 1)
        self.assertNotIn("admin-config-sentinel", printed.stdout)

    def test_fake_control_plane_success_outputs_and_schemas(self) -> None:
        credentials = self.write_credentials(
            self.credentials_path("demo.json"),
            app_id="app_1",
            app_name="demo",
        )
        mcp_config = self.root / "mcp.json"
        mcp_config.write_text("{}", encoding="utf-8")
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
        app_view = {
            "app_id": "app_1",
            "name": "demo",
            "status": "active",
            "multiagent": False,
            "created_at": "2026-01-01T00:00:00Z",
            "updated_at": "2026-01-01T00:00:00Z",
        }
        mcp_view = {
            "name": "srv",
            "transport": "stdio",
            "allowed_tools": [],
            "secret_refs": [],
        }
        init_credentials = self.root / "init-credentials.json"
        app_init_credentials = self.root / "app-init-credentials.json"
        with FakeControlPlane() as plane:
            plane.add_route("GET", "/meta", json_response(200, meta_document()))
            plane.add_route("GET", "/status", json_response(200, status_snapshot()))
            plane.add_json("GET", "/admin/model-providers", {"providers": []})
            plane.add_json("GET", "/admin/mcp", {"servers": []})
            plane.add_json("GET", "/admin/apps", {"apps": []})
            plane.add_json("GET", "/admin/runs", {"runs": []})
            plane.add_json("GET", "/admin/runs/run_1", run_view("run_1", "queued"))
            plane.add_json("GET", "/admin/daemons", {"daemons": []})
            plane.add_json("GET", "/admin/tasks", {"tasks": []})
            plane.add_json("GET", "/api/v1/apps/app_1", {
                "app_id": "app_1",
                "name": "demo",
                "status": "active",
                "multiagent": False,
                "created_at": "2026-01-01T00:00:00Z",
                "updated_at": "2026-01-01T00:00:00Z",
            })
            plane.add_json("POST", "/api/v1/ws-token", {
                "ws_url": "/api/v1/ws",
                "ws_token": "ws-token-value",
                "expires_in": 600,
            })
            plane.add_json("POST", "/api/v1/runs", {
                "run_id": "run_1",
                "status": "queued",
                "ws_url": "/api/v1/ws",
                "ws_token": "ws-token-value",
            }, status=200)
            plane.add_json("GET", "/api/v1/runs/run_1", run_view("run_1", "queued"))
            plane.add_json("POST", "/api/v1/runs/run_1/cancel", {"run_id": "run_1", "status": "cancelled"})
            plane.add_json("POST", "/api/v1/runs/run_1/resume", {"run_id": "run_1", "status": "running"})
            plane.add_json("GET", "/admin/runs/run_1", run_view("run_1", "queued"))
            plane.add_json("POST", "/admin/runs/run_1/cancel", {"run_id": "run_1", "status": "cancelled"})
            plane.add_json("POST", "/admin/model-providers", provider)
            plane.add_json("PUT", "/admin/model-providers/demo/secret", provider)
            plane.add_json("POST", "/admin/model-providers/demo/check", provider)
            plane.add_route("DELETE", "/admin/model-providers/demo", Response(status=200, body=None))
            plane.add_json("POST", "/admin/mcp", mcp_view)
            plane.add_route("DELETE", "/admin/mcp/srv", Response(status=200, body=None))
            plane.add_json("POST", "/admin/apps", {"app": app_view, "api_key": "new-app-key-value"})
            plane.add_json("POST", "/admin/apps/app_1/rotate-key", {"api_key": "rotated-app-key-value"})

            cases = [
                (["describe", "--server", plane.url, "--json"], "describe"),
                (["status", "--server", plane.url, "--json"], "status"),
                (["model", "list", "--server", plane.url, "--admin-token", "token", "--json"], "model-provider-list"),
                (["mcp", "list", "--server", plane.url, "--admin-token", "token", "--json"], "mcp-list"),
                (["app", "list", "--server", plane.url, "--admin-token", "token", "--json"], "app-list"),
                (["admin", "ops", "runs", "list", "--server", plane.url, "--admin-token", "token", "--json"], "ops-runs-list"),
                (["admin", "ops", "runs", "show", "--run-id", "run_1", "--server", plane.url, "--admin-token", "token", "--json"], "ops-run"),
                (["admin", "ops", "daemons", "--server", plane.url, "--admin-token", "token", "--json"], "ops-daemons"),
                (["admin", "ops", "tasks", "--server", plane.url, "--admin-token", "token", "--json"], "ops-tasks"),
                (["runtime", "list", "--server", plane.url, "--admin-token", "token", "--json"], "runtime-list"),
                (["app", "show", "--credentials", str(credentials), "--server", plane.url, "--json"], "app-show"),
                (["app", "check", "--credentials", str(credentials), "--server", plane.url, "--json"], "app-check"),
                (["admin", "describe", "--server", plane.url, "--json"], "describe"),
                (["model", "check", "--name", "demo", "--server", plane.url, "--admin-token", "token", "--json"], "model-provider"),
                (["model", "remove", "--name", "demo", "--yes", "--server", plane.url, "--admin-token", "token", "--json"], "model-remove"),
                (["model", "delete", "--name", "demo", "--yes", "--server", plane.url, "--admin-token", "token", "--json"], "model-remove"),
                (["mcp", "add", "--name", "srv", "--config-file", str(mcp_config), "--server", plane.url, "--admin-token", "token", "--json"], "mcp"),
                (["mcp", "update", "--name", "srv", "--config-file", str(mcp_config), "--server", plane.url, "--admin-token", "token", "--json"], "mcp"),
                (["mcp", "remove", "--name", "srv", "--yes", "--server", plane.url, "--admin-token", "token", "--json"], "mcp-remove"),
                (["mcp", "delete", "--name", "srv", "--yes", "--server", plane.url, "--admin-token", "token", "--json"], "mcp-remove"),
                (["run", "show", "run_1", "--credentials", str(credentials), "--server", plane.url, "--json"], "run-show"),
                (["run", "cancel", "run_1", "--credentials", str(credentials), "--server", plane.url, "--yes", "--json"], "run-cancel"),
                (["run", "resume", "run_1", "--credentials", str(credentials), "--server", plane.url, "--value", "answer", "--json"], "run-resume"),
                (["admin", "ops", "runs", "cancel", "--run-id", "run_1", "--server", plane.url, "--admin-token", "token", "--yes", "--json"], "ops-run-cancel"),
            ]
            for args, schema in cases:
                with self.subTest(args=args):
                    result = self.run_cli(args)
                    payload = self.assert_json_success(result, schema)
                    self.assertTrue(payload["ok"])
                    self.assertEqual(json.loads(result.stdout), payload)

            submit = self.run_cli([
                "run", "submit",
                "--credentials", str(credentials),
                "--server", plane.url,
                "--prompt", "hello",
                "--no-watch",
                "--json",
            ])
            payload = self.assert_json_success(submit, "run")
            self.assertEqual(payload["run_id"], "run_1")
            self.assertEqual(payload["status"], "queued")

            init = self.run_cli([
                "init", "--name", "demo", "--credentials-out", str(init_credentials),
                "--server", plane.url, "--admin-token", "token", "--json",
            ])
            payload = self.assert_json_success(init, "init")
            self.assertEqual(payload["app_id"], "app_1")
            self.assertTrue(init_credentials.is_file())

            app_init = self.run_cli([
                "app", "init", "--name", "demo", "--credentials-out", str(app_init_credentials),
                "--server", plane.url, "--admin-token", "token", "--json",
            ])
            self.assert_json_success(app_init, "app-init")
            self.assertTrue(app_init_credentials.is_file())
            rotate = self.run_cli([
                "app", "rotate-key", "--credentials", str(app_init_credentials),
                "--server", plane.url, "--admin-token", "token", "--yes", "--json",
            ])
            self.assert_json_success(rotate, "app-init")

    def test_waiting_object_exit_eight_and_schema(self) -> None:
        credentials = self.write_credentials(self.credentials_path("demo.json"))
        with FakeControlPlane() as plane:
            plane.add_json("GET", "/api/v1/runs/run_wait", run_view("run_wait", "waiting"))
            plane.add_json("GET", "/api/v1/runs/run_wait/events", {"events": [], "caught_up": True})
            result = self.run_cli([
                "run", "watch",
                "run_wait",
                "--credentials", str(credentials),
                "--server", plane.url,
                "--interval", "10ms",
                "--timeout", "2s",
                "--json",
            ])
            self.assertEqual(result.code, 8, result.diagnostic())
            payload = result.json()
            self.assertEqual(payload["ok"], True)
            self.assertEqual(payload["status"], "waiting")
            self.assertEqual(payload["run_id"], "run_wait")
            from tests.functional.harness import validate_schema
            validate_schema("waiting", payload)

    def test_run_and_run_submit_waiting_objects(self) -> None:
        credentials = self.write_credentials(self.credentials_path("demo.json"))
        for args_prefix in (["run", "--prompt", "hello"], ["run", "submit", "--prompt", "hello"]):
            with self.subTest(args=args_prefix), FakeControlPlane() as plane:
                plane.add_json("POST", "/api/v1/runs", {
                    "run_id": "run_wait", "status": "queued", "ws_url": "/api/v1/ws", "ws_token": "t",
                })
                plane.add_json("GET", "/api/v1/runs/run_wait", run_view("run_wait", "waiting"))
                plane.add_json("GET", "/api/v1/runs/run_wait/events", {"events": [], "caught_up": True})
                result = self.run_cli([
                    *args_prefix,
                    "--credentials", str(credentials),
                    "--server", plane.url,
                    "--interval", "10ms",
                    "--watch-timeout", "2s",
                    "--json",
                ] + (["--watch"] if "submit" in args_prefix else []))
                self.assertEqual(result.code, 8, result.diagnostic())
                payload = result.json()
                self.assertEqual(payload["status"], "waiting")
                self.assertEqual(payload["run_id"], "run_wait")
                from tests.functional.harness import validate_schema

                validate_schema("waiting", payload)

    def test_run_watch_terminal_success_schema(self) -> None:
        credentials = self.write_credentials(self.credentials_path("demo.json"))
        with FakeControlPlane() as plane:
            plane.add_json("GET", "/api/v1/runs/run_done", run_view("run_done", "completed"))
            plane.add_json("GET", "/api/v1/runs/run_done/events", {
                "events": [{
                    "run_id": "run_done", "attempt": 1, "seq": 1, "source": "runtime",
                    "event_type": "MESSAGE_COMPLETED", "data": {"content": "done"}, "ts_ms": 1,
                }],
                "caught_up": True,
            })
            result = self.run_cli([
                "run", "watch", "run_done",
                "--credentials", str(credentials),
                "--server", plane.url,
                "--interval", "10ms",
                "--timeout", "2s",
                "--json",
            ])
            payload = self.assert_json_success(result, "run-watch")
            self.assertEqual(payload["run_id"], "run_done")
            self.assertEqual(payload["status"], "completed")

    def test_registry_supports_json_commands_have_success_or_documented_deferred_path(self) -> None:
        tested_schemas = {
            "version", "setup", "config-check", "config-print", "describe", "status",
            "model-provider-list", "model-provider", "model-remove", "mcp-list", "mcp",
            "mcp-remove", "app-list", "app-show", "app-check", "app-init", "init",
            "ops-runs-list", "ops-run", "ops-run-cancel", "ops-daemons", "ops-tasks",
            "runtime-list", "run", "run-watch", "run-show", "run-cancel", "run-resume",
        }
        deferred = {
            "doctor": "requires a reachable PostgreSQL database for its success path",
            "admin migrate status": "requires real PostgreSQL",
            "admin migrate up": "requires real PostgreSQL",
            "admin maintenance status": "requires real PostgreSQL",
            "admin maintenance prune": "requires real PostgreSQL",
            "admin daemon check": "requires a live gRPC RuntimeChannel daemon",
            "admin selfcheck": "requires PostgreSQL/gRPC hops",
            "selfcheck": "requires PostgreSQL/gRPC hops",
        }
        for command in registry_commands():
            if not command.get("supports_json"):
                continue
            path = command["path"]
            schema = (command.get("json_schemas") or {}).get("success")
            self.assertTrue(schema, f"{path}: supports_json without success schema")
            if schema in tested_schemas:
                continue
            self.assertIn(path, deferred, f"{path}: add a success-path test for schema {schema}")

    def test_human_and_json_failure_exit_codes_match(self) -> None:
        common = ["model", "list", "--server", "http://127.0.0.1:1", "--admin-token", "token", "--timeout", "300ms"]
        human = self.run_cli(common)
        encoded = self.run_cli([*common, "--json"])
        self.assertEqual(human.code, 4, human.diagnostic())
        self.assertEqual(encoded.code, human.code, encoded.diagnostic())
        self.assert_json_error(encoded, exit_code=4)
        self.assertIn("error:", human.stderr)
        self.assertEqual(human.stdout.strip(), "")
        self.assertEqual(json.loads(encoded.stdout), encoded.json())

    def test_long_running_and_non_json_commands_reject_json(self) -> None:
        selected = []
        for command in registry_commands():
            if command.get("role") == "group":
                continue
            if command.get("long_running") or not command.get("supports_json"):
                if command["path"] in {"setup", "doctor", "version", "help"}:
                    continue
                if command["path"] in {"up", "down", "logs", "ps", "stack", "stack up", "stack down", "stack ps", "stack logs"}:
                    selected.append(command["path"])
                elif command.get("long_running"):
                    selected.append(command["path"])
        for path in sorted(set(selected)):
            with self.subTest(path=path):
                result = self.run_cli(path.split() + ["--json"])
                self.assertEqual(result.code, 2, result.diagnostic())
                self.assertNotIn("usage", result.stdout.lower())
                self.assertTrue(result.stderr.strip(), result.diagnostic())
