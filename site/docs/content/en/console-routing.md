---
title: Pairs routing
status: published
description: Draw App-to-Runtime default bindings and candidate routes in the graph, then check connectivity or submit test runs.
updated: 2026-12-20
---

The **Pairs** page expresses scheduling relationships as a graph: Apps own business tools and state, Runtimes execute `run(ctx)`, and Pairs decide where a Run goes when no explicit `runtime_name` is supplied.

## 1. Legend

- **Solid navy line**: the selected App's default binding (fallback).
- **Dashed rust line**: a candidate route; labels show weight and status.
- **Line width**: route weight; higher weight means higher priority.
- **Grey dashed line**: a disabled route.

See the [Apps page](console-apps.md) and [Runtimes page](console-runtimes.md) for App connection and Runtime initialization.

## 2. Create and edit routes

Select an App, then click a target Runtime or drag from the App connector dot to create a candidate route with weight 1. Clicking an existing line only selects it and opens the inspector; it does not edit the route. Weight, enable/disable and delete actions live in the inspector or the route table below.

## 3. Inspector and test runs

Selecting a line opens the inspector, which can:

- run a connectivity check without creating a Run;
- start the target Runtime container and wait for a healthy daemon;
- submit a test Run.

A test can target the selected Runtime or follow Pair routing without an explicit `runtime_name`.

> [!NOTE]
> A Pair test with routing enabled may land on another healthy Runtime. The console reports the actual `runtime_name` once the Run is assigned.

## 4. Route precedence

A Run without `runtime_name` uses the App's default binding as fallback and eligible Pairs as candidate routes. Scheduling considers healthy instances, available capacity and route weight; an explicit `runtime_name` on the Run bypasses the graph.

## 5. Next

- [Web console](console.md)
- [Apps page](console-apps.md)
- [Runtimes page](console-runtimes.md)
- [Runs from the CLI or SDK](app-runs.md)
