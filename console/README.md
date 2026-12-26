# Levier Console

The browser console for Levier. It is a separate listener:

```text
browser -> levier console (:3521) -> levier serve (:3520)
              SPA + same-origin proxy   control plane
```

The proxy injects the admin credential on the server. The browser never sees it.

## Development

Start the control plane first, then run the console proxy and Vite together:

```sh
LEVIER_ADMIN_TOKEN=... sh ../scripts/console-dev.sh
```

Or run them separately:

```sh
# terminal 1
LEVIER_ADMIN_TOKEN=... go run ../cmd/levier console \
  --listen 127.0.0.1:3521 \
  --upstream http://127.0.0.1:3520 \
  --allow-origin http://127.0.0.1:5173

# terminal 2
npm install
npm run dev
```

Vite serves the UI on `http://127.0.0.1:5173` and forwards API paths to the
console proxy. The proxy's Origin allowlist includes the Vite origin so writes
still pass the CSRF check.

## Localization

The console ships Chinese and English. `src/i18n.ts` detects the browser language
on first visit, stores a manual choice in `localStorage` under
`levier-console-language`, and exposes `t(...)` for source strings. English
translations live in `src/i18n.en.ts`, keyed by the Chinese source text. Add a
new string with `t("中文")` and add its English value to the dictionary; use
`{0}`, `{1}` placeholders for dynamic values.

## State persistence

Page-level UI state is stored in `localStorage` so refreshes and navigation keep
the operator's working context. Shared helpers live in
`src/hooks/usePersistedState.ts`; keys use the `levier-console-state:` prefix
(JSON encoded) and fall back to defaults when storage is unavailable or the
stored value is invalid.

Persisted state includes:

- Runs, Logs, Audit, Metrics, Traces and Tools filters/searches;
- Apps search/selected App, Pairs selected App/Pair, Runners selected Runner,
  Run detail tab/event filter;
- Runtime workspace selected file per runtime, file filter, bottom dock tab and
  open state, AI panel open state, explorer state and panel sizes;
- language (`levier-console-language`), terminal theme and Runner host-spec
  draft rows.

## External links

The top bar exposes the documentation site and the GitHub repository. The command
palette (`Ctrl/Cmd + K`) also lists both resources. Targets default to the public
Pages site and repository, and can be overridden at build time:

```sh
VITE_LEVIER_DOCS_URL=https://example.com/levier/docs/ \
VITE_LEVIER_GITHUB_URL=https://github.com/org/repo \
npm run build
```

## Checks

```sh
npm run typecheck
npm test
npm run build
```

`npm run build` writes to `../internal/console/dist`. The Go Makefile detects
that directory and builds the binary with the `consoleembed` build tag; a clean
checkout without dist serves the placeholder page instead.

## Design

The UI follows the warm editorial language of the public site in `site/`:

- paper `#ffffff`, canvas `#fbfaf7`, rust accent `#a4472c`, navy secondary `#1a3a5c`,
  slate `#35505f` for observability;
- Newsreader for display, IBM Plex Sans for interface, IBM Plex Mono for data;
- 6–7px controls, 12–16px surfaces, hairline dividers, no decorative elevation;
- 160ms ease transitions, reduced-motion aware;
- status colors only for real state; one primary action per page;
- the favicon and sidebar mark use the transparent wrench PNG (`src/assets/wrench-icon.png`).

### Information architecture

Navigation has four tiers: Workbench (Overview), Orchestration (Apps, Runtimes, Pairs,
Runners), Capabilities (Models, Tools, MCP) and Observability (Runs, Traces, Metrics,
Logs, Audit). Each domain owns one accent colour, which is repeated in the sidebar,
the sticky module tab bar, page eyebrows and panel icons. The tab bar is generated
from `src/navigation.tsx`, so a page declares nothing to join its module. `⌘K` / `Ctrl+K`
opens the command palette.

### Workspace patterns

- **Overview** is an operations cockpit: control-plane health, quick actions, six live
  KPIs, attention items, the run-status pipeline, runtime capacity and recent runs.
- **Pairs** is graph-first. Apps and Runtimes are nodes with measured SVG bezier links:
  solid navy is a default binding, dashed rust is a candidate route, line width is the
  route weight, and disabled routes are grey. Click an App then a Runtime, or drag from
  the App's connector dot, to create a route. Selecting a link opens the inspector;
  the table remains available for bulk management.
- **Runtimes** presents the three initialization paths as a choice of placement:
  managed container, host-directory import and host-local Runner. The summary always
  reflects managed, observed and live-daemon capacity.
- **Apps** uses a registry/detail split; **Runs** and the observability pages share one
  module tab bar so run, trace, metric, log and audit views are one click apart.

## Apps and Runtimes

- **Apps** run on the host. The console connects existing apps through either a `levier init` CLI handoff or a Runner `app.init` task. Runner init writes only `.levier.json`, `.levier/credentials.json` and `.levier/.gitignore` beneath an existing project directory allowed by `runner.yaml`'s `app_roots`; it never writes `app.py`, requirements or a virtual environment. After connection the console manages the default Runtime binding, pairs, probes, key rotation and lifecycle.
- **Managed Runtimes** own a managed workspace, an initial `runtime.py`, and revisions. They can be created directly or imported from an allowlisted host directory; import is a one-time text-file snapshot and does not copy `.venv`. Container execution starts a managed container. The runtime image already contains `levier` and `levier_runtime`; a workspace `.venv` is optional and only needed for extra dependencies. The workspace page and create/import dialogs can build it from `requirements.txt` inside the workspace container.
- **Observed Runtimes** are discovered from daemons and are read-only. The console can also create a host-local Runtime through a Runner task: the Runner writes `runtime.py`, an optional host `.venv` from the project's `requirements.txt`, and `.levier-runtime.json` under `runtime_roots`. It never edits `runner.yaml`; the console shows the spec snippet for local approval. After the host process starts, it appears as an observed Runtime.
