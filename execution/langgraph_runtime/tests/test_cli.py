"""Levier — LangGraph runtime CLI contract tests.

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

from levier_langgraph_runtime.__main__ import main, read_runtime_specs


def write_config(directory: str, body: str) -> str:
    path = Path(directory) / "runtime.yaml"
    path.write_text(body, encoding="utf-8")
    return str(path)


BASIC_CONFIG = """
middleware:
  address: "levier:3522"
  auth_token: "token-sentinel"
runtime:
  name: "lg1"
  instance_id: "daemon-lg-1"
  graph: "math:sqrt"
  final: "math:cos"
"""


class LangGraphCLITest(unittest.TestCase):
    def setUp(self) -> None:
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        patcher = mock.patch.dict(os.environ, {"LEVIER_HOME": directory.name}, clear=True)
        patcher.start()
        self.addCleanup(patcher.stop)

    def test_version_and_help_exit_zero(self) -> None:
        output = StringIO()
        with redirect_stdout(output):
            code = main(["--version"])
        self.assertEqual(code, 0)
        self.assertIn("levier_langgraph_runtime", output.getvalue())

        output = StringIO()
        with redirect_stdout(output):
            with self.assertRaises(SystemExit) as raised:
                main(["--help"])
        self.assertEqual(raised.exception.code, 0)
        text = output.getvalue()
        for flag in ("--config", "--check", "--print-config", "--version", "--log-level"):
            self.assertIn(flag, text)

    def test_check_valid_config(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            path = write_config(directory, BASIC_CONFIG)
            output = StringIO()
            with redirect_stdout(output):
                code = main(["--config", path, "--check"])
            self.assertEqual(code, 0)
            self.assertIn("runtime lg1 / daemon-lg-1", output.getvalue())

    def test_check_missing_graph_exits_2(self) -> None:
        body = BASIC_CONFIG.replace('  graph: "math:sqrt"\n', "").replace(
            '  final: "math:cos"\n', ""
        )
        with tempfile.TemporaryDirectory() as directory:
            path = write_config(directory, body)
            error = StringIO()
            with redirect_stderr(error):
                code = main(["--config", path, "--check"])
            self.assertEqual(code, 2)
            self.assertIn("runtime.graph is required", error.getvalue())

    def test_check_invalid_graph_and_final_specs_exit_2(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            path = write_config(directory, BASIC_CONFIG.replace("math:sqrt", "nocolon"))
            error = StringIO()
            with redirect_stderr(error):
                code = main(["--config", path, "--check"])
            self.assertEqual(code, 2)
            self.assertIn("runtime.graph must look like", error.getvalue())

            path = write_config(directory, BASIC_CONFIG.replace("math:cos", "alsobad"))
            error = StringIO()
            with redirect_stderr(error):
                code = main(["--config", path, "--check"])
            self.assertEqual(code, 2)
            self.assertIn("runtime.final must look like", error.getvalue())

    def test_check_missing_module_and_non_callable_exit_2(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            path = write_config(
                directory, BASIC_CONFIG.replace("math:sqrt", "definitely_missing_module:build")
            )
            error = StringIO()
            with redirect_stderr(error):
                code = main(["--config", path, "--check"])
            self.assertEqual(code, 2)
            self.assertIn("could not be imported", error.getvalue())

            path = write_config(directory, BASIC_CONFIG.replace("math:sqrt", "math:pi"))
            error = StringIO()
            with redirect_stderr(error):
                code = main(["--config", path, "--check"])
            self.assertEqual(code, 2)
            self.assertIn("does not name a callable", error.getvalue())

            path = write_config(directory, BASIC_CONFIG.replace("math:cos", "missing_final_module:final"))
            error = StringIO()
            with redirect_stderr(error):
                code = main(["--config", path, "--check"])
            self.assertEqual(code, 2)
            self.assertIn("runtime.final", error.getvalue())

    def test_missing_token_exits_3(self) -> None:
        body = BASIC_CONFIG.replace('  auth_token: "token-sentinel"\n', "")
        with tempfile.TemporaryDirectory() as directory:
            path = write_config(directory, body)
            error = StringIO()
            with redirect_stderr(error):
                code = main(["--config", path, "--check"])
            self.assertEqual(code, 3)
            self.assertIn("auth_token", error.getvalue())

    def test_missing_config_file_exits_2(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            error = StringIO()
            with redirect_stderr(error):
                code = main(["--config", str(Path(directory) / "missing.yaml"), "--check"])
            self.assertEqual(code, 2)
            self.assertIn("config error", error.getvalue())

    def test_print_config_redacts_token_and_shows_graph(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            path = write_config(directory, BASIC_CONFIG)
            output = StringIO()
            with redirect_stdout(output):
                code = main(["--config", path, "--print-config"])
            self.assertEqual(code, 0)
            text = output.getvalue()
            self.assertNotIn("token-sentinel", text)
            self.assertIn("middleware_auth_token: ***", text)
            self.assertIn("graph: math:sqrt", text)
            self.assertIn("final: math:cos", text)

    def test_read_runtime_specs_errors_are_config_errors(self) -> None:
        from levier_runtime import ConfigError

        with tempfile.TemporaryDirectory() as directory:
            missing = Path(directory) / "missing.yaml"
            with self.assertRaises(ConfigError):
                read_runtime_specs(missing)

    def test_default_example_config_is_packaged(self) -> None:
        import levier_langgraph_runtime.__main__ as entry

        package_example = Path(entry.__file__).with_name("langgraph.example.yaml")
        self.assertTrue(package_example.is_file())
        self.assertTrue(Path(entry._DEFAULT_CONFIG).is_file())
        self.assertIn("runtime:", package_example.read_text(encoding="utf-8"))


if __name__ == "__main__":
    unittest.main()
