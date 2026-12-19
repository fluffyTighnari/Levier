from __future__ import annotations

import asyncio
import json
import os
import threading
import time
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

    def test_async_tool_handler_is_awaited(self) -> None:
        app = self.app()
        loops: list[int] = []

        @app.tool(
            "counter_get_async",
            schema={"type": "object", "properties": {}},
        )
        async def counter_get_async(_arguments):
            loops.append(id(asyncio.get_running_loop()))
            return {"value": 7}

        call = json.loads((FIXTURES / "local_tool_call.json").read_text())
        call["tool_name"] = "counter_get_async"
        call["arguments_json"] = "{}"
        first = app._dispatch_local_tool(call)
        second = app._dispatch_local_tool(call)
        self.assertTrue(first["ok"])
        self.assertTrue(second["ok"])
        self.assertEqual(json.loads(first["result_json"]), {"value": 7})
        # Async handlers share one long-lived loop across invocations.
        self.assertEqual(len(loops), 2)
        self.assertEqual(loops[0], loops[1])
        app._close_async_loop()

    def test_async_handler_cancel_becomes_tool_error(self) -> None:
        app = self.app()

        @app.tool(
            "cancelled_tool",
            schema={"type": "object", "properties": {}},
        )
        async def cancelled_tool(_arguments):
            raise asyncio.CancelledError()

        call = json.loads((FIXTURES / "local_tool_call.json").read_text())
        call["tool_name"] = "cancelled_tool"
        call["arguments_json"] = "{}"
        result = app._dispatch_local_tool(call)
        self.assertFalse(result["ok"])
        self.assertEqual(result["error"]["code"], "TOOL_CANCELLED")
        app._close_async_loop()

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

    def test_app_cli_missing_credentials_exits_3(self) -> None:
        from contextlib import redirect_stderr

        error = StringIO()
        with redirect_stderr(error):
            code = LevierApp.run_cli(
                argv=["--credentials", "/nonexistent/levier-credentials.json"]
            )
        self.assertEqual(code, 3)
        self.assertIn("credentials error", error.getvalue())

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
        app._handle_hello_ack({
            "protocol": 2,
            "connection_id": "c1",
            "heartbeat_interval_ms": 15000,
        })
        self.assertEqual(app._heartbeat_interval_ms, 15000)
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

    def test_context_management_operations(self) -> None:
        pending_events = {"events": [{"event_type": "TOOL_CALL_BEGIN", "data": {
            "invocation_id": "inv-1",
            "tool_name": "ask_human",
            "arguments_json": '{"question":"proceed?"}',
        }}], "caught_up": True}
        transport = FakeTransport(
            response({"session_id": "session-1", "status": "active"}),
            response(pending_events),
            response(pending_events),
            response({"session_id": "session-1", "status": "expired"}),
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
        self.assertEqual(app.get_session("session-1")["status"], "active")
        events = app.get_session_events("session-1")
        self.assertEqual(events[0]["event_type"], "TOOL_CALL_BEGIN")
        self.assertEqual(
            app.pending_request("run-1")["question"],
            "proceed?",
        )
        rotated = app.rotate_session("session-1")
        self.assertTrue(rotated)
        self.assertNotEqual(rotated, "session-1")
        self.assertEqual(len(rotated), 32)

    def test_pending_request_paginates_all_run_events(self) -> None:
        transport = FakeTransport(
            response({
                "events": [{"event_type": "RUN_STATUS", "data": {"status": "running"}}],
                "caught_up": False,
                "next_attempt": 1,
                "next_seq": 1,
            }),
            response({
                "events": [{"event_type": "TOOL_CALL_BEGIN", "data": {
                    "invocation_id": "inv-1",
                    "tool_name": "ask_human",
                    "arguments_json": '{"question":"page2?"}',
                }}],
                "caught_up": True,
                "next_attempt": 1,
                "next_seq": 2,
            }),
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
        self.assertEqual(app.pending_request("run-1")["question"], "page2?")
        self.assertIn("after_seq=1", transport.requests[1].url)

    def test_sync_tool_progress_and_cooperative_cancel(self) -> None:
        app = self.app()
        started = threading.Event()
        stopped = threading.Event()

        @app.tool("slow_sync", schema={"type": "object", "properties": {}})
        def slow_sync(_arguments):
            call = app.current_call()
            self.assertIsNotNone(call)
            self.assertFalse(app.cancelled)
            app.progress({"phase": "working"})
            started.set()
            while not call.cancelled:
                call.wait(0.005)
            stopped.set()
            return {"ignored": True}

        class FakeWS:
            def __init__(self) -> None:
                self.sent: list[dict] = []

            def send_json(self, payload: dict) -> None:
                self.sent.append(payload)

        ws = FakeWS()
        app._handle_message(ws, {
            "type": "local_tool_call",
            "msg_id": "msg-sync",
            "invocation_id": "inv-sync",
            "run_id": "run-1",
            "tool_name": "slow_sync",
            "arguments_json": "{}",
        })
        self.assertTrue(started.wait(2.0))
        app._handle_message(
            ws,
            {"type": "cancel", "invocation_id": "inv-sync", "reason": "test"},
        )
        self.assertTrue(stopped.wait(2.0))
        deadline = time.monotonic() + 2.0
        while time.monotonic() < deadline:
            results = [
                item for item in ws.sent
                if item.get("type") == "local_tool_result"
            ]
            if results:
                break
            time.sleep(0.01)
        progress = [
            item for item in ws.sent if item.get("type") == "local_tool_progress"
        ]
        self.assertEqual(progress[0]["invocation_id"], "inv-sync")
        results = [
            item for item in ws.sent if item.get("type") == "local_tool_result"
        ]
        self.assertEqual(len(results), 1)
        self.assertFalse(results[0]["ok"])
        self.assertEqual(results[0]["error"]["code"], "TOOL_CANCELLED")
        app._close_async_loop()

    def test_async_tool_is_cancelled_by_server_cancel(self) -> None:
        app = self.app()
        started = threading.Event()

        @app.tool("slow_async", schema={"type": "object", "properties": {}})
        async def slow_async(_arguments):
            started.set()
            await asyncio.sleep(30)
            return {"done": True}

        class FakeWS:
            def __init__(self) -> None:
                self.sent: list[dict] = []

            def send_json(self, payload: dict) -> None:
                self.sent.append(payload)

        ws = FakeWS()
        app._handle_message(ws, {
            "type": "local_tool_call",
            "msg_id": "msg-async",
            "invocation_id": "inv-async",
            "run_id": "run-1",
            "tool_name": "slow_async",
            "arguments_json": "{}",
        })
        self.assertTrue(started.wait(2.0))
        app._handle_message(
            ws,
            {"type": "cancel", "invocation_id": "inv-async", "reason": "test"},
        )
        deadline = time.monotonic() + 2.0
        while time.monotonic() < deadline:
            results = [
                item for item in ws.sent
                if item.get("type") == "local_tool_result"
            ]
            if results:
                break
            time.sleep(0.01)
        results = [
            item for item in ws.sent if item.get("type") == "local_tool_result"
        ]
        self.assertEqual(len(results), 1)
        self.assertFalse(results[0]["ok"])
        self.assertEqual(results[0]["error"]["code"], "TOOL_CANCELLED")
        app._close_async_loop()

    def test_concurrent_async_calls_keep_their_own_context_and_progress(self) -> None:
        app = self.app()

        class FakeWS:
            def __init__(self) -> None:
                self.sent: list[dict] = []

            def send_json(self, payload: dict) -> None:
                self.sent.append(payload)

        @app.tool(
            "async_ctx",
            schema={
                "type": "object",
                "properties": {"label": {"type": "string"}},
            },
        )
        async def async_ctx(arguments):
            call = app.current_call()
            if call is None:
                raise RuntimeError("missing call context")
            app.progress({"label": arguments["label"]})
            await asyncio.sleep(0.02)
            return {
                "label": arguments["label"],
                "invocation_id": call.invocation_id,
            }

        ws = FakeWS()
        for index in (1, 2):
            app._handle_message(ws, {
                "type": "local_tool_call",
                "msg_id": f"msg-{index}",
                "invocation_id": f"inv-{index}",
                "run_id": "run-1",
                "tool_name": "async_ctx",
                "arguments_json": json.dumps({"label": f"L{index}"}),
            })
        deadline = time.monotonic() + 2.0
        while time.monotonic() < deadline:
            results = [
                item for item in ws.sent
                if item.get("type") == "local_tool_result"
            ]
            if len(results) == 2:
                break
            time.sleep(0.01)
        results = [
            item for item in ws.sent if item.get("type") == "local_tool_result"
        ]
        progress = [
            item for item in ws.sent if item.get("type") == "local_tool_progress"
        ]
        self.assertEqual(len(results), 2)
        self.assertEqual(len(progress), 2)
        payloads = {
            item["invocation_id"]: json.loads(item["result_json"])
            for item in results
        }
        self.assertEqual(payloads["inv-1"]["invocation_id"], "inv-1")
        self.assertEqual(payloads["inv-2"]["invocation_id"], "inv-2")
        self.assertTrue(all(item["ok"] for item in results))
        app._close_async_loop()

    def test_max_calls_waits_for_worker_result_and_resets_stop(self) -> None:
        from unittest import mock

        app = self.app()
        app._stop_requested = True

        @app.tool("delayed", schema={"type": "object", "properties": {}})
        def delayed(_arguments):
            time.sleep(0.05)
            return {"done": True}

        class FakeWS:
            def __init__(self) -> None:
                self.sent: list[dict] = []
                self.messages = [{
                    "type": "local_tool_call",
                    "msg_id": "msg-1",
                    "invocation_id": "inv-1",
                    "run_id": "run-1",
                    "tool_name": "delayed",
                    "arguments_json": "{}",
                }]

            def recv_json(self, timeout=None) -> dict:
                if self.messages:
                    return self.messages.pop(0)
                raise OSError("done")

            def send_json(self, payload: dict) -> None:
                self.sent.append(payload)

            def close(self) -> None:
                return None

        ws = FakeWS()
        with mock.patch.object(app, "_connect", return_value=ws):
            code = app.run(max_calls=1, handle_signals=False)
        self.assertEqual(code, 0)
        results = [
            item for item in ws.sent if item.get("type") == "local_tool_result"
        ]
        self.assertEqual(len(results), 1)
        self.assertTrue(results[0]["ok"])
        self.assertEqual(json.loads(results[0]["result_json"]), {"done": True})

    def test_duplicate_invocation_id_is_ignored(self) -> None:
        app = self.app()
        gate = threading.Event()

        @app.tool("blocking", schema={"type": "object", "properties": {}})
        def blocking(_arguments):
            gate.wait(1.0)
            return {"ok": True}

        class FakeWS:
            def __init__(self) -> None:
                self.sent: list[dict] = []

            def send_json(self, payload: dict) -> None:
                self.sent.append(payload)

        ws = FakeWS()
        message = {
            "type": "local_tool_call",
            "msg_id": "msg-1",
            "invocation_id": "inv-1",
            "run_id": "run-1",
            "tool_name": "blocking",
            "arguments_json": "{}",
        }
        self.assertTrue(app._handle_message(ws, message))
        self.assertFalse(app._handle_message(ws, message))
        gate.set()
        app._wait_for_workers(timeout=2.0)
        results = [
            item for item in ws.sent if item.get("type") == "local_tool_result"
        ]
        self.assertEqual(len(results), 1)

    def test_run_maps_startup_errors_to_cli_exit_codes(self) -> None:
        from levier_app import AppInactiveError, HTTPError, TransportError

        cases = [
            (HTTPError(401, "UNAUTHORIZED", "bad token"), 3),
            (HTTPError(403, "FORBIDDEN", "forbidden"), 3),
            (HTTPError(404, "NOT_FOUND", "missing"), 2),
            (HTTPError(409, "CONFLICT", "conflict"), 5),
            (HTTPError(502, "UPSTREAM", "bad gateway"), 4),
            (HTTPError(200, "BAD_RESPONSE", "invalid JSON"), 4),
            (HTTPError(500, "HTTP_ERROR", "upstream"), 4),
            (AppInactiveError("inactive"), 5),
            (TransportError("connection refused"), 4),
        ]
        for error, expected in cases:
            with self.subTest(error=error):
                app = self.app()
                with patch.object(app, "_connect", side_effect=error):
                    code = app.run(handle_signals=False)
                self.assertEqual(code, expected)

    def test_error_hierarchy_has_canonical_fields(self) -> None:
        from levier_app import (
            AppInactiveError,
            CredentialsError,
            HTTPError,
            ProtocolError,
            TransportError,
        )

        errors = [
            HTTPError(400, "BAD_REQUEST", "bad"),
            TransportError("offline"),
            ProtocolError("framing"),
            AppInactiveError("inactive"),
            ToolExecutionError("TOOL_EXEC_ERROR", "failed", retryable=True),
            CredentialsError("missing"),
        ]
        for error in errors:
            self.assertTrue(isinstance(error.code, str) and error.code)
            self.assertTrue(isinstance(error.message, str) and error.message)
            self.assertIsInstance(error.retryable, bool)
        self.assertTrue(errors[1].retryable)
        self.assertTrue(errors[5].retryable is False)
        self.assertIsInstance(errors[5], ValueError)


if __name__ == "__main__":
    unittest.main()
