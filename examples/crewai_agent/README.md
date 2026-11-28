"""CrewAI on Levier: one Crew per run, no checkpoint/resume.

CrewAI owns the agents, tasks and their internal loop; Levier owns the run
lifecycle, events, cancellation and the tool bridge. The adapter is the small
file next to this one.

```text
examples/crewai_agent/
  crew_runtime.py   run(ctx): build the crew, run it, reply, return completed
  crew.py           the only file that imports crewai
  tests/            runs the adapter against a fake crew, no package needed
```

## Run it

```sh
pip install crewai
export LEVIER_MIDDLEWARE_ADDRESS=127.0.0.1:9090
export LEVIER_RUNTIME_TOKEN=change-me
PYTHONPATH=execution/runtime_sdk/src:examples/crewai_agent \
  python -c "import asyncio, crew_runtime; raise SystemExit(asyncio.run(crew_runtime.serve()))"
```

Then submit a run to this runtime's name with a prompt.

## What you get, and what you do not

| Guarantee | CrewAI example |
| --- | --- |
| Run lifecycle, events, cancellation | Yes, from the Runtime SDK |
| Tool bridge (`ctx.call_tool`) | Yes |
| Checkpoint / resume | **No** — see below |
| Cross-run session memory | Only what you implement yourself |

**There is no checkpoint or resume.** CrewAI's internal state is not serialized,
so a run that dies mid-crew (daemon loss, host restart, cancel) restarts from
scratch on retry. That is why this example serves `checkpoint` only to be
eligible for retries it will redo, and why it does not declare `waiting`: it has
no way to pause and continue.

If you need resumable multi-agent work, use `ctx.agent()` with a checkpoint you
own, or the LangGraph helper, which does serialize its graph state.

## Why the adapter is this small

The example deliberately does not translate CrewAI's internal trace into Levier
events. Levier has a single event source: the run's own events. Mirroring a
framework's trace would duplicate sequence numbers and make cancellation and
retry ownership ambiguous. If you want visibility into the crew, emit your own
`ctx.emit_custom(...)` calls at the points you care about.
