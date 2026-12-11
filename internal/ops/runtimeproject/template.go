// Package runtimeproject contains the editable Runtime scaffold.
//
// The console "create runtime" action and `levier runtime init` must produce
// the same starting file. Keeping the template here prevents them from drifting.
//
// Copyright 2026 The Levier Authors.
package runtimeproject

// PythonTemplate is the starter `runtime.py` written by runtime init.
const PythonTemplate = `"""A Levier runtime: write the logic, not the plumbing."""

from levier import Context, Runtime


async def run(ctx: Context) -> str:
    # Everything the Run needs is already on ctx.
    # tools = await ctx.toolbox()
    # reply = await ctx.chat(ctx.input, tools=tools)
    # results = await ctx.invoke_all(reply, toolbox=tools)
    text = ctx.input[-1].content if ctx.input else "hello"
    await ctx.reply(f"you said: {text}")
    return "completed"


if __name__ == "__main__":
    Runtime.start(run)
`
