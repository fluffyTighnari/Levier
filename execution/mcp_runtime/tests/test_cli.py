"""Levier — MCP runtime CLI contract tests.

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

from levier_mcp_runtime.__main__ import build_parser, main

try:
    import mcp as _mcp  # noqa: F401

    HAS_MCP = True
except ImportError:  # pragma: no cover - optional dependency in lightweight envs
    HAS_MCP = False


class MCPCLITest(unittest.TestCase):
    def test_version_and_help_exit_zero_without_optional_dependencies(self) -> None:
        output = StringIO()
        with redirect_stdout(output):
            with self.assertRaises(SystemExit) as raised:
                main(["--version"])
        self.assertEqual(raised.exception.code, 0)
        self.assertIn("levier-mcp-runtime", output.getvalue())

        output = StringIO()
        with redirect_stdout(output):
            with self.assertRaises(SystemExit) as raised:
                main(["--help"])
        self.assertEqual(raised.exception.code, 0)
        self.assertIn("--secrets-file", output.getvalue())

    def test_stdio_conflicts_with_socket(self) -> None:
        error = StringIO()
        with redirect_stderr(error):
            with self.assertRaises(SystemExit) as raised:
                main(["--stdio", "--socket", "/tmp/test.sock"])
        self.assertEqual(raised.exception.code, 2)
        self.assertIn("--stdio", error.getvalue())

    def test_missing_secrets_file_exits_3(self) -> None:
        error = StringIO()
        with redirect_stderr(error):
            code = main(["--stdio", "--secrets-file", "/nonexistent/levier-secrets.json"])
        self.assertEqual(code, 3)
        self.assertIn("secrets file error", error.getvalue())

    def test_parser_defaults_none_for_endpoint_flags(self) -> None:
        args = build_parser().parse_args([])
        self.assertIsNone(args.socket)
        self.assertIsNone(args.addr)

    def test_profile_uses_shared_resolver_bom_quotes_and_non_utf8(self) -> None:
        from levier_mcp_runtime.profile import default_mcp_socket, profile_values

        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "config.yaml"
            path.write_bytes(
                b"\xef\xbb\xbfmcp_socket: \"tcp://127.0.0.1:9999\"\r\n"
                b"note: 'it''s ok'\r\n"
                b"bad: \"unterminated\r\n"
            )
            with mock.patch.dict(os.environ, {"LEVIER_HOME": directory}, clear=True):
                values = profile_values()
                self.assertEqual(values["mcp_socket"], "tcp://127.0.0.1:9999")
                self.assertEqual(values["note"], "it's ok")
                self.assertNotIn("bad", values)
                self.assertEqual(default_mcp_socket(), "tcp://127.0.0.1:9999")

            path.write_bytes(b"mcp_socket: \xff\xfe\n")
            with mock.patch.dict(os.environ, {"LEVIER_HOME": directory}, clear=True):
                self.assertEqual(profile_values(), {})

    def test_endpoint_precedence_pairs(self) -> None:
        from levier_mcp_runtime.__main__ import _resolve_endpoint

        parser = build_parser()
        with tempfile.TemporaryDirectory() as directory:
            (Path(directory) / "config.yaml").write_text(
                "mcp_socket: /tmp/profile.sock\n", encoding="utf-8"
            )
            env = {"LEVIER_HOME": directory}
            with mock.patch.dict(os.environ, env, clear=True):
                self.assertEqual(
                    _resolve_endpoint(parser, parser.parse_args(["--addr", "127.0.0.1:9999"])),
                    ("", "127.0.0.1:9999"),
                )
                self.assertEqual(
                    _resolve_endpoint(parser, parser.parse_args([])),
                    ("/tmp/profile.sock", ""),
                )
            with mock.patch.dict(
                os.environ,
                {**env, "LEVIER_MCP_ADDR": "127.0.0.1:8888"},
                clear=True,
            ):
                self.assertEqual(
                    _resolve_endpoint(parser, parser.parse_args(["--socket", "/tmp/explicit.sock"])),
                    ("/tmp/explicit.sock", ""),
                )
                self.assertEqual(
                    _resolve_endpoint(parser, parser.parse_args([])),
                    ("", "127.0.0.1:8888"),
                )
            with mock.patch.dict(
                os.environ,
                {**env, "LEVIER_MCP_SOCKET": "tcp://127.0.0.1:7777", "LEVIER_MCP_ADDR": ""},
                clear=True,
            ):
                self.assertEqual(
                    _resolve_endpoint(parser, parser.parse_args([])),
                    ("", "tcp://127.0.0.1:7777"),
                )
            with mock.patch.dict(
                os.environ,
                {**env, "LEVIER_MCP_ADDR": "127.0.0.1:7777", "LEVIER_MCP_RUNTIME_SOCKET": "/tmp/runtime.sock"},
                clear=True,
            ):
                # LEVIER_MCP_ADDR is a higher priority layer than runtime socket.
                self.assertEqual(
                    _resolve_endpoint(parser, parser.parse_args([])),
                    ("", "127.0.0.1:7777"),
                )
            with mock.patch.dict(
                os.environ, {**env, "LEVIER_MCP_RUNTIME_SOCKET": "/tmp/runtime.sock"}, clear=True
            ):
                self.assertEqual(
                    _resolve_endpoint(parser, parser.parse_args([])),
                    ("/tmp/runtime.sock", ""),
                )
            with tempfile.TemporaryDirectory() as empty_home:
                with mock.patch.dict(os.environ, {"LEVIER_HOME": empty_home}, clear=True):
                    import types

                    fake_os = types.SimpleNamespace(name="nt", environ=os.environ)
                    with mock.patch("levier_mcp_runtime.__main__.os", fake_os):
                        self.assertEqual(
                            _resolve_endpoint(parser, parser.parse_args(["--socket", "/tmp/levier-mcp.sock"])),
                            ("/tmp/levier-mcp.sock", ""),
                        )
                        self.assertEqual(
                            _resolve_endpoint(parser, parser.parse_args([])),
                            ("", "127.0.0.1:3523"),
                        )

    @unittest.skipUnless(HAS_MCP, "mcp runtime dependency not installed")
    def test_runtime_startup_failures_map_to_exit_codes(self) -> None:
        from unittest.mock import AsyncMock, patch

        import levier_mcp_runtime.server as server_module

        with patch.object(
            server_module.McpRuntimeServer,
            "start",
            new=AsyncMock(side_effect=ValueError("bad address")),
        ):
            error = StringIO()
            with redirect_stderr(error):
                code = main(["--addr", "bad"])
            self.assertEqual(code, 2)

        with patch.object(
            server_module.McpRuntimeServer,
            "start",
            new=AsyncMock(side_effect=OSError("bind failed")),
        ):
            error = StringIO()
            with redirect_stderr(error):
                code = main(["--addr", "127.0.0.1:0"])
            self.assertEqual(code, 4)

        with patch.object(
            server_module,
            "serve_stdio",
            new=AsyncMock(side_effect=KeyboardInterrupt()),
        ):
            error = StringIO()
            with redirect_stderr(error):
                code = main(["--stdio"])
            self.assertEqual(code, 0)


if __name__ == "__main__":
    unittest.main()
