"""Import isolation tests.

Importing the SDK must not pull in PyYAML or grpcio: the config loader and the
gRPC transport import them lazily, so type-only and construction-only uses stay
cheap and do not fail when those packages are absent.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

import builtins
import unittest
from unittest.mock import patch

_BLOCKED = ("yaml", "grpc")


def _blocking_import(original, imported: list[str]):
    def guarded(name, *args, **kwargs):
        if name.split(".")[0] in _BLOCKED or name.endswith("runtime_pb2_grpc"):
            imported.append(name)
            raise AssertionError(f"eager import of {name}")
        return original(name, *args, **kwargs)

    return guarded


class LazyImportTest(unittest.TestCase):
    def test_importing_the_sdk_needs_neither_yaml_nor_grpc(self) -> None:
        imported: list[str] = []
        original = builtins.__import__
        with patch("builtins.__import__", new=_blocking_import(original, imported)):
            import importlib

            import levier_runtime
            import levier_runtime.channel.client
            import levier_runtime.config
            import levier_runtime.runtime

            importlib.reload(levier_runtime.config)
            importlib.reload(levier_runtime.channel.client)

        self.assertEqual(imported, [])

    def test_capability_labels_work_without_yaml_or_grpc(self) -> None:
        from levier_runtime.runtime import _capability_labels

        original = builtins.__import__
        with patch("builtins.__import__", new=_blocking_import(original, [])):
            labels = _capability_labels(["waiting"], {"session": "true"})

        self.assertEqual(
            labels, {"checkpoint": "true", "session": "true", "waiting": "true"}
        )

    def test_importing_the_sdk_does_not_load_the_mcp_client(self) -> None:
        # The base install must not carry the optional MCP client: a runtime
        # without MCP bindings never opens one. A subprocess keeps the answer
        # independent of what other tests already imported.
        import os
        import subprocess
        import sys

        script = (
            "import sys, levier_runtime;"
            "print(sorted(m for m in sys.modules if m.startswith('levier_runtime.mcp')))"
        )
        completed = subprocess.run(
            [sys.executable, "-c", script],
            capture_output=True,
            text=True,
            env=dict(os.environ),
            check=False,
        )
        self.assertEqual(completed.returncode, 0, completed.stderr)
        self.assertEqual(completed.stdout.strip(), "[]")


if __name__ == "__main__":
    unittest.main()
