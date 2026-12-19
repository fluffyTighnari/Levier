"""Levier — start.sh / start.ps1 thin wrapper contract tests (CLI-WRAP-003/004/010).

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

import os
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
START_SH = ROOT / "start.sh"
START_PS1 = ROOT / "start.ps1"

FAKE_POSIX = """#!/bin/sh
printf 'CWD:%s\\n' "$PWD"
for arg in "$@"; do
  printf 'ARG:%s\\n' "$arg"
done
for arg in "$@"; do
  if [ "$arg" = "exit-7" ]; then exit 7; fi
done
"""


def parse_args(stdout: str) -> list[str]:
    return [
        line[len("ARG:") :]
        for line in stdout.splitlines()
        if line.startswith("ARG:")
    ]


class StartShTest(unittest.TestCase):
    def setUp(self) -> None:
        self.sh = shutil.which("sh")
        if not self.sh:
            self.skipTest("sh not available")
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)
        shutil.copy2(START_SH, self.root / "start.sh")
        bindir = self.root / "bin"
        bindir.mkdir()
        for name in ("levier", "levier.exe"):
            fake = bindir / name
            fake.write_text(FAKE_POSIX, encoding="utf-8", newline="\n")
            fake.chmod(0o755)

    def run_wrapper(self, *args: str, cwd: Path | None = None) -> subprocess.CompletedProcess[str]:
        return subprocess.run(
            [self.sh, str(self.root / "start.sh"), *args],
            cwd=cwd or self.root,
            capture_output=True,
            text=True,
            check=False,
        )

    def test_default_and_up_translation(self) -> None:
        result = self.run_wrapper()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(parse_args(result.stdout), ["up"])

        result = self.run_wrapper(
            "--profile",
            "a",
            "--mode=host",
            "--profile=b",
            "--timeout",
            "5",
            "--build",
            "--no-open",
            "--dry-run",
            "--allow-weak-secrets",
            "--runner-config",
            "runner.yaml",
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(
            parse_args(result.stdout),
            [
                "up",
                "--profile",
                "a,b",
                "--mode",
                "host",
                "--runner-config",
                "runner.yaml",
                "--timeout",
                "5s",
                "--dry-run",
                "--no-open",
                "--build",
                "--allow-weak-secrets",
            ],
        )

    def test_reset_forwards_down_options(self) -> None:
        result = self.run_wrapper("reset", "--yes")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(parse_args(result.stdout), ["down", "--volumes", "--yes"])

        result = self.run_wrapper("reset", "--dry-run", "--yes", "--file", "compose.yml")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(
            parse_args(result.stdout),
            ["down", "--file", "compose.yml", "--dry-run", "--volumes", "--yes"],
        )

    def test_logs_preserves_service_names(self) -> None:
        result = self.run_wrapper(
            "logs", "my service", "--follow", "--", "--weird", "postgres"
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(
            parse_args(result.stdout),
            ["logs", "--follow", "--", "my service", "--weird", "postgres"],
        )

        result = self.run_wrapper("logs", "/var")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(parse_args(result.stdout), ["logs", "--", "/var"])

    def test_cwd_is_preserved_and_exit_code_is_forwarded(self) -> None:
        subdir = self.root / "subdir"
        subdir.mkdir()
        result = self.run_wrapper("--dry-run", cwd=subdir)
        self.assertEqual(result.returncode, 0, result.stderr)
        cwd_lines = [line for line in result.stdout.splitlines() if line.startswith("CWD:")]
        self.assertEqual(len(cwd_lines), 1)
        self.assertEqual(Path(cwd_lines[0][4:]).name, "subdir")

        result = self.run_wrapper("logs", "exit-7")
        self.assertEqual(result.returncode, 7, result.stderr)
        self.assertIn("ARG:exit-7", result.stdout)

        result = self.run_wrapper(
            "logs", "--verbose", "--", "--token=secret-value", "--admin-token-file=/secret/path"
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertNotIn("secret-value", result.stderr)
        self.assertNotIn("/secret/path", result.stderr)
        self.assertIn("--token=***", result.stderr)
        self.assertIn("--admin-token-file=***", result.stderr)

    def test_option_validation_and_empty_values(self) -> None:
        for args in (
            ("--bogus",),
            ("down", "--mode", "host"),
            ("status", "--dry-run"),
            ("down", "--timeout", ""),
            ("up", "--mode="),
            ("logs", "--file", ""),
            ("logs", "-5"),
            ("logs", "---x"),
            ("--help=false",),
        ):
            with self.subTest(args=args):
                result = self.run_wrapper(*args)
                self.assertEqual(result.returncode, 2, result.stderr)

    def test_boolean_value_forms_match_powershell_semantics(self) -> None:
        result = self.run_wrapper("--dry-run=false", "--build=TRUE", "up")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(parse_args(result.stdout), ["up", "--build"])

        result = self.run_wrapper("--yes=false", "down", "--volumes")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(parse_args(result.stdout), ["down", "--volumes"])

        result = self.run_wrapper("--dry-run=maybe")
        self.assertEqual(result.returncode, 2)

    def test_help_points_to_cli_help(self) -> None:
        result = self.run_wrapper("--help")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("levier help", result.stdout)
        self.assertIn("levier up --help", result.stdout)

    def test_verbose_output_quotes_and_redacts_services(self) -> None:
        result = self.run_wrapper(
            "logs", "--verbose", "--", "my service", "--token", "secret-value"
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("+ levier 'logs'", result.stderr)
        self.assertIn("'my service'", result.stderr)
        self.assertNotIn("secret-value", result.stderr)

        result = self.run_wrapper(
            "logs", "--verbose", "--", "--token-file", "/secret/path",
            "--admin-token-file", "/another/secret",
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertNotIn("/secret/path", result.stderr)
        self.assertNotIn("/another/secret", result.stderr)


class StartPowershellTest(unittest.TestCase):
    def setUp(self) -> None:
        if sys.platform != "win32":
            self.skipTest("PowerShell wrapper parity test runs on Windows CI")
        self.shell = shutil.which("powershell") or shutil.which("pwsh")
        self.go = shutil.which("go")
        if not self.shell or not self.go:
            self.skipTest("PowerShell and Go are required for wrapper exec test")
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)
        shutil.copy2(START_PS1, self.root / "start.ps1")
        bindir = self.root / "bin"
        bindir.mkdir()
        source = self.root / "fake.go"
        source.write_text(
            "package main\n"
            "import (\"fmt\"; \"os\")\n"
            "func main(){ cwd,_ := os.Getwd(); fmt.Println(\"CWD:\" + cwd); code := 0; for _, a := range os.Args[1:] { fmt.Println(\"ARG:\" + a); if a == \"exit-7\" { code = 7 } }; os.Exit(code) }\n",
            encoding="utf-8",
        )
        (self.root / "go.mod").write_text("module fake\n\ngo 1.22\n", encoding="utf-8")
        build = subprocess.run(
            [self.go, "build", "-o", str(bindir / "levier.exe"), str(source)],
            cwd=self.root,
            capture_output=True,
            text=True,
            check=False,
        )
        if build.returncode != 0:
            self.skipTest(f"could not build fake levier.exe: {build.stderr}")

    def run_wrapper(self, *args: str, cwd: Path | None = None) -> subprocess.CompletedProcess[str]:
        return subprocess.run(
            [
                self.shell,
                "-NoProfile",
                "-ExecutionPolicy",
                "Bypass",
                "-File",
                str(self.root / "start.ps1"),
                *args,
            ],
            cwd=cwd or self.root,
            capture_output=True,
            text=True,
            check=False,
        )

    def test_long_options_and_reset_translation(self) -> None:
        result = self.run_wrapper(
            "--dry-run",
            "--mode",
            "host",
            "--profile=a",
            "--timeout",
            "5",
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(
            parse_args(result.stdout),
            ["up", "--profile", "a", "--mode", "host", "--timeout", "5s", "--dry-run"],
        )

        result = self.run_wrapper("reset", "--dry-run", "--yes", "--file", "compose.yml")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(
            parse_args(result.stdout),
            ["down", "--file", "compose.yml", "--dry-run", "--volumes", "--yes"],
        )

        result = self.run_wrapper("logs", "my service", "--follow", "--", "--weird")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(
            parse_args(result.stdout),
            ["logs", "--follow", "--", "my service", "--weird"],
        )

    def test_empty_value_and_help(self) -> None:
        result = self.run_wrapper("up", "--mode=")
        self.assertEqual(result.returncode, 2)
        result = self.run_wrapper("-Help")
        self.assertEqual(result.returncode, 0)
        self.assertIn("Levier start", result.stdout)
        self.assertIn("-Profile", result.stdout)
        self.assertIn("levier help", result.stdout)
        self.assertIn("levier up --help", result.stdout)

    def test_boolean_value_forms(self) -> None:
        result = self.run_wrapper("--dry-run=false", "--build=true", "up")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(parse_args(result.stdout), ["up", "--build"])

        result = self.run_wrapper("--yes=false", "down", "--volumes")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(parse_args(result.stdout), ["down", "--volumes"])

        result = self.run_wrapper("--dry-run=maybe")
        self.assertEqual(result.returncode, 2)

    def test_cwd_preserved_exit_forwarded_verbose_redacted_and_option_parity(self) -> None:
        subdir = self.root / "subdir"
        subdir.mkdir()
        result = self.run_wrapper("--dry-run", cwd=subdir)
        self.assertEqual(result.returncode, 0, result.stderr)
        cwd_lines = [line for line in result.stdout.splitlines() if line.startswith("CWD:")]
        self.assertEqual(len(cwd_lines), 1)
        self.assertEqual(Path(cwd_lines[0][4:]).name, "subdir")

        result = self.run_wrapper("logs", "exit-7")
        self.assertEqual(result.returncode, 7, result.stderr)

        result = self.run_wrapper(
            "logs", "--verbose", "--", "my service", "--token", "secret-value"
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("+ levier", result.stderr)
        self.assertNotIn("secret-value", result.stderr)
        self.assertIn("'***'", result.stderr)

        result = self.run_wrapper(
            "logs", "--verbose", "--", "--token=secret-value", "--admin-token-file=/secret/path"
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertNotIn("secret-value", result.stderr)
        self.assertNotIn("/secret/path", result.stderr)
        self.assertIn("--token=***", result.stderr)
        self.assertIn("--admin-token-file=***", result.stderr)

        result = self.run_wrapper("logs", "/var")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(parse_args(result.stdout), ["logs", "--", "/var"])
        for args in (("logs", "-5"), ("logs", "---x"), ("--help=false",)):
            with self.subTest(args=args):
                result = self.run_wrapper(*args)
                self.assertEqual(result.returncode, 2, result.stdout + result.stderr)


if __name__ == "__main__":
    unittest.main()
