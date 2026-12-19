"""Levier - external process, Compose, Python and wrapper functional tests."""

from __future__ import annotations

import json
import os
import shutil
import signal
import subprocess
import sys
import time
from pathlib import Path

from tests.functional.fake_control_plane import FakeControlPlane, json_response
from tests.functional.fake_tools import install_fake_tool, prepend_path, read_tool_records
from tests.functional.harness import FunctionalTestCase, ROOT


def _write_app_script(path: Path) -> None:
    path.write_text(
        "import json, os, pathlib, sys, time\n"
        "dump = os.environ.get('DUMP_PATH')\n"
        "if dump:\n"
        "    env = {\n"
        "        key: os.environ.get(key)\n"
        "        for key in (\n"
        "            'LEVIER_CREDENTIALS', 'LEVIER_APP_CREDENTIALS',\n"
        "            'LEVIER_SERVER', 'LEVIER_APP_MCP_REFS',\n"
        "            'LEVIER_RUNTIME_TOKEN', 'LEVIER_RUNTIME_NAME',\n"
        "            'LEVIER_MIDDLEWARE_ADDRESS', 'LEVIER_RUNTIME_CONFIG',\n"
        "        )\n"
        "    }\n"
        "    payload = {'argv': sys.argv, 'cwd': os.getcwd(), 'env': env}\n"
        "    if os.environ.get('READ_STDIN') == '1':\n"
        "        payload['stdin'] = sys.stdin.read()\n"
        "    tmp = dump + '.tmp'\n"
        "    pathlib.Path(tmp).write_text(json.dumps(payload), encoding='utf-8')\n"
        "    os.replace(tmp, dump)\n"
        "print(os.environ.get('APP_STDOUT', 'app child output'))\n"
        "if os.environ.get('APP_STDERR'):\n"
        "    print(os.environ['APP_STDERR'], file=sys.stderr)\n"
        "sleep_ms = int(os.environ.get('APP_SLEEP_MS', '0') or '0')\n"
        "if sleep_ms > 0:\n"
        "    time.sleep(sleep_ms / 1000.0)\n"
        "sys.exit(int(os.environ.get('APP_EXIT', '0') or '0'))\n",
        encoding="utf-8",
    )


def _write_signal_script(path: Path) -> None:
    path.write_text(
        "import json, os, pathlib, signal, sys, time\n"
        "if os.environ.get('READ_STDIN') == '1':\n"
        "    sys.stdin.read()\n"
        "def handle(signum, frame):\n"
        "    marker = os.environ.get('SIGNAL_MARKER')\n"
        "    if marker:\n"
        "        pathlib.Path(marker).write_text(f'signal-{signum}', encoding='utf-8')\n"
        "    sys.exit(0)\n"
        "signal.signal(signal.SIGINT, handle)\n"
        "signal.signal(signal.SIGTERM, handle)\n"
        "dump = os.environ.get('DUMP_PATH')\n"
        "if dump:\n"
        "    payload = {'argv': sys.argv, 'cwd': os.getcwd(), 'env': {k: os.environ.get(k) for k in ('LEVIER_CREDENTIALS', 'LEVIER_APP_CREDENTIALS', 'LEVIER_SERVER', 'LEVIER_RUNTIME_TOKEN')}}\n"
        "    tmp = dump + '.tmp'\n"
        "    pathlib.Path(tmp).write_text(json.dumps(payload), encoding='utf-8')\n"
        "    os.replace(tmp, dump)\n"
        "while True:\n"
        "    time.sleep(0.05)\n",
        encoding="utf-8",
    )


def _write_unhandled_signal_script(path: Path) -> None:
    path.write_text(
        "import os, pathlib, sys, time\n"
        "dump = os.environ.get('DUMP_PATH')\n"
        "if dump:\n"
        "    tmp = dump + '.tmp'\n"
        "    pathlib.Path(tmp).write_text('ready', encoding='utf-8')\n"
        "    os.replace(tmp, dump)\n"
        "while True:\n"
        "    time.sleep(0.05)\n",
        encoding="utf-8",
    )


def _kill_process_group(process: subprocess.Popen[bytes]) -> None:
    if process.poll() is not None:
        return
    try:
        os.killpg(os.getpgid(process.pid), signal.SIGKILL)
    except Exception:
        try:
            process.kill()
        except Exception:
            pass
    try:
        process.wait(timeout=5)
    except Exception:
        pass



class StackComposeProcessTest(FunctionalTestCase):
    def setUp(self) -> None:
        super().setUp()
        self.compose = self.write_compose_file(self.work / "docker-compose.yml")
        self.fake_bin = self.root / "fake-docker"
        install_fake_tool(self.fake_bin, "docker")
        self.record = self.root / "docker.jsonl"
        self.env_with_tools = prepend_path(self.env(), self.fake_bin)

    def _run(self, args: list[str], *, stdin: str | bytes | None = None, **extra_env: str):
        env = {
            "FAKE_TOOL_RECORD": str(self.record),
            "FAKE_TOOL_CAPTURE_ENV": "LEVIER_RUNTIME_HOST_WORKSPACE_ROOT,LEVIER_RUNTIME_HOST_REVISION_ROOT",
            **extra_env,
        }
        return self.run_command(
            [self.bin_path, *args],
            base_env=self.env_with_tools,
            stdin=stdin,
            env=env,
            merge_env=False,
        )

    def test_compose_command_mapping_and_stdio_forwarding(self) -> None:
        result = self._run(
            [
                "stack", "up",
                "--file", str(self.compose),
                "--project-directory", str(self.work),
                "--project-name", "demo",
                "--profile", "a,b",
                "--build",
            ],
            FAKE_TOOL_STDOUT="fake compose stdout",
            FAKE_TOOL_STDERR="fake compose stderr",
        )
        self.assertEqual(result.code, 0, result.diagnostic())
        self.assertIn("fake compose stdout", result.stdout)
        self.assertIn("fake compose stderr", result.stderr)
        records = read_tool_records(self.record)
        self.assertEqual(len(records), 1)
        args = records[0]["args"]
        self.assertEqual(args[:2], ["compose", "--file"])
        self.assertIn("--project-directory", args)
        self.assertEqual(args[args.index("--project-name") + 1], "demo")
        self.assertEqual(args.count("--profile"), 2)
        self.assertIn("up", args)
        self.assertIn("--build", args)
        self.assertIn("--detach", args)
        captured = records[0]["env"]
        self.assertEqual(
            Path(captured["LEVIER_RUNTIME_HOST_WORKSPACE_ROOT"]).resolve(),
            (self.work / "data" / "workspaces").resolve(),
        )
        self.assertEqual(
            Path(captured["LEVIER_RUNTIME_HOST_REVISION_ROOT"]).resolve(),
            (self.work / "data" / "revisions").resolve(),
        )

        self.record.unlink()
        result = self._run([
            "logs", "--file", str(self.compose),
            "--tail", "5", "--follow", "svc1", "svc2",
        ])
        self.assertEqual(result.code, 0, result.diagnostic())
        args = read_tool_records(self.record)[-1]["args"]
        for expected in ("logs", "--tail=5", "--follow", "svc1", "svc2"):
            self.assertIn(expected, args)

        self.record.unlink()
        result = self._run(["ps", "--file", str(self.compose)])
        self.assertEqual(result.code, 0, result.diagnostic())
        self.assertIn("ps", read_tool_records(self.record)[-1]["args"])

        self.record.unlink()
        result = self._run(["stack", "ps", "--file", str(self.compose)])
        self.assertEqual(result.code, 0, result.diagnostic())
        self.assertIn("ps", read_tool_records(self.record)[-1]["args"])

        self.record.unlink()
        result = self._run(["down", "--file", str(self.compose)])
        self.assertEqual(result.code, 0, result.diagnostic())
        args = read_tool_records(self.record)[-1]["args"]
        self.assertIn("down", args)
        self.assertIn("--remove-orphans", args)

        # Compose/child receives CLI stdin and stdout/stderr are forwarded.
        self.record.unlink()
        stdin_result = self._run(
            ["stack", "ps", "--file", str(self.compose)],
            stdin="compose-stdin-payload\n",
            FAKE_TOOL_READ_STDIN="1",
            FAKE_TOOL_ECHO_STDIN="1",
        )
        self.assertEqual(stdin_result.code, 0, stdin_result.diagnostic())
        self.assertIn("compose-stdin-payload", stdin_result.stdout)
        self.assertEqual(read_tool_records(self.record)[-1]["stdin"], "compose-stdin-payload\n")

    def test_up_dry_run_plan_and_compose_failure_missing_tool(self) -> None:
        dry = self.run_cli([
            "up", "--dry-run", "--file", str(self.compose), "--build",
            "--profile", "demo", "--mode", "containers", "--no-open",
        ])
        self.assertEqual(dry.code, 0, dry.diagnostic())
        self.assertIn("docker compose", dry.stdout)
        self.assertIn("up --detach", dry.stdout)
        self.assertIn("build", dry.stdout)
        self.assertFalse((self.work / ".env").exists())
        self.assertFalse((self.work / "data").exists())

        failed = self._run(["stack", "ps", "--file", str(self.compose)], FAKE_TOOL_EXIT="7")
        self.assertEqual(failed.code, 6, failed.diagnostic())
        self.assertIn("CHILD_PROCESS_FAILED", failed.stderr)
        self.assertIn("exit code 7", failed.stderr)

        empty_path = self.root / "empty-bin"
        empty_path.mkdir()
        missing = self.run_command(
            [self.bin_path, "stack", "ps", "--file", str(self.compose)],
            base_env=self.env({"PATH": str(empty_path)}),
            merge_env=False,
        )
        self.assertEqual(missing.code, 1, missing.diagnostic())
        self.assertIn("docker compose", missing.stderr.lower())

        self.record.unlink(missing_ok=True)
        dry_stack = self._run(["stack", "ps", "--file", str(self.compose), "--dry-run"])
        self.assertEqual(dry_stack.code, 0, dry_stack.diagnostic())
        self.assertIn("docker compose", dry_stack.stdout)
        self.assertEqual(read_tool_records(self.record), [])

    def test_logs_follow_signal_graceful_exit_zero(self) -> None:
        if os.name == "nt":
            self.skipTest(
                "POSIX signal forwarding for logs --follow is not implemented in the Windows harness; "
                "Linux/macOS CI must execute this case"
            )
        for sig in (signal.SIGINT, signal.SIGTERM):
            with self.subTest(signal=sig):
                self.record.unlink(missing_ok=True)
                env = self.env(
                    {"FAKE_TOOL_RECORD": str(self.record), "FAKE_TOOL_SLEEP_MS": "30000"},
                    base=self.env_with_tools,
                )
                process = subprocess.Popen(
                    [str(self.bin_path), "logs", "--follow", "--file", str(self.compose)],
                    cwd=str(self.work),
                    env=env,
                    stdin=subprocess.DEVNULL,
                    stdout=subprocess.PIPE,
                    stderr=subprocess.PIPE,
                )
                try:
                    deadline = time.time() + 10
                    while time.time() < deadline and not read_tool_records(self.record):
                        time.sleep(0.05)
                    self.assertTrue(read_tool_records(self.record), "logs --follow never started fake docker")
                    started = time.monotonic()
                    process.send_signal(sig)
                    stdout, stderr = process.communicate(timeout=5)
                    elapsed = time.monotonic() - started
                    self.assertLess(elapsed, 4.0, f"signal {sig} did not stop quickly")
                    self.assertEqual(
                        process.returncode,
                        0,
                        f"stdout={stdout.decode(errors='replace')}\nstderr={stderr.decode(errors='replace')}",
                    )
                finally:
                    if process.poll() is None:
                        process.kill()
                        process.wait(timeout=5)


class ChildProcessTest(FunctionalTestCase):
    def setUp(self) -> None:
        super().setUp()
        self.script = self.work / "app.py"
        _write_app_script(self.script)
        self.credentials = self.write_credentials(self.credentials_path("demo.json"))
        self.dump = self.root / "child-dump.json"

    def test_dev_env_cwd_stdio_and_exit_codes(self) -> None:
        result = self.run_cli(
            [
                "dev",
                "--file", str(self.script),
                "--python", sys.executable,
                "--credentials", str(self.credentials),
                "--server", "http://127.0.0.1:3500/",
                "--mcp-ref", "ref1,ref2",
            ],
            env={
                "DUMP_PATH": str(self.dump),
                "APP_STDOUT": "app-visible-stdout",
                "APP_STDERR": "app-visible-stderr",
                "READ_STDIN": "1",
            },
            stdin="stdin-from-parent\n",
        )
        self.assertEqual(result.code, 0, result.diagnostic())
        self.assertIn("app-visible-stdout", result.stdout)
        self.assertIn("app-visible-stderr", result.stderr)
        payload = json.loads(self.dump.read_text(encoding="utf-8"))
        self.assertEqual(payload.get("stdin"), "stdin-from-parent\n")
        self.assertEqual(Path(payload["cwd"]).resolve(), self.work.resolve())
        self.assertEqual(Path(payload["argv"][0]).resolve(), self.script.resolve())
        self.assertEqual(payload["env"]["LEVIER_CREDENTIALS"], str(self.credentials))
        self.assertEqual(payload["env"]["LEVIER_APP_CREDENTIALS"], str(self.credentials))
        self.assertEqual(payload["env"]["LEVIER_SERVER"], "http://127.0.0.1:3500")
        self.assertEqual(payload["env"]["LEVIER_APP_MCP_REFS"], "ref1,ref2")

        failed = self.run_cli(
            [
                "dev",
                "--file", str(self.script),
                "--python", sys.executable,
                "--credentials", str(self.credentials),
            ],
            env={"DUMP_PATH": str(self.dump), "APP_EXIT": "7"},
        )
        self.assertEqual(failed.code, 6, failed.diagnostic())
        self.assertIn("CHILD_PROCESS_FAILED", failed.stderr)
        self.assertIn("status 7", failed.stderr)

        missing_app = self.run_cli([
            "dev", "--file", str(self.root / "missing.py"),
            "--python", sys.executable, "--credentials", str(self.credentials),
        ])
        self.assertEqual(missing_app.code, 2, missing_app.diagnostic())
        missing_creds = self.run_cli([
            "dev", "--file", str(self.script), "--python", sys.executable,
            "--credentials", str(self.credentials_path("missing.json")),
        ])
        self.assertEqual(missing_creds.code, 3, missing_creds.diagnostic())
        missing_python = self.run_cli([
            "dev", "--file", str(self.script),
            "--python", str(self.root / "missing-python"),
            "--credentials", str(self.credentials),
        ])
        self.assertEqual(missing_python.code, 1, missing_python.diagnostic())

    def test_runtime_start_success_child_env_cwd_stdio(self) -> None:
        runtime_file = self.work / "runtime.py"
        _write_app_script(runtime_file)
        result = self.run_cli(
            [
                "runtime", "start",
                "--file", str(runtime_file),
                "--python", sys.executable,
                "--name", "runtime-child-test",
                "--token", "example-runtime-token",
                "--grpc", "127.0.0.1:3522",
            ],
            env={
                "DUMP_PATH": str(self.dump),
                "APP_STDOUT": "runtime child stdout",
                "APP_STDERR": "runtime child stderr",
                "READ_STDIN": "1",
            },
            stdin="runtime-stdin-payload\n",
        )
        self.assertEqual(result.code, 0, result.diagnostic())
        self.assertIn("runtime child stdout", result.stdout)
        self.assertIn("runtime child stderr", result.stderr)
        payload = json.loads(self.dump.read_text(encoding="utf-8"))
        self.assertEqual(Path(payload["argv"][0]).resolve(), runtime_file.resolve())
        self.assertEqual(Path(payload["cwd"]).resolve(), self.work.resolve())
        self.assertEqual(payload["stdin"], "runtime-stdin-payload\n")
        self.assertEqual(payload["env"]["LEVIER_RUNTIME_TOKEN"], "example-runtime-token")
        self.assertEqual(payload["env"]["LEVIER_RUNTIME_NAME"], "runtime-child-test")
        self.assertEqual(payload["env"]["LEVIER_MIDDLEWARE_ADDRESS"], "127.0.0.1:3522")

    def test_dev_and_runtime_start_forward_signals_to_child(self) -> None:
        if os.name == "nt":
            self.skipTest(
                "POSIX signal forwarding for dev/runtime start is not implemented in the Windows harness; "
                "Linux/macOS CI must execute this case"
            )
        script = self.work / "signal_app.py"
        _write_signal_script(script)
        cases = [
            ("dev", ["dev", "--file", str(script), "--python", sys.executable, "--credentials", str(self.credentials)]),
            ("runtime start", ["runtime", "start", "--file", str(script), "--python", sys.executable, "--token", "example-runtime-token"]),
        ]
        for label, args in cases:
            with self.subTest(label=label):
                dump = self.root / f"{label.replace(' ', '-')}-dump.json"
                marker = self.root / f"{label.replace(' ', '-')}-signal.marker"
                env = self.env({"DUMP_PATH": str(dump), "SIGNAL_MARKER": str(marker)})
                process = subprocess.Popen(
                    [str(self.bin_path), *args],
                    cwd=str(self.work),
                    env=env,
                    stdin=subprocess.DEVNULL,
                    stdout=subprocess.PIPE,
                    stderr=subprocess.PIPE,
                    start_new_session=True,
                )
                try:
                    deadline = time.time() + 10
                    while time.time() < deadline and not dump.is_file():
                        time.sleep(0.05)
                    self.assertTrue(dump.is_file(), f"{label} child did not start")
                    process.send_signal(signal.SIGINT)
                    stdout, stderr = process.communicate(timeout=5)
                    self.assertEqual(
                        process.returncode,
                        0,
                        f"{label}: stdout={stdout.decode(errors='replace')}\nstderr={stderr.decode(errors='replace')}",
                    )
                    self.assertTrue(marker.is_file(), f"{label} did not forward SIGINT")
                    self.assertIn("signal-2", marker.read_text(encoding="utf-8"))
                finally:
                    _kill_process_group(process)

        # A child terminated by the forwarded signal maps to exit code 6.
        unhandled = self.work / "unhandled_signal_app.py"
        _write_unhandled_signal_script(unhandled)
        dump = self.root / "unhandled-signal-dump.txt"
        env = self.env({"DUMP_PATH": str(dump)})
        process = subprocess.Popen(
            [
                str(self.bin_path), "dev", "--file", str(unhandled),
                "--python", sys.executable, "--credentials", str(self.credentials),
            ],
            cwd=str(self.work),
            env=env,
            stdin=subprocess.DEVNULL,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            start_new_session=True,
        )
        try:
            deadline = time.time() + 10
            while time.time() < deadline and not dump.is_file():
                time.sleep(0.05)
            self.assertTrue(dump.is_file(), "unhandled signal child did not start")
            process.send_signal(signal.SIGINT)
            stdout, stderr = process.communicate(timeout=5)
            self.assertEqual(
                process.returncode,
                6,
                f"stdout={stdout.decode(errors='replace')}\nstderr={stderr.decode(errors='replace')}",
            )
            self.assertIn("CHILD_PROCESS_FAILED", stderr.decode(errors="replace"))
        finally:
            _kill_process_group(process)

    def test_runtime_start_child_failure_and_missing_inputs(self) -> None:
        runtime_file = self.work / "runtime.py"
        _write_app_script(runtime_file)
        failed = self.run_cli(
            [
                "runtime", "start",
                "--file", str(runtime_file),
                "--python", sys.executable,
                "--token", "runtime-token",
            ],
            env={"APP_EXIT": "4"},
        )
        self.assertEqual(failed.code, 6, failed.diagnostic())
        self.assertIn("CHILD_PROCESS_FAILED", failed.stderr)

        missing_file = self.run_cli([
            "runtime", "start", "--file", str(self.root / "missing.py"),
            "--python", sys.executable, "--token", "runtime-token",
        ])
        self.assertEqual(missing_file.code, 2, missing_file.diagnostic())
        missing_python = self.run_cli([
            "runtime", "start", "--file", str(runtime_file),
            "--python", str(self.root / "missing-python"), "--token", "runtime-token",
        ])
        self.assertEqual(missing_python.code, 1, missing_python.diagnostic())

    def test_run_with_app_child_environment_and_json_stdout_isolation(self) -> None:
        with FakeControlPlane() as plane:
            status_calls = {"count": 0}
            baseline = {
                "status_version": 1,
                "service": "levier",
                "apps": {"registered": 1, "websocket_connections": 0},
            }
            connected = {
                "status_version": 1,
                "service": "levier",
                "apps": {"registered": 1, "websocket_connections": 1},
            }

            def status_responder(_request, _match):
                status_calls["count"] += 1
                body = connected if self.dump.exists() else baseline
                return json_response(200, body)

            plane.add_route("GET", "/status", status_responder)
            plane.add_json("POST", "/api/v1/runs", {
                "run_id": "run_with_app",
                "status": "queued",
                "ws_url": "/api/v1/ws",
                "ws_token": "ws-token",
            })
            result = self.run_cli(
                [
                    "run",
                    "--with-app",
                    "--app", str(self.script),
                    "--python", sys.executable,
                    "--credentials", str(self.credentials),
                    "--server", plane.url,
                    "--prompt", "hello",
                    "--no-watch",
                    "--json",
                ],
                env={
                    "DUMP_PATH": str(self.dump),
                    "APP_STDOUT": "APP_STDOUT_MUST_NOT_LEAK_TO_JSON",
                    "APP_SLEEP_MS": "4000",
                },
                timeout=20,
            )
            self.assertEqual(result.code, 0, result.diagnostic())
            payload = json.loads(result.stdout)
            self.assertEqual(payload["ok"], True)
            self.assertEqual(payload["run_id"], "run_with_app")
            self.assertNotIn("APP_STDOUT_MUST_NOT_LEAK_TO_JSON", result.stdout)
            self.assertTrue(self.dump.is_file(), "run --with-app did not start app.py")
            child = json.loads(self.dump.read_text(encoding="utf-8"))
            self.assertEqual(child["env"]["LEVIER_APP_CREDENTIALS"], str(self.credentials))
            self.assertEqual(child["env"]["LEVIER_CREDENTIALS"], str(self.credentials))
            self.assertEqual(child["env"]["LEVIER_SERVER"], plane.url)
            self.assertGreaterEqual(status_calls["count"], 2)
            requests = list(plane.requests)
            status_indices = [
                index for index, request in enumerate(requests)
                if request.method == "GET" and request.path == "/status"
            ]
            post_indices = [
                index for index, request in enumerate(requests)
                if request.method == "POST" and request.path == "/api/v1/runs"
            ]
            self.assertGreaterEqual(len(status_indices), 2)
            self.assertEqual(len(post_indices), 1)
            self.assertLess(status_indices[1], post_indices[0])

        missing_app = self.run_cli(
            [
                "run", "--with-app", "--app", str(self.root / "missing-app.py"),
                "--python", sys.executable, "--credentials", str(self.credentials),
                "--server", "http://127.0.0.1:1", "--prompt", "hello", "--no-watch", "--json",
            ]
        )
        self.assert_json_error(missing_app, exit_code=2)
        missing_python = self.run_cli(
            [
                "run", "--with-app", "--app", str(self.script),
                "--python", str(self.root / "missing-python"), "--credentials", str(self.credentials),
                "--server", "http://127.0.0.1:1", "--prompt", "hello", "--no-watch", "--json",
            ]
        )
        self.assert_json_error(missing_python, exit_code=1)


class WrapperProcessTest(FunctionalTestCase):
    def _wrapper_root(self, script_name: str, *, with_binary: bool = True) -> Path:
        root = self.root / f"wrapper-{script_name}"
        root.mkdir(parents=True, exist_ok=True)
        shutil.copy2(ROOT / script_name, root / script_name)
        if with_binary:
            bindir = root / "bin"
            install_fake_tool(bindir, "levier")
        return root

    def test_start_sh_translation_verbose_exit_and_missing_binary(self) -> None:
        if not shutil.which("sh"):
            self.skipTest("POSIX sh is not available on this runner")
        wrapper = self._wrapper_root("start.sh")
        record = self.root / "wrapper-sh.jsonl"

        result = self.run_shell_wrapper(
            wrapper / "start.sh",
            [
                "up",
                "--mode=host",
                "--profile", "a",
                "--profile=b",
                "--timeout", "5",
                "--dry-run",
                "--build",
                "--no-open",
                "--allow-weak-secrets",
                "--runner-config", "runner.yaml",
                "--file", "compose.yml",
            ],
            env={"FAKE_TOOL_RECORD": str(record), "PATH": prepend_path(self.env(), wrapper / "bin")["PATH"]},
        )
        self.assertEqual(result.code, 0, result.diagnostic())
        records = read_tool_records(record)
        self.assertEqual(len(records), 1)
        self.assertEqual(
            records[0]["args"],
            [
                "up",
                "--file", "compose.yml",
                "--profile", "a,b",
                "--mode", "host",
                "--runner-config", "runner.yaml",
                "--timeout", "5s",
                "--dry-run",
                "--no-open",
                "--build",
                "--allow-weak-secrets",
            ],
        )

        record.unlink()
        reset = self.run_shell_wrapper(
            wrapper / "start.sh",
            ["reset", "--yes", "--dry-run", "--file", "compose.yml"],
            env={"FAKE_TOOL_RECORD": str(record), "PATH": prepend_path(self.env(), wrapper / "bin")["PATH"]},
        )
        self.assertEqual(reset.code, 0, reset.diagnostic())
        self.assertEqual(
            read_tool_records(record)[-1]["args"],
            ["down", "--file", "compose.yml", "--dry-run", "--volumes", "--yes"],
        )

        record.unlink()
        verbose_env = {
            "FAKE_TOOL_RECORD": str(record),
            "PATH": prepend_path(self.env(), wrapper / "bin")["PATH"],
            "LEVIER_ADMIN_TOKEN": "example-wrapper-secret-env-token",
        }
        verbose = self.run_shell_wrapper(
            wrapper / "start.sh",
            ["logs", "--verbose", "--", "my-token-service", "--visible-arg"],
            env=verbose_env,
        )
        self.assertEqual(verbose.code, 0, verbose.diagnostic())
        self.assertIn("my-token-service", verbose.stderr)
        self.assertIn("--visible-arg", verbose.stderr)
        self.assertNotIn("'***'", verbose.stderr)
        self.assertNotIn("example-wrapper-secret-env-token", verbose.output)
        self.assertEqual(
            read_tool_records(record)[-1]["args"],
            ["logs", "--", "my-token-service", "--visible-arg"],
        )

        record.unlink()
        redacted = self.run_shell_wrapper(
            wrapper / "start.sh",
            ["logs", "--verbose", "--", "--token=secret-value", "--admin-token-file=secret-path-value"],
            env={**verbose_env, "FAKE_TOOL_RECORD": str(record)},
        )
        self.assertEqual(redacted.code, 0, redacted.diagnostic())
        self.assertIn("--token=***", redacted.stderr)
        self.assertIn("--admin-token-file=***", redacted.stderr)
        self.assertNotIn("secret-value", redacted.stderr)
        self.assertNotIn("secret-path-value", redacted.stderr)
        self.assertEqual(
            read_tool_records(record)[-1]["args"],
            ["logs", "--", "--token=secret-value", "--admin-token-file=secret-path-value"],
        )

        record.unlink()
        separated = self.run_shell_wrapper(
            wrapper / "start.sh",
            ["logs", "--verbose", "--", "--token", "secret-value", "--visible-arg"],
            env={**verbose_env, "FAKE_TOOL_RECORD": str(record)},
        )
        self.assertEqual(separated.code, 0, separated.diagnostic())
        self.assertIn("'***'", separated.stderr)
        self.assertNotIn("secret-value", separated.stderr)
        self.assertIn("--visible-arg", separated.stderr)
        self.assertEqual(
            read_tool_records(record)[-1]["args"],
            ["logs", "--", "--token", "secret-value", "--visible-arg"],
        )

        record.unlink()
        extra = self.run_shell_wrapper(
            wrapper / "start.sh",
            [
                "up", "--env-file", ".env.test", "--no-build", "--demo", "--all",
                "--build=false", "--allow-weak-secrets",
            ],
            env={"FAKE_TOOL_RECORD": str(record), "PATH": prepend_path(self.env(), wrapper / "bin")["PATH"]},
        )
        self.assertEqual(extra.code, 0, extra.diagnostic())
        extra_args = read_tool_records(record)[-1]["args"]
        for expected in ("up", "--env-file", ".env.test", "--no-build", "--demo", "--all", "--allow-weak-secrets"):
            self.assertIn(expected, extra_args)
        self.assertNotIn("--build", extra_args)

        invalid = self.run_shell_wrapper(
            wrapper / "start.sh",
            ["--definitely-unknown"],
            env={"PATH": prepend_path(self.env(), wrapper / "bin")["PATH"]},
        )
        self.assertEqual(invalid.code, 2, invalid.diagnostic())

        forwarded = self.run_shell_wrapper(
            wrapper / "start.sh",
            ["logs"],
            env={
                "PATH": prepend_path(self.env(), wrapper / "bin")["PATH"],
                "FAKE_TOOL_EXIT": "7",
            },
        )
        self.assertEqual(forwarded.code, 7, forwarded.diagnostic())

        # Dry-run must not create bin/levier; fake go receives `go run`.
        dry_wrapper = self.root / "wrapper-sh-dry"
        dry_wrapper.mkdir()
        shutil.copy2(ROOT / "start.sh", dry_wrapper / "start.sh")
        tools = self.root / "fake-go-sh"
        install_fake_tool(tools, "go")
        go_record = self.root / "fake-go-sh.jsonl"
        dry = self.run_shell_wrapper(
            dry_wrapper / "start.sh",
            ["--dry-run"],
            env={
                "FAKE_TOOL_RECORD": str(go_record),
                "PATH": prepend_path(self.env(), tools)["PATH"],
            },
        )
        self.assertEqual(dry.code, 0, dry.diagnostic())
        self.assertFalse((dry_wrapper / "bin").exists())
        self.assertEqual(read_tool_records(go_record)[-1]["args"], ["run", "./cmd/levier", "up", "--dry-run"])

        # Missing Levier and Go reports exit 1 with a fix. On Windows Git Bash
        # symlink shims are not reliable, so this subcase is POSIX-only.
        if os.name != "nt":
            missing_root = self.root / "wrapper-sh-missing"
            missing_root.mkdir()
            shutil.copy2(ROOT / "start.sh", missing_root / "start.sh")
            shim = self.root / "shim"
            shim.mkdir()
            dirname = shutil.which("dirname")
            if dirname:
                os.symlink(dirname, shim / "dirname")
            missing = self.run_shell_wrapper(
                missing_root / "start.sh",
                ["up"],
                env={"PATH": str(shim)},
            )
            self.assertEqual(missing.code, 1, missing.diagnostic())
            self.assertIn("levier CLI not found", missing.stderr)

    def test_start_ps1_translation_verbose_exit_and_dry_run(self) -> None:
        shell = shutil.which("pwsh") or shutil.which("powershell")
        if not shell:
            if os.name == "nt":
                self.fail("PowerShell is required on Windows for start.ps1 functional tests")
            self.skipTest("PowerShell (pwsh/powershell) is not installed on this runner")
        wrapper = self._wrapper_root("start.ps1")
        record = self.root / "wrapper-ps.jsonl"
        env = prepend_path(self.env(), wrapper / "bin")

        result = self.run_shell_wrapper(
            wrapper / "start.ps1",
            ["-DryRun", "-Mode", "host", "-Profile", "a", "-Timeout", "5", "up"],
            env={"FAKE_TOOL_RECORD": str(record), "PATH": env["PATH"]},
        )
        self.assertEqual(result.code, 0, result.diagnostic())
        self.assertEqual(
            read_tool_records(record)[-1]["args"],
            ["up", "--profile", "a", "--mode", "host", "--timeout", "5s", "--dry-run"],
        )

        record.unlink()
        reset = self.run_shell_wrapper(
            wrapper / "start.ps1",
            ["reset", "--dry-run", "--yes", "--file", "compose.yml"],
            env={"FAKE_TOOL_RECORD": str(record), "PATH": env["PATH"]},
        )
        self.assertEqual(reset.code, 0, reset.diagnostic())
        self.assertEqual(
            read_tool_records(record)[-1]["args"],
            ["down", "--file", "compose.yml", "--dry-run", "--volumes", "--yes"],
        )

        record.unlink()
        verbose_env = {
            "FAKE_TOOL_RECORD": str(record),
            "PATH": env["PATH"],
            "LEVIER_ADMIN_TOKEN": "example-wrapper-secret-env-token",
        }
        verbose = self.run_shell_wrapper(
            wrapper / "start.ps1",
            ["logs", "-Verbose", "--", "my-token-service", "--visible-arg"],
            env=verbose_env,
        )
        self.assertEqual(verbose.code, 0, verbose.diagnostic())
        self.assertIn("my-token-service", verbose.stderr)
        self.assertIn("--visible-arg", verbose.stderr)
        self.assertNotIn("example-wrapper-secret-env-token", verbose.output)
        self.assertEqual(
            read_tool_records(record)[-1]["args"],
            ["logs", "--", "my-token-service", "--visible-arg"],
        )

        record.unlink()
        redacted = self.run_shell_wrapper(
            wrapper / "start.ps1",
            ["logs", "-Verbose", "--", "--token=secret-value", "--admin-token-file=secret-path-value"],
            env={**verbose_env, "FAKE_TOOL_RECORD": str(record)},
        )
        self.assertEqual(redacted.code, 0, redacted.diagnostic())
        self.assertNotIn("secret-value", redacted.stderr)
        self.assertNotIn("secret-path-value", redacted.stderr)
        self.assertIn("--token=***", redacted.stderr)
        self.assertEqual(
            read_tool_records(record)[-1]["args"],
            ["logs", "--", "--token=secret-value", "--admin-token-file=secret-path-value"],
        )

        record.unlink()
        separated = self.run_shell_wrapper(
            wrapper / "start.ps1",
            ["logs", "-Verbose", "--", "--token", "secret-value", "--visible-arg"],
            env={**verbose_env, "FAKE_TOOL_RECORD": str(record)},
        )
        self.assertEqual(separated.code, 0, separated.diagnostic())
        self.assertIn("'***'", separated.stderr)
        self.assertNotIn("secret-value", separated.stderr)
        self.assertIn("--visible-arg", separated.stderr)
        self.assertEqual(
            read_tool_records(record)[-1]["args"],
            ["logs", "--", "--token", "secret-value", "--visible-arg"],
        )

        record.unlink()
        extra = self.run_shell_wrapper(
            wrapper / "start.ps1",
            ["up", "-EnvFile", ".env.test", "-NoBuild", "-Demo", "-All", "-Build=false", "-AllowWeakSecrets"],
            env=verbose_env,
        )
        self.assertEqual(extra.code, 0, extra.diagnostic())
        extra_args = read_tool_records(record)[-1]["args"]
        for expected in ("up", "--env-file", ".env.test", "--no-build", "--demo", "--all", "--allow-weak-secrets"):
            self.assertIn(expected, extra_args)
        self.assertNotIn("--build", extra_args)

        invalid = self.run_shell_wrapper(wrapper / "start.ps1", ["--definitely-unknown"], env={"PATH": env["PATH"]})
        self.assertEqual(invalid.code, 2, invalid.diagnostic())

        forwarded = self.run_shell_wrapper(
            wrapper / "start.ps1",
            ["logs"],
            env={"PATH": env["PATH"], "FAKE_TOOL_EXIT": "7"},
        )
        self.assertEqual(forwarded.code, 7, forwarded.diagnostic())

        # PowerShell dry-run with no levier binary uses go run and creates no bin.
        dry_wrapper = self.root / "wrapper-ps-dry"
        dry_wrapper.mkdir()
        shutil.copy2(ROOT / "start.ps1", dry_wrapper / "start.ps1")
        tools = self.root / "fake-go-ps"
        install_fake_tool(tools, "go")
        go_record = self.root / "fake-go-ps.jsonl"
        dry = self.run_shell_wrapper(
            dry_wrapper / "start.ps1",
            ["--dry-run"],
            env={
                "FAKE_TOOL_RECORD": str(go_record),
                "PATH": prepend_path(self.env(), tools)["PATH"],
            },
        )
        self.assertEqual(dry.code, 0, dry.diagnostic())
        self.assertFalse((dry_wrapper / "bin").exists())
        self.assertEqual(read_tool_records(go_record)[-1]["args"], ["run", "./cmd/levier", "up", "--dry-run"])

        # Missing launcher and Go reports exit 1 with a fix.
        missing_wrapper = self.root / "wrapper-ps-missing"
        missing_wrapper.mkdir()
        shutil.copy2(ROOT / "start.ps1", missing_wrapper / "start.ps1")
        empty_path = self.root / "ps-empty-path"
        empty_path.mkdir()
        missing = self.run_shell_wrapper(
            missing_wrapper / "start.ps1",
            ["up"],
            env={"PATH": str(empty_path)},
        )
        self.assertEqual(missing.code, 1, missing.diagnostic())
        self.assertIn("levier CLI not found", missing.stderr)
