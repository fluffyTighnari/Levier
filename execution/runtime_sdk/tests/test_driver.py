"""Runtime driver and capability contract tests."""

from __future__ import annotations

import asyncio
import unittest
from unittest.mock import patch

from levier_runtime import Runtime, RuntimeCapabilities
from levier_runtime.config import MiddlewareConfig, RuntimeConfig
from levier_runtime.driver import driver_run_function
from levier_runtime.runtime import _capability_labels


def test_runtime_config() -> RuntimeConfig:
    return RuntimeConfig(
        runtime_name="driver-test",
        instance_id="driver-test-1",
        middleware=MiddlewareConfig(
            address="127.0.0.1:9090",
            auth_token="test-token",
        ),
    )


class DriverWithHooks:
    capabilities = RuntimeCapabilities(
        checkpoint=True,
        custom_events=True,
        waiting=True,
    )

    def __init__(self, calls: list[str]) -> None:
        self.calls = calls

    async def on_start(self, runtime: Runtime) -> None:
        self.calls.append("start")

    async def on_shutdown(self) -> None:
        self.calls.append("shutdown")

    async def run(self, ctx) -> str:
        self.calls.append("run")
        return "completed"


class DriverTest(unittest.IsolatedAsyncioTestCase):
    async def test_driver_lifecycle_and_run(self) -> None:
        calls: list[str] = []
        driver = DriverWithHooks(calls)
        runtime = Runtime(config=test_runtime_config())

        async def fake_serve(
            run,
            *,
            handle_signals: bool = True,
            capabilities: dict[str, str] | None = None,
        ) -> None:
            calls.append("serve")
            self.assertEqual(capabilities, driver.capabilities.as_labels())
            status = await run(object())
            self.assertEqual(status, "completed")

        with patch.object(runtime, "serve", new=fake_serve):
            await runtime.serve_driver(driver, handle_signals=False)

        self.assertEqual(calls, ["start", "serve", "run", "shutdown"])
        self.assertTrue(driver.capabilities.checkpoint)
        self.assertTrue(driver.capabilities.custom_events)
        self.assertTrue(driver.capabilities.waiting)

    async def test_simple_callable_still_works(self) -> None:
        calls: list[str] = []

        async def simple_run(ctx) -> str:
            calls.append("run")
            return "completed"

        runtime = Runtime(config=test_runtime_config())

        async def fake_serve(
            run,
            *,
            handle_signals: bool = True,
            capabilities: dict[str, str] | None = None,
        ) -> None:
            await run(object())

        with patch.object(runtime, "serve", new=fake_serve):
            await runtime.serve_driver(simple_run, handle_signals=False)

        self.assertEqual(calls, ["run"])

    def test_capability_mapping(self) -> None:
        caps = RuntimeCapabilities(checkpoint=True, runtime_tools=True)
        self.assertEqual(
            caps.as_dict(),
            {
                "checkpoint": True,
                "custom_events": False,
                "runtime_tools": True,
                "providers": False,
                "waiting": False,
                "sandbox": False,
                "session": False,
            },
        )

    def test_waiting_implies_checkpoint(self) -> None:
        caps = RuntimeCapabilities(waiting=True)
        self.assertTrue(caps.as_dict()["checkpoint"])
        self.assertEqual(caps.as_labels(), {"checkpoint": "true", "waiting": "true"})

    def test_capabilities_are_additive(self) -> None:
        caps = RuntimeCapabilities.from_names(
            ["session", "sandbox", "runtime_tools", "waiting"]
        )
        self.assertEqual(
            caps.as_labels(),
            {
                "checkpoint": "true",
                "runtime_tools": "true",
                "waiting": "true",
                "sandbox": "true",
                "session": "true",
            },
        )

    def test_unknown_capability_is_rejected(self) -> None:
        with self.assertRaises(ValueError):
            RuntimeCapabilities.from_names(["longterm"])

    def test_invalid_driver_is_rejected(self) -> None:
        with self.assertRaises(TypeError):
            driver_run_function(object())


class CapabilityDeclarationTest(unittest.TestCase):
    def test_names_extend_what_configuration_enables(self) -> None:
        self.assertEqual(
            _capability_labels(["waiting"], {"session": "true"}),
            {"checkpoint": "true", "session": "true", "waiting": "true"},
        )

    def test_mapping_extends_what_configuration_enables(self) -> None:
        self.assertEqual(
            _capability_labels({"sandbox": "true"}, {"session": "true"}),
            {"sandbox": "true", "session": "true"},
        )

    def test_mapping_normalizes_implications(self) -> None:
        self.assertEqual(
            _capability_labels({"waiting": "true"}, {}),
            {"checkpoint": "true", "waiting": "true"},
        )

    def test_absent_declaration_keeps_configuration(self) -> None:
        configured = {"session": "true"}
        self.assertEqual(_capability_labels(None, configured), configured)

    def test_unknown_name_is_rejected(self) -> None:
        with self.assertRaises(ValueError):
            _capability_labels(["longterm"], {})

    def test_run_forwards_the_declaration_to_serve(self) -> None:
        captured: dict[str, object] = {}

        async def fake_serve(
            run, *, handle_signals=True, capabilities=None, has_session_store=None
        ):
            captured["capabilities"] = capabilities
            captured["has_session_store"] = has_session_store

        runtime = Runtime(config=test_runtime_config())
        with patch.object(runtime, "serve", new=fake_serve):
            runtime.run(
                lambda ctx: None,
                capabilities=["waiting"],
                handle_signals=False,
                has_session_store=True,
            )

        self.assertEqual(captured["capabilities"], ["waiting"])
        self.assertTrue(captured["has_session_store"])

    def test_serving_a_session_claim_without_a_store_is_refused(self) -> None:
        """The declaration is checked against the wiring, not trusted.

        Without this, an entry point that hand-writes "session" while the agent has
        no store gets a chat that answers normally and forgets every earlier turn.
        """
        runtime = Runtime(config=test_runtime_config())

        async def serve() -> None:
            await runtime.serve(
                lambda ctx: None,
                capabilities=["session"],
                has_session_store=False,
            )

        with self.assertRaises(RuntimeError) as raised:
            asyncio.run(serve())
        self.assertIn("session capability but has no session store", str(raised.exception))


if __name__ == "__main__":
    unittest.main()
