---
title: Web console
status: published
description: Start the console and navigate Overview, orchestration, capabilities and observability.
updated: 2026-12-20
---

The web console is a separate listener for the control plane. It serves the SPA, proxies `/admin`, `/api`, `/status`, `/metrics` and `/meta`, and injects the admin credential on the server. The browser never receives the admin token.

## 1. Start the console

```sh
LEVIER_ADMIN_TOKEN=... levier console \
  --listen 127.0.0.1:3521 \
  --upstream http://127.0.0.1:3520
```

Open `http://127.0.0.1:3521` after the control plane is ready.

| Local service | Default port |
|---|---|
| Control plane HTTP / Admin API | `3520` |
| Web console | `3521` |
| Runtime Gateway (gRPC) | `3522` |
| MCP Runtime (TCP) | `3523` |

> [!NOTE]
> `--allow-origin http://localhost:5173` is only needed while developing the SPA with the Vite dev server.

## 2. Four navigation layers

| Layer | Pages | Use it for |
|---|---|---|
| Workbench | Overview | Health, attention items, run pipeline, capacity and recent runs |
| Orchestration | Apps, Runtimes, Pairs, Runners | Connecting Apps to runtimes and supervising host agents |
| Capabilities | Models, Tools, MCP | Model providers, tool catalog and MCP servers |
| Observability | Runs, Traces, Metrics, Logs, Audit | Following a run into events, traces, metrics, logs and admin history |

Each page keeps a module tab bar below the top bar. The tab bar, sidebar and page accent share one module colour, so you can move between related surfaces without losing context.

## 3. Page map

| Page | Focus | Guide |
|---|---|---|
| Apps | App registry, connection paths, credentials, default Runtime binding, connection checks and lifecycle | [Apps page](console-apps.md) |
| Runtimes | Three initialization paths, capacity, health, container status and clone operations | [Runtimes page](console-runtimes.md) |
| Runtime Workspace | Files, immutable revisions, diff, tests, apply and rollback | [Runtime Workspace](console-workspace.md) |
| Pairs | Default bindings, candidate route graph, weights, inspector and test runs | [Pairs routing](console-routing.md) |
| Runs and observability | Run detail, traces, metrics, logs, audit and runners | [Runs and observability](console-observability.md) |

## 4. Global controls

- **Command palette** searches page titles, descriptions and routes.
- **Navigation badges** show active runs and connected runtimes.
- **Control-plane status** reports readiness and database health.
- **Module tabs** stay visible while the page scrolls.
- **Language** follows the browser on first visit (Chinese or English). The top-bar language control switches immediately and remembers the choice.

```text
Ctrl/Cmd + K   search or jump
Esc            close the command palette
```

## 5. First run

1. Open **Apps** and connect an App with the CLI handoff or a Runner initialization task.
2. Open **Runtimes** and choose a managed container, a host-directory import or a host-local Runner runtime.
3. Open **Pairs**, choose an App, then click a target Runtime to create a candidate route (weight 1); adjust weight and enabled state in the inspector or route table.
4. Submit a test Run from the route inspector and follow it in **Runs**.
5. Use **Traces**, **Metrics**, **Logs** and **Audit** when the run needs deeper inspection.

```sh
levier up
levier status
```

## 6. Security boundary

> [!WARNING]
> Keep the console listener private. The proxy can write to the admin API, and `--console-token` only adds actor trust for write endpoints; it does not replace network isolation.

## 7. Next

- [Apps page](console-apps.md)
- [Runtimes page](console-runtimes.md)
- [Runtime Workspace](console-workspace.md)
- [Pairs routing](console-routing.md)
- [Runs and observability](console-observability.md)
- [Install, connect and start](levier-install.md)
