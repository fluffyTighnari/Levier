"""Registry/schema/entrypoint coverage helpers for functional tests and reports."""

from __future__ import annotations

import json
import re
from collections import Counter
from pathlib import Path
from typing import Any

from tests.functional.harness import (
    COMMANDS_FILE,
    PROFILE_FIXTURES,
    ROOT,
    SCHEMA_DIR,
    alias_target,
    command_registry,
    registry_commands,
)

SPEC_FILE = ROOT / "docs" / "specs" / "FUNCTIONAL_TEST_PARADIGM.md"
CLAUSE_RE = re.compile(r"^- `(FT-[A-Z]+-\d{3})`", re.MULTILINE)
GATE_RE = re.compile(r"FT-GATE-\d{3}")

ENTRYPOINT_ASSETS = {
    "cmd/migrate": "cmd/migrate/main.go",
    "cmd/mw-daemon-check": "cmd/mw-daemon-check/main.go",
    "start.sh": "start.sh",
    "start.ps1": "start.ps1",
    "levier-echo-runtime": "execution/echo_runtime/src/levier_echo_runtime/__main__.py",
    "levier-react-runtime": "execution/react_runtime/src/levier_react_runtime/__main__.py",
    "levier-mcp-runtime": "execution/mcp_runtime/src/levier_mcp_runtime/__main__.py",
    "python -m levier_langgraph_runtime": "execution/langgraph_runtime/src/levier_langgraph_runtime/__main__.py",
    "levier_app.run_cli": "sdk/python/src/levier_app/cli.py",
}

FUNCTIONAL_TEST_MODULES = (
    "test_harness_smoke.py",
    "test_cli_matrix.py",
    "test_profile_tokens.py",
    "test_secrets.py",
    "test_http_errors.py",
    "test_output_exit_codes.py",
    "test_confirm_dryrun.py",
    "test_processes.py",
    "test_entrypoints.py",
    "test_real_integration.py",
    "test_traceability.py",
)


def parse_functional_spec() -> dict[str, Any]:
    text = SPEC_FILE.read_text(encoding="utf-8")
    clauses: dict[str, list[str]] = {}
    order: list[str] = []
    current: str | None = None
    for line in text.splitlines():
        match = CLAUSE_RE.match(line)
        if match:
            clause_id = match.group(1)
            if clause_id in clauses:
                raise AssertionError(f"duplicate functional clause id: {clause_id}")
            current = clause_id
            order.append(clause_id)
            clauses[clause_id] = [line]
            continue
        if current is not None and (line.startswith("  ") or line.startswith("\t") or not line.strip()):
            clauses[current].append(line)
    gates = sorted({gate for lines in clauses.values() for gate in GATE_RE.findall("\n".join(lines))})
    return {"clauses": clauses, "order": order, "gates": gates, "text": text}


def _validate_schema_file(name: str, errors: list[str]) -> None:
    path = SCHEMA_DIR / f"{name}.schema.json"
    if not path.is_file():
        errors.append(f"missing schema file: {path.relative_to(ROOT)}")
        return
    try:
        import jsonschema

        schema = json.loads(path.read_text(encoding="utf-8"))
        validator_cls = jsonschema.validators.validator_for(schema)
        validator_cls.check_schema(schema)
    except Exception as exc:  # noqa: BLE001 - report invalid schema as coverage error
        errors.append(f"invalid schema {name}.schema.json: {exc}")


def build_coverage_report() -> dict[str, Any]:
    commands = registry_commands()
    paths = {command["path"] for command in commands}
    roles = Counter(command.get("role", "") for command in commands)
    categories = Counter(command.get("category", "") for command in commands)
    aliases: dict[str, str | None] = {}
    schema_names: set[str] = set()
    errors: list[str] = []
    command_details: dict[str, dict[str, Any]] = {}

    for command in commands:
        path = command["path"]
        target = alias_target(command) if command.get("role") == "alias" else None
        if command.get("role") == "alias":
            aliases[path] = target
            if not target or target not in paths:
                errors.append(f"{path}: unresolved alias target {command.get('target')!r}")
        if command.get("parent") and command["parent"] not in paths:
            errors.append(f"{path}: missing parent {command['parent']!r}")
        schemas = command.get("json_schemas") or {}
        for kind in ("success", "waiting", "error"):
            name = schemas.get(kind)
            if name:
                schema_names.add(str(name))
                file_path = SCHEMA_DIR / f"{name}.schema.json"
                if not file_path.is_file():
                    errors.append(f"{path}: missing schema {name}.schema.json")
        if command.get("supports_json") and not schemas.get("error"):
            errors.append(f"{path}: supports_json without error schema")
        clause_ids = list(command.get("clause_ids") or [])
        gates = list(command.get("verification_gates") or [])
        if not clause_ids:
            errors.append(f"{path}: missing clause_ids")
        if not gates:
            errors.append(f"{path}: missing verification_gates")
        command_details[path] = {
            "role": command.get("role"),
            "category": command.get("category"),
            "parent": command.get("parent") or "",
            "handler": command.get("handler") or "",
            "alias_target": target,
            "supports_json": bool(command.get("supports_json")),
            "supports_dry_run": bool(command.get("supports_dry_run")),
            "supports_yes": bool(command.get("supports_yes")),
            "long_running": bool(command.get("long_running")),
            "destructive": command.get("destructive", "never"),
            "clause_ids": clause_ids,
            "verification_gates": gates,
            "json_schemas": schemas,
        }

    for schema in sorted(schema_names):
        _validate_schema_file(schema, errors)

    fixtures = json.loads(PROFILE_FIXTURES.read_text(encoding="utf-8"))
    entrypoints = command_registry().get("entrypoints", [])
    entrypoint_details: dict[str, dict[str, Any]] = {}
    for entry in entrypoints:
        name = entry["name"]
        asset = ENTRYPOINT_ASSETS.get(name, "")
        if not asset:
            errors.append(f"entrypoint {name}: missing asset mapping")
        elif not (ROOT / asset).is_file():
            errors.append(f"entrypoint {name}: missing asset {asset}")
        entrypoint_details[name] = {
            "kind": entry.get("kind"),
            "target": entry.get("target"),
            "asset": asset,
            "deprecated": bool(entry.get("deprecated")),
            "clause_ids": list(entry.get("clause_ids") or []),
            "verification_gates": list(entry.get("verification_gates") or []),
        }
    test_dir = ROOT / "tests" / "functional"
    for module in FUNCTIONAL_TEST_MODULES:
        if not (test_dir / module).is_file():
            errors.append(f"missing functional test module: tests/functional/{module}")

    spec = parse_functional_spec()
    return {
        "schema_version": 1,
        "commands": len(commands),
        "command_paths": sorted(paths),
        "command_details": command_details,
        "roles": dict(sorted(roles.items())),
        "categories": dict(sorted(categories.items())),
        "supports_json": sum(1 for command in commands if command.get("supports_json")),
        "supports_dry_run": sum(1 for command in commands if command.get("supports_dry_run")),
        "supports_yes": sum(1 for command in commands if command.get("supports_yes")),
        "destructive": sum(1 for command in commands if command.get("destructive") != "never"),
        "long_running": sum(1 for command in commands if command.get("long_running")),
        "aliases": aliases,
        "entrypoints": sorted(entry["name"] for entry in entrypoints),
        "entrypoint_details": entrypoint_details,
        "schemas": sorted(schema_names),
        "profile_fixture_sections": sorted(k for k, v in fixtures.items() if isinstance(v, list)),
        "functional_clauses": len(spec["order"]),
        "functional_clause_ids": spec["order"],
        "functional_gates": spec["gates"],
        "functional_test_modules": list(FUNCTIONAL_TEST_MODULES),
        "errors": errors,
    }


def build_coverage_summary() -> dict[str, Any]:
    report = build_coverage_report()
    return {
        "commands": report["commands"],
        "entrypoints": len(report["entrypoints"]),
        "json_commands": report["supports_json"],
        "schemas": len(report["schemas"]),
        "functional_clauses": report["functional_clauses"],
        "functional_gates": report["functional_gates"],
        "functional_test_modules": len(report["functional_test_modules"]),
        "errors": report["errors"],
    }
