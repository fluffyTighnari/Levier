"""Levier - compatibility binaries, wrappers and Python process CLI tests."""

from __future__ import annotations

import os
import secrets
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

from tests.functional.coverage import ENTRYPOINT_ASSETS
from tests.functional.fake_tools import fake_tool_binary, read_tool_records
from tests.functional.harness import FunctionalTestCase, ROOT

ENTRYPOINT_SECRET_ENV = {
    name: f"example-{name.lower().replace('_', '-')}-{secrets.token_hex(8)}"
    for name in (
        "LEVIER_ADMIN_TOKEN",
        "LEVIER_HTTP_ADMIN_TOKEN",
        "LEVIER_DAEMON_TOKEN",
        "LEVIER_RUNTIME_TOKEN",
        "LEVIER_RUNNER_TOKEN",
        "LEVIER_CONSOLE_TOKEN",
        "LEVIER_MODEL_API_KEY",
        "LEVIER_API_KEY",
    )
}

ENTRYPOINT_TESTS = {
    "cmd/migrate": ("tests.functional.test_entrypoints.CompatBinaryTest.test_compat_migrate_translation_help_and_missing_binary",),
    "cmd/mw-daemon-check": ("tests.functional.test_entrypoints.CompatBinaryTest.test_compat_mw_daemon_check_translation_and_help",),
    "start.sh": ("tests.functional.test_processes.WrapperProcessTest.test_start_sh_translation_verbose_exit_and_missing_binary",),
    "start.ps1": ("tests.functional.test_processes.WrapperProcessTest.test_start_ps1_translation_verbose_exit_and_dry_run",),
    "levier-echo-runtime": ("tests.functional.test_entrypoints.PythonEntrypointTest.test_echo_runtime_cli",),
    "levier-react-runtime": ("tests.functional.test_entrypoints.PythonEntrypointTest.test_react_runtime_cli",),
    "levier-mcp-runtime": ("tests.functional.test_entrypoints.PythonEntrypointTest.test_mcp_runtime_cli",),
    "python -m levier_langgraph_runtime": ("tests.functional.test_entrypoints.PythonEntrypointTest.test_langgraph_runtime_cli",),
    "levier_app.run_cli": ("tests.functional.test_entrypoints.PythonEntrypointTest.test_app_cli_process",),
}

def _assert_no_entrypoint_leak(test_case, result, *extra: str) -> None:
    result.assert_no_leak(*ENTRYPOINT_SECRET_ENV.values(), *extra)


def entrypoint_assets() -> dict[str, str]:
    return ENTRYPOINT_ASSETS

class EntrypointCoverageTest(FunctionalTestCase):
    def test_registry_entrypoints_are_mapped_and_assets_exist(self) -> None:
        from tests.functional.harness import command_registry

        names = {entry["name"] for entry in command_registry().get("entrypoints", [])}
        self.assertEqual(set(ENTRYPOINT_TESTS), names)
        self.assertEqual(set(entrypoint_assets()), names)
        for name, relative in entrypoint_assets().items():
            self.assertTrue((ROOT / relative).is_file(), f"{name}: missing {relative}")
        for name, tests in ENTRYPOINT_TESTS.items():
            self.assertTrue(tests, f"{name}: no test mapping")
            for dotted in tests:
                import importlib

                parts = dotted.split(".")
                resolved = None
                for cut in range(len(parts) - 1, 0, -1):
                    try:
                        target = importlib.import_module(".".join(parts[:cut]))
                    except ModuleNotFoundError:
                        continue
                    try:
                        for part in parts[cut:]:
                            target = getattr(target, part)
                    except AttributeError:
                        continue
                    resolved = target
                    break
                self.assertIsNotNone(resolved, f"{name}: missing test {dotted}")


class CompatBinaryTest(FunctionalTestCase):
    @classmethod
    def setUpClass(cls) -> None:
        super().setUpClass()
        cls._build_dir = tempfile.TemporaryDirectory(prefix="levier-compat-bin-")
        cls.build_dir = Path(cls._build_dir.name)
        go = shutil.which("go")
        if not go:
            raise RuntimeError("go is required to build compatibility binaries")
        suffix = ".exe" if os.name == "nt" else ""
        cls.migrate = cls.build_dir / f"migrate{suffix}"
        cls.daemon_check = cls.build_dir / f"mw-daemon-check{suffix}"
        for output, package in (
            (cls.migrate, "./cmd/migrate"),
            (cls.daemon_check, "./cmd/mw-daemon-check"),
        ):
            completed = subprocess.run(
                [go, "build", "-o", str(output), package],
                cwd=str(ROOT),
                capture_output=True,
                text=True,
                check=False,
            )
            if completed.returncode != 0:
                raise RuntimeError(f"build {package} failed: {completed.stderr}")

    @classmethod
    def tearDownClass(cls) -> None:
        cls._build_dir.cleanup()
        super().tearDownClass()

    def test_compat_migrate_translation_help_and_missing_binary(self) -> None:
        record = self.root / "migrate.jsonl"
        result = self.run_command(
            [self.migrate, "-config", "levier.yaml", "--json"],
            env={"LEVIER_BINARY": str(fake_tool_binary()), "FAKE_TOOL_RECORD": str(record)},
        )
        self.assertEqual(result.code, 0, result.diagnostic())
        self.assertEqual(
            read_tool_records(record)[-1]["args"],
            ["admin", "migrate", "up", "--config", "levier.yaml", "--json"],
        )

        real = self.run_command(
            [self.migrate, "--help"],
            env={"LEVIER_BINARY": str(self.bin_path)},
        )
        self.assertEqual(real.code, 0, real.diagnostic())
        self.assertIn("usage: levier admin migrate up", real.stdout)

        empty = self.root / "compat-empty-path"
        empty.mkdir()
        missing = self.run_command(
            [self.migrate, "--help"],
            env={"LEVIER_BINARY": None, "PATH": str(empty)},
        )
        self.assertEqual(missing.code, 1, missing.diagnostic())
        self.assertIn("levier binary not found", missing.stderr)
        self.assertIn("LEVIER_BINARY", missing.stderr)

        forwarded = self.run_command(
            [self.migrate, "--help"],
            env={"LEVIER_BINARY": str(fake_tool_binary()), "FAKE_TOOL_EXIT": "7"},
        )
        self.assertEqual(forwarded.code, 7, forwarded.diagnostic())

    def test_compat_mw_daemon_check_translation_and_help(self) -> None:
        record = self.root / "daemon.jsonl"
        result = self.run_command(
            [
                self.daemon_check,
                "--http", "http://127.0.0.1:3520",
                "--grpc", "127.0.0.1:3522",
                "--daemon-id", "daemon-1",
                "--token", "daemon-token",
                "--admin-token", "admin-token",
                "--runtime", "echo1",
                "--timeout", "2s",
                "--json",
            ],
            env={"LEVIER_BINARY": str(fake_tool_binary()), "FAKE_TOOL_RECORD": str(record)},
        )
        self.assertEqual(result.code, 0, result.diagnostic())
        self.assertEqual(
            read_tool_records(record)[-1]["args"],
            [
                "admin", "daemon", "check",
                "--server", "http://127.0.0.1:3520",
                "--grpc", "127.0.0.1:3522",
                "--daemon-id", "daemon-1",
                "--token", "daemon-token",
                "--admin-token", "admin-token",
                "--runtime", "echo1",
                "--timeout", "2s",
                "--json",
            ],
        )

        record.unlink()
        equals_http = self.run_command(
            [self.daemon_check, "--http=http://127.0.0.1:3520", "--json"],
            env={"LEVIER_BINARY": str(fake_tool_binary()), "FAKE_TOOL_RECORD": str(record)},
        )
        self.assertEqual(equals_http.code, 0, equals_http.diagnostic())
        self.assertEqual(
            read_tool_records(record)[-1]["args"],
            ["admin", "daemon", "check", "--server=http://127.0.0.1:3520", "--json"],
        )

        real = self.run_command(
            [self.daemon_check, "--help"],
            env={"LEVIER_BINARY": str(self.bin_path)},
        )
        self.assertEqual(real.code, 0, real.diagnostic())
        self.assertIn("usage: levier admin daemon check", real.stdout)

        empty = self.root / "daemon-empty-path"
        empty.mkdir()
        missing = self.run_command(
            [self.daemon_check, "--help"],
            env={"LEVIER_BINARY": None, "PATH": str(empty)},
        )
        self.assertEqual(missing.code, 1, missing.diagnostic())
        self.assertIn("levier binary not found", missing.stderr)
        self.assertIn("LEVIER_BINARY", missing.stderr)

        forwarded = self.run_command(
            [self.daemon_check, "--help"],
            env={"LEVIER_BINARY": str(fake_tool_binary()), "FAKE_TOOL_EXIT": "9"},
        )
        self.assertEqual(forwarded.code, 9, forwarded.diagnostic())


class PythonEntrypointTest(FunctionalTestCase):
    def _candidate_python(self) -> list[str]:
        candidates: list[str] = []
        if os.environ.get("LEVIER_FUNCTIONAL_PYTHON"):
            candidates.append(os.environ["LEVIER_FUNCTIONAL_PYTHON"])
        candidates.append(sys.executable)
        candidates.extend([shutil.which("python3") or "", shutil.which("python") or ""])
        for relative in (
            "execution/react_runtime/.venv/Scripts/python.exe",
            "execution/react_runtime/.venv/bin/python",
            "execution/mcp_runtime/.venv/Scripts/python.exe",
            "execution/mcp_runtime/.venv/bin/python",
            "execution/runtime_sdk/.venv/Scripts/python.exe",
            "execution/runtime_sdk/.venv/bin/python",
        ):
            candidate = ROOT / relative
            if candidate.is_file():
                candidates.append(str(candidate))
        result: list[str] = []
        for item in candidates:
            if item and item not in result:
                result.append(item)
        return result

    def _secret(self, label: str) -> str:
        value = f"example-{label}-{secrets.token_hex(8)}"
        self.register_secret(value)
        return value

    def _python_for(self, module: str, paths: list[str]) -> tuple[str, dict[str, str]]:
        pythonpath = os.pathsep.join(str(ROOT / item) for item in paths)
        if module == "levier_app":
            probe = ["-c", "import levier_app.cli"]
        else:
            probe = ["-m", module, "--version"]
        errors: list[str] = []
        for candidate in self._candidate_python():
            env = self.env({"PYTHONPATH": pythonpath})
            check = subprocess.run(
                [candidate, *probe],
                cwd=str(ROOT),
                env=env,
                capture_output=True,
                text=True,
                timeout=15,
                check=False,
            )
            if check.returncode == 0:
                return candidate, env
            tail = (check.stderr or check.stdout).strip().splitlines()
            errors.append(f"{candidate}: {tail[-1] if tail else 'exit ' + str(check.returncode)}")
        self.skipTest(
            f"Python package {module} is not runnable in any runner interpreter "
            f"(install runtime/App SDK packages; CI python job does this); attempts: {errors[-2:]}"
        )

    def _run_python_module(
        self,
        module: str,
        paths: list[str],
        args: list[str],
        *,
        env_overrides: dict[str, str | None] | None = None,
    ):
        python, _ = self._python_for(module, paths)
        pythonpath = os.pathsep.join(str(ROOT / item) for item in paths)
        env = {"PYTHONPATH": pythonpath}
        if env_overrides:
            env.update(env_overrides)
        return self.run_command([python, "-m", module, *args], env=env, timeout=30)

    def _write_runtime_config(self, name: str = "runtime.yaml", *, token: str | None = None) -> Path:
        path = self.root / name
        lines = [
            "middleware:",
            '  address: "127.0.0.1:3522"',
        ]
        if token is not None:
            lines.append(f'  auth_token: "{token}"')
        lines += [
            "runtime:",
            '  name: "echo1"',
            '  instance_id: "echo-local-1"',
            '  type: "normal"',
            "  max_concurrent_runs: 4",
            "logging:",
            '  level: "info"',
        ]
        path.write_text("\n".join(lines) + "\n", encoding="utf-8")
        return path

    def test_echo_runtime_cli(self) -> None:
        paths = ["execution/runtime_sdk/src", "execution/echo_runtime/src"]
        version = self._run_python_module("levier_echo_runtime", paths, ["--version"], env_overrides=ENTRYPOINT_SECRET_ENV)
        _assert_no_entrypoint_leak(self, version)
        self.assertEqual(version.code, 0, version.diagnostic())
        self.assertIn("levier-echo-runtime", version.stdout)
        help_result = self._run_python_module("levier_echo_runtime", paths, ["--help"], env_overrides=ENTRYPOINT_SECRET_ENV)
        _assert_no_entrypoint_leak(self, help_result)
        self.assertEqual(help_result.code, 0, help_result.diagnostic())
        for flag in ("--config", "--check", "--print-config", "--version", "--log-level"):
            self.assertIn(flag, help_result.stdout)

        token = self._secret("echo")
        config = self._write_runtime_config(token=token)
        check = self._run_python_module("levier_echo_runtime", paths, ["--config", str(config), "--check"], env_overrides=ENTRYPOINT_SECRET_ENV)
        self.assertEqual(check.code, 0, check.diagnostic())
        self.assertIn("runtime echo1 / echo-local-1", check.stdout)
        printed = self._run_python_module("levier_echo_runtime", paths, ["--config", str(config), "--print-config"], env_overrides=ENTRYPOINT_SECRET_ENV)
        self.assertEqual(printed.code, 0, printed.diagnostic())
        _assert_no_entrypoint_leak(self, printed, token)
        self.assertIn("middleware_auth_token: ***", printed.stdout)

        missing = self._run_python_module("levier_echo_runtime", paths, ["--config", str(self.root / "missing.yaml"), "--check"], env_overrides=ENTRYPOINT_SECRET_ENV)
        self.assertEqual(missing.code, 2, missing.diagnostic())
        _assert_no_entrypoint_leak(self, missing)
        no_token = self._write_runtime_config("no-token.yaml", token=None)
        missing_token = self._run_python_module("levier_echo_runtime", paths, ["--config", str(no_token), "--check"])
        self.assertEqual(missing_token.code, 3, missing_token.diagnostic())

    def test_react_runtime_cli(self) -> None:
        paths = ["execution/runtime_sdk/src", "execution/agent_core/src", "execution/react_runtime/src"]
        version = self._run_python_module("levier_react_runtime", paths, ["--version"], env_overrides=ENTRYPOINT_SECRET_ENV)
        _assert_no_entrypoint_leak(self, version)
        self.assertEqual(version.code, 0, version.diagnostic())
        self.assertIn("levier-react-runtime", version.stdout)
        help_result = self._run_python_module("levier_react_runtime", paths, ["--help"], env_overrides=ENTRYPOINT_SECRET_ENV)
        _assert_no_entrypoint_leak(self, help_result)
        self.assertEqual(help_result.code, 0, help_result.diagnostic())
        self.assertIn("--print-config", help_result.stdout)
        token = self._secret("react")
        config = self._write_runtime_config(token=token)
        check = self._run_python_module("levier_react_runtime", paths, ["--config", str(config), "--check"], env_overrides=ENTRYPOINT_SECRET_ENV)
        self.assertEqual(check.code, 0, check.diagnostic())
        printed = self._run_python_module("levier_react_runtime", paths, ["--config", str(config), "--print-config"], env_overrides=ENTRYPOINT_SECRET_ENV)
        self.assertEqual(printed.code, 0, printed.diagnostic())
        _assert_no_entrypoint_leak(self, printed, token)
        missing = self._run_python_module("levier_react_runtime", paths, ["--config", str(self.root / "missing.yaml"), "--check"], env_overrides=ENTRYPOINT_SECRET_ENV)
        self.assertEqual(missing.code, 2, missing.diagnostic())
        _assert_no_entrypoint_leak(self, missing)

    def test_langgraph_runtime_cli(self) -> None:
        paths = ["execution/runtime_sdk/src", "execution/langgraph_runtime/src"]
        version = self._run_python_module("levier_langgraph_runtime", paths, ["--version"], env_overrides=ENTRYPOINT_SECRET_ENV)
        _assert_no_entrypoint_leak(self, version)
        self.assertEqual(version.code, 0, version.diagnostic())
        self.assertIn("levier_langgraph_runtime", version.stdout)
        help_result = self._run_python_module("levier_langgraph_runtime", paths, ["--help"], env_overrides=ENTRYPOINT_SECRET_ENV)
        _assert_no_entrypoint_leak(self, help_result)
        self.assertEqual(help_result.code, 0, help_result.diagnostic())
        for flag in ("--config", "--check", "--print-config", "--version", "--log-level"):
            self.assertIn(flag, help_result.stdout)

        token = self._secret("langgraph")
        config = self.root / "langgraph.yaml"
        config.write_text(
            "middleware:\n"
            '  address: "127.0.0.1:3522"\n'
            f'  auth_token: "{token}"\n'
            "runtime:\n"
            '  name: "lg1"\n'
            '  instance_id: "daemon-lg-1"\n'
            '  graph: "math:sqrt"\n'
            '  final: "math:cos"\n'
            "logging:\n"
            '  level: "info"\n',
            encoding="utf-8",
        )
        check = self._run_python_module("levier_langgraph_runtime", paths, ["--config", str(config), "--check"], env_overrides=ENTRYPOINT_SECRET_ENV)
        self.assertEqual(check.code, 0, check.diagnostic())
        self.assertIn("runtime lg1 / daemon-lg-1", check.stdout)
        printed = self._run_python_module("levier_langgraph_runtime", paths, ["--config", str(config), "--print-config"], env_overrides=ENTRYPOINT_SECRET_ENV)
        self.assertEqual(printed.code, 0, printed.diagnostic())
        _assert_no_entrypoint_leak(self, printed, token)
        self.assertIn("middleware_auth_token: ***", printed.stdout)

        invalid = self.root / "langgraph-bad.yaml"
        invalid.write_text(config.read_text(encoding="utf-8").replace("math:sqrt", "nocolon"), encoding="utf-8")
        bad = self._run_python_module("levier_langgraph_runtime", paths, ["--config", str(invalid), "--check"], env_overrides=ENTRYPOINT_SECRET_ENV)
        self.assertEqual(bad.code, 2, bad.diagnostic())
        _assert_no_entrypoint_leak(self, bad)
        missing = self._run_python_module("levier_langgraph_runtime", paths, ["--config", str(self.root / "missing.yaml"), "--check"], env_overrides=ENTRYPOINT_SECRET_ENV)
        self.assertEqual(missing.code, 2, missing.diagnostic())
        _assert_no_entrypoint_leak(self, missing)

    def test_mcp_runtime_cli(self) -> None:
        paths = ["execution/mcp_runtime/src"]
        version = self._run_python_module("levier_mcp_runtime", paths, ["--version"], env_overrides=ENTRYPOINT_SECRET_ENV)
        _assert_no_entrypoint_leak(self, version)
        self.assertEqual(version.code, 0, version.diagnostic())
        self.assertIn("levier-mcp-runtime", version.stdout)
        help_result = self._run_python_module("levier_mcp_runtime", paths, ["--help"], env_overrides=ENTRYPOINT_SECRET_ENV)
        _assert_no_entrypoint_leak(self, help_result)
        self.assertEqual(help_result.code, 0, help_result.diagnostic())
        for flag in ("--socket", "--addr", "--stdio", "--secrets-file", "--log-level", "--version"):
            self.assertIn(flag, help_result.stdout)
        conflict = self._run_python_module(
            "levier_mcp_runtime", paths, ["--stdio", "--socket", "/tmp/x.sock"], env_overrides=ENTRYPOINT_SECRET_ENV
        )
        self.assertEqual(conflict.code, 2, conflict.diagnostic())
        _assert_no_entrypoint_leak(self, conflict)
        missing_secrets = self._run_python_module(
            "levier_mcp_runtime",
            paths,
            ["--stdio", "--secrets-file", str(self.root / "missing-secrets.json")],
            env_overrides=ENTRYPOINT_SECRET_ENV,
        )
        self.assertEqual(missing_secrets.code, 3, missing_secrets.diagnostic())
        _assert_no_entrypoint_leak(self, missing_secrets)

    def test_app_cli_process(self) -> None:
        script = self.work / "app_cli.py"
        script.write_text(
            "import sys\n"
            "from levier_app.cli import run_app\n"
            "raise SystemExit(run_app(argv=sys.argv[1:], prog='levier-app'))\n",
            encoding="utf-8",
        )
        python, _ = self._python_for("levier_app", ["sdk/python/src"])
        pythonpath = str(ROOT / "sdk/python/src")
        base_env = {"PYTHONPATH": pythonpath, **ENTRYPOINT_SECRET_ENV}
        version = self.run_command([python, str(script), "--version"], env=base_env)
        self.assertEqual(version.code, 0, version.diagnostic())
        self.assertIn("levier-app", version.stdout)
        _assert_no_entrypoint_leak(self, version)
        help_result = self.run_command([python, str(script), "--help"], env=base_env)
        self.assertEqual(help_result.code, 0, help_result.diagnostic())
        for flag in ("--credentials", "--server", "--mcp-ref", "--max-calls", "--log-level", "--version"):
            self.assertIn(flag, help_result.stdout)
        missing = self.run_command([python, str(script)], env=base_env, cwd=self.work)
        self.assertEqual(missing.code, 3, missing.diagnostic())
        self.assertIn("credentials error", missing.stderr)
        _assert_no_entrypoint_leak(self, missing)
        usage = self.run_command([python, str(script), "--definitely-unknown"], env=base_env, cwd=self.work)
        self.assertEqual(usage.code, 2, usage.diagnostic())
        self.assertIn("usage:", usage.stderr.lower())
        _assert_no_entrypoint_leak(self, usage)
