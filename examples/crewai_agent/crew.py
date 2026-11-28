"""Build a two-agent CrewAI crew for one Levier run.

This is the only file that imports ``crewai``. The Levier side never does, so the
rest of the example (and its tests) run without the package installed.

Copyright 2026 The Levier Authors.
"""

from __future__ import annotations

from typing import Any

from levier_runtime import RunContext

RESEARCHER_ROLE = "researcher"
WRITER_ROLE = "writer"


def build_crew(ctx: RunContext) -> Any:
    """Return a Crew that researches the prompt and writes the answer."""
    from crewai import Agent, Crew, Process, Task

    from crew_runtime import inputs_from

    prompt = inputs_from(ctx)["prompt"]
    model = _model_name(ctx)

    researcher = Agent(
        role=RESEARCHER_ROLE,
        goal="Find the facts the prompt needs",
        backstory="You check what is actually known before anyone writes.",
        llm=model,
        verbose=False,
    )
    writer = Agent(
        role=WRITER_ROLE,
        goal="Answer the prompt using only the research",
        backstory="You are terse and never invent facts.",
        llm=model,
        verbose=False,
    )
    research = Task(
        description=f"Collect the facts needed to answer: {prompt}",
        expected_output="A short list of facts.",
        agent=researcher,
    )
    writing = Task(
        description=f"Answer this with the research: {prompt}",
        expected_output="The final answer for the user.",
        agent=writer,
        context=[research],
    )
    return Crew(
        agents=[researcher, writer],
        tasks=[research, writing],
        process=Process.sequential,
        verbose=False,
    )


def _model_name(ctx: RunContext) -> str:
    """Reuse the model the control plane resolved for this run."""
    if ctx.model is None or not ctx.model.model:
        raise RuntimeError("this example needs a resolved model; connect a provider first")
    provider = ctx.model.provider or "openai"
    return f"{provider}/{ctx.model.model}"
