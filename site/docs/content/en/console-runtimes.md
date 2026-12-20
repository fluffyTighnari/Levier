---
title: Runtimes page
status: published
description: Three Runtime initialization paths, capacity and health, container status, clone and delete operations.
updated: 2026-12-20
---

The **Runtimes** page unifies execution locations into one inventory: managed Runtimes have an editable workspace, host and built-in Runtimes stay read-only, and capacity, heartbeat and container status are shown together.

## 1. Page layout

- **Initialization launcher**: three cards at the top for a new managed Runtime, a host-directory import and a host-local Runner Runtime.
- **Summary metrics**: Managed, Registered, Live daemons and Capacity with a total usage bar.
- **Managed runtimes**: cards for Runtimes with editable workspaces, showing source, execution kind, workspace, active revision, health and update time.
- **Host runtimes / built-in services**: registered host instances and Compose built-ins, shown read-only.
- **Live daemons**: heartbeats, capacity and load for online daemon instances, plus hints for offline Runtimes still bound to Apps.

## 2. Three initialization paths

### Create a managed Runtime

The control plane creates a managed workspace, an initial `runtime.py` template and an initial revision. Container execution starts a managed container when enabled; Runner execution still requires an approved spec on the host.

### Import from a host directory

An allowlisted host directory is copied once into a managed workspace. Only UTF-8 text files are imported; `.venv`, `.git`, binaries and symlinks are skipped. This is a snapshot, not continuous synchronization.

### Host-local Runner Runtime

The Runner writes `runtime.py`, `.levier-runtime.json` and an optional `.venv` into any existing directory you choose, and **never edits `runner.yaml`**. The console only shows a copyable `runner.yaml` spec suggestion. After the operator approves and starts the process locally, it appears as an observed Runtime in the list.

```sh
levier runtime init --name my-runtime
levier runtime start --file runtime.py
```

## 3. Inventory, capacity and health

- **Managed**: the control plane owns the workspace and revisions; cards show workspace, active revision, daemon health and update time, with actions to open the workspace, clone, edit metadata or delete.
- **Registered**: host daemons or built-in Runtimes shown read-only; offline instances keep their identity and return online after starting or connecting.
- **Live daemons**: show daemon instance, heartbeat, health, capacity and running Runs; capacity totals come from online daemons, not from managed cards.
- **Capacity**: summarizes running / available and renders the used ratio in a CapacityBar.
- **Offline bindings**: App default bindings remain valid while the Runtime is offline; matching Runs stay queued until an instance appears.

## 4. Runtime operations

- `Open workspace` enters Runtime Workspace to edit files, manage revisions and control containers, logs and terminals in the bottom dock.
- `Check` runs a connectivity check on the selected Runtime without creating a Run.
- `Clone` creates a new managed Runtime from a managed or observed one; `Edit metadata` updates display name and description.
- `Delete Runtime` applies only to managed Runtimes and removes the workspace and revision metadata; observed host instances are not adopted automatically.

> [!NOTE]
> Observed host Runtimes are read-only by default; the console never copies or continuously syncs host source. Import an allowlisted directory or clone a managed Runtime when you need to edit.

## 5. Next

- [Web console](console.md)
- [Runtime Workspace](console-workspace.md)
- [Pairs routing](console-routing.md)
- [Configure and start a Runtime](runtime-start.md)
