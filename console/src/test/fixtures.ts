import type {
  AdminDaemonListResponse,
  AdminRunListResponse,
  AdminRunView,
  AdminTimelineResponse,
  AdminLogListResponse,
  AdminAppBindingListResponse,
  AppListResponse,
  EventListResponse,
  MetaDocument,
  StatusSnapshot
} from "../api/types";

export const statusFixture: StatusSnapshot = {
  status_version: 1,
  service: "levier",
  as_of: "2026-12-10T08:01:00Z",
  uptime_seconds: 3600,
  build: { version: "0.2.0", commit: "abc1234" },
  health: { liveness: "ok", readiness: "ok", database: "up" },
  daemons: {
    connected: 1,
    healthy: 1,
    capacity: 4,
    used: 1,
    available: 3,
    by_runtime: {
      normal: { connected: 1, healthy: 1, capacity: 4, used: 1, available: 3 }
    }
  },
  apps: { registered: 1, websocket_connections: 1 },
  runs: {
    total: 1,
    active: 0,
    by_status: {
      queued: 0,
      assigned: 0,
      running: 0,
      waiting: 0,
      completed: 1,
      failed: 0,
      cancelled: 0,
      timeout: 0
    }
  },
  workflow: {
    total: 2,
    pending: 0,
    leased: 0,
    done: 2,
    dead: 0,
    cancelled: 0,
    oldest_pending_seconds: 0
  }
};

export const emptyStatusFixture: StatusSnapshot = {
  ...statusFixture,
  daemons: {
    connected: 0,
    healthy: 0,
    capacity: 0,
    used: 0,
    available: 0,
    by_runtime: {}
  },
  apps: { registered: 0, websocket_connections: 0 },
  runs: {
    total: 0,
    active: 0,
    by_status: {
      queued: 0,
      assigned: 0,
      running: 0,
      waiting: 0,
      completed: 0,
      failed: 0,
      cancelled: 0,
      timeout: 0
    }
  },
  workflow: {
    total: 0,
    pending: 0,
    leased: 0,
    done: 0,
    dead: 0,
    cancelled: 0,
    oldest_pending_seconds: 0
  }
};

export const appFixture = {
  app_id: "app_counter",
  tenant_id: "default",
  name: "counter-agent",
  multiagent: false,
  status: "active",
  websocket_connections: 1,
  created_at: "2026-12-10T08:00:00Z",
  updated_at: "2026-12-10T08:00:00Z"
};

export const appsFixture: AppListResponse = { apps: [appFixture] };

export const bindingsFixture: AdminAppBindingListResponse = {
  bindings: [
    {
      app_id: appFixture.app_id,
      app_name: appFixture.name,
      tenant_id: appFixture.tenant_id,
      runtime_name: "echo1",
      updated_at: "2026-12-10T08:00:00Z"
    }
  ]
};

export const runFixture: AdminRunView = {
  run_id: "run_demo_0001",
  app_id: "app_counter",
  tenant_id: "default",
  runtime: "normal",
  runtime_name: "echo1",
  status: "completed",
  attempt: 1,
  trace_id: "trace-demo",
  assigned_daemon_id: "echo-local-1",
  lease_epoch: 1,
  last_event_attempt: 1,
  last_event_seq: 4,
  created_at: "2026-12-10T08:01:00Z",
  updated_at: "2026-12-10T08:01:02Z",
  tasks: [
    {
      task_id: "task_1",
      run_id: "run_demo_0001",
      task_type: "RUN_DISPATCH",
      status: "DONE",
      attempt: 1,
      max_attempts: 5,
      available_at: "2026-12-10T08:01:00Z",
      created_at: "2026-12-10T08:01:00Z",
      updated_at: "2026-12-10T08:01:02Z"
    }
  ]
};

export const runsFixture: AdminRunListResponse = { runs: [runFixture] };

export const daemonFixture = {
  daemon_id: "echo-local-1",
  runtime_name: "echo1",
  status: "online",
  runtime_type: "normal",
  max_concurrent_runs: 4,
  running: 1,
  reserved: 0,
  available: 3,
  healthy: true,
  connected_at: "2026-12-10T08:00:00Z",
  last_heartbeat: "2026-12-10T08:01:00Z"
};

export const daemonsFixture: AdminDaemonListResponse = { daemons: [daemonFixture] };

export const eventsFixture: EventListResponse = {
  events: [
    {
      run_id: "run_demo_0001",
      attempt: 1,
      seq: 1,
      source: "daemon",
      event_type: "RUN_STATUS",
      data: { status: "running" },
      ts_ms: 1796889660000
    },
    {
      run_id: "run_demo_0001",
      attempt: 1,
      seq: 2,
      source: "daemon",
      event_type: "TOOL_CALL_BEGIN",
      data: { tool: "counter_add" },
      ts_ms: 1796889661000
    }
  ],
  caught_up: true,
  next_attempt: 1,
  next_seq: 2
};

export const timelineFixture: AdminTimelineResponse = {
  run: {
    ...runFixture,
    input: [{ role: "user", content: "add 2 and read the counter" }],
    params: { max_steps: 8 },
    model: { provider: "deepseek", model: "deepseek-chat" },
    run_timeout_ms: 1800000,
    tool_timeout_ms: 60000
  },
  events: eventsFixture.events,
  tool_invocations: [
    {
      invocation_id: "inv_1",
      tool_name: "counter_add",
      status: "completed",
      result: { value: 2 },
      created_at: "2026-12-10T08:01:01Z",
      completed_at: "2026-12-10T08:01:01.500Z"
    }
  ],
  has_more: false
};

export const logsFixture: AdminLogListResponse = {
  logs: [
    {
      at: "2026-12-10T08:00:00Z",
      level: "info",
      message: "levier ready",
      attrs: { component: "control", run_id: "run_demo_0001" }
    },
    {
      at: "2026-12-10T08:01:02Z",
      level: "error",
      message: "tool invocation failed",
      attrs: { run_id: "run_demo_0001", tool: "counter_add" }
    }
  ]
};

export const metaFixture: MetaDocument = {
  meta_version: 1,
  service: "levier",
  build: { version: "0.2.0", commit: "abc1234" }
};
