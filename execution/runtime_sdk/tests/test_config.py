"""Runtime SDK configuration tests."""

from __future__ import annotations

import os
import tempfile
import unittest
from pathlib import Path
from unittest import mock

from levier_runtime.config import ConfigError, load_runtime_config

VALID = """
middleware:
  address: "127.0.0.1:3522"
  auth_token: "token"
runtime:
  name: "echo1"
  instance_id: "echo-local-1"
  type: "normal"
  max_concurrent_runs: 4
  labels:
    pool: "local"
logging:
  level: "debug"
"""


class ConfigTest(unittest.TestCase):
    def setUp(self) -> None:
        patcher = mock.patch.dict(os.environ, {}, clear=True)
        patcher.start()
        self.addCleanup(patcher.stop)

    def write(self, content: str) -> Path:
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        path = Path(directory.name) / "runtime.yaml"
        path.write_text(content, encoding="utf-8")
        return path

    def test_load_valid(self) -> None:
        config = load_runtime_config(self.write(VALID))
        self.assertEqual(config.runtime_name, "echo1")
        self.assertEqual(config.instance_id, "echo-local-1")
        self.assertEqual(config.middleware.auth_token, "token")
        self.assertEqual(config.max_concurrent_runs, 4)
        self.assertEqual(config.labels["pool"], "local")
        self.assertEqual(config.log_level, "debug")

    def test_capabilities_in_config_are_refused(self) -> None:
        # Capabilities are a property of the runtime code. A YAML line used to add
        # abilities the code could not retract, and a hand-written "session" with no
        # store produced a chat that silently forgot everything.
        with self.assertRaises(ConfigError) as raised:
            load_runtime_config(
                self.write(VALID.replace('  type: "normal"', '  capabilities: ["session"]'))
            )
        self.assertIn("runtime.capabilities is no longer read", str(raised.exception))

    def test_legacy_type_is_kept_but_grants_nothing(self) -> None:
        config = load_runtime_config(
            self.write(VALID.replace('type: "normal"', 'type: "longterm"'))
        )
        self.assertEqual(config.capabilities, {})
        self.assertEqual(config.runtime_type, "longterm")

    def test_unknown_runtime_type_is_rejected(self) -> None:
        with self.assertRaises(ConfigError):
            load_runtime_config(
                self.write(VALID.replace('type: "normal"', 'type: "nope"'))
            )

    def test_capabilities_cannot_come_from_env_either(self) -> None:
        with self.assertRaises(ConfigError):
            load_runtime_config(
                self.write(VALID),
                environ={"LEVIER_RUNTIME_CAPABILITIES": "runtime_tools,providers"},
            )
        with self.assertRaises(ConfigError):
            load_runtime_config(
                self.write(VALID),
                environ={"LEVIER_RUNTIME_CAPABILITIES": ""},
            )

    def test_env_overrides(self) -> None:
        config = load_runtime_config(
            self.write(VALID),
            environ={
                "LEVIER_RUNTIME_NAME": "react1",
                "LEVIER_RUNTIME_INSTANCE_ID": "react-local-1",
                "LEVIER_RUNTIME_TOKEN": "env-token",
                "LEVIER_RUNTIME_LABELS": "pool=test,region=cn",
            },
        )
        self.assertEqual(config.runtime_name, "react1")
        self.assertEqual(config.instance_id, "react-local-1")
        self.assertEqual(config.middleware.auth_token, "env-token")
        self.assertEqual(config.labels["region"], "cn")

    def test_session_store_path_comes_from_env(self) -> None:
        # The store lives outside the process: whoever starts the runtime hands it
        # a path through the environment, not through code baked into the image.
        config = load_runtime_config(
            self.write(VALID),
            environ={
                "LEVIER_SESSION_STORE": "file",
                "LEVIER_SESSION_PATH": "/sessions",
            },
        )
        self.assertEqual(config.session_store, "file")
        self.assertEqual(config.session_path, "/sessions")

    def test_relative_session_path_is_relative_to_config_file(self) -> None:
        content = VALID.replace(
            '  max_concurrent_runs: 4',
            '  max_concurrent_runs: 4\n  session:\n    store: file\n    path: sessions',
        )
        path = self.write(content)
        config = load_runtime_config(path)
        self.assertEqual(config.session_store, "file")
        self.assertEqual(config.session_path, str((path.parent / "sessions").resolve()))

    def test_env_session_path_is_not_rewritten(self) -> None:
        config = load_runtime_config(
            self.write(VALID),
            environ={
                "LEVIER_SESSION_STORE": "file",
                "LEVIER_SESSION_PATH": "relative-sessions",
            },
        )
        self.assertEqual(config.session_path, "relative-sessions")

    def test_sandbox_flag_defaults_off(self) -> None:
        config = load_runtime_config(self.write(VALID))
        self.assertFalse(config.sandbox_enabled)

    def test_sandbox_flag_from_yaml_and_env(self) -> None:
        yaml_config = VALID.replace(
            '  max_concurrent_runs: 4',
            '  sandbox:\n    enabled: true\n  max_concurrent_runs: 4',
        )
        self.assertTrue(load_runtime_config(self.write(yaml_config)).sandbox_enabled)

        # The sandbox launcher sets this env inside the container.
        config = load_runtime_config(
            self.write(VALID),
            environ={"LEVIER_RUNTIME_SANDBOX": "true"},
        )
        self.assertTrue(config.sandbox_enabled)
        overridden = load_runtime_config(
            self.write(yaml_config),
            environ={"LEVIER_RUNTIME_SANDBOX": "false"},
        )
        self.assertFalse(overridden.sandbox_enabled)

    def test_sandbox_section_must_be_a_mapping(self) -> None:
        with self.assertRaises(ConfigError):
            load_runtime_config(
                self.write(VALID.replace('  max_concurrent_runs: 4', '  sandbox: "yes"'))
            )

    def test_env_only_runtime_config(self) -> None:
        # A managed Runtime container starts with no runtime.yaml; the control
        # plane supplies the full configuration through LEVIER_RUNTIME_*.
        config = load_runtime_config(
            self.write(""),
            environ={
                "LEVIER_MIDDLEWARE_ADDRESS": "levier:3522",
                "LEVIER_RUNTIME_TOKEN": "runtime-token",
                "LEVIER_RUNTIME_NAME": "demo",
                "LEVIER_RUNTIME_INSTANCE_ID": "runtime-demo",
                "LEVIER_RUNTIME_MAX_CONCURRENT_RUNS": "2",
            },
        )
        self.assertEqual(config.middleware.address, "levier:3522")
        self.assertEqual(config.middleware.auth_token, "runtime-token")
        self.assertEqual(config.runtime_name, "demo")
        self.assertEqual(config.instance_id, "runtime-demo")
        self.assertEqual(config.max_concurrent_runs, 2)

    def test_relative_auth_token_file_resolves_from_config_dir(self) -> None:
        import os

        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        config_dir = Path(directory.name) / "cfg"
        config_dir.mkdir()
        (config_dir / "runtime.token").write_text("file-token\n", encoding="utf-8")
        config_path = config_dir / "runtime.yaml"
        config_path.write_text(
            'middleware:\n  address: "127.0.0.1:3522"\n  auth_token_file: "runtime.token"\n'
            'runtime:\n  name: "demo"\n  instance_id: "demo-1"\n',
            encoding="utf-8",
        )
        other = Path(directory.name) / "other"
        other.mkdir()
        previous = os.getcwd()
        os.chdir(other)
        try:
            config = load_runtime_config(config_path)
        finally:
            os.chdir(previous)
        self.assertEqual(config.middleware.auth_token, "file-token")
        self.assertEqual(
            Path(config.middleware.auth_token_file),
            (config_dir / "runtime.token").resolve(),
        )

    def test_tilde_config_path_expands(self) -> None:
        import os
        from unittest import mock

        with tempfile.TemporaryDirectory() as directory:
            home = Path(directory)
            config_dir = home / "cfg"
            config_dir.mkdir()
            (config_dir / "runtime.yaml").write_text(VALID, encoding="utf-8")
            with mock.patch.dict(
                os.environ,
                {"HOME": directory, "USERPROFILE": directory},
                clear=True,
            ):
                config = load_runtime_config("~/cfg/runtime.yaml")
            self.assertEqual(config.runtime_name, "echo1")

    def test_requires_instance_id(self) -> None:
        content = VALID.replace('  instance_id: "echo-local-1"\n', "")
        with self.assertRaises(ConfigError):
            load_runtime_config(self.write(content))

    def test_requires_token(self) -> None:
        content = VALID.replace('  auth_token: "token"\n', "")
        with self.assertRaises(ConfigError):
            load_runtime_config(self.write(content))

    def test_rejects_unknown_runtime_type(self) -> None:
        content = VALID.replace('type: "normal"', 'type: "vm"')
        with self.assertRaises(ConfigError):
            load_runtime_config(self.write(content))

    def test_rejects_unknown_yaml_fields(self) -> None:
        content = VALID.replace(
            '  max_concurrent_runs: 4',
            '  max_concurrent_runs: 4\n  bogus: true',
        )
        with self.assertRaises(ConfigError) as raised:
            load_runtime_config(self.write(content))
        self.assertIn("unknown runtime field", str(raised.exception))
        with self.assertRaises(ConfigError):
            load_runtime_config(
                self.write(VALID.replace('logging:', 'unexpected: true\nlogging:'))
            )

    def test_rejects_invalid_health_address_and_empty_middleware_address(self) -> None:
        with self.assertRaises(ConfigError):
            load_runtime_config(
                self.write(VALID.replace('  max_concurrent_runs: 4', '  max_concurrent_runs: 4\n  health_address: "bad"'))
            )
        with self.assertRaises(ConfigError):
            load_runtime_config(
                self.write(VALID.replace('address: "127.0.0.1:3522"', 'address: "   "'))
            )


if __name__ == "__main__":
    unittest.main()
