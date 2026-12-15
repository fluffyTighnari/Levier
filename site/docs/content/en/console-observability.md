---
title: Runs and observability
status: published
description: Inspect runs, traces, metrics, logs, audit and host runner state from the console.
updated: 2026-12-14
---

The observability module follows one execution from the control-plane snapshot down to individual events and tool calls.

## 1. Overview

**Overview** is the operational cockpit:

- Control-plane readiness, database health and uptime.
- Active runs, queue depth, free capacity, Apps online and dead letters.
- Attention items for dead workflow tasks, queue age and unhealthy runtime instances.
- Run pipeline by status, runtime capacity and recent runs.

Each panel links into the deeper surface instead of duplicating it.

## 2. Runs and Run detail

**Runs** filters by status and App and loads older pages with a cursor. Selecting a row opens Run detail.

Run detail contains the status and ownership fields, input and model metadata, workflow tasks, the event timeline and tool invocations. Active runs can be cancelled; waiting runs can be resumed. Failed or timed-out runs can request an AI explanation when a default model provider is configured.

```sh
levier run "Add 2 and 3." --no-watch
levier logs --follow
```

## 3. Traces

**Traces** accepts a `trace_id` and groups matching Runs. Select a Run to read its logs next to the trace list, then open Run detail for the full event and tool timeline.

## 4. Metrics

**Metrics** reads the Prometheus endpoint every 10 seconds. It shows KPI totals, metric families with sample counts and sums, and the raw samples with labels. Use the search field to narrow long metric families.

## 5. Logs and audit

**Logs** reads the bounded structured log ring, filters by level and `run_id`, and shows run attributes. **Audit** records admin actions with actor, target, source IP, request ID and detail.

> [!NOTE]
> Logs and audit are bounded views. If an entry has rotated out, use the control-plane logs or the persisted audit store instead of assuming the action never happened.

## 6. Runners

**Runners** shows host agents, heartbeat and lease state, approved specs, process state and local logs. Start and stop change desired state; an offline Runner receives the change only after it reconnects. Sandbox tests and local approval remain host-side operations.

## 7. Next

- [Web console](console.md)
- [Connections and runtimes](console-routing.md)
- [Runtime list and capacity](levier-runtime-list.md)
- [Errors and troubleshooting](errors.md)
