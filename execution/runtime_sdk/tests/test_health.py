"""Health endpoint tests.

A runtime has no listening port of its own, so this endpoint is the only thing a
Kubernetes probe can talk to. Its readiness answer must track the control-plane
stream, not the process.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

import unittest

from levier_runtime.health import HealthServer, optional_server, parse_address


class AddressTest(unittest.TestCase):
    def test_parse(self) -> None:
        self.assertEqual(parse_address("0.0.0.0:8081"), ("0.0.0.0", 8081))
        self.assertEqual(parse_address(":8081"), ("0.0.0.0", 8081))

    def test_rejects_junk(self) -> None:
        for bad in ["", "8081", "host:abc", "host:70000"]:
            with self.assertRaises(ValueError, msg=bad):
                parse_address(bad)

    def test_zero_port_means_any_free_port(self) -> None:
        # Used by tests and by a runtime that would rather not pick a number.
        self.assertEqual(parse_address("127.0.0.1:0"), ("127.0.0.1", 0))

    def test_disabled_address_yields_no_server(self) -> None:
        self.assertIsNone(optional_server("", is_ready=lambda: True))
        self.assertIsNotNone(optional_server(":0", is_ready=lambda: True))


class AnswerTest(unittest.TestCase):
    """The status codes are the contract; the body is for humans."""

    def server(self, ready: bool) -> HealthServer:
        return HealthServer(":0", is_ready=lambda: ready)

    def test_healthz_is_liveness_only(self) -> None:
        # A runtime that lost its stream is still alive; restarting it would not
        # help, so liveness must not follow readiness.
        status, _ = self.server(ready=False)._answer("/healthz")
        self.assertEqual(status, "200 OK")

    def test_readyz_follows_the_stream(self) -> None:
        self.assertEqual(self.server(ready=True)._answer("/readyz")[0], "200 OK")
        self.assertEqual(
            self.server(ready=False)._answer("/readyz")[0], "503 Service Unavailable"
        )

    def test_unknown_paths_are_404(self) -> None:
        self.assertEqual(self.server(ready=True)._answer("/nope")[0], "404 Not Found")


class ServeTest(unittest.IsolatedAsyncioTestCase):
    async def test_serves_both_endpoints_over_http(self) -> None:
        import asyncio

        server = HealthServer("127.0.0.1:0", is_ready=lambda: True)
        await server.start()
        host, port = server.bound or ("127.0.0.1", 0)
        try:
            for path, expected in (("/healthz", "200"), ("/readyz", "200")):
                reader, writer = await asyncio.open_connection(host, port)
                writer.write(f"GET {path} HTTP/1.1\r\nHost: x\r\n\r\n".encode())
                await writer.drain()
                response = await reader.read(200)
                writer.close()
                self.assertTrue(
                    response.startswith(f"HTTP/1.1 {expected}".encode()),
                    msg=response[:40],
                )
        finally:
            await server.stop()


if __name__ == "__main__":
    unittest.main()
