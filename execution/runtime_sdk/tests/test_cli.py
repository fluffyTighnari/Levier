"""Levier — shared Runtime CLI shell tests.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

import os
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout
from io import StringIO
from pathlib import Path
from unittest import mock

from levier_runtime.cli import run_cli
from levier_runtime.config import ConfigError

VALID = """
middleware:
  address: "127.0.0.1:3522"
  auth_token: "token"
runtime:
  name: "demo"
  instance_id: "demo-1"
"""


async def _noop_serve(_runtime, _args) -> None:
    return None


class RuntimeCLITest(unittest.TestCase):
    def setUp(self) -> None:
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        patcher = mock.patch.dict(os.environ, {"LEVIER_HOME": directory.name}, clear=True)
        patcher.start()
        self.addCleanup(patcher.stop)

    def write(self, body: str) -> str:
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        path = Path(directory.name) / "runtime.yaml"
        path.write_text(body, encoding="utf-8")
        return str(path)

    def run_cli(self, *args: str, validate=None):
        output = StringIO()
        error = StringIO()
        with redirect_stdout(output), redirect_stderr(error):
            code = run_cli(
                prog="demo-runtime",
                version="1.2.3",
                default_config="runtime.yaml",
                serve=_noop_serve,
                validate=validate,
                argv=list(args),
            )
        return code, output.getvalue(), error.getvalue()

    def test_version_does_not_require_config(self) -> None:
        code, output, error = self.run_cli("--version")
        self.assertEqual(code, 0, error)
        self.assertIn("demo-runtime 1.2.3", output)

    def test_check_and_print_config(self) -> None:
        path = self.write(VALID)
        code, output, error = self.run_cli("--config", path, "--check")
        self.assertEqual(code, 0, error)
        self.assertIn("runtime demo / demo-1", output)

        code, output, error = self.run_cli("--config", path, "--print-config")
        self.assertEqual(code, 0, error)
        self.assertIn("middleware_auth_token: ***", output)
        self.assertNotIn("token\n", output.replace("token:", ""))

    def test_config_and_usage_errors_exit_2(self) -> None:
        code, _output, error = self.run_cli("--config", "/nonexistent/runtime.yaml", "--check")
        self.assertEqual(code, 2)
        self.assertIn("config error", error)

        code, _output, error = self.run_cli(
            "--config", "/tmp/credentials-missing.yaml", "--check"
        )
        self.assertEqual(code, 2)
        self.assertIn("config error", error)

        path = self.write(VALID.replace('  name: "demo"\n', ""))
        code, _output, error = self.run_cli("--config", path, "--check")
        self.assertEqual(code, 2)
        self.assertIn("config error", error)

    def test_missing_token_exits_3(self) -> None:
        body = VALID.replace('  address: "127.0.0.1:3522"\n', '  address: "levier:3522"\n').replace(
            '  auth_token: "token"\n', ""
        )
        path = self.write(body)
        code, _output, error = self.run_cli("--config", path, "--check")
        self.assertEqual(code, 3)
        self.assertIn("auth_token", error)

    def test_validate_hook_runs_for_check_and_maps_to_2(self) -> None:
        path = self.write(VALID)

        def reject(_runtime, _args) -> None:
            raise ConfigError("runtime.graph is required")

        code, _output, error = self.run_cli("--config", path, "--check", validate=reject)
        self.assertEqual(code, 2)
        self.assertIn("runtime.graph is required", error)

    def test_serve_connection_and_runtime_failures_exit_4_and_1(self) -> None:
        path = self.write(VALID)

        async def connection_failure(_runtime, _args) -> None:
            raise ConnectionError("refused")

        output = StringIO()
        error = StringIO()
        with redirect_stdout(output), redirect_stderr(error):
            code = run_cli(
                prog="demo-runtime",
                version="1.2.3",
                default_config="runtime.yaml",
                serve=connection_failure,
                argv=["--config", path],
            )
        self.assertEqual(code, 4)
        self.assertIn("upstream error", error.getvalue())

        async def runtime_failure(_runtime, _args) -> None:
            raise RuntimeError("boom")

        output = StringIO()
        error = StringIO()
        with redirect_stdout(output), redirect_stderr(error):
            code = run_cli(
                prog="demo-runtime",
                version="1.2.3",
                default_config="runtime.yaml",
                serve=runtime_failure,
                argv=["--config", path],
            )
        self.assertEqual(code, 1)
        self.assertIn("runtime error", error.getvalue())


if __name__ == "__main__":
    unittest.main()
