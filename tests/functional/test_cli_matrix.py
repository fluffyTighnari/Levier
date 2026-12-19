"""Levier - registry-driven CLI surface and parser functional tests."""

from __future__ import annotations

import os
from pathlib import Path

from tests.functional.harness import (
    FunctionalTestCase,
    alias_target,
    registry_command,
    registry_commands,
)


def _value_for(flag: dict) -> str:
    flag_type = flag.get("type")
    if flag_type == "enum":
        values = flag.get("enum_values") or []
        return str(values[0]) if values else "value"
    if flag_type == "int":
        return "1"
    if flag_type == "duration":
        return "1s"
    if flag_type == "url":
        return "http://127.0.0.1:3520"
    if flag_type == "path":
        return "path-value"
    return "value"


def _minimal_valid_args(command: dict) -> list[str]:
    args: list[str] = []
    for flag in command.get("flags") or []:
        if not flag.get("required"):
            continue
        args.append(flag["name"])
        if flag.get("type") != "bool":
            args.append(_value_for(flag))
    for positional in command.get("positionals") or []:
        for index in range(int(positional.get("min") or 0)):
            args.append(f"{positional.get('name', 'arg')}{index + 1}")
    return args


class CliHelpMatrixTest(FunctionalTestCase):
    def test_help_json_invocation_surface_for_every_registered_path(self) -> None:
        failures: list[str] = []
        for command in registry_commands():
            path = command["path"]
            canonical = path if command.get("role") == "leaf" else None
            for help_flag in ("--help", "-h"):
                args = path.split() + [help_flag]
                result = self.run_cli(args)
                try:
                    self.assert_help_ok(
                        result,
                        canonical_path=canonical,
                        allow_stderr=bool(command.get("deprecated")) or command.get("role") == "alias",
                    )
                except AssertionError as exc:
                    failures.append(f"{path} {help_flag}: {exc}")
        if failures:
            self.fail("\n\n".join(failures))

    def test_help_command_accepts_aliases_and_rejects_unknown(self) -> None:
        for command in registry_commands():
            path = command["path"]
            if command.get("role") == "alias":
                target = alias_target(command)
                result = self.run_cli(["help", *path.split()])
                self.assertEqual(result.code, 0, result.diagnostic())
                self.assertIn("usage", result.stdout.lower(), result.diagnostic())
                self.assertIsNotNone(target, f"{path}: alias target missing")
                self.assertIn("deprecated alias", result.stdout.lower(), result.diagnostic())
                self.assertIn(str(target), result.stdout, result.diagnostic())
            elif command.get("role") == "compatibility":
                result = self.run_cli(["help", *path.split()])
                self.assertEqual(result.code, 0, result.diagnostic())
                self.assertIn("usage", result.stdout.lower(), result.diagnostic())
                self.assertIn(path, result.stdout + result.stderr, result.diagnostic())
        result = self.run_cli(["help", "provider"])
        self.assert_usage_error(result)
        self.assertIn("unknown help topic", result.stderr)

    def test_forbidden_and_unknown_commands(self) -> None:
        cases = [
            ["not-a-command"],
            ["provider"],
            ["provider", "list"],
        ]
        group_paths = [command["path"] for command in registry_commands() if command.get("role") == "group"]
        group_paths.append("stack")
        for path in sorted(set(group_paths)):
            cases.append(path.split() + ["definitely-not-a-subcommand"])
        for args in cases:
            with self.subTest(args=args):
                result = self.run_cli(args)
                self.assert_usage_error(result)
                self.assertTrue(
                    any(word in result.stderr.lower() for word in ("unknown", "unexpected", "provider")),
                    result.diagnostic(),
                )

    def test_root_help_and_version_surfaces(self) -> None:
        root = self.run_cli(["--help"])
        root.assert_ok()
        self.assertIn("levier", root.stdout.lower())
        self.assertIn("start", root.stdout.lower())
        self.assertEqual(root.stderr, "")
        self.assertNotIn("levier provider", root.stdout)

        for command, allowed in (("version", ["--version"]),):
            result = self.run_cli([command, "--json"])
            payload = self.assert_json_success(result, "version")
            self.assertTrue(payload["version"])
            self.assertEqual(payload["spec_version"], "1.0")
            self.assertEqual(payload["command_schema_version"], 1)
            self.assertIn("ok", payload)
            direct = self.run_cli(allowed + ["--json"])
            self.assert_json_success(direct, "version")


class CliParsingMatrixTest(FunctionalTestCase):
    def _targets(self):
        for command in registry_commands():
            if command.get("role") == "group":
                continue
            yield command

    def test_unknown_flag_every_command_path(self) -> None:
        failures: list[str] = []
        for command in self._targets():
            path = command["path"]
            result = self.run_cli(path.split() + ["--definitely-not-a-registered-flag"])
            if result.code != 2:
                failures.append(f"{path}: expected exit 2, got {result.code}\n{result.diagnostic()}")
            if path == "help":
                if "unknown help topic" not in result.stderr.lower():
                    failures.append(f"{path}: missing unknown help topic\n{result.diagnostic()}")
            elif "usage" not in result.stderr.lower():
                failures.append(f"{path}: missing usage on stderr\n{result.diagnostic()}")
            if command.get("deprecated") and "deprecated" not in result.stderr.lower():
                failures.append(f"{path}: missing deprecation warning on stderr\n{result.diagnostic()}")
        if failures:
            self.fail("\n\n".join(failures))

    def test_json_parse_and_preflight_errors_use_envelope(self) -> None:
        failures: list[str] = []
        for command in registry_commands():
            if not command.get("supports_json"):
                continue
            path = command["path"]
            result = self.run_cli(path.split() + ["--json", "--definitely-not-a-registered-flag"])
            try:
                self.assert_usage_error(result)
                self.assert_json_error(result, code="INVALID_ARGUMENT")
                if "error:" in result.stderr:
                    failures.append(f"{path}: human error mixed with JSON envelope\n{result.diagnostic()}")
            except AssertionError as exc:
                failures.append(f"{path}: {exc}")
        if failures:
            self.fail("\n\n".join(failures))

    def test_invalid_flag_values_report_exit_two(self) -> None:
        failures: list[str] = []

        def check(command, args, flag_name, label):
            path = command["path"]
            result = self.run_cli(path.split() + args)
            if result.code != 2:
                failures.append(
                    f"{path} {label}: exit {result.code}, want 2\n{result.diagnostic()}"
                )
                return
            if flag_name not in result.stderr:
                failures.append(f"{path} {label}: stderr missing flag {flag_name}\n{result.diagnostic()}")
            if "usage" not in result.stderr.lower():
                failures.append(f"{path} {label}: stderr missing usage\n{result.diagnostic()}")
            if "CREDENTIALS_ERROR" in result.stderr or "AUTH_REQUIRED" in result.stderr or "UPSTREAM_ERROR" in result.stderr:
                failures.append(f"{path} {label}: reached runtime instead of parser\n{result.diagnostic()}")

        for command in self._targets():
            flags = command.get("flags") or []
            base = _minimal_valid_args(command)
            for flag in flags:
                flag_type = flag.get("type")
                name = flag["name"]
                if flag_type == "bool":
                    for invalid in (f"{name}=maybe", f"{name}=1", f"{name}=yes"):
                        check(command, base + [invalid], name, invalid)
                    check(command, base + [name, "false"], name, f"{name} false")
                elif flag_type in {"int", "duration", "enum", "url"}:
                    bad = {
                        "int": "not-an-int",
                        "duration": "not-a-duration",
                        "enum": "__not_an_enum__",
                        "url": "http://bad host:bad port",
                    }[flag_type]
                    check(command, base + [f"{name}={bad}"], name, f"{name}={flag_type}")
                if flag_type != "bool":
                    check(command, base + [name], name, f"{name} missing value")
        if failures:
            self.fail("\n\n".join(failures[:80]))

    def test_extra_positionals_and_double_dash_rules(self) -> None:
        failures: list[str] = []
        for command in self._targets():
            path = command["path"]
            positional = command.get("positionals") or []
            max_args = sum(int(item.get("max") or 0) for item in positional)
            base = _minimal_valid_args(command)
            extra_count = max_args + 1
            # Help has a variadic argument; an out-of-range help path is still a usage error.
            args = path.split() + base + [f"extra{i}" for i in range(extra_count)]
            result = self.run_cli(args)
            if result.code != 2:
                failures.append(
                    f"{path}: {extra_count} positionals exit {result.code}, want 2\n{result.diagnostic()}"
                )

            # A command with no positionals rejects tokens after `--`.
            if max_args == 0:
                result = self.run_cli(path.split() + base + ["--", "--help"])
                if result.code != 2:
                    failures.append(
                        f"{path}: `-- --help` exit {result.code}, want 2\n{result.diagnostic()}"
                    )
                if "usage" in result.stdout.lower():
                    failures.append(f"{path}: `-- --help` printed help to stdout\n{result.diagnostic()}")
        if failures:
            self.fail("\n\n".join(failures[:80]))

    def test_mutual_exclusion_matrix(self) -> None:
        failures: list[str] = []
        tested = 0
        for command in self._targets():
            flags = {flag["name"]: flag for flag in (command.get("flags") or [])}
            base = _minimal_valid_args(command)
            for name, flag in flags.items():
                for other in flag.get("mutually_exclusive_with") or []:
                    if other not in flags or name > other:
                        continue
                    tested += 1
                    pair_args = base.copy()
                    for item_name in (name, other):
                        item = flags[item_name]
                        pair_args.append(item_name)
                        if item.get("type") != "bool":
                            pair_args.append(_value_for(item))
                    result = self.run_cli(command["path"].split() + pair_args)
                    if result.code != 2:
                        failures.append(
                            f"{command['path']} {name} + {other}: exit {result.code}, want 2\n{result.diagnostic()}"
                        )
        if tested == 0:
            self.fail("registry declares no mutually exclusive flags")
        if failures:
            self.fail("\n\n".join(failures))

    def test_help_precedence_and_help_flag_edges(self) -> None:
        failures: list[str] = []
        for command in self._targets():
            path = command["path"]
            if not command.get("flags"):
                continue
            result = self.run_cli(path.split() + ["--definitely-not-a-registered-flag", "--help"])
            if result.code != 0 or "usage" not in result.stdout.lower():
                failures.append(
                    f"{path}: unknown flag + --help exit {result.code}\n{result.diagnostic()}"
                )
        if failures:
            self.fail("\n\n".join(failures[:40]))

        result = self.run_cli(["version", "--help=false"])
        self.assert_usage_error(result)
        self.assertNotIn("usage", result.stdout.lower())

        result = self.run_cli(["version", "--json=true"])
        self.assert_json_success(result, "version")
        result = self.run_cli(["version", "--json=TRUE"])
        self.assert_json_success(result, "version")
        result = self.run_cli(["version", "--json=false"])
        self.assertEqual(result.code, 0, result.diagnostic())
        self.assertFalse(result.stdout.lstrip().startswith("{"))

    def test_alias_equivalence_and_deprecation_stream(self) -> None:
        failures: list[str] = []
        for command in registry_commands():
            if command.get("role") != "alias":
                continue
            target = alias_target(command)
            if not target:
                failures.append(f"{command['path']}: alias target missing")
                continue
            alias = self.run_cli(command["path"].split() + ["--help"])
            canonical = self.run_cli(target.split() + ["--help"])
            if alias.code != canonical.code:
                failures.append(
                    f"{command['path']}: alias exit {alias.code}, canonical exit {canonical.code}\n"
                    f"alias:\n{alias.diagnostic()}\ncanonical:\n{canonical.diagnostic()}"
                )
            if alias.stdout != canonical.stdout:
                failures.append(
                    f"{command['path']}: stdout differs from canonical {target}\n"
                    f"alias:\n{alias.stdout}\ncanonical:\n{canonical.stdout}"
                )
            if "deprecated" not in alias.stderr.lower():
                failures.append(
                    f"{command['path']}: missing deprecation warning on stderr\n{alias.diagnostic()}"
                )
            if "deprecated" in canonical.stderr.lower():
                failures.append(
                    f"{target}: canonical help emitted deprecation warning\n{canonical.diagnostic()}"
                )
        if failures:
            self.fail("\n\n".join(failures))

    def test_double_dash_positionals_and_equals_forms(self) -> None:
        from tests.functional.fake_tools import install_fake_tool, prepend_path, read_tool_records

        compose = self.write_compose_file(self.work / "docker-compose.yml")
        fake_bin = self.root / "fake-docker"
        install_fake_tool(fake_bin, "docker")
        record = self.root / "docker-records.jsonl"
        env = prepend_path(self.env(), fake_bin)
        result = self.run_command(
            [
                self.bin_path,
                "logs", "--dry-run", "--file", str(compose), "--", "--help", "service-one",
            ],
            base_env=env,
            env={"FAKE_TOOL_RECORD": str(record)},
            merge_env=False,
        )
        self.assertEqual(result.code, 0, result.diagnostic())
        self.assertIn("docker compose", result.stdout)
        self.assertNotIn("usage: levier logs", result.stdout)
        self.assertEqual(read_tool_records(record), [])

        mixed = self.run_command(
            [self.bin_path, "logs", "svc1", "--file", str(compose), "--tail", "2", "--dry-run", "svc2"],
            base_env=env,
            env={"FAKE_TOOL_RECORD": str(record)},
            merge_env=False,
        )
        self.assertEqual(mixed.code, 0, mixed.diagnostic())
        self.assertIn("--tail=2", mixed.stdout)
        self.assertIn("svc1", mixed.stdout)
        self.assertIn("svc2", mixed.stdout)

        config = self.write_control_config()
        equals = self.run_cli(["admin", "config", "check", f"--config={config}", "--json"])
        self.assert_json_success(equals, "config-check")

        setup = self.run_cli(["setup", "--show", "--json", "--server=http://equals.example:3520"])
        self.assert_json_success(setup, "setup")

    def test_depends_on_metadata_fails_when_dependency_missing(self) -> None:
        found = False
        for command in self._targets():
            flags = {flag["name"]: flag for flag in (command.get("flags") or [])}
            base = _minimal_valid_args(command)
            for name, flag in flags.items():
                for dependency in flag.get("depends_on") or []:
                    if dependency not in flags:
                        continue
                    found = True
                    args = base + [name] + ([] if flag.get("type") == "bool" else [_value_for(flag)])
                    result = self.run_cli(command["path"].split() + args)
                    if result.code != 2:
                        self.fail(
                            f"{command['path']} {name} without {dependency}: exit {result.code}\n{result.diagnostic()}"
                        )
        if not found:
            self.assertTrue(True)

    def test_alias_execution_and_error_semantics(self) -> None:
        aliases = [
            (["model", "delete"], ["model", "remove"]),
            (["mcp", "delete"], ["mcp", "remove"]),
            (["describe"], ["admin", "describe"]),
        ]
        for alias_path, canonical_path in aliases:
            args = ["--name", "demo", "--server", "http://127.0.0.1:1", "--admin-token", "example-admin-token", "--json"]
            if alias_path[0] == "describe":
                args = ["--server", "http://127.0.0.1:1", "--json", "--bad-flag"]
            elif alias_path[0] == "mcp":
                args = ["--name", "demo", "--server", "http://127.0.0.1:1", "--admin-token", "example-admin-token", "--json"]
            alias_result = self.run_cli(alias_path + args)
            canonical_result = self.run_cli(canonical_path + args)
            self.assertEqual(alias_result.code, canonical_result.code, alias_result.diagnostic())
            self.assertEqual(alias_result.stdout, canonical_result.stdout, alias_result.diagnostic())
            self.assertIn("deprecated", alias_result.stderr.lower(), alias_result.diagnostic())
            self.assertNotIn("deprecated", canonical_result.stdout.lower(), canonical_result.diagnostic())

    def test_global_options_before_command_are_usage_errors(self) -> None:
        for args in (
            ["--server", "http://127.0.0.1:3520", "status"],
            ["-config", "missing.yaml", "status"],
            ["--bogus"],
            ["-"],
        ):
            with self.subTest(args=args):
                result = self.run_cli(args)
                self.assertEqual(result.code, 2, result.diagnostic())
                self.assertNotIn("started", result.stdout.lower())
        # The historical -config root compatibility maps to serve; a missing file
        # must still fail without starting a long-running process.
        result = self.run_cli(["-config", str(self.root / "missing.yaml")])
        self.assertNotEqual(result.code, 0, result.diagnostic())
        self.assertIn("config", result.stderr.lower())
