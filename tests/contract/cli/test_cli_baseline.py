"""Levier — CLI baseline contract checks (offline).

Validates shared profile fixtures against the Python reference implementation
and runs the offline CLI baseline gate.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

import importlib.util
import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

ROOT = Path(__file__).resolve().parents[3]
for _path in (
    ROOT / "contracts" / "sdk",
    ROOT / "sdk" / "python" / "src",
    ROOT / "execution" / "runtime_sdk" / "src",
):
    value = str(_path)
    if value not in sys.path:
        sys.path.insert(0, value)

from profile_resolution import (  # noqa: E402
    default_runtime_name,
    parse_flat_profile,
    resolve_app_credentials_path,
    resolve_app_name,
    resolve_app_server,
    resolve_runtime_name,
)


def load_cli_check():
    spec = importlib.util.spec_from_file_location("cli_check_under_test", ROOT / "scripts" / "cli_check.py")
    module = importlib.util.module_from_spec(spec)
    assert spec.loader is not None
    spec.loader.exec_module(module)
    return module


class CLIBaselineContractTest(unittest.TestCase):
    def setUp(self) -> None:
        self.fixtures = json.loads(
            (ROOT / "contracts" / "cli" / "profile-fixtures" / "profile_cases.json").read_text(
                encoding="utf-8"
            )
        )

    def test_profile_parse_fixtures(self) -> None:
        for case in self.fixtures["profile_parse"]:
            with self.subTest(case=case["name"]):
                values = parse_flat_profile(case["text"])
                for key, expected in case["expected"].items():
                    if key == "runtime_name":
                        actual = default_runtime_name(profile=values)
                    else:
                        actual = values.get(key, "")
                    self.assertEqual(actual, expected)
                for key in case.get("absent", []):
                    self.assertNotIn(key, values)

    def test_name_resolution_fixtures(self) -> None:
        for case in self.fixtures["name_resolution"]:
            with self.subTest(case=case["name"]):
                if case.get("kind") == "app":
                    actual = resolve_app_name(
                        case["override"],
                        environ=case.get("environ", {}),
                        project=case.get("project", {}),
                        profile=case.get("profile", {}),
                    )
                else:
                    actual = resolve_runtime_name(
                        case["override"],
                        environ=case.get("environ", {}),
                        project=case.get("project", {}),
                        profile=case.get("profile", {}),
                    )
                self.assertEqual(actual, case["expected"])

    def test_server_and_credentials_fixtures(self) -> None:
        for case in self.fixtures["server_resolution"]:
            with self.subTest(case=case["name"]):
                actual = resolve_app_server(
                    case.get("credentials_server", ""),
                    case.get("override", ""),
                    environ=case.get("environ", {}),
                    project=case.get("project", {}),
                    profile=case.get("profile", {}),
                )
                self.assertEqual(actual, case["expected"])
        for case in self.fixtures["credentials_resolution"]:
            with self.subTest(case=case["name"]):
                environ = dict(case.get("environ", {}))
                home = case.get("home", "")
                if home:
                    environ["LEVIER_HOME"] = home
                actual = resolve_app_credentials_path(
                    "app",
                    override=case.get("override", ""),
                    environ=environ,
                    project=case.get("project", {}),
                    profile=case.get("profile", {}),
                )
                expected = case["expected"].replace("$LEVIER_HOME", home)
                self.assertEqual(actual, Path(expected))

    def test_profile_values_invalid_utf8_returns_empty(self) -> None:
        from profile_resolution import profile_values

        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "config.yaml"
            path.write_bytes(b"server: \xff\xfe\n")
            with mock.patch.dict(os.environ, {"LEVIER_HOME": directory}, clear=False):
                self.assertEqual(profile_values(), {})

    def test_registry_timeout_scopes_and_mutual_exclusions(self) -> None:
        import yaml

        data = yaml.safe_load((ROOT / "contracts" / "cli" / "commands.yaml").read_text(encoding="utf-8"))
        commands = {command["path"]: command for command in data["commands"]}

        def flag(path: str, name: str) -> dict:
            return next(item for item in commands[path]["flags"] if item["name"] == name)

        self.assertEqual(flag("run", "--timeout")["timeout_scope"], "request")
        self.assertEqual(flag("run", "--watch-timeout")["timeout_scope"], "overall")
        self.assertEqual(flag("run watch", "--request-timeout")["timeout_scope"], "request")
        self.assertEqual(flag("run watch", "--timeout")["timeout_scope"], "overall")
        self.assertEqual(flag("up", "--timeout")["timeout_scope"], "readiness")
        self.assertEqual(flag("admin migrate status", "--timeout")["timeout_scope"], "overall")
        self.assertEqual(flag("admin migrate up", "--timeout")["timeout_scope"], "overall")
        self.assertEqual(flag("admin maintenance status", "--timeout")["timeout_scope"], "overall")
        self.assertEqual(flag("admin maintenance prune", "--timeout")["timeout_scope"], "overall")
        self.assertEqual(flag("admin selfcheck", "--timeout")["timeout_scope"], "hop")
        self.assertEqual(flag("admin daemon check", "--timeout")["timeout_scope"], "overall")
        for path, first, second in (
            ("up", "--token", "--token-file"),
            ("up", "--build", "--no-build"),
            ("run", "--watch", "--no-watch"),
            ("run resume", "--approve", "--deny"),
            ("console", "--admin-token", "--admin-token-file"),
            ("console", "--console-token", "--console-token-file"),
            ("runner", "--token", "--token-file"),
            ("admin daemon check", "--token", "--daemon-token-file"),
            ("admin selfcheck", "--admin-token", "--admin-token-file"),
            ("admin selfcheck", "--daemon-token", "--daemon-token-file"),
            ("app init", "--dry-run", "--yes"),
            ("down", "--dry-run", "--yes"),
            ("stack down", "--dry-run", "--yes"),
        ):
            self.assertIn(second, flag(path, first).get("mutually_exclusive_with", []), f"{path} {first}")
            self.assertIn(first, flag(path, second).get("mutually_exclusive_with", []), f"{path} {second}")

    def test_offline_gate_passes(self) -> None:
        result = subprocess.run(
            [sys.executable, str(ROOT / "scripts" / "cli_check.py")],
            cwd=ROOT,
            capture_output=True,
            text=True,
            check=False,
        )
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_registry_snapshot_up_to_date(self) -> None:
        result = subprocess.run(
            [sys.executable, str(ROOT / "scripts" / "gen_cli_registry.py"), "--check"],
            cwd=ROOT,
            capture_output=True,
            text=True,
            check=False,
        )
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_gate_rejects_bad_clauses_and_references(self) -> None:
        module = load_cli_check()
        with self.assertRaises(ValueError):
            module.check_continuity(module.parse_clauses("- `CLI-ARG-001`：missing domains\n"))
        with self.assertRaises(ValueError):
            module.check_continuity(
                module.parse_clauses("- `CLI-ARG-001`：x\n- `CLI-ARG-001`：dup\n")
            )
        clauses = module.parse_clauses(
            (ROOT / "docs" / "specs" / "CLI_PARADIGM.md").read_text(encoding="utf-8")
        )
        with self.assertRaises(ValueError):
            module.check_spec_references("see CLI-ARG-999", clauses)
        with self.assertRaises(ValueError):
            module.check_spec_references("range CLI-ARG-001...CLI-ARG-005", clauses)
        with self.assertRaises(ValueError):
            module.check_spec_references("range CLI-ARG-005..CLI-ARG-001", clauses)
        with self.assertRaises(ValueError):
            module.check_spec_references("range CLI-ARG-001..CLI-RES-006", clauses)
        with self.assertRaises(ValueError):
            module.check_spec_references("range CLI-RES-006..CLI-RES-010", clauses)

    def test_gate_rejects_registry_mutations(self) -> None:
        import yaml

        module = load_cli_check()
        clauses = module.parse_clauses(
            (ROOT / "docs" / "specs" / "CLI_PARADIGM.md").read_text(encoding="utf-8")
        )
        data = yaml.safe_load(
            (ROOT / "contracts" / "cli" / "commands.yaml").read_text(encoding="utf-8")
        )
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "commands.yaml"
            duplicated = json.loads(json.dumps(data))
            duplicated["commands"].append(dict(duplicated["commands"][0]))
            path.write_text(yaml.safe_dump(duplicated, allow_unicode=True), encoding="utf-8")
            with mock.patch.object(module, "COMMANDS", path):
                with self.assertRaises(ValueError):
                    module.check_commands(clauses)

            invalid = json.loads(json.dumps(data))
            invalid["commands"][0]["flags"][0]["type"] = "bogus"
            path.write_text(yaml.safe_dump(invalid, allow_unicode=True), encoding="utf-8")
            with mock.patch.object(module, "COMMANDS", path):
                with self.assertRaises(Exception):
                    module.check_commands(clauses)

    def test_gate_rejects_doc_drift(self) -> None:
        module = load_cli_check()
        clauses = module.parse_clauses(
            (ROOT / "docs" / "specs" / "CLI_PARADIGM.md").read_text(encoding="utf-8")
        )
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            reference = root / "docs" / "reference"
            reference.mkdir(parents=True)
            (reference / "CLI_REFERENCE.md").write_text(
                "Normative: docs/specs/CLI_PARADIGM.md\n\n```text\nlevier provider list\n```\n",
                encoding="utf-8",
            )
            (reference / "OPERATIONS_SURFACE.md").write_text(
                "Normative: docs/specs/CLI_PARADIGM.md\n", encoding="utf-8"
            )
            with mock.patch.object(module, "ROOT", root):
                with self.assertRaises(ValueError):
                    module.check_docs(clauses)
            (reference / "CLI_REFERENCE.md").write_text(
                "Normative: docs/specs/CLI_PARADIGM.md\nsee CLI-ARG-999\n", encoding="utf-8"
            )
            with mock.patch.object(module, "ROOT", root):
                with self.assertRaises(ValueError):
                    module.check_docs(clauses)
            (reference / "CLI_REFERENCE.md").write_text(
                "Normative: docs/specs/CLI_PARADIGM.md\n```sh\nlevier up [--bogus]\n```\n",
                encoding="utf-8",
            )
            with mock.patch.object(module, "ROOT", root):
                with self.assertRaises(ValueError):
                    module.check_docs(clauses)
            (reference / "CLI_REFERENCE.md").write_text(
                "Normative: docs/specs/CLI_PARADIGM.md\n```sh\nlevier up [--file PATH]\n```\n",
                encoding="utf-8",
            )
            with mock.patch.object(module, "ROOT", root):
                with self.assertRaises(ValueError):
                    module.check_docs(clauses)
            import yaml

            data = yaml.safe_load((ROOT / "contracts" / "cli" / "commands.yaml").read_text(encoding="utf-8"))
            up_flags = " ".join(
                flag["name"] for flag in next(c for c in data["commands"] if c["path"] == "up")["flags"]
            )
            (reference / "CLI_REFERENCE.md").write_text(
                "Normative: docs/specs/CLI_PARADIGM.md\n```sh\nlevier up "
                + up_flags
                + " [--bogus]\n```\n",
                encoding="utf-8",
            )
            with mock.patch.object(module, "ROOT", root):
                with self.assertRaises(ValueError):
                    module.check_docs(clauses)

    def test_gate_rejects_invalid_architecture_exception_metadata(self) -> None:
        module = load_cli_check()
        clauses = module.parse_clauses(
            (ROOT / "docs" / "specs" / "CLI_PARADIGM.md").read_text(encoding="utf-8")
        )
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "exceptions.yaml"
            path.write_text(
                "schema_version: 1\nexceptions:\n"
                "  - id: BAD\n    pattern: 'internal/**'\n    reason: 'test'\n"
                "    owner: 'cli'\n    expires_in: 'Phase 9 complete'\n"
                "    clause_ids: ['CLI-LAY-005']\n",
                encoding="utf-8",
            )
            path.write_text(
                "schema_version: 1\nexceptions:\n"
                "  - id: BAD\n    pattern: 'internal/**'\n    reason: 'test'\n"
                "    owner: 'cli'\n    expires_in: '1.1.0'\n"
                "    clause_ids: ['CLI-LAY-005']\n",
                encoding="utf-8",
            )
            with mock.patch.object(module, "EXCEPTIONS", path):
                with self.assertRaises(ValueError):
                    module.check_exceptions(clauses)
            root = Path(directory) / "root"
            root.mkdir()
            (root / "VERSION").write_text("1.0.0\n", encoding="utf-8")
            (root / "keep.go").write_text("package x\n", encoding="utf-8")
            path.write_text(
                "schema_version: 1\nexceptions:\n"
                "  - id: EXPIRED\n    pattern: 'keep.go'\n    reason: 'test'\n"
                "    owner: 'cli'\n    expires_in: '1.0.0'\n"
                "    clause_ids: ['CLI-LAY-005']\n",
                encoding="utf-8",
            )
            with mock.patch.object(module, "ROOT", root), mock.patch.object(module, "EXCEPTIONS", path):
                with self.assertRaises(ValueError):
                    module.check_exceptions(clauses)

    def test_gate_rejects_handler_flag_drift(self) -> None:
        module = load_cli_check()
        import yaml

        data = yaml.safe_load((ROOT / "contracts" / "cli" / "commands.yaml").read_text(encoding="utf-8"))
        run_command = next(command for command in data["commands"] if command["path"] == "run")
        run_command["flags"] = [flag for flag in run_command["flags"] if flag["name"] != "--idempotency-key"]
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "commands.yaml"
            path.write_text(yaml.safe_dump(data, sort_keys=False), encoding="utf-8")
            with mock.patch.object(module, "COMMANDS", path):
                with self.assertRaises(ValueError):
                    module.check_handler_flags()

    def test_gate_rejects_unexcused_handler_architecture(self) -> None:
        module = load_cli_check()
        clauses = module.parse_clauses(
            (ROOT / "docs" / "specs" / "CLI_PARADIGM.md").read_text(encoding="utf-8")
        )
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            handlers = root / "internal" / "cli" / "commands"
            handlers.mkdir(parents=True)
            (handlers / "bad.go").write_text(
                "package commands\nimport (\"flag\"; \"os\")\nfunc f(){ _ = flag.NewFlagSet(\"x\", flag.ContinueOnError); _ = os.Getenv(\"X\") }\n",
                encoding="utf-8",
            )
            cmd_dir = root / "cmd" / "levier"
            cmd_dir.mkdir(parents=True)
            (cmd_dir / "main.go").write_text("package main\nfunc main(){}\n", encoding="utf-8")
            exceptions = root / "architecture-exceptions.yaml"
            exceptions.write_text("schema_version: 1\nexceptions: []\n", encoding="utf-8")
            with mock.patch.object(module, "ROOT", root), mock.patch.object(module, "EXCEPTIONS", exceptions):
                with self.assertRaises(ValueError):
                    module.check_architecture(clauses)

    def test_gate_main_fails_on_traceability_drift_and_missing_asset(self) -> None:
        module = load_cli_check()
        with tempfile.TemporaryDirectory() as directory:
            stale = Path(directory) / "traceability.yaml"
            stale.write_text("schema_version: 1\nreserved_ids: []\nclauses: {}\n", encoding="utf-8")
            with mock.patch.object(module, "TRACEABILITY", stale):
                self.assertEqual(module.main([]), 1)
            with mock.patch.object(module, "PROFILE_FIXTURES", Path(directory) / "missing.json"):
                self.assertEqual(module.main([]), 1)


if __name__ == "__main__":
    unittest.main()
