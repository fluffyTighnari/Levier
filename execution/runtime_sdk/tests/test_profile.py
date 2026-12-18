from __future__ import annotations

import os
import tempfile
import unittest
from pathlib import Path
from unittest import mock

from levier_runtime.profile import (
    default_mcp_socket,
    default_middleware_address,
    default_runtime_config,
    profile_path,
)


class ProfileTest(unittest.TestCase):
    def test_profile_values_are_used_by_runtime_defaults(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            home = Path(directory)
            runtime_config = home / "runtime.yaml"
            (home / "config.yaml").write_text(
                "server: http://127.0.0.1:3520\n"
                f"runtime_config: {runtime_config}\n"
                f"mcp_socket: {home / 'mcp.sock'}\n",
                encoding="utf-8",
            )
            with mock.patch.dict(os.environ, {"LEVIER_HOME": directory}):
                self.assertEqual(profile_path(), home / "config.yaml")
                self.assertEqual(default_runtime_config(), str(runtime_config))
                self.assertEqual(default_mcp_socket(), str(home / "mcp.sock"))

    def test_profile_defaults_honor_explicit_environment(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            home = Path(directory)
            runtime_config = home / "runtime.yaml"
            runtime_config.write_text(
                "middleware:\n"
                '  address: "127.0.0.1:3522"\n'
                '  auth_token: "token"\n'
                "runtime:\n"
                '  name: "profile-runtime"\n'
                '  instance_id: "profile-1"\n',
                encoding="utf-8",
            )
            (home / "config.yaml").write_text(
                "server: http://127.0.0.1:3520\n"
                f"runtime_config: {runtime_config}\n"
                f"mcp_socket: {home / 'mcp.sock'}\n",
                encoding="utf-8",
            )
            env = {"LEVIER_HOME": directory}
            self.assertEqual(profile_path(env), home / "config.yaml")
            self.assertEqual(default_runtime_config(env), str(runtime_config))
            self.assertEqual(default_mcp_socket(env), str(home / "mcp.sock"))
            self.assertEqual(
                default_middleware_address(env),
                "127.0.0.1:3522",
            )
            from levier_runtime.config import load_runtime_config

            config = load_runtime_config(environ=env)
            self.assertEqual(config.runtime_name, "profile-runtime")
            self.assertEqual(config.instance_id, "profile-1")


if __name__ == "__main__":
    unittest.main()
