import type { components } from "./generated";

// Generated from docs/api/openapi.yaml by `npm run generate:api`.
// Keep the aliases here so page code never depends on generated structure names.
export type StatusSnapshot = components["schemas"]["StatusSnapshot"];
export type AdminTaskView = components["schemas"]["AdminTaskView"];
export type AdminRunView = components["schemas"]["AdminRunView"];
export type AdminRunListResponse = components["schemas"]["AdminRunListResponse"];
export type AdminDaemonView = components["schemas"]["AdminDaemonView"];
export type AdminDaemonListResponse = components["schemas"]["AdminDaemonListResponse"];
export type AdminAppBindingView = components["schemas"]["AdminAppBindingView"];
export type AdminAppBindingListResponse = components["schemas"]["AdminAppBindingListResponse"];
export type AdminRuntimePair = components["schemas"]["AdminRuntimePair"];
export type AdminRuntimePairListResponse = components["schemas"]["AdminRuntimePairListResponse"];
export type AdminRuntimePairUpsertRequest = components["schemas"]["AdminRuntimePairUpsertRequest"];
export type AdminRuntimePairUpdateRequest = components["schemas"]["AdminRuntimePairUpdateRequest"];
export type ProbeRequest = components["schemas"]["ProbeRequest"];
export type ProbeCheck = components["schemas"]["ProbeCheck"];
export type ProbeResponse = components["schemas"]["ProbeResponse"];
export type MCPCheckTool = components["schemas"]["MCPCheckTool"];
export type MCPCheckResult = components["schemas"]["MCPCheckResult"];
export type MCPServerView = components["schemas"]["MCPServerView"];
export type MCPListResponse = components["schemas"]["MCPListResponse"];
export type RunnerView = components["schemas"]["RunnerView"];
export type AdminRunnerListResponse = components["schemas"]["AdminRunnerListResponse"];
export type ManagedProcessView = components["schemas"]["ManagedProcessView"];
export type AdminManagedProcessListResponse = components["schemas"]["AdminManagedProcessListResponse"];
export type ManagedProcessActionResponse = components["schemas"]["ManagedProcessActionResponse"];
export type ManagedProcessLog = components["schemas"]["ManagedProcessLog"];
export type ManagedProcessLogsResponse = components["schemas"]["ManagedProcessLogsResponse"];
export type RuntimeWorkspaceFileInfo = components["schemas"]["RuntimeWorkspaceFileInfo"];
export type AdminRuntimeWorkspaceTree = components["schemas"]["AdminRuntimeWorkspaceTree"];
export type AdminRuntimeWorkspaceFile = components["schemas"]["AdminRuntimeWorkspaceFile"];
export type AdminRuntimeWorkspaceFileUpdate = components["schemas"]["AdminRuntimeWorkspaceFileUpdate"];
export type AdminRuntimeVenvRequest = components["schemas"]["AdminRuntimeVenvRequest"];
export type RuntimeEnvTask = components["schemas"]["RuntimeEnvTask"];
export type AdminRuntimeRevisionView = components["schemas"]["AdminRuntimeRevisionView"];
export type AdminRuntimeRevisionListResponse = components["schemas"]["AdminRuntimeRevisionListResponse"];
export type AdminRuntimeRevisionActionResponse = components["schemas"]["AdminRuntimeRevisionActionResponse"];
export type AdminRuntimeRevisionDiffFile = components["schemas"]["AdminRuntimeRevisionDiffFile"];
export type AdminRuntimeRevisionDiffResponse = components["schemas"]["AdminRuntimeRevisionDiffResponse"];
export type SandboxTaskRequest = components["schemas"]["SandboxTaskRequest"];
export type SandboxResult = components["schemas"]["SandboxResult"];
export type AdminSandboxTaskView = components["schemas"]["AdminSandboxTaskView"];
export type Runtime = components["schemas"]["Runtime"];
export type AdminRuntimeListResponse = components["schemas"]["AdminRuntimeListResponse"];
export type AdminRuntimeCreateRequest = components["schemas"]["AdminRuntimeCreateRequest"];
export type AdminRuntimeAdoptRequest = components["schemas"]["AdminRuntimeAdoptRequest"];
export type AdminRuntimeCloneRequest = components["schemas"]["AdminRuntimeCloneRequest"];
export type AdminRuntimeImportRequest = components["schemas"]["AdminRuntimeImportRequest"];
export type AdminRuntimeImportResponse = components["schemas"]["AdminRuntimeImportResponse"];
export type AdminRuntimeAssistRequest = components["schemas"]["AdminRuntimeAssistRequest"];
export type AdminRuntimeAssistResponse = components["schemas"]["AdminRuntimeAssistResponse"];
export type AppInitTask = components["schemas"]["AppInitTask"];
export type AdminAppInitTaskRequest = components["schemas"]["AdminAppInitTaskRequest"];
export type AppInitResult = components["schemas"]["AppInitResult"];
export type RuntimeInitTask = components["schemas"]["RuntimeInitTask"];
export type AdminRuntimeInitTaskRequest = components["schemas"]["AdminRuntimeInitTaskRequest"];
export type RuntimeInitResult = components["schemas"]["RuntimeInitResult"];
export type RuntimeContainerStatus = components["schemas"]["RuntimeContainerStatus"];
export type RuntimeContainerLogs = components["schemas"]["RuntimeContainerLogs"];
export type AppView = components["schemas"]["AppView"];
export type AppListResponse = components["schemas"]["AppListResponse"];
export type RunEventView = components["schemas"]["RunEventView"];
export type EventListResponse = components["schemas"]["EventListResponse"];
export type AdminTimelineRunView = components["schemas"]["AdminTimelineRunView"];
export type AdminToolInvocationView = components["schemas"]["AdminToolInvocationView"];
export type AdminTimelineResponse = components["schemas"]["AdminTimelineResponse"];
export type LogEntry = components["schemas"]["LogEntry"];
export type AdminLogListResponse = components["schemas"]["AdminLogListResponse"];
export type AdminAuditEntry = components["schemas"]["AdminAuditEntry"];
export type AdminAuditListResponse = components["schemas"]["AdminAuditListResponse"];
export type AdminToolView = components["schemas"]["AdminToolView"];
export type AdminToolListResponse = components["schemas"]["AdminToolListResponse"];
export type MetaDocument = components["schemas"]["MetaDocument"];
export type ErrorEnvelope = components["schemas"]["ErrorResponse"];

export const RUN_STATUSES = [
  "queued",
  "assigned",
  "running",
  "waiting",
  "completed",
  "failed",
  "cancelled",
  "timeout"
] as const;

export type RunStatus = (typeof RUN_STATUSES)[number] | string;
