"""Levier — RuntimeChannel cross-language golden test.

Parses the shared contract fixtures with the generated Python stubs and
checks that the canonical proto JSON round-trips without loss.

Copyright 2026 The Levier Authors.
"""

import json
import os
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

from google.protobuf import json_format

from middleware.runtime.v1 import runtime_pb2

ROOT = Path(__file__).resolve().parents[2]
for _path in (
    ROOT / "sdk" / "python" / "src",
    ROOT / "sdk" / "levier" / "src",
):
    _value = str(_path)
    if _value not in sys.path:
        sys.path.insert(0, _value)


def _normalize_json_numbers(value):
    if isinstance(value, float) and value.is_integer():
        return int(value)
    if isinstance(value, dict):
        return {key: _normalize_json_numbers(item) for key, item in value.items()}
    if isinstance(value, list):
        return [_normalize_json_numbers(item) for item in value]
    return value


class ContractGoldenTest(unittest.TestCase):
    def test_envelopes_round_trip(self) -> None:
        path = Path(__file__).resolve().parent / "envelopes.json"
        fixtures = json.loads(path.read_text(encoding="utf-8"))

        for index, raw in enumerate(fixtures["messages"]):
            message = runtime_pb2.Envelope()
            json_format.Parse(json.dumps(raw), message)
            got = json_format.MessageToDict(
                message,
                preserving_proto_field_name=True,
            )
            self.assertEqual(
                _normalize_json_numbers(got),
                _normalize_json_numbers(raw),
                f"fixture {index} round-trip mismatch",
            )

    def test_legacy_envelopes_round_trip(self) -> None:
        path = Path(__file__).resolve().parent / "envelopes_legacy.json"
        fixtures = json.loads(path.read_text(encoding="utf-8"))
        for index, raw in enumerate(fixtures["messages"]):
            message = runtime_pb2.Envelope()
            json_format.Parse(json.dumps(raw), message)
            got = json_format.MessageToDict(message, preserving_proto_field_name=True)
            self.assertEqual(
                _normalize_json_numbers(got),
                _normalize_json_numbers(raw),
                f"legacy fixture {index} round-trip mismatch",
            )
            self.assertEqual(message.task_assign.input[0].tool_call_id, "")
            self.assertEqual(len(message.task_assign.input[0].tool_calls), 0)
            self.assertEqual(message.task_assign.tools[0].timeout_ms, 0)

    def test_sdk_contract_registry_is_consistent(self) -> None:
        root = Path(__file__).resolve().parents[2]
        sdk_contract = root / "contracts" / "sdk"
        schema = json.loads(
            (sdk_contract / "canonical-models.schema.json").read_text(encoding="utf-8")
        )
        capabilities = json.loads(
            (sdk_contract / "capabilities.json").read_text(encoding="utf-8")
        )
        operations = json.loads(
            (sdk_contract / "operations.json").read_text(encoding="utf-8")
        )
        for definition in (
            "Error",
            "ToolSpec",
            "ToolCall",
            "ToolResult",
            "Message",
            "ModelProfile",
            "Timeouts",
            "Event",
            "SessionRef",
        ):
            self.assertIn(definition, schema["$defs"])
        self.assertEqual(capabilities["schema_version"], "1")
        self.assertEqual(operations["schema_version"], "1")

        from levier_runtime.driver import CAPABILITY_NAMES

        self.assertEqual(
            set(capabilities["runtime_capabilities"]["items"]),
            set(CAPABILITY_NAMES),
        )
        named = {item["name"] for item in operations["operations"]}
        for required in (
            "run.submit",
            "tool.call",
            "context.attach",
            "context.get",
            "context.events",
            "context.rotate",
            "context.load",
            "checkpoint.save",
        ):
            self.assertIn(required, named)

        # The Python App hello fixture and the canonical feature registry must
        # describe the same protocol feature vocabulary.
        hello = json.loads(
            (root / "sdk" / "python" / "tests" / "fixtures" / "hello.json").read_text(
                encoding="utf-8"
            )
        )
        self.assertEqual(
            hello["capabilities"],
            capabilities["app_features"]["names"],
        )

    def test_sdk_profile_resolution_is_synced_and_shared(self) -> None:
        root = Path(__file__).resolve().parents[2]
        canonical = (root / "contracts" / "sdk" / "profile_resolution.py").read_bytes()
        for relative in (
            "sdk/python/src/levier_app/_profile_resolution.py",
            "execution/runtime_sdk/src/levier_runtime/_profile_resolution.py",
            "execution/mcp_runtime/src/levier_mcp_runtime/_profile_resolution.py",
        ):
            self.assertEqual(
                (root / relative).read_bytes(),
                canonical,
                f"{relative} is out of sync with contracts/sdk/profile_resolution.py",
            )

        from levier_app.credentials import (
            default_credentials_path,
            profile_path as app_profile_path,
            profile_values as app_profile_values,
            resolve_server,
            Credentials,
            Secret,
        )
        from levier_runtime.profile import (
            default_middleware_address,
            default_mcp_socket,
            default_runtime_config,
            profile_path as runtime_profile_path,
            profile_values as runtime_profile_values,
        )

        with tempfile.TemporaryDirectory() as directory:
            home = Path(directory)
            credentials_file = home / "creds" / "demo.json"
            (home / "config.yaml").write_text(
                "server: http://profile-host:3520/\n"
                f"credentials: {credentials_file}\n"
                f"runtime_config: {home / 'runtime.yaml'}\n"
                f"mcp_socket: {home / 'mcp.sock'}\n",
                encoding="utf-8",
            )
            with mock.patch.dict(os.environ, {"LEVIER_HOME": directory}, clear=False):
                os.environ.pop("LEVIER_APP_CREDENTIALS", None)
                os.environ.pop("LEVIER_CREDENTIALS", None)
                os.environ.pop("LEVIER_SERVER", None)
                os.environ.pop("LEVIER_APP_URL", None)
                os.environ.pop("LEVIER_URL", None)
                os.environ.pop("LEVIER_MCP_RUNTIME_SOCKET", None)
                self.assertEqual(app_profile_path(), home / "config.yaml")
                self.assertEqual(runtime_profile_path(), home / "config.yaml")
                self.assertEqual(app_profile_values(), runtime_profile_values())
                self.assertEqual(
                    default_credentials_path("demo"),
                    credentials_file,
                )
                credential = Credentials(
                    app_id="app-1",
                    app_name="demo",
                    api_key=Secret("mw_secret"),
                    server="http://stored:3520",
                )
                self.assertEqual(
                    resolve_server(credential),
                    "http://profile-host:3520",
                )
                self.assertEqual(default_runtime_config(), str(home / "runtime.yaml"))
                self.assertEqual(default_mcp_socket(), str(home / "mcp.sock"))
                self.assertEqual(
                    default_middleware_address(),
                    "profile-host:3522",
                )

    def test_sdk_profile_format_and_name_resolution(self) -> None:
        from levier_app import _profile_resolution as app_profile
        from levier_runtime import _profile_resolution as runtime_profile

        parsed = runtime_profile.parse_flat_profile(
            "\ufeffserver: \"http://x:3520\"\r\n"
            "note: 'it''s ok'\r\n"
            "empty: \"\"\r\n"
            "bad: \"unterminated\r\n"
            "runtime: legacy\r\n"
        )
        self.assertEqual(parsed["server"], "http://x:3520")
        self.assertEqual(parsed["note"], "it's ok")
        self.assertEqual(parsed["empty"], "")
        self.assertNotIn("bad", parsed)
        self.assertEqual(parsed["runtime"], "legacy")

        self.assertEqual(
            runtime_profile.resolve_runtime_name(
                "flag",
                environ={"LEVIER_RUNTIME_NAME": "env"},
                project={"runtime": "proj"},
                profile={"runtime_name": "prof"},
            ),
            "flag",
        )
        self.assertEqual(
            runtime_profile.resolve_runtime_name(
                "",
                environ={"LEVIER_RUNTIME_NAME": "env"},
                project={"runtime": "proj"},
                profile={"runtime_name": "prof"},
            ),
            "env",
        )
        self.assertEqual(
            runtime_profile.resolve_runtime_name(
                "",
                environ={},
                project={"runtime": "proj"},
                profile={"runtime_name": "prof"},
            ),
            "proj",
        )
        self.assertEqual(
            runtime_profile.resolve_runtime_name(
                "",
                environ={},
                project={},
                profile={"runtime_name": "prof", "runtime": "legacy"},
            ),
            "prof",
        )
        self.assertEqual(
            runtime_profile.resolve_runtime_name(
                "",
                environ={},
                project={},
                profile={"runtime": "legacy"},
            ),
            "legacy",
        )
        self.assertEqual(
            app_profile.resolve_app_credentials_path(
                "demo",
                override="/override/creds.json",
                environ={"LEVIER_CREDENTIALS": "/env/creds.json"},
                project={"credentials": "/project/creds.json"},
                profile={"credentials": "/profile/creds.json"},
            ),
            Path("/override/creds.json"),
        )
        self.assertEqual(
            app_profile.resolve_app_name(
                "",
                environ={"LEVIER_APP_NAME": "env-app"},
                project={"app_name": "project-app"},
                profile={"app_name": "profile-app"},
            ),
            "env-app",
        )
        self.assertEqual(
            app_profile.resolve_app_name(
                "",
                environ={},
                project={"app_name": "project-app"},
                profile={"app_name": "profile-app"},
            ),
            "project-app",
        )

    def test_sdk_conformance_messages(self) -> None:
        from levier_app.http import _normalize_run_input

        fixtures = json.loads(
            (ROOT / "contracts" / "sdk" / "conformance" / "messages.json").read_text(
                encoding="utf-8"
            )
        )
        self.assertEqual(fixtures["version"], "1")
        for case in fixtures["cases"]:
            with self.subTest(case=case["name"]):
                expected_error = case.get("expect_error")
                if expected_error:
                    self.assertEqual(expected_error, "INVALID_ARGUMENT")
                    with self.assertRaises((ValueError, TypeError)):
                        _normalize_run_input(case.get("prompt"), case.get("messages"))
                else:
                    self.assertEqual(
                        _normalize_run_input(case.get("prompt"), case.get("messages")),
                        case["expect_input"],
                    )

    def test_app_ws_schema_matches_fixtures_and_v2_fields(self) -> None:
        schema = json.loads(
            (ROOT / "contracts" / "app-ws.schema.json").read_text(encoding="utf-8")
        )
        defs = schema["$defs"]
        fixture_dir = ROOT / "sdk" / "python" / "tests" / "fixtures"
        hello = json.loads((fixture_dir / "hello.json").read_text(encoding="utf-8"))
        for key in hello:
            self.assertIn(key, defs["hello"]["properties"])
        local_call = json.loads(
            (fixture_dir / "local_tool_call.json").read_text(encoding="utf-8")
        )
        for key in local_call:
            self.assertIn(key, defs["localToolCall"]["properties"])
        for key in local_call:
            if key in defs["localToolCall"].get("required", []):
                self.assertIn(key, local_call)
        for field in (
            "heartbeat_interval_ms",
            "app_id",
            "server_version",
        ):
            self.assertIn(field, defs["helloAck"]["properties"])
        self.assertIn("correlation_id", defs["localToolProgress"]["properties"])
        self.assertNotIn(
            "correlation_id",
            defs["localToolProgress"].get("required", []),
        )

        try:
            import jsonschema
        except ImportError:
            return
        validator = jsonschema.Draft202012Validator(schema)
        samples = [
            hello,
            local_call,
            json.loads(
                (fixture_dir / "local_tool_result_success.json").read_text(
                    encoding="utf-8"
                )
            ),
            json.loads(
                (fixture_dir / "local_tool_result_error.json").read_text(
                    encoding="utf-8"
                )
            ),
            {
                "type": "hello_ack",
                "protocol": 2,
                "connection_id": "c1",
                "app_id": "app-1",
                "capabilities": ["tool_call_v2"],
                "heartbeat_interval_ms": 20000,
            },
            {
                "type": "local_tool_progress",
                "invocation_id": "inv-1",
                "progress_json": '{"phase":"working"}',
            },
            {
                "type": "cancel",
                "invocation_id": "inv-1",
                "reason": "run cancelled",
            },
        ]
        for index, sample in enumerate(samples):
            errors = list(validator.iter_errors(sample))
            self.assertEqual(errors, [], f"schema sample {index}: {errors}")

    def test_sdk_conformance_capabilities(self) -> None:
        from levier_runtime.context import RunContext, RuntimeUsageError
        from levier_runtime.events import EventWriter
        from levier_runtime.session import MemorySessionStore, SessionUnavailableError
        from levier_runtime.types import Message, Timeouts

        fixtures = json.loads(
            (ROOT / "contracts" / "sdk" / "conformance" / "capabilities.json").read_text(
                encoding="utf-8"
            )
        )
        self.assertEqual(fixtures["version"], "1")

        class FakeChannel:
            async def send(self, envelope) -> None:
                return None

        async def run_case(declared, operation) -> None:
            channel = FakeChannel()
            ctx = RunContext(
                runtime_name="contract",
                run_id="run-1",
                app_id="app-1",
                input_messages=[Message(role="user", content="hello")],
                params={},
                model=None,
                tools=[],
                mcp_bindings=[],
                timeouts=Timeouts(run_ms=1000, tool_ms=500),
                session_id="session-1",
                resume_from=None,
                trace_id="trace",
                channel=channel,
                events=EventWriter(channel, "run-1", 1, 1),
                attempt=1,
                lease_epoch=1,
                session_store=MemorySessionStore(),
                capabilities=set(declared),
            )
            if operation == "register_tool":
                ctx.register_tool("lookup", lambda arguments: arguments)
            elif operation == "emit_custom":
                await ctx.emit_custom("intent", {})
            elif operation == "emit_custom_direct":
                await ctx.emit("CUSTOM", {}, name="intent", schema_version="1")
            elif operation == "checkpoint":
                await ctx.checkpoint(b"ok")
            elif operation == "wait":
                await ctx.wait(b"ok")
            elif operation == "session_load":
                await ctx.session.load()
            elif operation == "finish_custom":
                await ctx.finish("final", events=[("intent", {})])
            elif operation == "agent":
                async with ctx.agent("helper"):
                    pass
            else:
                raise AssertionError(f"unknown conformance operation {operation}")

        import asyncio

        for case in fixtures["cases"]:
            with self.subTest(case=case["name"]):
                expected = case.get("expect_error")
                try:
                    asyncio.run(run_case(case["declared"], case["operation"]))
                except (RuntimeUsageError, SessionUnavailableError) as exc:
                    self.assertIsNotNone(expected)
                    self.assertEqual(getattr(exc, "code", ""), expected)
                    self.assertIs(getattr(exc, "retryable", None), False)
                else:
                    self.assertIsNone(expected)

    def test_sdk_conformance_context_operations(self) -> None:
        from levier_app.app import describe_pending_request
        from levier_app.http import HttpResponse, LevierClient

        fixtures = json.loads(
            (ROOT / "contracts" / "sdk" / "conformance" / "context_operations.json").read_text(
                encoding="utf-8"
            )
        )
        self.assertEqual(fixtures["version"], "1")

        class FakeTransport:
            def __init__(self, payload: dict, status: int) -> None:
                self.payload = payload
                self.status = status
                self.requests = []

            def send(self, request):
                self.requests.append(request)
                return HttpResponse(
                    status=self.status,
                    headers={},
                    body=json.dumps(self.payload).encode("utf-8"),
                )

        from levier_app import HTTPError

        for case in fixtures["cases"]:
            with self.subTest(case=case["name"]):
                operation = case["operation"]
                status = case.get("status") or (202 if operation == "run.submit" else 200)
                transport = FakeTransport(case.get("response") or {}, status)
                client = LevierClient(
                    "http://levier:3520",
                    "app-1",
                    "secret",
                    transport,
                )
                data = case["input"]
                expected = case["expect"]
                captured_error = None
                try:
                    if operation == "context.list":
                        result = client.list_sessions(limit=data["limit"])
                    elif operation == "context.get":
                        result = client.get_session(data["session_id"])
                    elif operation == "context.events":
                        result = client.list_session_events(
                            data["session_id"],
                            after_attempt=data["after_attempt"],
                            after_seq=data["after_seq"],
                            limit=data["limit"],
                        )
                    elif operation == "context.close":
                        result = client.close_session(data["session_id"])
                    elif operation == "context.rotate":
                        result = client.rotate_session(
                            data["session_id"],
                            close=data["close"],
                        )
                    elif operation == "run.submit":
                        result = client.submit_run(
                            messages=data["messages"],
                            runtime=data["runtime"],
                        )
                    elif operation == "pending_request":
                        result = describe_pending_request(
                            data["events"],
                            run_id=data["run_id"],
                        )
                    else:
                        raise AssertionError(f"unknown conformance operation {operation}")
                except HTTPError as exc:
                    captured_error = exc
                    result = None

                actual_http = [
                    f"{request.method} {request.url[len('http://levier:3520'):]}"
                    for request in transport.requests
                ]
                self.assertEqual(actual_http, expected.get("http", []))
                if "error_code" in expected:
                    self.assertIsNotNone(captured_error)
                    self.assertEqual(captured_error.code, expected["error_code"])
                    self.assertIs(captured_error.retryable, expected.get("retryable", False))
                    continue
                result_kind = expected.get("result")
                if result_kind == "sessions":
                    self.assertEqual(result, case["response"]["sessions"])
                elif result_kind == "session":
                    self.assertEqual(result, case["response"])
                elif result_kind == "events":
                    self.assertEqual(result, case["response"])
                elif result_kind == "fresh_session_id":
                    self.assertIsInstance(result, str)
                    self.assertEqual(len(result), 32)
                    self.assertNotEqual(result, data["session_id"])
                elif result_kind == "run":
                    self.assertEqual(result, case["response"])
                    body = json.loads(transport.requests[0].body)
                    for key, value in expected.get("request_body", {}).items():
                        self.assertEqual(body.get(key), value)
                elif operation == "pending_request":
                    for key, value in expected.items():
                        if key == "result":
                            continue
                        self.assertEqual(result.get(key), value)
                else:
                    raise AssertionError(f"unknown expected result {result_kind}")


if __name__ == "__main__":
    unittest.main()
