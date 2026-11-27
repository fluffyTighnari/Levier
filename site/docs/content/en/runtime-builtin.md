---
title: Built-in runtimes
status: published
description: react1 is the built-in daemon; echo1 is a fixture.
updated: 2026-11-27
---

There is exactly one built-in daemon: `react1`. `echo1` is a conformance fixture,
not "another runtime you can pick".

## 1. react1 — the built-in daemon

It covers the runtime abilities in full:

| Capability | Meaning |
| --- | --- |
| `checkpoint` | Saves a snapshot per step and on pause |
| `session` | A later run in the same session continues the conversation |
| `waiting` | The model can ask a person and pause until they answer |
| Tools | App / global / MCP / runtime-local tools in one toolbox |
| Subagents | `ctx.agent(name)`, sharing one event stream |

```sh
levier run "Add 2 and 3." --runtime react1
```

A model must be configured first:

```sh
levier model connect --url ... --key ... --model ...
```

### Human in the loop

The model can pause the run on purpose:

```text
model: ask_human(question="delete these 3 records?")
  → run becomes waiting
App: POST /api/v1/runs/{id}/resume  {"resume": "no"}
  → requeued; the answer becomes that tool call's result and the model continues
```

- A run with no session can pause too: its snapshot lives in the run domain.
- Waiting is bounded (`workflow.waiting_timeout`, 24h by default); it ends as `timeout`.

## 2. echo1 — the conformance fixture

The minimal implementation. No model, no tools, and it declares no capability.

```sh
levier run "hello" --runtime echo1
```

Its reasons to exist are not functional:

- the smoke gate uses it to exercise submit → dispatch → events → completion with no
  model key and no external API;
- it is the living documentation of a minimal runtime (45 lines, no extra dependency);
- it is only eligible for runs that require nothing, which is itself a live test of
  capability placement.

Not suitable for verifying models or tools.

## 3. Built-in CLIs

```text
levier-react-runtime --config PATH --check --print-config --version --log-level LEVEL
levier-echo-runtime  --config PATH --check --print-config --version --log-level LEVEL
```

`--print-config` masks the token.

## 4. Choosing

| Goal | Choice |
|---|---|
| Regular Agent loop | `react1` |
| Human in the loop / cross-run session | `react1` |
| Verify the whole chain (no model) | `echo1` |
| Custom prompt / tool ordering | your own `run(ctx)` |
| Graph execution (LangGraph) | `run_graph` from the optional `levier_langgraph_runtime` |
| No model at all | your own Runtime |

## 5. conformance

Echo is the minimal conformance example: it implements only the `run(ctx)`
contract and depends on neither React, LLM nor ToolRouter. Use its behaviour as a
reference when writing your own Runtime.

Do not confuse it with `levier daemon check`: that is a Go protocol-level fake
daemon used to check whether a control plane can handshake and dispatch.

## Next steps

- Write a Runtime: [Runtime core workflow](runtime-core.md)
- Context: [Context](runtime-context.md)
- Capabilities and placement: [Instances and capacity](runtime-remote.md)
