from __future__ import annotations

import json
import unittest

from levier_app.errors import HTTPError
from levier_app.http import HttpResponse, LevierClient


class FakeTransport:
    def __init__(self, *responses: HttpResponse) -> None:
        self.responses = list(responses)
        self.requests = []

    def send(self, request):
        self.requests.append(request)
        if not self.responses:
            raise AssertionError("unexpected request")
        return self.responses.pop(0)


def response(status: int, payload: dict) -> HttpResponse:
    return HttpResponse(status=status, headers={}, body=json.dumps(payload).encode())


class HttpTest(unittest.TestCase):
    def test_update_tools_and_ws_token(self) -> None:
        transport = FakeTransport(
            response(200, {"app_id": "app-1", "name": "demo", "status": "active"}),
            response(200, {
                "ws_url": "/api/v1/ws",
                "ws_token": "token",
                "expires_in": 60,
            }),
        )
        client = LevierClient("http://levier:8080/", "app-1", "secret", transport)

        self.assertEqual(client.get_app()["status"], "active")
        ws = client.create_ws_token()
        self.assertEqual(ws.ws_url, "/api/v1/ws")
        self.assertEqual(ws.token.reveal(), "token")
        self.assertNotIn("token", repr(ws))
        self.assertEqual(ws.expires_in, 60)
        self.assertEqual(transport.requests[0].headers["Authorization"], "Bearer secret")
        self.assertEqual(transport.requests[0].url, "http://levier:8080/api/v1/apps/app-1")

    def test_update_tools_sends_full_manifest(self) -> None:
        transport = FakeTransport(response(200, {"app_id": "app-1"}))
        client = LevierClient("http://levier:8080", "app-1", "secret", transport)
        client.update_tools("demo", [{
            "name": "counter_add",
            "description": "Add",
            "schema": {"type": "object"},
            "timeout_ms": 10000,
        }])
        request = transport.requests[0]
        self.assertEqual(request.url, "http://levier:8080/api/v1/apps")
        self.assertEqual(request.headers["Authorization"], "Bearer secret")
        payload = json.loads(request.body)
        self.assertEqual(payload["name"], "demo")
        self.assertFalse(payload["multiagent"])
        self.assertEqual(payload["tools"][0]["name"], "counter_add")

    def test_update_tools_sends_mcp_refs(self) -> None:
        transport = FakeTransport(response(200, {"app_id": "app-1"}))
        client = LevierClient("http://levier:8080", "app-1", "secret", transport)
        client.update_tools("demo", [], mcp_refs=["github", "e2e-echo"])
        payload = json.loads(transport.requests[0].body)
        self.assertEqual(payload["mcp_refs"], ["github", "e2e-echo"])

    def test_list_providers_and_submit_run(self) -> None:
        transport = FakeTransport(
            response(200, {"providers": [
                {"name": "deepseek", "adapter": "openai_compatible", "default_model": "deepseek-flash", "models": []},
            ]}),
            response(202, {"run_id": "run-1", "status": "queued"}),
        )
        client = LevierClient("http://levier:8080", "app-1", "secret", transport)
        providers = client.list_model_providers()
        self.assertEqual(providers[0]["name"], "deepseek")
        run = client.submit_run("hello", runtime="react1", provider="deepseek")
        self.assertEqual(run["run_id"], "run-1")
        payload = json.loads(transport.requests[1].body)
        self.assertEqual(payload["runtime_name"], "react1")
        self.assertEqual(payload["model"]["provider"], "deepseek")

    def test_submit_run_allows_server_default_binding(self) -> None:
        transport = FakeTransport(response(202, {"run_id": "run-1", "status": "queued"}))
        client = LevierClient("http://levier:8080", "app-1", "secret", transport)
        client.submit_run("hello")
        payload = json.loads(transport.requests[0].body)
        self.assertNotIn("runtime_name", payload)

    def test_submit_run_passes_session_and_runtime_type(self) -> None:
        transport = FakeTransport(response(202, {
            "run_id": "run-1",
            "status": "queued",
            "session_id": "session-1",
        }))
        client = LevierClient("http://levier:8080", "app-1", "secret", transport)
        run = client.submit_run(
            "hello",
            runtime="graph1",
            runtime_type="longterm",
            session_id="session-1",
        )
        self.assertEqual(run["session_id"], "session-1")
        payload = json.loads(transport.requests[0].body)
        self.assertEqual(payload["runtime"], "longterm")
        self.assertEqual(payload["session_id"], "session-1")

    def test_resume_run_and_wait_for_waiting(self) -> None:
        transport = FakeTransport(
            response(200, {"run_id": "run-1", "status": "waiting"}),
            response(200, {
                "run_id": "run-1",
                "status": "queued",
                "session_id": "session-1",
            }),
        )
        client = LevierClient("http://levier:8080", "app-1", "secret", transport)
        waiting = client.wait_run("run-1", timeout=1, interval=0.001)
        self.assertEqual(waiting["status"], "waiting")
        resumed = client.resume_run("run-1", {"approved": True})
        self.assertEqual(resumed["status"], "queued")
        self.assertEqual(resumed["session_id"], "session-1")
        self.assertEqual(
            transport.requests[1].url,
            "http://levier:8080/api/v1/runs/run-1/resume",
        )
        self.assertEqual(
            json.loads(transport.requests[1].body),
            {"resume": {"approved": True}},
        )

    def test_list_and_close_sessions(self) -> None:
        transport = FakeTransport(
            response(200, {"sessions": [{"session_id": "session-1"}]}),
            response(200, {"session_id": "session-1", "status": "expired"}),
        )
        client = LevierClient("http://levier:8080", "app-1", "secret", transport)
        sessions = client.list_sessions(limit=10)
        self.assertEqual(sessions[0]["session_id"], "session-1")
        self.assertEqual(
            transport.requests[0].url,
            "http://levier:8080/api/v1/sessions?limit=10",
        )
        closed = client.close_session("session-1")
        self.assertEqual(closed["status"], "expired")
        self.assertEqual(
            transport.requests[1].url,
            "http://levier:8080/api/v1/sessions/session-1/close",
        )

    def test_http_error_is_normalized(self) -> None:
        transport = FakeTransport(response(401, {
            "error": {"code": "UNAUTHORIZED", "message": "bad key"},
        }))
        client = LevierClient("http://levier:8080", "app-1", "bad", transport)
        with self.assertRaises(HTTPError) as raised:
            client.get_app()
        self.assertEqual(raised.exception.status, 401)
        self.assertEqual(raised.exception.code, "UNAUTHORIZED")


if __name__ == "__main__":
    unittest.main()
