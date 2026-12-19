"""Levier - smoke tests for the functional harness itself."""

from __future__ import annotations

import json
import threading
import urllib.error
import urllib.request

from tests.functional.fake_control_plane import FakeControlPlane
from tests.functional.harness import FunctionalTestCase


class HarnessSmokeTest(FunctionalTestCase):
    def test_version_json_and_isolated_home(self) -> None:
        result = self.run_cli(["version", "--json"])
        payload = self.assert_json_success(result, "version")
        self.assertEqual(payload["spec_version"], "1.0")
        self.assertEqual(payload["command_schema_version"], 1)
        self.assertTrue(self.profile_path().parent == self.home)

    def test_profile_fixture_is_isolated(self) -> None:
        self.write_profile(server="http://127.0.0.1:3520", app_name="isolated-app")
        result = self.run_cli(["setup", "--show", "--json"])
        payload = self.assert_json_success(result, "setup")
        self.assertEqual(payload["server"], "http://127.0.0.1:3520")
        self.assertFalse(payload.get("runtime", ""))


class FakeControlPlaneSelfTest(FunctionalTestCase):
    def test_stop_is_idempotent_before_and_after_start(self) -> None:
        plane = FakeControlPlane()
        plane.stop()
        plane.stop()

        with FakeControlPlane() as running:
            running.add_json("GET", "/ok", {"ok": True})
            with urllib.request.urlopen(running.url + "/ok", timeout=5) as response:
                self.assertEqual(json.loads(response.read().decode("utf-8")), {"ok": True})
        running.stop()
        running.stop()

    def test_responder_exception_becomes_safe_500(self) -> None:
        with FakeControlPlane() as plane:
            def boom(_request, _match):
                raise RuntimeError("responder failed")

            plane.add_route("GET", "/boom", boom)
            with self.assertRaises(urllib.error.HTTPError) as raised:
                urllib.request.urlopen(plane.url + "/boom", timeout=5)
            self.assertEqual(raised.exception.code, 500)
            body = json.loads(raised.exception.read().decode("utf-8"))
            self.assertEqual(body["error"]["code"], "FAKE_RESPONDER_ERROR")
            self.assertEqual(body["error"]["message"], "RuntimeError")

    def test_route_sequence_is_thread_safe(self) -> None:
        responses = [
            {"sequence": index}
            for index in range(6)
        ]
        with FakeControlPlane() as plane:
            from tests.functional.fake_control_plane import Response

            plane.route_sequence(
                "GET",
                "/seq",
                [Response(status=200, body=item, headers={"Content-Type": "application/json"}) for item in responses],
            )
            results: list[int] = []
            lock = threading.Lock()

            def fetch() -> None:
                with urllib.request.urlopen(plane.url + "/seq", timeout=5) as response:
                    value = json.loads(response.read().decode("utf-8"))["sequence"]
                with lock:
                    results.append(value)

            threads = [threading.Thread(target=fetch) for _ in range(5)]
            for thread in threads:
                thread.start()
            for thread in threads:
                thread.join(timeout=10)
            self.assertEqual(len(results), 5)
            self.assertEqual(len(set(results)), 5)
            self.assertTrue(all(0 <= value < 6 for value in results))
