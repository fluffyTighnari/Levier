// Package runtimeproject contains the editable Runtime scaffold.
//
// The console "create runtime" action and `levier runtime init` must produce
// the same starting files. Keeping the templates here prevents them from drifting.
//
// Copyright 2026 The Levier Authors.
package runtimeproject

import (
	_ "embed"
	"fmt"
	"strings"
)

// GuideFilename is the guide generated next to a new runtime entrypoint. It
// uses a Levier-specific name so it never collides with the project README.md.
const GuideFilename = "RUNTIME_GUIDE.md"

// Runtime init template names. The empty string is the default echo template so
// existing `levier runtime init` behavior never changes.
const (
	TemplateEcho        = "echo"
	TemplateSessionChat = "session-chat"
)

// PythonTemplate is the starter `runtime.py` written by runtime init.
const PythonTemplate = `"""A Levier runtime: write the logic, not the plumbing."""

from levier import Context, Runtime

# Declare only the capabilities this runtime actually implements, in code:
# capabilities = ["checkpoint", "waiting", "custom_events", "runtime_tools"]
# Runtime.start(run, capabilities=capabilities)
# See RUNTIME_GUIDE.md next to this file for the capability list and SDK overview.


async def run(ctx: Context) -> str:
    # Everything the Run needs is already on ctx.
    # tools = await ctx.toolbox()
    # reply = await ctx.chat(ctx.input, tools=tools)
    # results = await ctx.invoke_all(reply, toolbox=tools)
    text = ctx.input[-1].content if ctx.input else "hello"
    await ctx.reply(f"you said: {text}")
    return "completed"


if __name__ == "__main__":
    import argparse

    parser = argparse.ArgumentParser()
    parser.add_argument("--config", default="")
    args = parser.parse_args()
    Runtime.start(run, config=args.config or None)
`

// SessionChatTemplate is an opt-in session-aware starter: it keeps history in
// the runtime's session store, derives capabilities in code, calls an optional
// App tool with call_json, and emits exactly one final reply through finish().
const SessionChatTemplate = `"""A session-aware Levier runtime starter.

Keep conversation state in the runtime session store and emit one final reply.
The matching runtime.yaml snippet:

    runtime:
      name: my-runtime
      instance_id: my-runtime-local
      type: longterm
      session:
        store: file
        path: sessions
"""
from levier import Context, Runtime, RuntimeCapabilities

CAPABILITIES = RuntimeCapabilities(custom_events=True, session=True)


def _user_text(ctx: Context) -> str:
    value = str((ctx.params or {}).get("user_input") or "").strip()
    if value:
        return value
    if ctx.input:
        return str(ctx.input[-1].content or "").strip()
    return ""


async def run(ctx: Context) -> str:
    text = _user_text(ctx)
    if not text:
        await ctx.error("EMPTY_INPUT", "user_input is required")
        return "failed"

    state = await ctx.session.load(default={"messages": []})
    history = list(state.get("messages") or [])

    # Optional App tool example: call it only when the App declares it.
    messages = list(history)
    if any(tool.name == "lookup" for tool in ctx.tools):
        data = await ctx.call_json("lookup", {"query": text})
        messages.append({"role": "system", "content": f"lookup: {data}"})

    messages.append({"role": "user", "content": text})
    response = await ctx.chat(messages, tools=[])
    answer = str(getattr(response, "content", "") or "").strip()
    if not answer:
        await ctx.error("EMPTY_MODEL_REPLY", "model returned an empty reply")
        return "failed"

    await ctx.finish(
        answer,
        events=[("intent", {"intent_type": "chat", "ended": False})],
    )
    history.extend([
        {"role": "user", "content": text},
        {"role": "assistant", "content": answer},
    ])
    state["messages"] = history[-50:]
    await ctx.session.save(state)
    return "completed"


if __name__ == "__main__":
    import argparse

    parser = argparse.ArgumentParser()
    parser.add_argument("--config", default="")
    args = parser.parse_args()
    Runtime.start(
        run,
        capabilities=CAPABILITIES,
        config=args.config or None,
    )
`

// PythonFor returns the starter entrypoint for a named template. The default
// (empty) template is the echo template, preserving existing init behavior.
func PythonFor(template string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(template)) {
	case "", TemplateEcho:
		return PythonTemplate, nil
	case TemplateSessionChat:
		return SessionChatTemplate, nil
	default:
		return "", fmt.Errorf("unknown runtime template %q; use echo or session-chat", template)
	}
}

//go:embed runtime_guide.md
var GuideTemplate string

// GuideFor renders the starter guide for one runtime entrypoint.
func GuideFor(entrypoint string) string {
	name := strings.TrimSpace(entrypoint)
	if name == "" {
		name = "runtime.py"
	}
	return strings.ReplaceAll(GuideTemplate, "{{ENTRYPOINT}}", name)
}
