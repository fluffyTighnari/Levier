"""Offline RuntimeHarness tests."""

from __future__ import annotations

import unittest

from levier_runtime.context import RuntimeUsageError
from levier_runtime.session import MemorySessionStore
from levier_runtime.testing import FakeTool, RuntimeHarness, ScriptedModel
from levier_runtime.types import Message, ToolCall, ToolCallError


async def session_chat_run(ctx) -> str:
    state = await ctx.session.load(default={"messages": []})
    history = list(state.get("messages") or [])
    data = await ctx.call_json("lookup", {"query": ctx.input[-1].content})
    response = await ctx.chat([*history, {"role": "user", "content": str(data)}])
    await ctx.finish(
        response.content,
        events=[("intent", {"intent_type": "chat", "ended": False})],
    )
    history.append({"role": "user", "content": ctx.input[-1].content})
    history.append({"role": "assistant", "content": response.content})
    state["messages"] = history
    await ctx.session.save(state)
    return "completed"


class RuntimeHarnessTest(unittest.IsolatedAsyncioTestCase):
    async def test_harness_captures_events_tools_model_and_session(self) -> None:
        store = MemorySessionStore()
        model = ScriptedModel(["answer one", "answer two"])
        harness = RuntimeHarness(
            session_chat_run,
            tools={"lookup": FakeTool(result={"value": 42})},
            model=model,
            session=store,
        )
        first = await harness.run(input="hello", session_id="s-1")
        self.assertEqual(first.status, "completed")
        self.assertIsNone(first.error)
        self.assertEqual(first.replies, ["answer one"])
        self.assertEqual(len(first.messages_completed), 1)
        self.assertEqual(first.tool_calls, ["lookup"])
        self.assertEqual(first.tool_results[0]["ok"], True)
        self.assertEqual(
            first.custom_events,
            [{"name": "intent", "data": {"intent_type": "chat", "ended": False}}],
        )
        self.assertEqual(
            first.session_state,
            {
                "messages": [
                    {"role": "user", "content": "hello"},
                    {"role": "assistant", "content": "answer one"},
                ]
            },
        )
        self.assertEqual(len(first.model_calls), 1)
        self.assertIn("42", str(first.model_calls[0]["messages"][0]["content"]))

        second = await harness.run(input="again", session_id="s-1")
        self.assertEqual(second.status, "completed")
        self.assertEqual(second.replies, ["answer two"])
        # The second run sees the first run's history through the session store.
        self.assertEqual(len(second.model_calls), 1)
        self.assertEqual(len(second.model_calls[0]["messages"]), 3)
        self.assertEqual(len(second.session_state["messages"]), 4)

    async def test_tool_failure_raises_and_is_reported(self) -> None:
        async def failing_run(ctx) -> str:
            await ctx.call_json("missing", {})
            return "completed"

        harness = RuntimeHarness(failing_run, session=MemorySessionStore())
        result = await harness.run(input="hello", session_id="s-1")
        self.assertEqual(result.status, "failed")
        self.assertIn("TOOL_NOT_FOUND", result.error or "")
        self.assertIn("missing", result.error or "")
        self.assertEqual(result.tool_calls, ["missing"])

    async def test_fake_tool_error_and_handler(self) -> None:
        seen: list[dict] = []

        def handler(arguments):
            seen.append(arguments)
            return {"echo": arguments["value"]}

        async def run(ctx) -> str:
            value = await ctx.call_json("echo", {"value": "hi"})
            await ctx.reply(str(value))
            return "completed"

        harness = RuntimeHarness(
            run,
            tools={"echo": FakeTool(handler=handler)},
            session=MemorySessionStore(),
        )
        result = await harness.run(input="hello", session_id="s-1")
        self.assertEqual(result.status, "completed")
        self.assertEqual(result.replies, ["{'echo': 'hi'}"])
        self.assertEqual(seen, [{"value": "hi"}])

        failed = RuntimeHarness(
            run,
            tools={"echo": FakeTool(error_code="BAD_INPUT", error_message="nope")},
            session=MemorySessionStore(),
        )
        failure = await failed.run(input="hello", session_id="s-1")
        self.assertEqual(failure.status, "failed")
        self.assertIn("BAD_INPUT", failure.error or "")

    async def test_session_without_store_reports_fix_hint(self) -> None:
        harness = RuntimeHarness(session_chat_run, session=None)
        result = await harness.run(input="hello", session_id="s-1")
        self.assertEqual(result.status, "failed")
        self.assertIn("runtime.session.store", result.error or "")

    async def test_tool_call_error_from_json_helper(self) -> None:
        async def run(ctx) -> str:
            with self.assertRaises(ToolCallError):
                await ctx.call_json("lookup", {"query": "x"})
            return "completed"

        harness = RuntimeHarness(
            run,
            tools={"lookup": FakeTool(error_code="NOPE", error_message="failed")},
        )
        result = await harness.run(input="hello", session_id="s-1")
        self.assertEqual(result.status, "completed")

    async def test_corrupt_session_state_fails_run_instead_of_raising(self) -> None:
        async def run(ctx) -> str:
            await ctx.session.load()
            return "completed"

        store = MemorySessionStore()
        await store.save("s-1", b"not-json")
        harness = RuntimeHarness(run, session=store)
        result = await harness.run("hello", "s-1")
        self.assertEqual(result.status, "failed")
        self.assertIn("session state", result.error or "")

    async def test_harness_preserves_tool_call_fields_and_validates_input(self) -> None:
        seen: list[list[Message]] = []

        async def run(ctx) -> str:
            seen.append(ctx.input)
            return "completed"

        mapping_input = [
            {
                "role": "assistant",
                "content": "",
                "tool_calls": [
                    {
                        "call_id": "call-1",
                        "name": "lookup",
                        "arguments_json": '{"q":"x"}',
                        "invocation_id": "inv-1",
                    }
                ],
            },
            {"role": "tool", "content": "result", "tool_call_id": "call-1"},
        ]
        harness = RuntimeHarness(run, session=MemorySessionStore())
        result = await harness.run(input=mapping_input, session_id="s-1")
        self.assertEqual(result.status, "completed")
        self.assertEqual(seen[-1][0].tool_calls[0].name, "lookup")
        self.assertEqual(seen[-1][0].tool_calls[0].invocation_id, "inv-1")
        self.assertEqual(seen[-1][1].tool_call_id, "call-1")

        message_input = [
            Message(
                role="assistant",
                content="",
                tool_calls=(ToolCall(call_id="call-2", name="lookup"),),
            ),
            Message(role="tool", content="ok", tool_call_id="call-2"),
        ]
        result = await harness.run(input=message_input, session_id="s-1")
        self.assertEqual(result.status, "completed")
        self.assertEqual(seen[-1][0].tool_calls[0].call_id, "call-2")
        self.assertEqual(seen[-1][1].tool_call_id, "call-2")

        with self.assertRaises(RuntimeUsageError):
            await harness.run(input=[{"role": "developer", "content": "x"}])
        with self.assertRaises(RuntimeUsageError):
            await harness.run(input=[{"role": "user", "content": "x", "tool_calls": None}])
        with self.assertRaises(RuntimeUsageError):
            await harness.run(
                input=[{"role": "user", "content": "x", "tool_calls": [{"call_id": "c", "name": ""}]}]
            )


if __name__ == "__main__":
    unittest.main()
