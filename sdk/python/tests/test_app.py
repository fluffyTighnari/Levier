from __future__ import annotations

import json
import os
import unittest
from pathlib import Path
from unittest.mock import patch

from levier_app.http import HttpResponse

from contextlib import redirect_stdout
from io import StringIO

from levier_app import Credentials, CredentialsError, LevierApp, Secret, ToolExecutionError
from levier_app.app import PROTOCOL_VERSION, SDK_VERSION, hello_message

FIXTURES = Path(__file__).parent / "fixtures"


class AdapterContractTest(unittest.TestCase):
    def test_hello_fixture_and_versions(self) -> None:
        self.assertEqual(PROTOCOL_VERSION, 2)
        self.assertEqual(SDK_VERSION, "1.0.0")
        expected = json.loads((FIXTURES / "hello.json").read_text())
        with patch.dict(os.environ, {}, clear=False):
            os.environ.pop("LEVIER_RUNNER_ID", None)
            os.environ.pop("LEVIER_SPEC_NAME", None)
            self.assertEqual(hello_message(), expected)

    def test_hello_reports_runner_source(self) -> None:
        with patch.dict(
            os.environ,
            {"LEVIER_RUNNER_ID": "host-1", "LEVIER_SPEC_NAME": "counter"},
        ):
            message = hello_message()
        self.assertEqual(message["runner_id"], "host-1")
        self.assertEqual(message["spec_name"], "counter")

    def test_app_id_guard_rejects_mismatched_spec(self) -> None:
        credentials = Credentials(
            app_id="app-1",
            app_name="demo",
            api_key=Secret("mw_secret"),
            server="http://127.0.0.1:3520",
        )
        with patch.dict(os.environ, {"LEVIER_APP_ID": "app-2"}):
            with self.assertRaises(CredentialsError):
                LevierApp(credentials)


class FakeTransport:
    def __init__(self, *responses: HttpResponse) -> None:
        self.responses = list(responses)
        self.requests = []

    def send(self, request):
        self.requests.append(request)
        return self.responses.pop(0)


def response(payload: dict, status: int = 200) -> HttpResponse:
    return HttpResponse(status=status, headers={}, body=json.dumps(payload).encode())


class AppToolTest(unittest.TestCase):
    def app(self) -> LevierApp:
        return LevierApp(Credentials(
            app_id="app-1",
            app_name="demo",
            api_key=Secret("mw_secret"),
            server="http://127.0.0.1:3520",
        ))

    def test_manifest_and_successful_dispatch(self) -> None:
        app = self.app()

        @app.tool(
            "counter_add",
            description="Add a delta.",
            schema={
                "type": "object",
                "properties": {"delta": {"type": "integer"}},
                "required": ["delta"],
                "additionalProperties": False,
            },
        )
        def counter_add(arguments):
            return {"value": arguments["delta"]}

        manifest = app.tools_manifest()
        self.assertEqual(manifest[0]["name"], "counter_add")
        self.assertEqual(manifest[0]["timeout_ms"], 10000)

        call = json.loads((FIXTURES / "local_tool_call.json").read_text())
        result = app._dispatch_local_tool(call)
        expected = json.loads((FIXTURES / "local_tool_result_success.json").read_text())
        self.assertEqual(result, expected)

    def test_handler_error_maps_to_result(self) -> None:
        app = self.app()

        @app.tool("counter_add")
        def counter_add(_arguments):
            raise ToolExecutionError("TOOL_EXEC_ERROR", "delta must be an integer")

        call = json.loads((FIXTURES / "local_tool_call.json").read_text())
        result = app._dispatch_local_tool(call)
        expected = json.loads((FIXTURES / "local_tool_result_error.json").read_text())
        self.assertEqual(result, expected)

    def test_unknown_tool_and_bad_arguments(self) -> None:
        app = self.app()

        @app.tool("counter_get")
        def counter_get(_arguments):
            return 0

        call = json.loads((FIXTURES / "local_tool_call.json").read_text())
        call["tool_name"] = "missing"
        result = app._dispatch_local_tool(call)
        self.assertFalse(result["ok"])
        self.assertEqual(result["error"]["code"], "TOOL_NOT_FOUND")

        call["tool_name"] = "counter_get"
        call["arguments_json"] = "[]"
        result = app._dispatch_local_tool(call)
        self.assertFalse(result["ok"])
        self.assertEqual(result["error"]["code"], "TOOL_EXEC_ERROR")

    def test_mcp_refs_are_declared_on_connect(self) -> None:
        app = LevierApp(
            Credentials(
                app_id="app-1",
                app_name="demo",
                api_key=Secret("mw_secret"),
                server="http://127.0.0.1:3520",
            ),
            mcp_refs=["github"],
        )
        self.assertEqual(app.mcp_refs, ["github"])

    def test_app_cli_version_does_not_require_credentials(self) -> None:
        output = StringIO()
        with redirect_stdout(output):
            code = LevierApp.run_cli(argv=["--version"])
        self.assertEqual(code, 0)
        self.assertIn("levier-app", output.getvalue())

    def test_app_exposes_run_operations(self) -> None:
        transport = FakeTransport(
            response({"providers": [{"name": "deepseek"}]}),
            response({"run_id": "run-1", "status": "queued", "ws_url": "/ws", "ws_token": "t"}, status=202),
        )
        app = LevierApp(
            Credentials(
                app_id="app-1",
                app_name="demo",
                api_key=Secret("mw_secret"),
                server="http://127.0.0.1:3520",
            ),
            transport=transport,
        )
        self.assertEqual(app.list_model_providers()[0]["name"], "deepseek")
        run = app.submit_run("hello", runtime="react1", provider="deepseek")
        self.assertEqual(run["run_id"], "run-1")
        self.assertEqual(transport.requests[1].url, "http://127.0.0.1:3520/api/v1/runs")

    def test_submit_subscribes_and_reconnect_replays(self) -> None:
        transport = FakeTransport(
            response({"run_id": "run-1", "status": "queued", "ws_url": "/ws", "ws_token": "t"}, status=202),
        )
        app = LevierApp(
            Credentials(
                app_id="app-1",
                app_name="demo",
                api_key=Secret("mw_secret"),
                server="http://127.0.0.1:3520",
            ),
            transport=transport,
        )

        class FakeWS:
            def __init__(self) -> None:
                self.sent = []

            def send_json(self, payload) -> None:
                self.sent.append(payload)

        ws = FakeWS()
        app._active_ws = ws
        app._hello_acked = False
        app.submit_run("hello", runtime="react1")
        self.assertEqual(ws.sent, [])
        app._handle_hello_ack({"protocol": 2, "connection_id": "c1"})
        self.assertEqual(ws.sent[0]["type"], "subscribe")
        self.assertEqual(ws.sent[0]["run_id"], "run-1")

        app._hello_acked = False
        app._resume_cursor = {"run_id": "run-1", "last_attempt": 1, "last_seq": 7}
        ws.sent.clear()
        app.subscribe_run("run-1")
        app._handle_hello_ack({"protocol": 2, "connection_id": "c2"})
        self.assertEqual(ws.sent[0]["last_attempt"], 1)
        self.assertEqual(ws.sent[0]["last_seq"], 7)

    def test_duplicate_tool_is_rejected(self) -> None:
        app = self.app()

        @app.tool("counter_get")
        def first(_arguments):
            return 0

        with self.assertRaises(ValueError):
            @app.tool("counter_get")
            def second(_arguments):
                return 1

        self.assertEqual(len(app.tools_manifest()), 1)


if __name__ == "__main__":
    unittest.main()
