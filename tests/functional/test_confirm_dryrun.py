"""Levier - confirmation, TTY, destructive and dry-run functional tests."""

from __future__ import annotations

import os
import shutil
import sys
from pathlib import Path

from tests.functional.fake_control_plane import (
    FakeControlPlane,
    Response,
    json_response,
    run_view,
)
from tests.functional.fake_tools import install_fake_tool, prepend_path, read_tool_records
from tests.functional.harness import FunctionalTestCase, registry_commands


COVERED_DESTRUCTIVE_PATHS = {
    "down",
    "runner service uninstall",
    "setup",
    "init",
    "model remove",
    "model delete",
    "run cancel",
    "runtime init",
    "mcp remove",
    "mcp delete",
    "app init",
    "app rotate-key",
    "admin ops runs cancel",
    "admin maintenance prune",
    "stack",
    "stack down",
}


class ConfirmationTest(FunctionalTestCase):
    def setUp(self) -> None:
        super().setUp()
        self.safe_bin = self.root / "safe-tools"
        for tool in ("docker", "systemctl", "sc", "launchctl"):
            install_fake_tool(self.safe_bin, tool)
        self.base_env = prepend_path(self.base_env, self.safe_bin)
        self.compose = self.write_compose_file(self.work / "docker-compose.yml")
        self.credentials = self.write_credentials(self.credentials_path("demo.json"))
        self.runner_config = self.work / "runner.yaml"
        self.runner_config.write_text(
            "runner_id: test-runner\n"
            "server: http://127.0.0.1:3520\n"
            "specs:\n"
            "  - name: demo\n"
            "    kind: process\n"
            "    command: [\"echo\", \"hi\"]\n"
            "    cwd: .\n",
            encoding="utf-8",
        )

    @staticmethod
    def _snapshot(directory: Path) -> dict[str, bytes]:
        if not directory.exists():
            return {}
        return {
            path.relative_to(directory).as_posix(): path.read_bytes()
            for path in sorted(directory.rglob("*"))
            if path.is_file()
        }

    def test_non_tty_and_json_destructive_commands_exit_five(self) -> None:
        credential_target = self.root / "app-init-credentials.json"
        runtime_target = self.work / "runtime.py"
        cases = [
            (["down", "--volumes", "--file", str(self.compose)], None, "human"),
            (["stack", "down", "--volumes", "--file", str(self.compose)], None, "human"),
            (["runner", "service", "uninstall", "--name", "levier-test"], None, "human"),
            (["runtime", "init", "--file", str(runtime_target), "--force"], None, "human"),
            ([
                "app", "init", "--name", "demo", "--credentials-out", str(credential_target),
                "--server", "http://127.0.0.1:1", "--admin-token", "token", "--rotate", "--json",
            ], None, "json"),
            ([
                "app", "init", "--name", "demo", "--credentials-out", str(credential_target),
                "--server", "http://127.0.0.1:1", "--admin-token", "token", "--force", "--json",
            ], None, "json"),
            ([
                "app", "rotate-key", "--credentials", str(self.credentials),
                "--server", "http://127.0.0.1:1", "--admin-token", "token", "--json",
            ], None, "json"),
            ([
                "init", "--name", "demo", "--credentials-out", str(self.root / "init-creds.json"),
                "--server", "http://127.0.0.1:1", "--admin-token", "token", "--rotate", "--json",
            ], None, "json"),
            ([
                "init", "--name", "demo", "--credentials-out", str(self.root / "init-creds.json"),
                "--server", "http://127.0.0.1:1", "--admin-token", "token", "--force", "--json",
            ], None, "json"),
            ([
                "setup", "--reset", "--server", "http://127.0.0.1:3520", "--json",
            ], None, "json"),
            ([
                "model", "remove", "--name", "demo", "--server", "http://127.0.0.1:1",
                "--admin-token", "token", "--json",
            ], None, "json"),
            ([
                "model", "delete", "--name", "demo", "--server", "http://127.0.0.1:1",
                "--admin-token", "token", "--json",
            ], None, "json"),
            ([
                "mcp", "remove", "--name", "demo", "--server", "http://127.0.0.1:1",
                "--admin-token", "token", "--json",
            ], None, "json"),
            ([
                "mcp", "delete", "--name", "demo", "--server", "http://127.0.0.1:1",
                "--admin-token", "token", "--json",
            ], None, "json"),
        ]
        work_before = self._snapshot(self.work)
        for args, stdin, mode in cases:
            with self.subTest(args=args):
                result = self.run_cli(args, stdin=stdin)
                self.assertEqual(result.code, 5, result.diagnostic())
                if mode == "json":
                    self.assert_json_error(result, exit_code=5, code="CONFIRMATION_REQUIRED")
                else:
                    self.assertIn("CONFIRMATION_REQUIRED", result.stderr)
                self.assertFalse(credential_target.exists(), "confirmation refusal wrote credentials")
                self.assertFalse((self.root / "init-creds.json").exists(), "init refusal wrote credentials")
                self.assertFalse(runtime_target.exists(), "confirmation refusal wrote runtime.py")
                self.assertEqual(self._snapshot(self.work), work_before)

    def test_yes_confirmation_allows_action_or_reaches_business_validation(self) -> None:
        runtime_target = self.work / "runtime.py"
        result = self.run_cli(["runtime", "init", "--file", str(runtime_target), "--force", "--yes"])
        self.assertEqual(result.code, 0, result.diagnostic())
        self.assertTrue(runtime_target.is_file())

        # With --yes the action is allowed and reaches the server; a fake server
        # proves the destructive DELETE happens.
        with FakeControlPlane() as plane:
            plane.add_route("DELETE", "/admin/model-providers/demo", Response(status=200, body=None))
            result = self.run_cli([
                "model", "remove",
                "--name", "demo",
                "--server", plane.url,
                "--admin-token", "token",
                "--yes",
                "--json",
            ])
            self.assertEqual(result.code, 0, result.diagnostic())
            self.assertEqual(len(plane.requests_for("DELETE", "/admin/model-providers/demo")), 1)

        # down --volumes --yes runs compose with --volumes using a fake docker.
        fake_bin = self.root / "fake-docker"
        install_fake_tool(fake_bin, "docker")
        record = self.root / "docker-records.jsonl"
        env = prepend_path(self.env(), fake_bin)
        result = self.run_command(
            [self.bin_path, "down", "--volumes", "--yes", "--file", str(self.compose)],
            base_env=env,
            env={"FAKE_TOOL_RECORD": str(record)},
            merge_env=False,
        )
        self.assertEqual(result.code, 0, result.diagnostic())
        records = read_tool_records(record)
        self.assertTrue(records, "down --volumes --yes did not invoke docker compose")
        self.assertEqual(records[-1]["args"][0], "compose")
        self.assertIn("down", records[-1]["args"])
        self.assertIn("--volumes", records[-1]["args"])

    def test_dry_run_is_zero_side_effect_and_conflicts_with_yes(self) -> None:
        work_before = self._snapshot(self.work)
        home_before = self._snapshot(self.home)
        credentials_path = self.root / "dry-run-credentials.json"
        result = self.run_cli([
            "app", "init",
            "--name", "demo",
            "--credentials-out", str(credentials_path),
            "--dry-run",
            "--json",
        ])
        payload = self.assert_json_success(result)
        self.assertFalse(credentials_path.exists(), "app init --dry-run wrote credentials")
        self.assertEqual(payload["credentials"], str(credentials_path.resolve()) if sys.platform == "win32" else str(credentials_path))

        up = self.run_cli(["up", "--dry-run", "--file", str(self.compose)])
        self.assertEqual(up.code, 0, up.diagnostic())
        self.assertIn("docker compose", up.stdout)
        self.assertFalse((self.work / ".env").exists(), "up --dry-run wrote .env")
        self.assertFalse((self.work / "data").exists(), "up --dry-run wrote data/")

        fake_bin = self.root / "fake-docker"
        install_fake_tool(fake_bin, "docker")
        record = self.root / "docker-records.jsonl"
        env = prepend_path(self.env(), fake_bin)
        for args in (
            ["down", "--dry-run", "--file", str(self.compose)],
            ["logs", "--dry-run", "--file", str(self.compose)],
            ["ps", "--dry-run", "--file", str(self.compose)],
            ["stack", "down", "--dry-run", "--file", str(self.compose)],
        ):
            result = self.run_command(
                [self.bin_path, *args],
                base_env=env,
                env={"FAKE_TOOL_RECORD": str(record)},
                merge_env=False,
            )
            self.assertEqual(result.code, 0, result.diagnostic())
            self.assertIn("docker compose", result.stdout)
        self.assertEqual(read_tool_records(record), [], "dry-run invoked docker")
        self.assertEqual(self._snapshot(self.work), work_before)
        self.assertEqual(self._snapshot(self.home), home_before)

        for command in registry_commands():
            if not (command.get("supports_dry_run") and command.get("supports_yes")):
                continue
            path = command["path"]
            if path == "stack":
                continue  # top-level compatibility dispatcher; stack down covers the flags
            if not command.get("flags"):
                continue
            args = path.split() + ["--dry-run", "--yes"]
            if "app init" in path:
                args += ["--name", "demo", "--credentials-out", str(credentials_path)]
            if path.startswith("stack ") or path in {"down", "logs", "ps"}:
                args += ["--file", str(self.compose)]
            with self.subTest(conflict=path):
                result = self.run_cli(args)
                self.assertEqual(result.code, 2, result.diagnostic())

    def test_run_cancel_and_admin_ops_runs_cancel_confirmation(self) -> None:
        with FakeControlPlane() as plane:
            plane.add_json("GET", "/api/v1/runs/run_1", run_view("run_1", "queued"))
            plane.add_json("POST", "/api/v1/runs/run_1/cancel", {"run_id": "run_1", "status": "cancelled"})
            args = [
                "run", "cancel", "run_1",
                "--credentials", str(self.credentials),
                "--server", plane.url,
                "--json",
            ]
            denied = self.run_cli(args)
            self.assert_json_error(denied, exit_code=5, code="CONFIRMATION_REQUIRED")
            self.assertFalse(plane.requests_for("POST", "/api/v1/runs/run_1/cancel"))
            accepted = self.run_cli([*args, "--yes"])
            self.assert_json_success(accepted)
            self.assertEqual(len(plane.requests_for("POST", "/api/v1/runs/run_1/cancel")), 1)

        with FakeControlPlane() as plane:
            plane.add_json("GET", "/admin/runs/run_1", run_view("run_1", "queued"))
            plane.add_json("POST", "/admin/runs/run_1/cancel", {"run_id": "run_1", "status": "cancelled"})
            args = [
                "admin", "ops", "runs", "cancel",
                "--run-id", "run_1",
                "--server", plane.url,
                "--admin-token", "admin-token",
                "--json",
            ]
            denied = self.run_cli(args)
            self.assert_json_error(denied, exit_code=5, code="CONFIRMATION_REQUIRED")
            self.assertFalse(plane.requests_for("POST", "/admin/runs/run_1/cancel"))
            accepted = self.run_cli([*args, "--yes"])
            self.assert_json_success(accepted)
            self.assertEqual(len(plane.requests_for("POST", "/admin/runs/run_1/cancel")), 1)

    def test_destructive_registry_paths_are_covered_by_this_suite(self) -> None:
        destructive = {
            command["path"]
            for command in registry_commands()
            if command.get("destructive") != "never"
        }
        self.assertEqual(destructive, COVERED_DESTRUCTIVE_PATHS)

    def test_destructive_when_metadata_drives_trigger_flags(self) -> None:
        expected = {
            "down": {"--volumes"},
            "init": {"--force", "--rotate"},
            "runtime init": {"--force"},
            "setup": {"--reset"},
            "app init": {"--force", "--rotate"},
            "admin maintenance prune": {"--yes"},
            "stack": {"--volumes"},
            "stack down": {"--volumes"},
        }
        trigger_cases = {
            "down": lambda flags: ["down", *flags, "--file", str(self.compose)],
            "stack down": lambda flags: ["stack", "down", *flags, "--file", str(self.compose)],
            "setup": lambda flags: ["setup", "--server", "http://127.0.0.1:3520", *flags, "--json"],
            "init": lambda flags: [
                "init", "--name", "demo", "--credentials-out", str(self.root / "meta-init.json"),
                "--server", "http://127.0.0.1:1", "--admin-token", "token", *flags, "--json",
            ],
            "app init": lambda flags: [
                "app", "init", "--name", "demo", "--credentials-out", str(self.root / "meta-app-init.json"),
                "--server", "http://127.0.0.1:1", "--admin-token", "token", *flags, "--json",
            ],
            "runtime init": lambda flags: [
                "runtime", "init", "--file", str(self.work / "meta-runtime.py"), *flags,
            ],
        }
        for command in registry_commands():
            if command.get("destructive") == "never":
                continue
            clauses = command.get("destructive_when") or []
            flags = {
                condition["flag"]
                for clause in clauses
                for condition in clause.get("all") or []
                if condition.get("equals") is True
            }
            path = command["path"]
            if command.get("destructive") == "conditional":
                self.assertEqual(flags, expected[path], path)
            else:
                self.assertEqual(flags, set(), path)
            builder = trigger_cases.get(path)
            if builder is None:
                continue
            for clause in clauses or [{"all": []}]:
                clause_flags = [
                    condition["flag"]
                    for condition in clause.get("all") or []
                    if condition.get("equals") is True
                ]
                args = builder(clause_flags)
                result = self.run_cli(args)
                self.assertEqual(result.code, 5, result.diagnostic())
                self.assertIn("CONFIRMATION_REQUIRED", result.stdout + result.stderr)

    def test_maintenance_prune_special_modes(self) -> None:
        conflict = self.run_cli(["admin", "maintenance", "prune", "--dry-run", "--yes", "--json"])
        self.assert_json_error(conflict, exit_code=2, code="INVALID_ARGUMENT")

        missing = self.run_cli(["admin", "maintenance", "prune", "--config", str(self.root / "missing.yaml"), "--json"])
        self.assert_json_error(missing, exit_code=2, code="CONFIG_ERROR")
        self.assertNotIn("CONFIRMATION_REQUIRED", missing.stderr + missing.stdout)

        enabled = self.write_control_config(retention_enabled=True)
        plan = self.run_cli([
            "admin", "maintenance", "prune",
            "--config", str(enabled),
            "--json",
            "--timeout", "500ms",
        ], timeout=15)
        self.assertNotEqual(plan.code, 5, plan.diagnostic())
        self.assertNotIn("CONFIRMATION_REQUIRED", plan.stdout + plan.stderr)

        disabled = self.write_control_config(retention_enabled=False)
        refused = self.run_cli([
            "admin", "maintenance", "prune",
            "--config", str(disabled),
            "--yes",
            "--json",
        ])
        self.assert_json_error(refused, exit_code=5, code="PRECONDITION_FAILED")

    def test_piped_stdin_is_not_a_tty(self) -> None:
        result = self.run_cli(
            ["down", "--volumes", "--file", str(self.compose)],
            stdin="y\nyes\n",
        )
        self.assertEqual(result.code, 5, result.diagnostic())
        self.assertIn("CONFIRMATION_REQUIRED", result.stderr)


class TtyConfirmationTest(FunctionalTestCase):
    def setUp(self) -> None:
        super().setUp()
        if os.name == "nt":
            self.skipTest(
                "Windows ConPTY confirmation harness is not implemented; "
                "POSIX pty confirmation is required in Linux CI"
            )
        self.compose = self.write_compose_file(self.work / "docker-compose.yml")
        fake_bin = self.root / "fake-docker"
        install_fake_tool(fake_bin, "docker")
        self.env_with_tools = prepend_path(self.env(), fake_bin)

    def _run_tty(self, answer: bytes, record: Path):
        import pty
        import subprocess

        master, slave = pty.openpty()
        process = None
        try:
            process = subprocess.Popen(
                [str(self.bin_path), "down", "--volumes", "--file", str(self.compose)],
                cwd=str(self.work),
                env=self.env(env={"FAKE_TOOL_RECORD": str(record)}, base=self.env_with_tools),
                stdin=slave,
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
            )
            os.close(slave)
            slave = -1
            os.write(master, answer)
            try:
                stdout, stderr = process.communicate(timeout=15)
            except subprocess.TimeoutExpired:
                process.kill()
                stdout, stderr = process.communicate(timeout=5)
                raise AssertionError(
                    f"TTY command timed out; stdout={stdout.decode(errors='replace')} "
                    f"stderr={stderr.decode(errors='replace')}"
                )
            return (
                process.returncode,
                stdout.decode("utf-8", errors="replace"),
                stderr.decode("utf-8", errors="replace"),
            )
        finally:
            if process is not None and process.poll() is None:
                process.kill()
                try:
                    process.wait(timeout=5)
                except Exception:
                    pass
            if slave >= 0:
                os.close(slave)
            os.close(master)

    def test_tty_accept_and_decline(self) -> None:
        record = self.root / "docker-accept.jsonl"
        code, stdout, stderr = self._run_tty(b"y\n", record)
        self.assertEqual(code, 0, f"stdout={stdout}\nstderr={stderr}")
        self.assertIn("[y/N]", stderr)
        self.assertTrue(read_tool_records(record), "accepted confirmation did not run docker compose")

        record = self.root / "docker-decline.jsonl"
        code, stdout, stderr = self._run_tty(b"n\n", record)
        self.assertEqual(code, 5, f"stdout={stdout}\nstderr={stderr}")
        self.assertIn("[y/N]", stderr)
        self.assertIn("CONFIRMATION_REQUIRED", stderr)
        self.assertEqual(read_tool_records(record), [], "declined confirmation ran docker compose")
