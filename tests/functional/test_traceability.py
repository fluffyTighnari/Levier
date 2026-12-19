"""Levier - functional test traceability and registry/schema coverage tests."""

from __future__ import annotations

import ast
import json
import os
from pathlib import Path

from tests.functional.coverage import (
    ENTRYPOINT_ASSETS,
    build_coverage_report,
    build_coverage_summary,
    parse_functional_spec,
)
from tests.functional.harness import COMMANDS_FILE, ROOT, FunctionalTestCase, validate_schema


class TraceabilityTest(FunctionalTestCase):
    def test_functional_spec_clauses_and_gates_are_consistent(self) -> None:
        spec = parse_functional_spec()
        clauses = spec["clauses"]
        self.assertGreaterEqual(len(clauses), 30)
        gate_ids = {"FT-GATE-001", "FT-GATE-002", "FT-GATE-003", "FT-GATE-004", "FT-GATE-005"}
        self.assertTrue(gate_ids.issubset(set(spec["gates"])), spec["gates"])
        self.assertTrue(gate_ids.issubset(set(clauses)), "gate clauses must exist in the spec")
        for clause_id, lines in clauses.items():
            if clause_id in gate_ids:
                continue
            text = "\n".join(lines)
            self.assertIn("验证：", text, f"{clause_id}: missing verification tag")
            self.assertRegex(text, r"验证：.*FT-GATE-\d{3}", f"{clause_id}: missing gate id")
        # Every non-stage gate referenced in the spec exists as a clause.
        for gate in spec["gates"]:
            self.assertIn(gate, clauses, f"unknown gate reference: {gate}")

    def test_registry_and_schema_coverage_has_no_errors(self) -> None:
        import jsonschema
        import yaml

        report = build_coverage_report()
        self.assertEqual(report["errors"], [])
        raw_commands = yaml.safe_load(COMMANDS_FILE.read_text(encoding="utf-8"))["commands"]
        self.assertEqual(report["commands"], len(raw_commands))
        self.assertEqual(set(report["command_paths"]), {command["path"] for command in raw_commands})
        self.assertEqual(set(report["command_details"]), set(report["command_paths"]))
        for path, details in report["command_details"].items():
            self.assertTrue(details["clause_ids"], f"{path}: no clause_ids")
            self.assertTrue(details["verification_gates"], f"{path}: no verification_gates")
        for role in ("group", "leaf", "dual", "alias", "compatibility"):
            self.assertGreater(report["roles"].get(role, 0), 0, f"missing command role {role}")
        self.assertGreater(report["supports_json"], 0)
        self.assertGreater(report["supports_dry_run"], 0)
        self.assertGreater(report["supports_yes"], 0)
        self.assertGreater(report["destructive"], 0)
        self.assertGreater(report["long_running"], 0)
        self.assertGreaterEqual(len(report["schemas"]), 10)
        raw = yaml.safe_load(COMMANDS_FILE.read_text(encoding="utf-8"))
        expected_entrypoints = {entry["name"] for entry in raw.get("entrypoints", [])}
        self.assertEqual(set(report["entrypoints"]), expected_entrypoints)
        self.assertEqual(set(report["entrypoint_details"]), expected_entrypoints)
        self.assertEqual(set(ENTRYPOINT_ASSETS), expected_entrypoints)
        for name, details in report["entrypoint_details"].items():
            self.assertTrue(details["asset"], name)
            self.assertTrue((ROOT / details["asset"]).is_file(), name)
            self.assertTrue(details["clause_ids"], name)
        self.assertIn("profile_parse", report["profile_fixture_sections"])
        expected_clauses = parse_functional_spec()["order"]
        self.assertEqual(report["functional_clauses"], len(expected_clauses))
        self.assertEqual(report["functional_clause_ids"], expected_clauses)
        for module in report["functional_test_modules"]:
            self.assertTrue((ROOT / "tests" / "functional" / module).is_file(), module)

        for alias, target in report["aliases"].items():
            self.assertTrue(target, f"{alias}: unresolved alias target")
        for schema in report["schemas"]:
            payload = json.loads((ROOT / "contracts" / "cli" / "schemas" / f"{schema}.schema.json").read_text(encoding="utf-8"))
            validator_cls = jsonschema.validators.validator_for(payload)
            validator_cls.check_schema(payload)

        summary = build_coverage_summary()
        self.assertEqual(summary["errors"], [])
        self.assertEqual(summary["commands"], report["commands"])
        coverage_path = os.environ.get("LEVIER_FUNCTIONAL_COVERAGE", "").strip()
        if coverage_path:
            destination = Path(coverage_path)
            destination.parent.mkdir(parents=True, exist_ok=True)
            destination.write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        print("FUNCTIONAL_COVERAGE " + json.dumps(summary, ensure_ascii=False, sort_keys=True))

    def test_error_envelope_schema_accepts_cli_shape(self) -> None:
        validate_schema(
            "error-envelope",
            {
                "ok": False,
                "error": {
                    "code": "INVALID_ARGUMENT",
                    "message": "bad input",
                    "retryable": False,
                    "fix": "check --help",
                },
            },
        )

    def test_feature_tests_are_registry_driven(self) -> None:
        for relative in (
            "tests/functional/test_cli_matrix.py",
            "tests/functional/test_secrets.py",
            "tests/functional/test_output_exit_codes.py",
            "tests/functional/test_confirm_dryrun.py",
        ):
            text = (ROOT / relative).read_text(encoding="utf-8")
            tree = ast.parse(text)
            has_registry_loop = any(
                isinstance(node, ast.For)
                and isinstance(node.iter, ast.Call)
                and isinstance(node.iter.func, ast.Name)
                and node.iter.func.id == "registry_commands"
                for node in ast.walk(tree)
            )
            self.assertTrue(has_registry_loop, f"{relative}: must iterate registry_commands()")
        from tests.functional.test_entrypoints import ENTRYPOINT_TESTS

        self.assertEqual(set(ENTRYPOINT_TESTS), set(ENTRYPOINT_ASSETS))

    @staticmethod
    def _commands():
        from tests.functional.harness import registry_commands

        return registry_commands()
