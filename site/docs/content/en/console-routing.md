---
title: Connections and runtimes
status: published
description: Connect Apps, initialize runtimes and draw App-to-Runtime routes in the console.
updated: 2026-12-14
---

Three surfaces make the execution topology: Apps own business state, Runtimes execute `run(ctx)`, and Pairs decide which runtime receives a run.

## 1. Connect an App

The **Apps** page keeps a registry on the left and the selected App on the right. There are two connection paths:

- **CLI handoff**: the console shows the exact `levier init` command, then waits for the App WebSocket to connect.
- **Runner initialization**: the host Runner writes project metadata into any existing host directory you choose.

```sh
levier init --name counter-agent
```

The Runner path writes `.levier.json`, `.levier/credentials.json` and `.levier/.gitignore`. It does not write `app.py`, requirements or a virtual environment; the project must already exist.

> [!TIP]
> The API key is returned only once. Keep the generated credentials file; rotation invalidates the old key immediately.

After connection, the App detail manages the default Runtime binding, probes, key rotation and lifecycle. The default binding is a fallback, not a candidate route.

## 2. Initialize a runtime

The **Runtimes** page exposes three initialization paths as a choice of placement.

### Managed container

The control plane owns the workspace, the initial `runtime.py` and immutable revisions. Container execution starts a managed container that mounts the active revision.

### Host-directory import

An allowlisted host directory is copied once into a managed workspace. Only UTF-8 text files are imported; `.venv`, `.git`, binaries and symlinks are skipped. This is a snapshot, not continuous synchronization.

### Host-local through a Runner

A Runner writes `runtime.py` and an optional host `.venv` into any existing host directory chosen in the console. The console can generate a `runner.yaml` spec for that path; the operator approves the spec locally and starts the process. It then appears as an observed Runtime.

## 3. Open the workspace

Managed runtimes open a workspace editor with an optimistic content hash. Create an immutable revision, compare it with the current workspace or its parent, run a sandbox test, then apply or roll back. Container runtimes also provide container start/stop/restart, logs and a terminal.

## 4. Draw a Pair

The **Pairs** page is graph-first:

- Solid navy lines are default bindings.
- Dashed rust lines are candidate routes.
- Line width reflects route weight.
- Grey dashed lines are disabled routes.

Click an App and then a Runtime, or drag from the App's connector dot, to create a route. Selecting a line opens the inspector; the table below remains available for bulk management.

## 5. Probe, launch and test

The route inspector and table can probe connectivity, launch the runtime container and wait for a healthy daemon, or submit a test Run. A test can target the selected runtime or follow Pair routing without an explicit `runtime_name`.

> [!NOTE]
> A Pair test with routing enabled may land on a different healthy runtime. The console reports the actual `runtime_name` when the run is assigned.

## 6. Route precedence

A Run that does not specify `runtime_name` uses the App's default binding as fallback and eligible Pairs as candidates. The scheduler considers healthy instances, available capacity and route weight. Explicit `runtime_name` on the Run bypasses the route graph.

## 7. Next

- [Web console](console.md)
- [Runs and observability](console-observability.md)
- [Runs from the CLI or SDK](app-runs.md)
