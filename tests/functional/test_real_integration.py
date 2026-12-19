"""Levier - optional real dependency integration tests.

These tests are never part of the default offline contract: they only execute
when their explicit opt-in environment variable is set, and otherwise skip with
a visible reason in the JSON report.
"""

from __future__ import annotations

import os
import re
import shutil
import subprocess
from pathlib import Path

from tests.functional.harness import ROOT, FunctionalTestCase


class RealIntegrationOptInTest(FunctionalTestCase):
    def test_postgres_integration_is_opt_in(self) -> None:
        if os.environ.get("LEVIER_TEST_POSTGRES") != "1":
            self.skipTest("LEVIER_TEST_POSTGRES is not set to 1; real PostgreSQL tests are opt-in")
        dsn = os.environ.get("LEVIER_TEST_DATABASE_URL", "")
        if not dsn:
            self.skipTest("LEVIER_TEST_DATABASE_URL is required when LEVIER_TEST_POSTGRES=1")
        go = shutil.which("go")
        if not go:
            self.skipTest("go executable not found for real PostgreSQL integration")
        env = dict(os.environ)
        env["LEVIER_TEST_POSTGRES"] = "1"
        env["LEVIER_TEST_DATABASE_URL"] = dsn
        completed = subprocess.run(
            [
                go,
                "test",
                "./internal/platform/db",
                "./internal/controlplane/control",
                "./internal/ops/maintenance",
            ],
            cwd=str(ROOT),
            env=env,
            capture_output=True,
            text=True,
            timeout=600,
            check=False,
        )
        output = completed.stdout + completed.stderr
        for secret in (dsn,):
            if secret:
                output = output.replace(secret, "<REDACTED_DSN>")
        output = re.sub(r"postgres(?:ql)?://[^\s\"']+", "<REDACTED_DSN>", output)
        self.assertEqual(
            completed.returncode,
            0,
            f"real PostgreSQL integration failed:\n{output}",
        )

    def test_docker_e2e_is_opt_in(self) -> None:
        if os.environ.get("LEVIER_DOCKER_E2E") != "1":
            self.skipTest("LEVIER_DOCKER_E2E is not set to 1; real Docker E2E is opt-in")
        image = os.environ.get("LEVIER_DOCKER_E2E_IMAGE", "").strip()
        if not image:
            self.skipTest("LEVIER_DOCKER_E2E_IMAGE is required when LEVIER_DOCKER_E2E=1")
        go = shutil.which("go")
        if not go:
            self.skipTest("go executable not found for real Docker E2E")
        completed = subprocess.run(
            [
                go,
                "test",
                "./internal/runtime/sandbox",
                "-run",
                "TestSandboxE2EMatrix",
                "-count=1",
                "-timeout",
                "10m",
            ],
            cwd=str(ROOT),
            env={**os.environ, "LEVIER_DOCKER_E2E": "1"},
            capture_output=True,
            text=True,
            timeout=660,
            check=False,
        )
        self.assertEqual(completed.returncode, 0, completed.stdout + completed.stderr)

    def test_opt_in_targets_are_registered(self) -> None:
        makefile = (ROOT / "Makefile").read_text(encoding="utf-8")
        for target in ("functional-test:", "test-postgres:", "sandbox-e2e:"):
            self.assertIn(target, makefile)
        for script in (
            "tests/e2e/global_cli_e2e.sh",
            "tests/e2e/demo.sh",
            "tests/e2e/mcp_e2e.sh",
        ):
            self.assertTrue((ROOT / script).is_file(), f"missing opt-in E2E script: {script}")
