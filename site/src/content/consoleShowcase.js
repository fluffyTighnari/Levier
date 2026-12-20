/* Static Console showcase copy shared by the landing preview and section. */

export const CONSOLE_SCENES = [
  {
    id: "apps",
    label: "Apps",
    summary:
      "Register an App through CLI handoff or Runner initialization, then manage credentials, default Runtime binding, connection checks and lifecycle from one page.",
    docsHref: "./docs/index.html#/console-apps"
  },
  {
    id: "runtimes",
    label: "Runtimes",
    summary:
      "Create a managed container Runtime, import an allowlisted host directory, or initialize a host-local Runner Runtime. Inspect health, capacity and operations together.",
    docsHref: "./docs/index.html#/console-runtimes"
  },
  {
    id: "workspace",
    label: "Workspace",
    summary:
      "Managed runtimes expose an editable workspace with content-hash optimistic locking, immutable revisions, diff, sandbox tests and controlled apply or rollback in the bottom dock.",
    docsHref: "./docs/index.html#/console-workspace"
  },
  {
    id: "pairs",
    label: "Pairs",
    summary:
      "The Pairs graph shows one selected App, its default binding as a solid line, and weighted candidate routes as dashed lines, with an inspector for checks and test runs.",
    docsHref: "./docs/index.html#/console-routing"
  }
];

export const CONSOLE_CAPABILITY_MATRIX = [
  {
    surface: "Apps",
    title: "Own tools, state and credentials",
    description: "Two connection paths, write-only credentials, default Runtime fallback and lifecycle controls.",
    tone: "primary",
    items: ["CLI / Runner connect", "Credentials + rotate key", "Default Runtime binding", "Connection check + sources"]
  },
  {
    surface: "Runtimes",
    title: "Three init paths, one capacity view",
    description: "Managed containers, host snapshots and Runner Runtimes in one inventory with health and controls.",
    tone: "primary",
    items: ["Create / import / host-local", "Managed vs observed", "Health + capacity", "Clone + metadata + delete"]
  },
  {
    surface: "Runtime Workspace",
    title: "Edit, version, test and apply",
    description: "Files, immutable revisions, sandbox tests and bottom-dock revisions, terminal and container panels.",
    tone: "primary",
    items: ["File tree + editor", "Diff + Test", "Apply / rollback + restart", "Terminal + container + .venv"]
  },
  {
    surface: "Pairs",
    title: "Default binding and candidate routes",
    description: "Graph-first routing for one selected App with weighted candidates, inspector checks and test runs.",
    tone: "primary",
    items: ["Selected App graph", "Default vs candidate", "Weight + disabled", "Inspector check + test"]
  }
];
