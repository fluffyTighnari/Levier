#!/usr/bin/env python3
"""Run the offline Levier functional test suite and print a JSON summary.

Usage:
    python -m tests.functional.run [-v]
    python tests/functional/run.py -v

Set LEVIER_FUNCTIONAL_REPORT to write the JSON summary to a file.
Optional LEVIER_FUNCTIONAL_PATTERN selects a unittest discovery pattern.
"""

from __future__ import annotations

import argparse
import json
import os
import sys
import time
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

from tests.functional.harness import levier_binary  # noqa: E402


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("-v", "--verbose", action="store_true")
    parser.add_argument("--pattern", default=os.environ.get("LEVIER_FUNCTIONAL_PATTERN", "test_*.py"))
    args = parser.parse_args(argv)

    start = time.monotonic()
    try:
        binary = levier_binary()
        build_ok = True
        build_error = ""
    except Exception as exc:  # noqa: BLE001 - report build failures as test failure
        binary = None
        build_ok = False
        build_error = str(exc)

    if not build_ok:
        report = {
            "schema_version": 1,
            "suite": "functional",
            "ok": False,
            "binary": None,
            "tests_run": 0,
            "passed": 0,
            "failures": 0,
            "errors": 1,
            "unique_failed_tests": 1,
            "skipped": 0,
            "duration_seconds": round(time.monotonic() - start, 3),
            "failed_cases": ["build:levier"],
            "skipped_cases": [],
            "failure_details": [{"test": "build:levier", "detail": build_error[:1000]}],
            "coverage": None,
            "coverage_error": "",
            "zero_tests": False,
            "build_error": build_error,
        }
        _emit_report(report)
        return 1

    loader = unittest.TestLoader()
    suite = loader.discover(
        start_dir=str(ROOT / "tests" / "functional"),
        pattern=args.pattern,
        top_level_dir=str(ROOT),
    )
    runner = unittest.TextTestRunner(verbosity=2 if args.verbose else 1)
    result = runner.run(suite)
    duration = round(time.monotonic() - start, 3)

    failure_ids = sorted({test.id() for test, _ in result.failures})
    error_ids = sorted({test.id() for test, _ in result.errors})
    failed_cases = sorted(set(failure_ids) | set(error_ids))
    skipped_cases = [
        {"test": test.id(), "reason": reason}
        for test, reason in result.skipped
    ]
    failed_unique = set(failed_cases)
    skipped_unique = {item["test"] for item in skipped_cases}
    failed_without_skip = len(failed_unique - skipped_unique)
    passed = max(0, result.testsRun - failed_without_skip - len(skipped_unique))
    failure_details = []
    for test, traceback_text in [*result.failures, *result.errors]:
        lines = [line for line in traceback_text.strip().splitlines() if line.strip()]
        detail = lines[-1] if lines else ""
        failure_details.append({"test": test.id(), "detail": detail[:1000]})

    from tests.functional.coverage import build_coverage_summary

    coverage_error = ""
    try:
        coverage = build_coverage_summary()
        if coverage.get("errors"):
            coverage_error = "; ".join(str(item) for item in coverage["errors"][:10])
    except Exception as exc:  # noqa: BLE001 - coverage failure must fail the run
        coverage = {"errors": [str(exc)]}
        coverage_error = str(exc)

    zero_tests = result.testsRun == 0
    ok = result.wasSuccessful() and not coverage_error and not zero_tests
    report = {
        "schema_version": 1,
        "suite": "functional",
        "ok": ok,
        "binary": str(binary),
        "tests_run": result.testsRun,
        "passed": passed,
        "failures": len(result.failures),
        "errors": len(result.errors),
        "unique_failed_tests": len(failed_cases),
        "skipped": len(result.skipped),
        "duration_seconds": duration,
        "failed_cases": failed_cases,
        "skipped_cases": skipped_cases,
        "failure_details": failure_details,
        "coverage": coverage,
        "coverage_error": coverage_error,
        "zero_tests": zero_tests,
    }
    _emit_report(report)
    return 0 if ok else 1


def _emit_report(report: dict) -> None:
    text = json.dumps(report, ensure_ascii=False, sort_keys=True)
    print(f"FUNCTIONAL_TEST_REPORT {text}")
    path = os.environ.get("LEVIER_FUNCTIONAL_REPORT", "").strip()
    if path:
        destination = Path(path)
        destination.parent.mkdir(parents=True, exist_ok=True)
        destination.write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        print(f"functional report written to {destination}")


if __name__ == "__main__":
    raise SystemExit(main())
