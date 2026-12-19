#!/usr/bin/env python3
"""Levier — offline CLI baseline gate (CLI-GATE-001/004/008/011/012 skeleton).

Checks the normative spec clause IDs, traceability map, command registry schema
and cross-references without network/Docker/PostgreSQL access.

Usage:
    python scripts/cli_check.py
    python scripts/cli_check.py --write-traceability
"""

from __future__ import annotations

import argparse
import glob
import json
import pathlib
import re
import sys

import jsonschema
import yaml

ROOT = pathlib.Path(__file__).resolve().parents[1]
SPEC = ROOT / "docs" / "specs" / "CLI_PARADIGM.md"
COMMANDS = ROOT / "contracts" / "cli" / "commands.yaml"
COMMANDS_SCHEMA = ROOT / "contracts" / "cli" / "commands.schema.json"
TRACEABILITY = ROOT / "contracts" / "cli" / "traceability.yaml"
EXCEPTIONS = ROOT / "contracts" / "cli" / "architecture-exceptions.yaml"
PROFILE_FIXTURES = ROOT / "contracts" / "cli" / "profile-fixtures" / "profile_cases.json"

RESERVED = {
    "CLI-RES": {7, 8, 9, 16, 17, 18, 19},
}
EXPECTED_MAX = {
    "CLI-ARG": 15,
    "CLI-CMD": 17,
    "CLI-COMP": 11,
    "CLI-EXIT": 14,
    "CLI-GATE": 12,
    "CLI-GOV": 8,
    "CLI-LAY": 8,
    "CLI-OUT": 10,
    "CLI-RES": 29,
    "CLI-RUN": 15,
    "CLI-SCOPE": 5,
    "CLI-SEC": 10,
    "CLI-WRAP": 10,
}
CLAUSE_RE = re.compile(r"^- `(CLI-[A-Z]+-(\d{3}))`")
ANY_ID_RE = re.compile(r"CLI-[A-Z]+-\d{3}")
# Strict range syntax: CLI-<DOMAIN>-<NNN>..[CLI-<SAME_DOMAIN>-]<NNN>
# (no surrounding spaces / extra dots / cross-domain endpoints).
RANGE_STRICT_RE = re.compile(r"CLI-([A-Z]+)-(\d{3})\.\.(?:CLI-([A-Z]+)-)?(\d{3})")
RANGE_LOOSE_RE = re.compile(r"CLI-[A-Z]+-\d{3}\s*\.\.+\s*(?:CLI-[A-Z]+-)?\s*\d{0,4}")
GATE_RE = re.compile(r"CLI-GATE-\d{3}")


def parse_clauses(text: str) -> dict[str, list[str]]:
    clauses: dict[str, list[str]] = {}
    current: str | None = None
    for line in text.splitlines():
        match = CLAUSE_RE.match(line)
        if match:
            current = match.group(1)
            if current in clauses:
                raise ValueError(f"duplicate clause ID: {current}")
            clauses[current] = [line]
            continue
        if current is not None and (line.startswith("  ") or line.startswith("\t") or not line.strip()):
            clauses[current].append(line)
        elif current is not None and (line.startswith("- ") or line.startswith("#")):
            current = None
    return clauses


def clause_gates(clause_id: str, lines: list[str]) -> list[str]:
    block = "\n".join(lines)
    index = block.rfind("验证：")
    if index < 0:
        raise ValueError(f"{clause_id}: missing 验证： gate tag")
    tail = block[index:]
    gates = sorted(set(GATE_RE.findall(tail)))
    if not gates:
        raise ValueError(f"{clause_id}: 验证： has no CLI-GATE id")
    return gates


def check_continuity(clauses: dict[str, list[str]]) -> None:
    by_domain: dict[str, list[int]] = {}
    for clause_id in clauses:
        domain, number = clause_id.rsplit("-", 1)
        by_domain.setdefault(domain, []).append(int(number))
    if set(by_domain) != set(EXPECTED_MAX):
        raise ValueError(f"clause domains mismatch: got {sorted(by_domain)}, want {sorted(EXPECTED_MAX)}")
    for domain, numbers in sorted(by_domain.items()):
        reserved = RESERVED.get(domain, set())
        expected = set(range(1, EXPECTED_MAX[domain] + 1)) - reserved
        actual = set(numbers)
        missing = sorted(expected - actual)
        extra = sorted(actual - expected)
        if missing:
            raise ValueError(f"{domain}: missing baseline clause IDs: {missing}")
        if extra:
            raise ValueError(f"{domain}: unexpected clause IDs (update EXPECTED_MAX/spec): {extra}")


def expected_traceability(clauses: dict[str, list[str]]) -> dict:
    mapping: dict[str, dict[str, list[str]]] = {}
    for clause_id, lines in clauses.items():
        gates = clause_gates(clause_id, lines)
        for gate in gates:
            if gate not in clauses:
                raise ValueError(f"{clause_id}: verification references unknown {gate}")
        mapping[clause_id] = {"gates": gates}
    reserved_ids = []
    for domain, numbers in RESERVED.items():
        for number in sorted(numbers):
            reserved_ids.append(f"{domain}-{number:03d}")
    return {
        "schema_version": 1,
        "reserved_ids": reserved_ids,
        "clauses": mapping,
    }


def check_spec_references(text: str, clauses: dict[str, list[str]]) -> None:
    refs = set(ANY_ID_RE.findall(text))
    reserved_ids = set()
    for domain, numbers in RESERVED.items():
        for number in numbers:
            reserved_ids.add(f"{domain}-{number:03d}")
    missing = sorted(refs - set(clauses) - reserved_ids)
    if missing:
        raise ValueError(f"spec references unknown clause IDs: {missing}")
    referenced_reserved = sorted(refs & reserved_ids)
    if referenced_reserved:
        raise ValueError(f"spec references reserved clause IDs: {referenced_reserved}")
    for loose in RANGE_LOOSE_RE.finditer(text):
        raw = loose.group(0)
        match = RANGE_STRICT_RE.fullmatch(raw)
        if not match:
            raise ValueError(f"malformed clause range: {raw!r}")
        domain = match.group(1)
        end_domain = match.group(3)
        start_number = int(match.group(2))
        end_number = int(match.group(4))
        if end_domain is not None and end_domain != domain:
            raise ValueError(f"cross-domain clause range: {raw}")
        if end_number < start_number:
            raise ValueError(f"invalid descending clause range: {raw}")
        for number in range(start_number, end_number + 1):
            clause_id = f"CLI-{domain}-{number:03d}"
            if clause_id in reserved_ids:
                raise ValueError(f"clause range crosses reserved ID {clause_id}: {raw}")
            if clause_id not in clauses:
                raise ValueError(f"clause range references unknown ID {clause_id}: {raw}")


def check_commands(clauses: dict[str, list[str]]) -> None:
    schema = json.loads(COMMANDS_SCHEMA.read_text(encoding="utf-8"))
    data = yaml.safe_load(COMMANDS.read_text(encoding="utf-8"))
    jsonschema.validate(instance=data, schema=schema)
    commands = data["commands"]
    paths = {}
    for command in commands:
        path = command["path"]
        if path in paths:
            raise ValueError(f"duplicate command path: {path}")
        paths[path] = command
    for command in commands:
        path = command["path"]
        parent = command["parent"]
        if parent:
            if parent not in paths:
                raise ValueError(f"{path}: parent not found: {parent}")
            if not path.startswith(parent + " "):
                raise ValueError(f"{path}: path is not prefixed by parent {parent}")
        if command["role"] == "alias":
            target = command.get("target", "")
            if target not in paths:
                raise ValueError(f"{path}: alias target not found: {target}")
            if command.get("flags") or command.get("positionals"):
                raise ValueError(f"{path}: alias must not declare independent flags/positionals")
        if command["role"] == "compatibility":
            if not command.get("target") and not command.get("handler"):
                raise ValueError(f"{path}: compatibility requires target or handler")
            if not command.get("legacy_mapping"):
                raise ValueError(f"{path}: compatibility requires non-empty legacy_mapping")
        if command["deprecated"]:
            if not command.get("remove_in"):
                raise ValueError(f"{path}: deprecated command requires remove_in")
            if str(command.get("remove_in")) != "3.0":
                raise ValueError(f"{path}: baseline 1.0 deprecated remove_in must be 3.0")
            if not command.get("replaced_by"):
                raise ValueError(f"{path}: deprecated command requires replaced_by")
        if not command["deprecated"] and command.get("remove_in"):
            raise ValueError(f"{path}: non-deprecated command must not set remove_in")
        if command["deprecated"] and command.get("replaced_by") == path:
            raise ValueError(f"{path}: deprecated command must not replace itself")
        if command["supports_json"]:
            for kind in ("success", "error"):
                if not command["json_schemas"].get(kind):
                    raise ValueError(f"{path}: supports_json command requires json_schemas.{kind}")
        for kind in ("success", "waiting", "error"):
            schema_name = command["json_schemas"].get(kind)
            if not schema_name:
                continue
            schema_path = ROOT / "contracts" / "cli" / "schemas" / f"{schema_name}.schema.json"
            if not schema_path.is_file():
                raise ValueError(f"{path}: missing JSON schema {schema_name} ({schema_path.relative_to(ROOT)})")
        for clause_id in command["clause_ids"]:
            if clause_id not in clauses:
                raise ValueError(f"{path}: unknown clause ID {clause_id}")
        for gate in command["verification_gates"]:
            if gate not in clauses:
                raise ValueError(f"{path}: unknown verification gate {gate}")
    # Ensure canonical leaf paths from the spec surface are present.
    required = [
        "version", "help", "up", "down", "logs", "ps", "status", "console",
        "runner", "runner approve", "runner revoke", "runner service install",
        "runner service uninstall", "runner service status", "setup", "doctor",
        "serve", "init", "dev", "model connect", "model list", "model check",
        "model remove", "run", "run submit", "run watch", "run show", "run cancel",
        "run resume", "runtime init", "runtime start", "runtime list", "mcp list",
        "mcp add", "mcp remove", "app init", "app show", "app check", "app list",
        "app rotate-key", "admin ops runs list", "admin ops runs show",
        "admin ops runs cancel", "admin ops daemons", "admin ops tasks",
        "admin migrate status", "admin migrate up", "admin maintenance status",
        "admin maintenance prune", "admin config check", "admin config print",
        "admin daemon check", "admin describe", "admin selfcheck",
    ]
    missing = [path for path in required if path not in paths]
    if missing:
        raise ValueError(f"commands.yaml missing baseline commands: {missing}")
    if "provider" in paths or any(path.startswith("provider ") for path in paths):
        raise ValueError("provider must not be registered as a command")
    entrypoints = data.get("entrypoints", [])
    names = set()
    for entry in entrypoints:
        name = entry["name"]
        if name in names:
            raise ValueError(f"duplicate entrypoint: {name}")
        names.add(name)
        for clause_id in entry["clause_ids"]:
            if clause_id not in clauses:
                raise ValueError(f"{name}: unknown clause ID {clause_id}")
        for gate in entry["verification_gates"]:
            if gate not in clauses:
                raise ValueError(f"{name}: unknown verification gate {gate}")
        if entry["deprecated"]:
            if not entry.get("remove_in"):
                raise ValueError(f"{name}: deprecated entrypoint requires remove_in")
            if str(entry.get("remove_in")) != "3.0":
                raise ValueError(f"{name}: baseline 1.0 deprecated remove_in must be 3.0")
            if not entry.get("target"):
                raise ValueError(f"{name}: deprecated entrypoint requires target")
        elif entry.get("remove_in"):
            raise ValueError(f"{name}: non-deprecated entrypoint must not set remove_in")
        if entry.get("kind") in {"compat_binary", "source_wrapper", "python_cli", "app_cli"} and not entry.get("target"):
            raise ValueError(f"{name}: entrypoint requires target")
    required_entrypoints = {
        "cmd/migrate",
        "cmd/mw-daemon-check",
        "start.sh",
        "start.ps1",
        "levier-echo-runtime",
        "levier-react-runtime",
        "levier-mcp-runtime",
        "python -m levier_langgraph_runtime",
        "levier_app.run_cli",
    }
    missing_entrypoints = sorted(required_entrypoints - names)
    if missing_entrypoints:
        raise ValueError(f"commands.yaml missing entrypoints: {missing_entrypoints}")


def _go_functions(commands_dir: pathlib.Path) -> dict[str, str]:
    functions: dict[str, str] = {}
    for path in sorted(commands_dir.glob("*.go")):
        if path.name.endswith("_test.go"):
            continue
        text = path.read_text(encoding="utf-8")
        for chunk in re.split(r"(?m)^func ", text)[1:]:
            match = re.match(r"(\w+)\s*\(", chunk)
            if match:
                functions[match.group(1)] = chunk
    return functions


def _go_flag_decls(chunk: str, var_name: str = "flags") -> list[tuple[str, str]]:
    decls: list[tuple[str, str]] = []
    direct = re.compile(rf"\b{re.escape(var_name)}\.(\w+)\(\s*\"([^\"]+)\"\s*,")
    for match in direct.finditer(chunk):
        method = match.group(1)
        if method not in {"String", "Bool", "Int", "Int64", "Duration", "Float64", "Uint", "Uint64"}:
            continue
        decls.append((method, match.group(2)))
    with_var = re.compile(rf"\b{re.escape(var_name)}\.(\w+Var)\(\s*[^,]+,\s*\"([^\"]+)\"\s*,")
    for match in with_var.finditer(chunk):
        method = match.group(1)[:-3]
        if method not in {"String", "Bool", "Int", "Int64", "Duration", "Float64", "Uint", "Uint64"}:
            continue
        decls.append((method, match.group(2)))
    return decls


def _handler_go_flags(chunk: str, functions: dict[str, str], seen: set[str] | None = None) -> list[str]:
    if seen is None:
        seen = set()
    decls = _go_flag_decls(chunk)
    for call in re.finditer(r":=\s*(\w+FlagSet)\s*\(", chunk):
        helper = call.group(1)
        if helper in functions and helper not in seen:
            seen.add(helper)
            decls = _go_flag_decls(functions[helper]) + decls
    names: list[str] = []
    for _, name in decls:
        if name not in names:
            names.append(name)
    return names


HANDLER_FUNCTION_OVERRIDES = {
    "version": None,
    "help": None,
    "model_connect": "runProviderConnect",
    "model_check": "runProviderCheck",
    "model_remove": "runProviderRemove",
    "model_list": "runModelList",
    "mcp_add": "runMCPUpsert",
    "mcp_remove": "runMCPRemove",
    "mcp_list": "runMCPList",
    "run": "runRunOnce",
    "runner_approve": "runRunnerApproval",
    "runner_revoke": "runRunnerApproval",
    "ps": "runPS",
    "serve": "runServer",
    "stack_ps": "runStackPS",
}


def _handler_function(handler: str) -> str:
    if handler in HANDLER_FUNCTION_OVERRIDES:
        return HANDLER_FUNCTION_OVERRIDES[handler]
    return "run" + "".join(part[:1].upper() + part[1:] for part in handler.split("_"))


def check_handler_flags() -> None:
    """Every implemented handler flag must match the registry (CLI-CMD-010/013)."""
    data = yaml.safe_load(COMMANDS.read_text(encoding="utf-8"))
    functions = _go_functions(ROOT / "internal" / "cli" / "commands")
    referenced: set[str] = set()
    for command in data["commands"]:
        handler = command.get("handler")
        if not handler:
            continue
        path = command["path"]
        if handler == "version":
            registered = {flag["name"] for flag in command.get("flags") or []}
            if registered != {"--json"}:
                raise ValueError(f"{path}: handler flag drift: expected ['--json'], got {sorted(registered)}")
            continue
        if handler == "help":
            if command.get("flags"):
                raise ValueError(f"{path}: help handler has no flags")
            continue
        function = _handler_function(handler)
        if function not in functions:
            raise ValueError(f"{path}: handler {handler} function {function} not found")
        referenced.add(function)
        implemented = {"--" + name for name in _handler_go_flags(functions[function], functions)}
        registered = {flag["name"] for flag in command.get("flags") or []}
        if implemented != registered:
            missing = sorted(implemented - registered)
            extra = sorted(registered - implemented)
            raise ValueError(
                f"{path}: handler flag drift (missing in registry: {missing}; not implemented: {extra})"
            )
    flagset_functions = {
        name for name, chunk in functions.items()
        if "flag.NewFlagSet" in chunk and name not in {"providerFlagSet", "mcpFlagSet", "printVersion"}
    }
    unmapped = sorted(flagset_functions - referenced)
    if unmapped:
        raise ValueError(f"Go flag handlers not mapped to registry commands: {unmapped}")


FORBIDDEN_HANDLER_PATTERNS = {
    "flag.NewFlagSet": r"\bflag\.NewFlagSet\b",
    "os.Getenv": r"\bos\.Getenv\b",
    "os.ReadFile": r"\bos\.ReadFile\b",
    "direct HTTP client": r"\bhttp\.(?:NewRequest\w*|Client\b|Get\b|Post\b|Head\b|DefaultClient\b)",
    "json.NewEncoder": r"\bjson\.NewEncoder\b",
    "os.Exit": r"\bos\.Exit\b",
    "log.Fatal": r"\blog\.(?:Fatal|Fatalf|Fatalln)\b",
}

PYTHON_ENTRYPOINT_HELPERS = {
    "execution/echo_runtime/src/levier_echo_runtime/app.py": "from levier_runtime.cli import run_cli",
    "execution/react_runtime/src/levier_react_runtime/__main__.py": "from levier_runtime.cli import run_cli",
    "execution/langgraph_runtime/src/levier_langgraph_runtime/__main__.py": "from levier_runtime.cli import run_cli",
    "execution/mcp_runtime/src/levier_mcp_runtime/__main__.py": "from levier_mcp_runtime.profile import profile_values",
    "sdk/python/src/levier_app/cli.py": "from .credentials import CredentialsError",
    "sdk/python/src/levier_app/credentials.py": "from . import _profile_resolution as _profile",
}


def _exception_matches(pattern: str, relative: str) -> bool:
    import fnmatch
    if pattern.endswith("/**"):
        prefix = pattern[:-3].rstrip("/")
        return relative == prefix or relative.startswith(prefix + "/")
    return fnmatch.fnmatch(relative, pattern)


def check_architecture(clauses: dict[str, list[str]]) -> None:
    """Static CLI-LAY-002/005/006/007 checks for handlers and cmd entrypoints."""
    exceptions = yaml.safe_load(EXCEPTIONS.read_text(encoding="utf-8")).get("exceptions", [])
    for path in sorted((ROOT / "cmd").rglob("*.go")):
        if path.name.endswith("_test.go"):
            continue
        text = path.read_text(encoding="utf-8")
        if not re.search(r"(?m)^package\s+main\s*$", text):
            relative = path.relative_to(ROOT).as_posix()
            raise ValueError(f"{relative}: cmd entrypoint must be package main (CLI-LAY-002)")
    for relative, helper in PYTHON_ENTRYPOINT_HELPERS.items():
        path = ROOT / relative
        if not path.is_file():
            raise ValueError(f"{relative}: registered Python CLI entrypoint is missing")
        text = path.read_text(encoding="utf-8")
        if helper not in text:
            raise ValueError(f"{relative}: Python CLI entrypoint must use shared helper {helper!r} (CLI-LAY-008)")
        python_violations = [
            label for label, pattern in (
                ("argparse parser", r"(?m)^\s*import\s+argparse\b"),
                ("direct os.environ read", r"\bos\.environ\b"),
                ("direct sys.exit", r"\bsys\.exit\b"),
            )
            if re.search(pattern, text)
        ]
        if python_violations:
            allowed = any(
                _exception_matches(str(item.get("pattern", "")), relative)
                and bool(set(item.get("clause_ids") or []) & {"CLI-LAY-005", "CLI-LAY-008"})
                for item in exceptions
            )
            if not allowed:
                raise ValueError(
                    f"{relative}: forbidden Python entrypoint logic {python_violations} without registered architecture exception"
                )
    for path in sorted((ROOT / "internal" / "cli" / "commands").rglob("*.go")):
        if path.name.endswith("_test.go"):
            continue
        relative = path.relative_to(ROOT).as_posix()
        text = path.read_text(encoding="utf-8")
        violations = [
            label for label, pattern in FORBIDDEN_HANDLER_PATTERNS.items()
            if re.search(pattern, text)
        ]
        if not violations:
            continue
        allowed = any(
            _exception_matches(str(item.get("pattern", "")), relative)
            and "CLI-LAY-005" in (item.get("clause_ids") or [])
            for item in exceptions
        )
        if not allowed:
            raise ValueError(
                f"{relative}: forbidden handler API usage {violations} without registered CLI-LAY-005 exception"
            )


def _expand_braces(pattern: str) -> list[str]:
    match = re.search(r"\{([^{}]+)\}", pattern)
    if not match:
        return [pattern]
    expanded = []
    for option in match.group(1).split(","):
        expanded.extend(_expand_braces(pattern[:match.start()] + option + pattern[match.end():]))
    return expanded


def check_exceptions(clauses: dict[str, list[str]]) -> None:
    data = yaml.safe_load(EXCEPTIONS.read_text(encoding="utf-8"))
    if data.get("schema_version") != 1:
        raise ValueError("architecture-exceptions.yaml: schema_version must be 1")
    version_path = ROOT / "VERSION"
    current_version = None
    if version_path.is_file():
        raw = version_path.read_text(encoding="utf-8").strip().lstrip("v")
        parts = raw.split(".")
        if len(parts) == 3 and all(part.isdigit() for part in parts):
            current_version = tuple(int(part) for part in parts)
    for item in data.get("exceptions", []):
        for key in ("id", "pattern", "reason", "owner", "expires_in"):
            if not item.get(key):
                raise ValueError(f"architecture exception missing {key}: {item}")
        if not re.fullmatch(r"\d+\.\d+\.\d+", str(item.get("expires_in"))):
            raise ValueError(f"{item['id']}: expires_in must be a target version (x.y.z)")
        if current_version is not None:
            expires = tuple(int(part) for part in str(item["expires_in"]).split("."))
            if expires <= current_version:
                raise ValueError(f"{item['id']}: architecture exception expired at {item['expires_in']}")
        pattern = str(item.get("pattern", "")).strip()
        if not pattern:
            raise ValueError(f"{item['id']}: pattern must not be empty")
        clause_ids = item.get("clause_ids")
        if not isinstance(clause_ids, list) or not clause_ids:
            raise ValueError(f"{item['id']}: clause_ids must be a non-empty list")
        if "CLI-LAY-005" in clause_ids:
            if not pattern or any(char in pattern for char in "*?[]{}"):
                raise ValueError(f"{item['id']}: CLI-LAY-005 exception must name one concrete file, got {pattern!r}")
            candidate = ROOT / pattern
            if not candidate.is_file():
                raise ValueError(f"{item['id']}: CLI-LAY-005 exception pattern {pattern!r} is not a file")
        if not any(
            pathlib.Path(match).is_file()
            for expansion in _expand_braces(pattern)
            for match in glob.glob(str(ROOT / expansion), recursive=True)
        ):
            raise ValueError(f"{item['id']}: exception pattern {pattern!r} matches no repository file")
        for clause_id in item.get("clause_ids", []):
            if clause_id not in clauses:
                raise ValueError(f"{item['id']}: unknown clause ID {clause_id}")


def _resolve_doc_command(
    tokens: list[str],
    commands: dict[str, dict],
    aliases: dict[str, str],
) -> tuple[dict | None, list[str]]:
    for index in range(len(tokens), 0, -1):
        candidate = " ".join(tokens[:index])
        if candidate in commands:
            command = commands[candidate]
            rest = tokens[index:]
            if command.get("role") == "alias" and command.get("target"):
                combined = str(command["target"]).split() + rest
                for sub_index in range(len(combined), 0, -1):
                    sub = " ".join(combined[:sub_index])
                    if sub in commands:
                        return commands[sub], combined[sub_index:]
                return None, rest
            return command, rest
    for index in range(1, len(tokens) + 1):
        candidate = " ".join(tokens[:index])
        if candidate in aliases and aliases[candidate]:
            combined = aliases[candidate].split() + tokens[index:]
            for sub_index in range(len(combined), 0, -1):
                sub = " ".join(combined[:sub_index])
                if sub in commands:
                    return commands[sub], combined[sub_index:]
    return None, tokens


def check_docs(clauses: dict[str, list[str]]) -> None:
    """Derived CLI reference docs must point to the spec and match the registry."""
    data = yaml.safe_load(COMMANDS.read_text(encoding="utf-8"))
    commands = {command["path"]: command for command in data["commands"]}
    aliases = {
        path: str(command.get("target", ""))
        for path, command in commands.items()
        if command.get("role") == "alias"
    }

    def validate_invocation(relative: str, line_number: int, text: str) -> None:
        tokens = text.split()
        if len(tokens) < 2 or tokens[0] != "levier":
            return
        first = tokens[1]
        if any(char in first for char in "|/<>") or first.startswith("-"):
            return
        command, rest = _resolve_doc_command(tokens[1:], commands, aliases)
        if command is None:
            raise ValueError(f"{relative}:{line_number}: unknown documented command: {text[:120]}")
        allowed = {f["name"] for f in command.get("flags", [])} | {"--help", "-h"}
        after_dash = False
        for token in rest:
            if token == "--":
                after_dash = True
                continue
            if after_dash:
                continue
            for match in re.findall(r"--[a-z0-9][a-z0-9-]*", token):
                if match not in allowed:
                    raise ValueError(
                        f"{relative}:{line_number}: undocumented flag {match} for `levier {command['path']}`"
                    )

    def check_fenced_usage(relative: str, line_number: int, first_line: str, text: str) -> None:
        tokens = first_line.split()
        if len(tokens) < 2 or tokens[0] != "levier":
            return
        command, _rest = _resolve_doc_command(tokens[1:], commands, aliases)
        if command is None or "[--" not in first_line:
            return
        missing = [
            flag["name"]
            for flag in command.get("flags", [])
            if flag["name"] not in text
        ]
        if missing:
            raise ValueError(
                f"{relative}:{line_number}: documented usage for `levier {command['path']}` omits registered flags {missing}"
            )

    for relative in (
        "docs/reference/CLI_REFERENCE.md",
        "docs/reference/OPERATIONS_SURFACE.md",
    ):
        path = ROOT / relative
        text = path.read_text(encoding="utf-8")
        if "CLI_PARADIGM.md" not in text[:2000]:
            raise ValueError(f"{relative}: missing normative CLI_PARADIGM.md reference")
        if re.search(r"(?m)(?:^|[^A-Za-z0-9_-])levier\s+provider\b", text):
            raise ValueError(f"{relative}: must not list the removed `levier provider` command")
        for clause_id in set(ANY_ID_RE.findall(text)):
            if clause_id not in clauses:
                raise ValueError(f"{relative}: unknown clause ID {clause_id}")
        in_fence = False
        pending_usage: tuple[int, str, str] | None = None
        for line_number, line in enumerate(text.splitlines(), 1):
            if line.lstrip().startswith("```"):
                if pending_usage is not None:
                    check_fenced_usage(relative, *pending_usage)
                    pending_usage = None
                in_fence = not in_fence
                continue
            for match in re.finditer(r"`(levier [^`]+)`", line):
                validate_invocation(relative, line_number, match.group(1).strip())
            if not in_fence:
                continue
            stripped = line.strip()
            if stripped.startswith("levier "):
                if pending_usage is not None:
                    check_fenced_usage(relative, *pending_usage)
                    pending_usage = None
                validate_invocation(relative, line_number, stripped)
                pending_usage = (line_number, stripped, stripped)
            elif pending_usage is not None and line.startswith(" ") and stripped and not stripped.startswith("#"):
                pending_usage = (pending_usage[0], pending_usage[1], pending_usage[2] + " " + stripped)
            else:
                if pending_usage is not None:
                    check_fenced_usage(relative, *pending_usage)
                    pending_usage = None
        if pending_usage is not None:
            check_fenced_usage(relative, *pending_usage)


def check_profile_fixtures() -> None:
    data = json.loads(PROFILE_FIXTURES.read_text(encoding="utf-8"))
    if data.get("version") != 1:
        raise ValueError("profile_cases.json: version must be 1")
    for section in ("profile_parse", "name_resolution", "server_resolution", "credentials_resolution"):
        if not data.get(section):
            raise ValueError(f"profile_cases.json: missing section {section}")
    registry_snapshot = ROOT / "internal" / "cli" / "registry" / "registry_gen.json"
    if not registry_snapshot.is_file():
        raise ValueError(f"missing generated registry snapshot: {registry_snapshot.relative_to(ROOT)}")
    json.loads(registry_snapshot.read_text(encoding="utf-8"))
    schema_dir = ROOT / "contracts" / "cli" / "schemas"
    for name in ("error-envelope.schema.json", "waiting.schema.json", "version.schema.json"):
        path = schema_dir / name
        if not path.is_file():
            raise ValueError(f"missing CLI schema asset: {path.relative_to(ROOT)}")
        json.loads(path.read_text(encoding="utf-8"))


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--write-traceability", action="store_true")
    args = parser.parse_args(argv)
    try:
        spec_text = SPEC.read_text(encoding="utf-8")
        clauses = parse_clauses(spec_text)
        check_continuity(clauses)
        check_spec_references(spec_text, clauses)
        check_handler_flags()
        check_architecture(clauses)
        expected = expected_traceability(clauses)
        if args.write_traceability:
            TRACEABILITY.write_text(
                yaml.safe_dump(expected, sort_keys=False, allow_unicode=True),
                encoding="utf-8",
                newline="\n",
            )
            print(f"wrote {TRACEABILITY.relative_to(ROOT)}")
        else:
            actual = yaml.safe_load(TRACEABILITY.read_text(encoding="utf-8"))
            if actual != expected:
                raise ValueError("traceability.yaml is out of date; run python scripts/cli_check.py --write-traceability")
        check_commands(clauses)
        check_exceptions(clauses)
        check_docs(clauses)
        check_profile_fixtures()
        print(f"CLI baseline check passed: {len(clauses)} clauses, {len(yaml.safe_load(COMMANDS.read_text(encoding='utf-8'))['commands'])} commands, {len(yaml.safe_load(COMMANDS.read_text(encoding='utf-8')).get('entrypoints', []))} entrypoints")
        return 0
    except Exception as exc:  # noqa: BLE001 - gate must report all validation failures
        print(f"CLI baseline check failed: {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
