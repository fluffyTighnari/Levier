from __future__ import annotations

import os
import tempfile
import unittest
from pathlib import Path
from unittest import mock

from levier_runtime.profile import (
    bound_runtime_token,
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
            with mock.patch.dict(os.environ, {"LEVIER_HOME": directory}, clear=True):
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


    def test_profile_token_is_bound_to_profile_grpc_target(self) -> None:
        from levier_runtime.config import ConfigError, load_runtime_config

        with tempfile.TemporaryDirectory() as directory:
            home = Path(directory)
            (home / "config.yaml").write_text(
                "server: http://127.0.0.1:3520/\n"
                "runtime_token: profile-runtime-secret\n",
                encoding="utf-8",
            )
            matching = {
                "LEVIER_HOME": directory,
                "LEVIER_MIDDLEWARE_ADDRESS": "localhost:3522",
            }
            config = load_runtime_config(environ=matching)
            self.assertEqual(config.middleware.address, "localhost:3522")
            self.assertEqual(config.middleware.auth_token, "profile-runtime-secret")

            changed = {
                "LEVIER_HOME": directory,
                "LEVIER_MIDDLEWARE_ADDRESS": "remote.example:3522",
            }
            with self.assertRaises(ConfigError):
                load_runtime_config(environ=changed)

            changed_with_env_token = {
                **changed,
                "LEVIER_RUNTIME_TOKEN": "env-runtime-secret",
            }
            config = load_runtime_config(environ=changed_with_env_token)
            self.assertEqual(config.middleware.auth_token, "env-runtime-secret")

    def test_default_middleware_address_env_and_final_fallback(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            env = {"LEVIER_HOME": directory}
            self.assertEqual(default_middleware_address(env), "127.0.0.1:3522")
            env["LEVIER_MIDDLEWARE_ADDRESS"] = "remote.example:3522"
            self.assertEqual(
                default_middleware_address(env),
                "remote.example:3522",
            )

    def test_bound_runtime_token_endpoint_matrix(self) -> None:
        profile = {
            "runtime_token": "secret",
            "middleware_address": "tcp://127.0.0.1:3522/",
        }
        self.assertEqual(bound_runtime_token("localhost:3522", profile=profile), "secret")
        self.assertEqual(bound_runtime_token("[::1]:3522", profile=profile), "secret")
        self.assertEqual(bound_runtime_token("127.0.0.1:3523", profile=profile), "")
        self.assertEqual(bound_runtime_token("remote.example:3522", profile=profile), "")
        self.assertEqual(
            bound_runtime_token("tcp://localhost:3522", profile=profile),
            "secret",
        )
        server_bound = {
            "runtime_token": "secret",
            "server": "http://127.0.0.1:3520",
        }
        self.assertEqual(bound_runtime_token("localhost:3522", profile=server_bound), "secret")
        self.assertEqual(bound_runtime_token("localhost:3523", profile=server_bound), "")
        malformed = {
            "runtime_token": "secret",
            "middleware_address": "grpc://host:notaport",
        }
        self.assertEqual(bound_runtime_token("host:3522", profile=malformed), "")
        self.assertEqual(bound_runtime_token("bad::address", profile=server_bound), "")


if __name__ == "__main__":
    unittest.main()
