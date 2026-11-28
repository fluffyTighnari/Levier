"""LangGraph helper and checkpoint adapter tests."""

from __future__ import annotations

import unittest
from typing import Any, TypedDict

from langgraph.graph import END, START, StateGraph
from langgraph.types import interrupt

from levier_langgraph_runtime import (
    LANGGRAPH_CAPABILITIES,
    LevierCheckpointSaver,
    LevierSaver,
    run_capabilities,
    run_graph,
)
from levier_runtime.types import Message


class GraphState(TypedDict):
    value: int
    answer: str


async def add_one(state: GraphState) -> dict[str, int]:
    return {"value": state["value"] + 1}


async def ask(state: GraphState) -> dict[str, str]:
    answer = interrupt({"question": "approve?", "value": state["value"]})
    return {"answer": str(answer)}


async def finish(state: GraphState) -> dict[str, int]:
    return {"value": state["value"] * 10}


def build_graph(saver: LevierSaver):
    graph = StateGraph(GraphState)
    graph.add_node("add", add_one)
    graph.add_node("ask", ask)
    graph.add_node("finish", finish)
    graph.add_edge(START, "add")
    graph.add_edge("add", "ask")
    graph.add_edge("ask", "finish")
    graph.add_edge("finish", END)
    return graph.compile(checkpointer=saver)


def build_finish_graph(saver: LevierSaver):
    graph = StateGraph(GraphState)
    graph.add_node("add", add_one)
    graph.add_node("finish", finish)
    graph.add_edge(START, "add")
    graph.add_edge("add", "finish")
    graph.add_edge("finish", END)
    return graph.compile(checkpointer=saver)


class FakeContext:
    def __init__(self, *, resume_from: bytes | None = None) -> None:
        self.runtime_name = "graph1"
        self.run_id = "run-1"
        self.session_id = "session-1"
        self.input = [Message(role="user", content="start")]
        self.params: dict[str, Any] = {}
        self.resume_from = resume_from
        self.resume_value: Any = None
        self.resume_value_set = False
        self.checkpoint_data: bytes | None = None
        self.checkpoint_calls = 0
        self.events: list[tuple[str, dict[str, Any], str]] = []
        self.errors: list[tuple[str, str, bool]] = []
        self.replies: list[str] = []
        self.tool_calls: list[tuple[str, str]] = []

    async def checkpoint(self, state: bytes) -> None:
        self.checkpoint_data = bytes(state)
        self.checkpoint_calls += 1

    async def emit_custom(
        self,
        name: str,
        data: dict[str, Any],
        *,
        schema_version: str = "1",
    ) -> None:
        self.events.append((name, data, schema_version))

    async def error(self, code: str, message: str, *, retryable: bool = False) -> None:
        self.errors.append((code, message, retryable))

    async def reply(self, content: str) -> None:
        self.replies.append(content)

    async def call_tool(self, name: str, arguments_json: str, **kwargs: Any) -> Any:
        self.tool_calls.append((name, arguments_json))

        class _Result:
            ok = True
            result_json = "{\"ok\":true}"
            error_code = ""

        return _Result()


class RunGraphTest(unittest.IsolatedAsyncioTestCase):
    async def test_graph_completes_and_emits_node_events(self) -> None:
        ctx = FakeContext()
        graph = build_finish_graph(LevierSaver(ctx))

        status = await run_graph(
            ctx, graph, input_builder=lambda _ctx: {"value": 1, "answer": ""}
        )

        self.assertEqual(status, "completed")
        self.assertIsNotNone(ctx.checkpoint_data)
        self.assertGreaterEqual(ctx.checkpoint_calls, 1)
        event_names = [name for name, _, _ in ctx.events]
        self.assertIn("graph.node.started", event_names)
        self.assertIn("graph.node.finished", event_names)
        self.assertIn("graph.completed", event_names)
        nodes = {
            data["node"]
            for name, data, _ in ctx.events
            if name == "graph.node.finished"
        }
        self.assertEqual(nodes, {"add", "finish"})

    async def test_interrupt_waits_then_resumes_from_checkpoint(self) -> None:
        first = FakeContext()
        graph = build_graph(LevierSaver(first))

        status = await run_graph(
            first, graph, input_builder=lambda _ctx: {"value": 1, "answer": ""}
        )
        self.assertEqual(status, "waiting")
        self.assertIsNotNone(first.checkpoint_data)
        paused = next(
            data for name, data, _ in first.events if name == "graph.interrupted"
        )
        self.assertEqual(paused["next"], ["ask"])
        self.assertEqual(paused["interrupts"][0]["value"]["question"], "approve?")

        second = FakeContext(resume_from=first.checkpoint_data)
        second.resume_value = "api-approved"
        second.resume_value_set = True
        resumed_graph = build_graph(LevierSaver(second))

        status = await run_graph(
            second,
            resumed_graph,
            input_builder=lambda _ctx: {"value": 1, "answer": ""},
            resume_value="configured-fallback",
        )

        self.assertEqual(status, "completed")
        self.assertEqual(second.errors, [])
        self.assertIsNotNone(second.checkpoint_data)
        self.assertIn("graph.completed", [name for name, _, _ in second.events])
        state = await resumed_graph.aget_state(
            {"configurable": {"thread_id": "session-1"}}
        )
        self.assertEqual(state.values["answer"], "api-approved")

    async def test_waiting_works_without_a_session(self) -> None:
        # A run-scoped checkpoint is what makes human-in-the-loop possible for a
        # single run with no session at all.
        first = FakeContext()
        first.session_id = ""
        graph = build_graph(LevierSaver(first))

        status = await run_graph(
            first, graph, input_builder=lambda _ctx: {"value": 1, "answer": ""}
        )

        self.assertEqual(status, "waiting")
        self.assertIsNotNone(first.checkpoint_data)
        self.assertEqual(LevierSaver(first).thread_id, "run-1")

        second = FakeContext(resume_from=first.checkpoint_data)
        second.session_id = ""
        second.resume_value = "approved"
        second.resume_value_set = True

        status = await run_graph(
            second,
            build_graph(LevierSaver(second)),
            input_builder=lambda _ctx: {"value": 1, "answer": ""},
        )

        self.assertEqual(status, "completed")
        self.assertEqual(second.errors, [])

    async def test_resume_without_levier_saver_reports_an_error(self) -> None:
        ctx = FakeContext(resume_from=b"{}")
        graph = build_finish_graph(None)  # no checkpointer attached

        status = await run_graph(
            ctx, graph, input_builder=lambda _ctx: {"value": 1, "answer": ""}
        )

        self.assertEqual(status, "failed")
        self.assertEqual(ctx.errors[0][0], "CHECKPOINT_UNSUPPORTED")

    async def test_capability_declaration_matches_the_helper(self) -> None:
        caps = run_capabilities()
        labels = caps.as_labels()
        self.assertEqual(labels["waiting"], "true")
        self.assertEqual(labels["checkpoint"], "true")
        self.assertEqual(labels["session"], "true")
        self.assertEqual(caps.as_dict()["custom_events"], True)
        self.assertEqual(set(LANGGRAPH_CAPABILITIES), set(labels))

    async def test_checkpoint_loader_rejects_wrong_session(self) -> None:
        ctx = FakeContext()
        saver = LevierCheckpointSaver(ctx, thread_id="session-1")
        data = saver.dump()

        other = FakeContext()
        other.session_id = "other-session"
        with self.assertRaises(Exception):
            LevierCheckpointSaver(other, thread_id="other-session").load(data)


if __name__ == "__main__":
    unittest.main()

class SessionStoreTest(unittest.IsolatedAsyncioTestCase):
    async def test_store_restores_between_runs_and_takes_the_final_state(self) -> None:
        """A second run continues the first one's graph state, not an empty one."""
        from levier_runtime.session import MemorySessionStore

        store = MemorySessionStore()
        captured: list[dict[str, Any]] = []

        def remember(values: dict[str, Any]) -> str:
            captured.append(dict(values))
            return "done"

        first = FakeContext()
        await run_graph(
            first,
            build_finish_graph(LevierSaver(first)),
            store=store,
            input_builder=lambda _ctx: {"value": 1, "answer": ""},
            final_builder=remember,
        )
        self.assertIsNotNone(await store.load("session-1"))

        # No resume_from: this is a later turn of the same session.
        second = FakeContext()
        await run_graph(
            second,
            build_finish_graph(LevierSaver(second)),
            store=store,
            input_builder=lambda _ctx: {},
            final_builder=remember,
        )

        self.assertEqual(captured[0]["value"], 20)
        self.assertEqual(captured[1]["value"], 210)  # 20 + 1, then x10
        self.assertEqual(first.replies, ["done"])
        self.assertEqual(second.replies, ["done"])

    async def test_a_broken_store_fails_the_run(self) -> None:
        class Broken:
            async def load(self, session_id: str) -> bytes | None:
                raise RuntimeError("disk gone")

            async def save(self, session_id: str, state: bytes) -> None:
                raise RuntimeError("disk gone")

        ctx = FakeContext()
        status = await run_graph(
            ctx,
            build_finish_graph(LevierSaver(ctx)),
            store=Broken(),
            input_builder=lambda _ctx: {"value": 1, "answer": ""},
        )
        self.assertEqual(status, "failed")
        self.assertEqual(ctx.errors[0][0], "SESSION_STORE_ERROR")


class ToolCallerTest(unittest.IsolatedAsyncioTestCase):
    async def test_nodes_can_call_tools_from_a_worker_thread(self) -> None:
        """LangGraph runs sync nodes off the loop, so the caller must hand back."""
        from levier_langgraph_runtime import tool_caller

        ctx = FakeContext()
        call = tool_caller(ctx)

        def node(state: GraphState) -> dict[str, int]:
            result = call("echo", {"value": state["value"]})
            assert result.ok
            return {"value": state["value"] + 1}

        graph = StateGraph(GraphState)
        graph.add_node("node", node)
        graph.add_edge(START, "node")
        graph.add_edge("node", END)

        status = await run_graph(
            ctx,
            graph.compile(checkpointer=LevierSaver(ctx)),
            input_builder=lambda _ctx: {"value": 1, "answer": ""},
        )

        self.assertEqual(status, "completed")
        self.assertEqual(ctx.tool_calls, [("echo", '{"value": 1}')])