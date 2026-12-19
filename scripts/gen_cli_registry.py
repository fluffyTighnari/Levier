#!/usr/bin/env python3
"""Levier — generate internal/cli/registry/registry_gen.json from commands.yaml.

commands.yaml remains the single source of truth (docs/specs/CLI_PARADIGM.md
CLI-CMD-009/013). The Go kernel embeds a generated JSON snapshot so it never
reads repository files at runtime.

Usage:
    python scripts/gen_cli_registry.py
    python scripts/gen_cli_registry.py --check
"""

from __future__ import annotations

import argparse
import json
import pathlib
import sys

import jsonschema
import yaml

ROOT = pathlib.Path(__file__).resolve().parents[1]
SOURCE = ROOT / "contracts" / "cli" / "commands.yaml"
TARGET = ROOT / "internal" / "cli" / "registry" / "registry_gen.json"


SCHEMA = ROOT / "contracts" / "cli" / "commands.schema.json"


def render() -> str:
    data = yaml.safe_load(SOURCE.read_text(encoding="utf-8"))
    schema = json.loads(SCHEMA.read_text(encoding="utf-8"))
    jsonschema.validate(instance=data, schema=schema)
    # Deterministic canonical JSON snapshot (sorted keys, UTF-8, LF, newline).
    return json.dumps(data, ensure_ascii=False, indent=2, sort_keys=True) + "\n"


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true", help="verify generated file is up to date")
    args = parser.parse_args(argv)
    try:
        expected = render()
    except Exception as exc:  # noqa: BLE001 - generator must report failures
        print(f"registry generation failed: {exc}", file=sys.stderr)
        return 1
    if args.check:
        if not TARGET.is_file():
            print(f"{TARGET.relative_to(ROOT)} is missing; run python scripts/gen_cli_registry.py", file=sys.stderr)
            return 1
        actual = TARGET.read_text(encoding="utf-8")
        if actual != expected:
            print(
                f"{TARGET.relative_to(ROOT)} is out of date; run python scripts/gen_cli_registry.py",
                file=sys.stderr,
            )
            return 1
        print(f"registry snapshot is up to date: {TARGET.relative_to(ROOT)}")
        return 0
    TARGET.parent.mkdir(parents=True, exist_ok=True)
    TARGET.write_text(expected, encoding="utf-8", newline="\n")
    print(f"wrote {TARGET.relative_to(ROOT)}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
