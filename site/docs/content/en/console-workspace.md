---
title: Runtime Workspace
status: published
description: File editing, immutable revisions, diff, tests, apply and rollback, containers and terminals for managed Runtimes.
updated: 2026-12-20
---

**Runtime Workspace** is the editing surface for managed Runtimes: the control plane stores workspace drafts and immutable revisions, while containers and Runners execute only explicitly applied versions.

## 1. Open and layout

From a managed Runtime card in **Runtimes**, choose `Open workspace`. The page contains:

- a top toolbar with back, Runtime identity and kind, unsaved marker, AI assistant, save, new file, create revision, initialize environment (containers only) and refresh;
- a workspace file tree on the left and the code editor in the middle;
- a toggleable AI assistant panel on the right;
- a fixed bottom dock with `Terminal` (containers only), `Versions` and `Container` (containers only) tabs, resizable by dragging its top edge.

## 2. Files and editing

- The editor uses content-hash optimistic locking: saving over a file changed elsewhere reports a conflict instead of silently overwriting.
- Paths are relative to the workspace root; `..`, absolute paths and hidden directories are rejected, and text content is handled as UTF-8.
- The first write creates the managed Runtime directory under `data/workspaces/`.
- A container Runtime workspace is isolated from the running container: the container mounts the active revision snapshot read-only, and current workspace edits never enter the running container automatically.

## 3. Revisions and optimistic locking

Each `Create revision` records an immutable snapshot with its file list, content hashes and creation time. Revision status is draft, active or superseded; the bottom `Versions` tab shows the count and list. Unsaved drafts never become a revision automatically.

## 4. Diff, test and publish

- A revision row can `Compare with current` or `Compare with parent` to show file-level differences.
- `Test` creates a one-time task for the selected revision: the host Runner executes static Python checks or an offline Docker sandbox, never arbitrary host paths.
- Draft revisions offer `Apply` and `Apply and restart`; superseded revisions offer `Roll back` and `Roll back and restart`.
- `Apply` or `Roll back` without restart only switches the active revision flag and does not copy files or restart the Runtime.
- The restart variants start or restart the managed Runtime container (container execution), or write the snapshot to the current workspace and restart the Runner-mapped process (Runner execution). Runner revisions must be approved locally first:

```sh
levier runner approve <revision> --config runner.yaml
```

> [!NOTE]
> Container execution can apply and restart its managed container directly; Runner execution requires local approval for `Apply and restart`. Unsaved workspace changes never enter the running container automatically.

## 5. Containers, terminal and environment

- The bottom `Container` panel shows container state with start, stop and restart controls plus a logs entry; the `Terminal` tab provides an interactive terminal.
- `Initialize environment` builds or rebuilds the workspace `.venv` from `requirements.txt`; the configuration takes effect after a container restart.
- The Runtime AI assistant proposes edits according to Runtime SDK best practices, but never saves or executes them without operator confirmation.
- Observed host Runtimes have no managed workspace and expose only status and connectivity checks; clone one from the Runtimes page when you need to edit.

## 6. Next

- [Runtimes page](console-runtimes.md)
- [Pairs routing](console-routing.md)
- [Runtime core workflow](runtime-core.md)
- [Configure and start a Runtime](runtime-start.md)
