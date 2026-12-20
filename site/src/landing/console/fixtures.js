/* One fixture set shared by every static Console preview scene. */

export const APPS = [
  {
    id: "app_01J...",
    name: "counter-agent",
    status: "online",
    defaultRuntime: "react1",
    connections: 1,
    source: "runner-1 / app.py"
  },
  {
    id: "app_01M...",
    name: "psych_agent",
    status: "online",
    defaultRuntime: "react1",
    connections: 1,
    source: "manual startup"
  },
  {
    id: "app_01K...",
    name: "research-copilot",
    status: "offline",
    defaultRuntime: "echo1",
    connections: 0,
    source: "manual startup"
  }
];

export const SELECTED_APP = APPS[0];

export const RUNTIMES = [
  {
    name: "react1",
    readonly: false,
    source: "managed",
    execution: "container",
    workspace: "managed · ready",
    revision: "rev_01J...",
    health: "Container running",
    daemon: "Daemon 1/1",
    updated: "2m ago",
    capacity: [3, 4]
  },
  {
    name: "psych_agent",
    readonly: false,
    source: "managed",
    execution: "runner",
    workspace: "managed · ready",
    revision: "rev_01M...",
    health: "Daemon 1/1 healthy",
    daemon: "Daemon 1/1",
    updated: "12m ago",
    capacity: [1, 4]
  },
  {
    name: "echo1",
    readonly: true,
    source: "builtin",
    execution: "builtin",
    workspace: "builtin · ready",
    health: "Daemon 1/1 healthy",
    capacity: [0, 4]
  },
  {
    name: "research-local",
    readonly: true,
    source: "daemon",
    execution: "runner",
    workspace: "observed · read-only",
    health: "Offline",
    capacity: [0, 0]
  }
];

export const MANAGED_RUNTIMES = RUNTIMES.filter((runtime) => !runtime.readonly);
export const OBSERVED_RUNTIMES = RUNTIMES.filter((runtime) => runtime.readonly);

const CAPACITY_USED = RUNTIMES.reduce((sum, runtime) => sum + runtime.capacity[0], 0);
const CAPACITY_TOTAL = RUNTIMES.reduce((sum, runtime) => sum + runtime.capacity[1], 0);
export const RUNTIME_CAPACITY = {
  used: CAPACITY_USED,
  total: CAPACITY_TOTAL,
  available: CAPACITY_TOTAL - CAPACITY_USED
};

export const PAIR_GRAPH = {
  app: SELECTED_APP,
  runtimes: [RUNTIMES[0], RUNTIMES[2]],
  defaultRuntime: "react1",
  candidate: { runtime: "echo1", weight: 3 }
};
