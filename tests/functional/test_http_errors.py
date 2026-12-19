"""Levier - loopback fake control-plane HTTP behavior functional tests."""

from __future__ import annotations

import http
import secrets
import time
from pathlib import Path

from tests.functional.fake_control_plane import (
    FakeControlPlane,
    Response,
    api_error,
    json_response,
)
from tests.functional.harness import FunctionalTestCase


class HttpErrorMappingTest(FunctionalTestCase):
    def test_http_status_to_exit_code_and_envelope(self) -> None:
        cases = [
            (400, 2, "INVALID_ARGUMENT"),
            (401, 3, "UNAUTHORIZED"),
            (403, 3, "FORBIDDEN"),
            (404, 2, "NOT_FOUND"),
            (409, 5, "CONFLICT"),
            (412, 5, "PRECONDITION_FAILED"),
            (422, 2, "INVALID_ARGUMENT"),
            (429, 4, "RATE_LIMITED"),
            (500, 4, "UPSTREAM_ERROR"),
        ]
        for status, exit_code, error_code in cases:
            with self.subTest(status=status), FakeControlPlane() as plane:
                plane.add_route(
                    "GET",
                    "/admin/model-providers",
                    Response(
                        status=status,
                        body={},
                        headers={
                            "Content-Type": "application/json",
                            "X-Request-ID": f"server-req-{status}",
                        },
                    ),
                )
                result = self.run_cli(
                    [
                        "model",
                        "list",
                        "--server",
                        plane.url,
                        "--admin-token",
                        "admin-test-token",
                        "--json",
                        "--timeout",
                        "2s",
                    ]
                )
                payload = self.assert_json_error(result, exit_code=exit_code, code=error_code)
                if status == 400:
                    self.assertEqual(payload["error"].get("request_id"), "server-req-400")
                attempts = len(plane.requests_for("GET", "/admin/model-providers"))
                expected_attempts = 3 if status in (429, 500) else 1
                self.assertEqual(attempts, expected_attempts, f"HTTP {status} attempts")
                self.assertEqual(result.stdout.count('"ok"'), 1)

    def test_error_envelope_is_preserved_and_mapped(self) -> None:
        with FakeControlPlane() as plane:
            plane.add_route(
                "GET",
                "/admin/model-providers",
                api_error(
                    409,
                    code="RESOURCE_BUSY",
                    message="provider is busy",
                    fix="wait and retry",
                    request_id="req-envelope-1",
                ),
            )
            result = self.run_cli(
                [
                    "model",
                    "list",
                    "--server",
                    plane.url,
                    "--admin-token",
                    "token",
                    "--json",
                    "--timeout",
                    "1s",
                ]
            )
            payload = self.assert_json_error(result)
            self.assertEqual(result.code, 4, result.diagnostic())
            self.assertEqual(payload["error"]["code"], "UPSTREAM_ERROR")
            self.assertEqual(payload["error"]["details"]["upstream_code"], "RESOURCE_BUSY")
            self.assertEqual(payload["error"].get("request_id"), "req-envelope-1")
            self.assertEqual(payload["error"].get("fix"), "wait and retry")
            self.assertEqual(len(plane.requests_for("GET", "/admin/model-providers")), 1)

    def test_error_envelope_message_fix_and_details_are_redacted(self) -> None:
        secret = secrets.token_hex(12)
        with FakeControlPlane() as plane:
            plane.add_route(
                "GET",
                "/admin/model-providers",
                api_error(
                    400,
                    code="INVALID_ARGUMENT",
                    message=f"provider rejected token={secret}",
                    fix=f"retry with token={secret}",
                    details={
                        "api_key": secret,
                        "nested": {"password": secret, "keep": "visible"},
                        "authorization": f"Bearer {secret}",
                    },
                ),
            )
            result = self.run_cli(
                [
                    "model", "list", "--server", plane.url,
                    "--admin-token", "example-admin-token", "--json", "--timeout", "1s",
                ]
            )
            payload = self.assert_json_error(result, exit_code=2, code="INVALID_ARGUMENT")
            self.assertNotIn(secret, result.stdout)
            self.assertNotIn(secret, result.stderr)
            self.assertIn("token=***", payload["error"]["message"])
            self.assertIn("token=***", payload["error"]["fix"])
            self.assertEqual(payload["error"]["details"]["api_key"], "***")
            self.assertEqual(payload["error"]["details"]["nested"]["password"], "***")
            self.assertEqual(payload["error"]["details"]["nested"]["keep"], "visible")
            self.assertEqual(payload["error"]["details"]["authorization"], "***")

            human = self.run_cli(
                [
                    "model", "list", "--server", plane.url,
                    "--admin-token", "example-admin-token", "--timeout", "1s",
                ]
            )
            human.assert_exit(2)
            self.assertNotIn(secret, human.stdout)
            self.assertNotIn(secret, human.stderr)
            self.assertIn("token=***", human.stderr)

    def test_unknown_business_code_is_safe_upstream_error(self) -> None:
        with FakeControlPlane() as plane:
            plane.add_route(
                "GET",
                "/admin/model-providers",
                api_error(418, code="TEAPOT_CUSTOM", message="unexpected"),
            )
            result = self.run_cli(
                [
                    "model",
                    "list",
                    "--server",
                    plane.url,
                    "--admin-token",
                    "token",
                    "--json",
                    "--timeout",
                    "1s",
                ]
            )
            payload = self.assert_json_error(result, exit_code=4, code="UPSTREAM_ERROR")
            self.assertEqual(payload["error"]["details"]["upstream_code"], "TEAPOT_CUSTOM")
            self.assertNotIn("TEAPOT_CUSTOM", payload["error"]["message"])


class HttpTransportAndRetryTest(FunctionalTestCase):
    credentials = None

    def setUp(self) -> None:
        super().setUp()
        self.credentials = self.write_credentials(self.credentials_path("demo.json"))

    def test_get_retries_then_succeeds_and_records_headers(self) -> None:
        with FakeControlPlane() as plane:
            plane.route_sequence(
                "GET",
                "/admin/model-providers",
                [
                    Response(status=500, body={"error": {"code": "INTERNAL", "message": "boom"}}),
                    Response(status=503, body={"error": {"code": "UNAVAILABLE", "message": "later"}}),
                    json_response(200, {"providers": []}),
                ],
            )
            result = self.run_cli(
                [
                    "model",
                    "list",
                    "--server",
                    plane.url,
                    "--admin-token",
                    "admin-header-token",
                    "--json",
                    "--timeout",
                    "2s",
                ]
            )
            payload = self.assert_json_success(result)
            self.assertEqual(payload["providers"], [])
            requests = plane.requests_for("GET", "/admin/model-providers")
            self.assertEqual(len(requests), 3)
            for request in requests:
                self.assertEqual(request.header("Authorization"), "Bearer admin-header-token")
                self.assertEqual(request.header("Accept"), "application/json")
                self.assertTrue(request.header("X-Request-ID"))
                self.assertEqual(requests[0].header("X-Request-ID"), request.header("X-Request-ID"))

    def test_get_429_respects_retry_after_exceeding_timeout(self) -> None:
        with FakeControlPlane() as plane:
            plane.add_route(
                "GET",
                "/admin/model-providers",
                Response(
                    status=429,
                    body={"error": {"code": "RATE_LIMITED", "message": "slow down"}},
                    headers={"Content-Type": "application/json", "Retry-After": "10"},
                ),
            )
            result = self.run_cli(
                [
                    "model",
                    "list",
                    "--server",
                    plane.url,
                    "--admin-token",
                    "token",
                    "--json",
                    "--timeout",
                    "500ms",
                ]
            )
            payload = self.assert_json_error(result, exit_code=4, code="REQUEST_TIMEOUT")
            self.assertLess(result.duration, 5.0)
            self.assertEqual(len(plane.requests_for("GET", "/admin/model-providers")), 1)

    def test_non_idempotent_post_is_not_retried_but_idempotency_key_is(self) -> None:
        with FakeControlPlane() as plane:
            plane.add_route(
                "POST",
                "/api/v1/runs",
                Response(status=500, body={"error": {"code": "INTERNAL", "message": "boom"}}),
            )
            result = self.run_cli(
                [
                    "run",
                    "submit",
                    "--credentials",
                    str(self.credentials),
                    "--server",
                    plane.url,
                    "--prompt",
                    "hello",
                    "--idempotency-key",
                    "key-123",
                    "--request-id",
                    "req-client-123",
                    "--no-watch",
                    "--json",
                    "--timeout",
                    "1s",
                ]
            )
            self.assert_json_error(result, exit_code=4, code="UPSTREAM_ERROR")
            requests = plane.requests_for("POST", "/api/v1/runs")
            self.assertEqual(len(requests), 3)
            for request in requests:
                self.assertEqual(request.header("Idempotency-Key"), "key-123")
                self.assertEqual(request.header("X-Request-ID"), "req-client-123")
                self.assertEqual(request.header("Content-Type"), "application/json")
                self.assertEqual(request.header("Accept"), "application/json")
                self.assertEqual(request.header("Authorization"), "Bearer app-key-sentinel")
                payload = request.json()
                self.assertEqual(payload["input"][0]["content"], "hello")

        with FakeControlPlane() as plane:
            plane.add_route(
                "POST",
                "/api/v1/runs",
                Response(status=500, body={"error": {"code": "INTERNAL", "message": "boom"}}),
            )
            result = self.run_cli(
                [
                    "run",
                    "submit",
                    "--credentials",
                    str(self.credentials),
                    "--server",
                    plane.url,
                    "--prompt",
                    "hello",
                    "--no-watch",
                    "--json",
                    "--timeout",
                    "1s",
                ]
            )
            self.assert_json_error(result, exit_code=4, code="UPSTREAM_ERROR")
            self.assertEqual(len(plane.requests_for("POST", "/api/v1/runs")), 1)

    def test_idempotent_post_retry_succeeds(self) -> None:
        with FakeControlPlane() as plane:
            plane.route_sequence(
                "POST",
                "/api/v1/runs",
                [
                    Response(status=500, body={"error": {"code": "INTERNAL", "message": "boom"}}),
                    json_response(200, {"run_id": "run_retry", "status": "queued", "ws_url": "/ws", "ws_token": "t"}),
                ],
            )
            result = self.run_cli(
                [
                    "run",
                    "submit",
                    "--credentials",
                    str(self.credentials),
                    "--server",
                    plane.url,
                    "--prompt",
                    "hello",
                    "--idempotency-key",
                    "key-123",
                    "--no-watch",
                    "--json",
                    "--timeout",
                    "2s",
                ]
            )
            payload = self.assert_json_success(result)
            self.assertEqual(payload["run_id"], "run_retry")
            self.assertEqual(len(plane.requests_for("POST", "/api/v1/runs")), 2)

    def test_invalid_json_and_oversized_response_are_upstream_errors(self) -> None:
        with FakeControlPlane() as plane:
            plane.add_route(
                "GET",
                "/admin/model-providers",
                Response(status=200, body="not-json", headers={"Content-Type": "text/plain"}),
            )
            result = self.run_cli(
                [
                    "model",
                    "list",
                    "--server",
                    plane.url,
                    "--admin-token",
                    "token",
                    "--json",
                    "--timeout",
                    "1s",
                ]
            )
            self.assert_json_error(result, exit_code=4, code="UPSTREAM_ERROR")

        oversized = b"x" * (4 * 1024 * 1024 + 64)
        with FakeControlPlane() as plane:
            plane.add_route(
                "GET",
                "/admin/model-providers",
                Response(status=200, body=oversized, headers={"Content-Type": "application/json"}),
            )
            result = self.run_cli(
                [
                    "model",
                    "list",
                    "--server",
                    plane.url,
                    "--admin-token",
                    "token",
                    "--json",
                    "--timeout",
                    "2s",
                ]
            )
            self.assert_json_error(result, exit_code=4, code="RESPONSE_TOO_LARGE")

    def test_connection_failure_maps_to_network_error(self) -> None:
        result = self.run_cli(
            [
                "model", "list", "--server", "http://127.0.0.1:1",
                "--admin-token", "token", "--json", "--timeout", "5s",
            ]
        )
        self.assert_json_error(result, exit_code=4, code="NETWORK_ERROR")

    def test_request_timeout_maps_to_request_timeout(self) -> None:
        with FakeControlPlane() as plane:
            plane.add_route(
                "GET",
                "/admin/model-providers",
                Response(status=200, body={"providers": []}, delay=1.0),
            )
            result = self.run_cli(
                [
                    "model", "list", "--server", plane.url,
                    "--admin-token", "token", "--json", "--timeout", "200ms",
                ]
            )
            payload = self.assert_json_error(result, exit_code=4, code="REQUEST_TIMEOUT")
            self.assertIn("timed out", payload["error"]["message"].lower())
