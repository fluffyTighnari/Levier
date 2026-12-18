#!/usr/bin/env python3
"""Generate the Runtime AI SDK API reference from the Python Runtime SDK.

The runtime SDK is the single source of truth: this script reads its AST,
including public signatures and docstrings, and writes a compact reference that
is embedded in the Go Runtime AI system prompt.

Usage:
    python scripts/generate_runtime_sdk_reference.py
    python scripts/generate_runtime_sdk_reference.py --check

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

import argparse
import ast
import difflib
import pathlib
import re
import sys
from dataclasses import dataclass

REPO_ROOT = pathlib.Path(__file__).resolve().parents[1]
SDK_ROOT = REPO_ROOT / "execution" / "runtime_sdk" / "src" / "levier_runtime"
DEFAULT_OUTPUT = REPO_ROOT / "internal" / "ops" / "assistant" / "runtime_sdk_reference.txt"

# Prefer a runtime-author-friendly order for the core package. Any newly
# exported symbol that is not listed here is still included after these, in the
# order it appears in levier_runtime.__all__.
CORE_ORDER = [
    "Runtime",
    "RunContext",
    "Context",
    "RunFunction",
    "SubagentContext",
    "Toolbox",
    "Tool",
    "RuntimeCapabilities",
    "RuntimeDriver",
    "load_runtime_config",
    "RuntimeConfig",
    "MiddlewareConfig",
    "Message",
    "ModelConfig",
    "ToolSpec",
    "McpBinding",
    "Timeouts",
    "ToolResult",
    "SubagentRegistry",
    "SubagentInfo",
    "RuntimeUsageError",
    "ConfigError",
]

# Public helper modules documented for runtime authors. Each entry is
# (module path, display title).
PUBLIC_MODULES = [
    ("levier_runtime.human", "levier_runtime.human"),
    ("levier_runtime.session", "levier_runtime.session"),
    ("levier_runtime.llm", "levier_runtime.llm"),
    ("levier_runtime.react", "levier_runtime.react"),
    ("levier_runtime.mcp", "levier_runtime.mcp"),
    ("levier_runtime.tools", "levier_runtime.tools"),
]

MAX_DOC_CHARS = 420


@dataclass
class Definition:
    module: str
    node: ast.AST
    source: str


class SDKIndex:
    def __init__(self, root: pathlib.Path) -> None:
        self.root = root
        self.trees: dict[str, ast.Module] = {}
        self.sources: dict[str, str] = {}
        self.definitions: dict[str, dict[str, Definition]] = {}
        for path in sorted(root.rglob("*.py")):
            relative = path.relative_to(root.parent)
            parts = list(relative.with_suffix("").parts)
            if parts[0] != "levier_runtime":
                continue
            if parts[-1] == "__init__":
                parts = parts[:-1]
            module = ".".join(parts)
            text = path.read_text(encoding="utf-8")
            tree = ast.parse(text, filename=str(path))
            self.trees[module] = tree
            self.sources[module] = text
            defs: dict[str, Definition] = {}
            for node in tree.body:
                if isinstance(node, (ast.ClassDef, ast.FunctionDef, ast.AsyncFunctionDef)):
                    if not node.name.startswith("_"):
                        defs[node.name] = Definition(module, node, text)
                elif isinstance(node, ast.Assign):
                    for target in node.targets:
                        if isinstance(target, ast.Name) and not target.id.startswith("_"):
                            if target.id != "__all__":
                                defs[target.id] = Definition(module, node, text)
            self.definitions[module] = defs

    def exports(self, module: str) -> list[str]:
        tree = self.trees.get(module)
        if tree is None:
            return []
        for node in tree.body:
            if isinstance(node, ast.Assign):
                for target in node.targets:
                    if isinstance(target, ast.Name) and target.id == "__all__":
                        try:
                            value = ast.literal_eval(node.value)
                        except (ValueError, SyntaxError):
                            return []
                        if isinstance(value, (list, tuple)):
                            return [item for item in value if isinstance(item, str)]
            if isinstance(node, ast.AnnAssign) and isinstance(node.target, ast.Name):
                if node.target.id == "__all__" and node.value is not None:
                    try:
                        value = ast.literal_eval(node.value)
                    except (ValueError, SyntaxError):
                        return []
                    if isinstance(value, (list, tuple)):
                        return [item for item in value if isinstance(item, str)]
        return []

    def resolve_export(self, module: str, name: str) -> Definition | None:
        """Resolve a name exported by a package/module __init__ file."""
        tree = self.trees.get(module)
        if tree is None:
            return None
        package = module if module in self.trees else module.rsplit(".", 1)[0]
        for node in tree.body:
            if isinstance(node, ast.ImportFrom):
                target_module = self._import_module(package, node)
                if target_module is None:
                    continue
                for alias in node.names:
                    if alias.name == "*":
                        continue
                    if (alias.asname or alias.name) == name:
                        return self._lookup(target_module, alias.name)
            elif isinstance(node, (ast.ClassDef, ast.FunctionDef, ast.AsyncFunctionDef)):
                if node.name == name:
                    return Definition(module, node, self.sources.get(module, ""))
            elif isinstance(node, ast.Assign):
                for target in node.targets:
                    if isinstance(target, ast.Name) and target.id == name:
                        if isinstance(node.value, ast.Name):
                            return self._lookup(module, node.value.id)
                        return Definition(module, node, self.sources.get(module, ""))
        return None

    def _lookup(self, module: str, name: str) -> Definition | None:
        definition = self.definitions.get(module, {}).get(name)
        if definition is not None:
            return definition
        # Submodule re-export (for example ``from .base import ...`` where base
        # is a package directory).
        if f"{module}.{name}" in self.trees:
            return None
        return self.resolve_export(module, name) if module in self.trees else None

    def _import_module(self, package: str, node: ast.ImportFrom) -> str | None:
        if node.level > 0:
            parts = package.split(".")
            if node.level > 1:
                parts = parts[: -(node.level - 1)]
            prefix = ".".join(parts)
            return f"{prefix}.{node.module}" if node.module else prefix
        return node.module


def _normalize_doc(doc: str | None, limit: int = MAX_DOC_CHARS) -> str:
    if not doc:
        return ""
    text = re.sub(r"\s+", " ", doc).strip()
    if len(text) <= limit:
        return text
    cut = text[:limit].rsplit(" ", 1)[0].rstrip(" ,;:")
    return cut + " ..."


def _unparse(node: ast.AST | None) -> str:
    if node is None:
        return ""
    return ast.unparse(node)


def _unparse_type(node: ast.AST | None) -> str:
    if node is None:
        return ""
    value = ast.unparse(node)
    if len(value) >= 2 and value[0] == value[-1] and value[0] in {"'", '"'}:
        value = value[1:-1]
    return value


def _arguments(args: ast.arguments, *, drop_first: bool = False) -> str:
    positional = list(args.posonlyargs) + list(args.args)
    defaults_offset = len(positional) - len(args.defaults)
    rendered: list[str] = []
    for index, arg in enumerate(positional):
        if drop_first and index == 0 and arg.arg in {"self", "cls"}:
            continue
        value = arg.arg
        if arg.annotation is not None:
            value += f": {_unparse_type(arg.annotation)}"
        default_index = index - defaults_offset
        if default_index >= 0:
            value += f" = {_unparse(args.defaults[default_index])}"
        rendered.append(value)
        if args.posonlyargs and index == len(args.posonlyargs) - 1:
            rendered.append("/")
    if args.vararg is not None:
        value = f"*{args.vararg.arg}"
        if args.vararg.annotation is not None:
            value += f": {_unparse_type(args.vararg.annotation)}"
        rendered.append(value)
    elif args.kwonlyargs:
        rendered.append("*")
    for arg, default in zip(args.kwonlyargs, args.kw_defaults):
        value = arg.arg
        if arg.annotation is not None:
            value += f": {_unparse_type(arg.annotation)}"
        if default is not None:
            value += f" = {_unparse(default)}"
        rendered.append(value)
    if args.kwarg is not None:
        value = f"**{args.kwarg.arg}"
        if args.kwarg.annotation is not None:
            value += f": {_unparse_type(args.kwarg.annotation)}"
        rendered.append(value)
    return ", ".join(rendered)


def _signature(node: ast.FunctionDef | ast.AsyncFunctionDef, *, method: bool) -> str:
    prefix = "async " if isinstance(node, ast.AsyncFunctionDef) else ""
    returns = f" -> {_unparse_type(node.returns)}" if node.returns is not None else ""
    return f"{prefix}{node.name}({_arguments(node.args, drop_first=method)}){returns}"


def _format_field_value(node: ast.AST) -> str:
    if isinstance(node, ast.Call) and isinstance(node.func, ast.Name) and node.func.id == "field":
        for keyword in node.keywords:
            if keyword.arg == "default":
                return _unparse(keyword.value)
            if keyword.arg == "default_factory":
                factory = keyword.value
                if isinstance(factory, ast.Name):
                    return {
                        "dict": "{}",
                        "list": "[]",
                        "set": "set()",
                        "tuple": "()",
                    }.get(factory.id, "<factory>")
                return "<factory>"
        return ""
    return _unparse(node)


def _infer_call_type(value: ast.Call) -> str:
    func = value.func
    if isinstance(func, ast.Name):
        return func.id
    if isinstance(func, ast.Attribute):
        if isinstance(func.value, ast.Name):
            base = func.value.id
            if base == "datetime":
                return base
            if base in {"asyncio", "logging", "json", "os", "time"}:
                return f"{base}.{func.attr}"
        if func.attr[:1].isupper():
            return func.attr
    return ""


def _class_attributes(node: ast.ClassDef, method_names: set[str]) -> list[str]:
    lines: list[str] = []
    for item in node.body:
        if isinstance(item, ast.AnnAssign) and isinstance(item.target, ast.Name):
            name = item.target.id
            if name.startswith("_") or name in method_names:
                continue
            annotation = _unparse_type(item.annotation)
            default = ""
            if item.value is not None:
                rendered = _format_field_value(item.value)
                if rendered:
                    default = f" = {rendered}"
            lines.append(f"    {name}: {annotation}{default}")
    # Public attributes assigned on self in __init__, which are the runtime
    # context values runtime authors actually read.
    init = next(
        (
            item
            for item in node.body
            if isinstance(item, ast.FunctionDef) and item.name == "__init__"
        ),
        None,
    )
    if init is not None:
        param_types: dict[str, str] = {}
        for arg in list(init.args.args) + list(init.args.kwonlyargs):
            if arg.annotation is not None:
                param_types[arg.arg] = _unparse_type(arg.annotation)
        seen = {line.strip().split(":", 1)[0] for line in lines}
        for item in init.body:
            if not isinstance(item, ast.Assign):
                continue
            for target in item.targets:
                if not (
                    isinstance(target, ast.Attribute)
                    and isinstance(target.value, ast.Name)
                    and target.value.id == "self"
                ):
                    continue
                name = target.attr
                if name.startswith("_") or name in method_names or name in seen:
                    continue
                annotation = ""
                if isinstance(item.value, ast.Name) and item.value.id in param_types:
                    annotation = param_types[item.value.id]
                elif isinstance(item.value, ast.Call):
                    annotation = _infer_call_type(item.value)
                elif isinstance(item.value, ast.Constant):
                    constant = item.value.value
                    if constant is None:
                        annotation = "None"
                    elif isinstance(constant, str):
                        annotation = "str"
                    elif isinstance(constant, bool):
                        annotation = "bool"
                    elif isinstance(constant, (int, float)):
                        annotation = "int" if isinstance(constant, int) else "float"
                if annotation:
                    lines.append(f"    {name}: {annotation}")
                else:
                    lines.append(f"    {name}")
                seen.add(name)
    return lines


def _render_class(
    title: str,
    node: ast.ClassDef,
    *,
    aliases: list[str] | None = None,
) -> list[str]:
    doc = _normalize_doc(ast.get_docstring(node, clean=True))
    heading = f"class {title}"
    bases = [b for b in (_unparse(base) for base in node.bases) if b and b != "object"]
    if bases:
        heading += f"({', '.join(bases)})"
    if aliases:
        heading += f" (alias: {', '.join(aliases)})"
    if doc:
        heading += f" — {doc}"
    lines = [heading]
    methods: list[ast.FunctionDef | ast.AsyncFunctionDef] = []
    method_names: set[str] = set()
    for item in node.body:
        if isinstance(item, (ast.FunctionDef, ast.AsyncFunctionDef)):
            method_names.add(item.name)
            if item.name.startswith("_"):
                continue
            methods.append(item)
    attributes = _class_attributes(node, method_names)
    if attributes:
        lines.append("  attributes:")
        lines.extend(attributes)
    for method in methods:
        decorators = {_unparse(decorator) for decorator in method.decorator_list}
        if "property" in decorators:
            returns = f" -> {_unparse_type(method.returns)}" if method.returns is not None else ""
            signature = f"property {method.name}{returns}"
        else:
            prefix = ""
            if "classmethod" in decorators:
                prefix = "classmethod "
            elif "staticmethod" in decorators:
                prefix = "staticmethod "
            signature = prefix + _signature(method, method=True)
            if "asynccontextmanager" in decorators:
                signature += " [async context manager]"
        doc_text = _normalize_doc(ast.get_docstring(method, clean=True))
        line = f"  {signature}"
        if doc_text:
            line += f" — {doc_text}"
        lines.append(line)
    return lines


def _render_function(name: str, node: ast.FunctionDef | ast.AsyncFunctionDef) -> list[str]:
    signature = _signature(node, method=False)
    doc = _normalize_doc(ast.get_docstring(node, clean=True))
    line = f"def {signature}" if not isinstance(node, ast.AsyncFunctionDef) else f"{signature}"
    if doc:
        line += f" — {doc}"
    return [line]


def _render_definition(name: str, definition: Definition | None, aliases: list[str] | None = None) -> list[str]:
    if definition is None:
        return [f"{name}: (definition not found)"]
    node = definition.node
    if isinstance(node, ast.ClassDef):
        return _render_class(name, node, aliases=aliases)
    if isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef)):
        return _render_function(name, node)
    if isinstance(node, ast.Assign):
        value = _unparse(node.value)
        return [f"{name} = {value}"]
    return [f"{name}"]


def _public_definitions(index: SDKIndex, module: str) -> list[tuple[str, Definition]]:
    definitions = index.definitions.get(module, {})
    return [(name, definition) for name, definition in definitions.items() if not name.startswith("_")]


def generate_reference() -> str:
    index = SDKIndex(SDK_ROOT)
    lines: list[str] = [
        "Levier Runtime SDK public API reference (generated from "
        "execution/runtime_sdk/src/levier_runtime; do not edit by hand).",
        "",
        "Import contract:",
        "- Runtime code normally imports: from levier import Context, Runtime (levier also re-exports RunContext, RuntimeCapabilities, RuntimeDriver, Toolbox).",
        "- from levier_runtime import <name> exposes every top-level export listed below; Context is an alias for RunContext.",
        "- Helper modules are imported explicitly, for example from levier_runtime.human import register_ask_human, from levier_runtime.llm import ProviderRouter, from levier_runtime.react import ReactAgent, or from levier_runtime.session import FileSessionStore.",
        "",
    ]

    core_exports = index.exports("levier_runtime")
    core_names = [name for name in CORE_ORDER if name in core_exports]
    core_names.extend(name for name in core_exports if name not in core_names)
    context_aliases = ["Context"] if "Context" in core_names else []
    if context_aliases:
        core_names = [name for name in core_names if name not in context_aliases]

    lines.append("## Core exports (levier_runtime / levier Runtime exports)")
    for name in core_names:
        definition = index.resolve_export("levier_runtime", name)
        lines.extend(_render_definition(name, definition, aliases=context_aliases if name == "RunContext" else None))
        lines.append("")

    for module_name, title in PUBLIC_MODULES:
        lines.append(f"## {title}")
        exports = index.exports(module_name)
        resolved: list[tuple[str, Definition | None, list[str] | None]] = []
        if exports:
            for name in exports:
                resolved.append((name, index.resolve_export(module_name, name), None))
        else:
            for name, definition in _public_definitions(index, module_name):
                resolved.append((name, definition, None))
        for name, definition, aliases in resolved:
            lines.extend(_render_definition(name, definition, aliases=aliases))
            lines.append("")

    # Collapse trailing blank lines into one newline.
    while lines and lines[-1] == "":
        lines.pop()
    return "\n".join(lines) + "\n"


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=pathlib.Path, default=DEFAULT_OUTPUT)
    parser.add_argument("--check", action="store_true", help="fail if the checked-in reference is stale")
    args = parser.parse_args()

    content = generate_reference()
    output = args.output
    try:
        display = output.resolve().relative_to(REPO_ROOT)
    except ValueError:
        display = output
    if args.check:
        current = output.read_text(encoding="utf-8") if output.exists() else ""
        if current != content:
            diff = difflib.unified_diff(
                current.splitlines(),
                content.splitlines(),
                fromfile=str(display),
                tofile="generated",
                lineterm="",
            )
            print("Runtime SDK API reference is stale; run: make assistant-sdk-reference", file=sys.stderr)
            for line in list(diff)[:80]:
                print(line, file=sys.stderr)
            return 1
        print(f"{display} is up to date")
        return 0
    output.parent.mkdir(parents=True, exist_ok=True)
    output.write_text(content, encoding="utf-8", newline="\n")
    print(f"wrote {display} ({len(content)} bytes)")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
