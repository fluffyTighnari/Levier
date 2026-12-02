"""Run a LangGraph graph as a Levier runtime daemon.

A graph is the only thing you write: point `runtime.graph` at a factory that
returns a compiled graph, start this module, and the daemon serves runs.

    python -m levier_langgraph_runtime --config langgraph.yaml

The factory is `module:attribute` and is called per run, so a graph never shares
state with another run of the same process:

    # my_graph.py
    def build(ctx, saver):
        graph = StateGraph(TripState)
        ...
        return graph.compile(checkpointer=saver)

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

import argparse
import importlib
import sys
from typing import Any

from levier_runtime import Runtime, RuntimeCapabilities, RunContext
from levier_runtime.session import from_config as session_store_from_config

from .driver import run_graph

def load_factory(spec: str) -> Any:
    """Resolve ``module:attribute`` into a callable."""
    module_name, _, attribute = (spec or "").partition(":")
    if not module_name or not attribute:
        raise ValueError(
            f"runtime.graph must look like 'module:factory', got {spec!r}"
        )
    module = importlib.import_module(module_name)
    factory = getattr(module, attribute, None)
    if factory is None or not callable(factory):
        raise ValueError(f"{spec!r} does not name a callable")
    return factory


def read_runtime_specs(config: Any) -> dict[str, str]:
    """Read `runtime.graph` (required) and `runtime.final` (optional)."""
    import yaml

    if config is None:
        return {"graph": "", "final": ""}
    with open(config, encoding="utf-8") as handle:
        data = yaml.safe_load(handle) or {}
    runtime = data.get("runtime") or {}
    return {
        "graph": str(runtime.get("graph") or ""),
        "final": str(runtime.get("final") or ""),
    }


def serve(factory: Any, config: Any, final_builder: Any = None) -> int:
    """Start one daemon whose runs are answered by `factory`."""
    runtime = Runtime.from_config(config)
    store = session_store_from_config(
        runtime.config.session_store, runtime.config.session_path
    )
    # Derived, not declared: a graph run through run_graph always checkpoints,
    # always pauses on interrupt and always emits node events; it keeps a
    # conversation only when a store was configured.
    capabilities = RuntimeCapabilities(
        checkpoint=True,
        custom_events=True,
        waiting=True,
        session=store is not None,
    )

    async def run(ctx: RunContext) -> str:
        from .checkpoint import LevierSaver

        saver = LevierSaver(ctx)
        graph = factory(ctx, saver)
        return await run_graph(ctx, graph, store=store, final_builder=final_builder)

    return runtime.run(
        run,
        capabilities=capabilities,
        has_session_store=store is not None,
    )


def main(argv: list[str] | None = None) -> int:
    # Graph code and tool results are usually UTF-8; Windows consoles are not.
    for stream in (sys.stdout, sys.stderr):
        try:
            stream.reconfigure(encoding="utf-8")
        except (AttributeError, ValueError):
            pass

    parser = argparse.ArgumentParser(prog="levier_langgraph_runtime")
    parser.add_argument("--config", default="", help="runtime YAML including runtime.graph")
    args = parser.parse_args(argv)

    specs = read_runtime_specs(args.config or None)
    if not specs["graph"]:
        parser.error("runtime.graph is required, e.g. 'my_graph:build'")
    final_builder = load_factory(specs["final"]) if specs["final"] else None
    return serve(load_factory(specs["graph"]), args.config or None, final_builder)


if __name__ == "__main__":
    raise SystemExit(main())
