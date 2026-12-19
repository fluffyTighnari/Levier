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

import importlib
from pathlib import Path
from typing import Any

from levier_runtime import (
    ConfigError,
    RunContext,
    Runtime,
    RuntimeCapabilities,
    __version__ as RUNTIME_VERSION,
)
from levier_runtime.cli import run_cli

from .driver import run_graph

_SOURCE_CONFIG = Path(__file__).resolve().parents[2] / "langgraph.example.yaml"
_DEFAULT_CONFIG = (
    _SOURCE_CONFIG
    if _SOURCE_CONFIG.is_file()
    else Path(__file__).with_name("langgraph.example.yaml")
)


def load_factory(spec: str, *, label: str = "runtime.graph") -> Any:
    """Resolve ``module:attribute`` into a callable."""
    module_name, _, attribute = (spec or "").partition(":")
    if not module_name or not attribute:
        raise ConfigError(
            f"{label} must look like 'module:factory', got {spec!r}"
        )
    try:
        module = importlib.import_module(module_name)
    except Exception as exc:  # noqa: BLE001 - config errors are reported cleanly
        raise ConfigError(
            f"{label} module {module_name!r} could not be imported: {exc}"
        ) from exc
    factory = getattr(module, attribute, None)
    if factory is None or not callable(factory):
        raise ConfigError(f"{label} {spec!r} does not name a callable")
    return factory


def read_runtime_specs(config: Any) -> dict[str, str]:
    """Read `runtime.graph` (required) and `runtime.final` (optional)."""
    import yaml

    if config is None:
        return {"graph": "", "final": ""}
    path = Path(config).expanduser()
    try:
        with path.open(encoding="utf-8") as handle:
            data = yaml.safe_load(handle) or {}
    except OSError as exc:
        raise ConfigError(f"read runtime config {path}: {exc}") from exc
    except yaml.YAMLError as exc:
        raise ConfigError(f"parse runtime config {path}: {exc}") from exc
    runtime = data.get("runtime") or {}
    return {
        "graph": str(runtime.get("graph") or "").strip(),
        "final": str(runtime.get("final") or "").strip(),
    }


def _validate_config(_runtime: Runtime, args: Any) -> None:
    specs = read_runtime_specs(getattr(args, "config", "") or None)
    graph = specs["graph"]
    if not graph:
        raise ConfigError("runtime.graph is required, e.g. 'my_graph:build'")
    module_name, _, attribute = graph.partition(":")
    if not module_name or not attribute:
        raise ConfigError(
            f"runtime.graph must look like 'module:factory', got {graph!r}"
        )
    final_spec = specs["final"]
    if final_spec:
        final_module, _, final_attribute = final_spec.partition(":")
        if not final_module or not final_attribute:
            raise ConfigError(
                f"runtime.final must look like 'module:factory', got {final_spec!r}"
            )
    load_factory(graph, label="runtime.graph")
    if final_spec:
        load_factory(final_spec, label="runtime.final")


def _print_config_extra(_runtime: Runtime, args: Any) -> list[str]:
    try:
        specs = read_runtime_specs(getattr(args, "config", "") or None)
    except ConfigError:
        return []
    lines = []
    if specs["graph"]:
        lines.append(f"graph: {specs['graph']}")
    if specs["final"]:
        lines.append(f"final: {specs['final']}")
    return lines


async def _serve(runtime: Runtime, args: Any) -> None:
    specs = read_runtime_specs(getattr(args, "config", "") or None)
    if not specs["graph"]:
        raise ConfigError("runtime.graph is required, e.g. 'my_graph:build'")
    final_builder = (
        load_factory(specs["final"], label="runtime.final") if specs["final"] else None
    )
    factory = load_factory(specs["graph"], label="runtime.graph")
    store = runtime.session_store()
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

    await runtime.serve(
        run,
        capabilities=capabilities,
        has_session_store=store is not None,
    )


def main(argv: list[str] | None = None) -> int:
    return run_cli(
        prog="levier_langgraph_runtime",
        version=RUNTIME_VERSION,
        default_config=_DEFAULT_CONFIG,
        config_env=("LEVIER_RUNTIME_CONFIG",),
        serve=_serve,
        validate=_validate_config,
        print_config_extra=_print_config_extra,
        argv=argv,
    )


if __name__ == "__main__":
    raise SystemExit(main())
