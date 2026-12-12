import { useState } from "react";
import { Link } from "react-router-dom";
import {
  AddOutlined,
  ContentCopyOutlined,
  DeleteOutlineOutlined,
  DnsOutlined,
  EditNoteOutlined,
  EditOutlined,
  FileUploadOutlined,
  FolderOpenOutlined,
  LinkOutlined,
  MemoryOutlined,
  NetworkCheckOutlined,
  Refresh as RefreshIcon
} from "@mui/icons-material";
import {
  Alert,
  Box,
  Button,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  IconButton,
  Stack,
  TextField,
  Tooltip,
  Typography
} from "@mui/material";

import { ApiError, deleteJSON, getJSON, patchJSON, postJSON } from "../api/client";
import type {
  AdminAppBindingListResponse,
  AdminDaemonListResponse,
  AdminDaemonView,
  AdminRuntimeListResponse,
  ProbeResponse,
  Runtime
} from "../api/types";
import { EmptyState, ErrorState, LoadingState, StaleNotice } from "../components/AsyncState";
import CapacityBar from "../components/CapacityBar";
import DataTable, { type Column } from "../components/DataTable";
import KpiCard from "../components/KpiCard";
import PageHeader from "../components/PageHeader";
import Panel from "../components/Panel";
import ProbeDialog from "../components/ProbeDialog";
import StatusBadge from "../components/StatusBadge";
import { useApi } from "../hooks/useApi";
import { formatDate, formatRelative } from "../lib/format";

function formatLabels(labels?: Record<string, string>): string {
  return Object.entries(labels ?? {})
    .map(([key, value]) => `${key}=${value}`)
    .join("\n");
}

function parseLabels(text: string): Record<string, string> | null {
  const labels: Record<string, string> = {};
  for (const line of text.split("\n")) {
    const trimmed = line.trim();
    if (!trimmed) {
      continue;
    }
    const index = trimmed.indexOf("=");
    if (index <= 0) {
      return null;
    }
    const key = trimmed.slice(0, index).trim();
    if (!key) {
      return null;
    }
    labels[key] = trimmed.slice(index + 1).trim();
  }
  return labels;
}

function runtimeSourceLabel(runtime: Runtime) {  switch (runtime.source_kind) {
    case "builtin":
      return "内置";
    case "external":
      return "外部";
    default:
      return "托管";
  }
}

function runtimeExecutionLabel(runtime: Runtime) {
  switch (runtime.execution_kind) {
    case "container":
      return "容器";
    case "builtin":
      return "镜像";
    default:
      return "Runner";
  }
}

export default function RuntimesPage() {
  const daemons = useApi<AdminDaemonListResponse>((signal) => getJSON("/admin/daemons", signal), [], {
    intervalMs: 10000
  });
  const runtimes = useApi<AdminRuntimeListResponse>(
    (signal) => getJSON("/admin/runtimes", signal),
    [],
    { intervalMs: 15000 }
  );
  const [probeOpen, setProbeOpen] = useState(false);
  const [probingRuntime, setProbingRuntime] = useState("");
  const [probeLoading, setProbeLoading] = useState(false);
  const [probeError, setProbeError] = useState<string | null>(null);
  const [probeResult, setProbeResult] = useState<ProbeResponse | null>(null);
  const [createOpen, setCreateOpen] = useState(false);
  const [createName, setCreateName] = useState("");
  const [createDescription, setCreateDescription] = useState("");
  const [createError, setCreateError] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);
  const [deletingName, setDeletingName] = useState("");
  const [adoptOpen, setAdoptOpen] = useState(false);
  const [adoptName, setAdoptName] = useState("");
  const [adoptDescription, setAdoptDescription] = useState("");
  const [adoptError, setAdoptError] = useState<string | null>(null);
  const [adopting, setAdopting] = useState(false);
  const [cloneSource, setCloneSource] = useState<Runtime | null>(null);
  const [cloneName, setCloneName] = useState("");
  const [cloneDescription, setCloneDescription] = useState("");
  const [cloneError, setCloneError] = useState<string | null>(null);
  const [cloning, setCloning] = useState(false);
  const [importOpen, setImportOpen] = useState(false);
  const [importName, setImportName] = useState("");
  const [importSource, setImportSource] = useState("");
  const [importDescription, setImportDescription] = useState("");
  const [importError, setImportError] = useState<string | null>(null);
  const [importing, setImporting] = useState(false);
  const [metaRuntime, setMetaRuntime] = useState<Runtime | null>(null);
  const [metaDisplayName, setMetaDisplayName] = useState("");
  const [metaDescription, setMetaDescription] = useState("");
  const [metaMaxRuns, setMetaMaxRuns] = useState("0");
  const [metaLabels, setMetaLabels] = useState("");
  const [metaError, setMetaError] = useState<string | null>(null);
  const [metaSaving, setMetaSaving] = useState(false);
  const bindings = useApi<AdminAppBindingListResponse>(
    (signal) => getJSON("/admin/app-bindings", signal),
    [],
    { intervalMs: 15000 }
  );

  const unavailable = daemons.error instanceof ApiError && daemons.error.status === 501;
  const rows = daemons.data?.daemons ?? [];
  const appsByRuntime = new Map<string, string[]>();
  for (const binding of bindings.data?.bindings ?? []) {
    const apps = appsByRuntime.get(binding.runtime_name) ?? [];
    apps.push(binding.app_name);
    appsByRuntime.set(binding.runtime_name, apps);
  }
  const liveRuntimeNames = new Set(rows.map((daemon) => daemon.runtime_name));
  const offlineBindings = Array.from(appsByRuntime.entries())
    .filter(([runtimeName]) => !liveRuntimeNames.has(runtimeName))
    .sort(([left], [right]) => left.localeCompare(right));
  const summary = rows.reduce(
    (current, daemon) => ({
      healthy: current.healthy + (daemon.healthy ? 1 : 0),
      capacity: current.capacity + daemon.max_concurrent_runs,
      running: current.running + daemon.running,
      available: current.available + daemon.available
    }),
    { healthy: 0, capacity: 0, running: 0, available: 0 }
  );

  const checkRuntime = async (runtimeName: string) => {
    setProbingRuntime(runtimeName);
    setProbeOpen(true);
    setProbeLoading(true);
    setProbeError(null);
    setProbeResult(null);
    try {
      const result = await postJSON<ProbeResponse>("/admin/probes", {
        runtime_name: runtimeName
      });
      setProbeResult(result);
    } catch (error) {
      setProbeError(error instanceof Error ? error.message : "Runtime 检查失败");
    } finally {
      setProbeLoading(false);
    }
  };

  const createRuntime = async () => {
    const name = createName.trim();
    if (!name) {
      setCreateError("请输入 Runtime 名称。");
      return;
    }
    setCreating(true);
    setCreateError(null);
    try {
      await postJSON<Runtime>("/admin/runtimes", {
        name,
        description: createDescription.trim()
      });
      setCreateOpen(false);
      setCreateName("");
      setCreateDescription("");
      runtimes.reload();
    } catch (error) {
      setCreateError(error instanceof Error ? error.message : "创建 Runtime 失败");
    } finally {
      setCreating(false);
    }
  };

  const openMetadata = (runtime: Runtime) => {
    setMetaRuntime(runtime);
    setMetaDisplayName(runtime.display_name ?? "");
    setMetaDescription(runtime.description ?? "");
    setMetaMaxRuns(String(runtime.max_concurrent_runs ?? 0));
    setMetaLabels(formatLabels(runtime.labels));
    setMetaError(null);
  };

  const saveMetadata = async () => {
    if (!metaRuntime) {
      return;
    }
    const labels = parseLabels(metaLabels);
    if (!labels) {
      setMetaError("Labels 必须是每行 key=value。");
      return;
    }
    setMetaSaving(true);
    setMetaError(null);
    try {
      await patchJSON<Runtime>(`/admin/runtimes/${encodeURIComponent(metaRuntime.runtime_name)}`, {
        display_name: metaDisplayName.trim(),
        description: metaDescription.trim(),
        max_concurrent_runs: Math.max(0, Number(metaMaxRuns) || 0),
        labels
      });
      setMetaRuntime(null);
      runtimes.reload();
    } catch (error) {
      setMetaError(error instanceof Error ? error.message : "保存 Runtime 元数据失败");
    } finally {
      setMetaSaving(false);
    }
  };

  const deleteRuntime = async (runtime: Runtime) => {    if (!window.confirm(`删除 Runtime ${runtime.runtime_name}？workspace 和 revision 元数据都会删除。`)) {
      return;
    }
    setDeletingName(runtime.runtime_name);
    try {
      await deleteJSON(`/admin/runtimes/${encodeURIComponent(runtime.runtime_name)}`);
      runtimes.reload();
    } catch (error) {
      window.alert(error instanceof Error ? error.message : "删除 Runtime 失败");
    } finally {
      setDeletingName("");
    }
  };

  const adoptRuntime = async () => {
    const name = adoptName.trim();
    if (!name) {
      setAdoptError("请输入 Runtime 名称。");
      return;
    }
    setAdopting(true);
    setAdoptError(null);
    try {
      await postJSON<Runtime>("/admin/runtimes/adopt", {
        name,
        description: adoptDescription.trim()
      });
      setAdoptOpen(false);
      setAdoptName("");
      setAdoptDescription("");
      runtimes.reload();
    } catch (error) {
      setAdoptError(error instanceof Error ? error.message : "接入 Runtime 失败");
    } finally {
      setAdopting(false);
    }
  };

  const cloneRuntime = async () => {
    if (!cloneSource) {
      return;
    }
    const newName = cloneName.trim();
    if (!newName) {
      setCloneError("请输入新 Runtime 名称。");
      return;
    }
    setCloning(true);
    setCloneError(null);
    try {
      await postJSON<Runtime>(
        `/admin/runtimes/${encodeURIComponent(cloneSource.runtime_name)}/clone`,
        { new_name: newName, description: cloneDescription.trim() }
      );
      setCloneSource(null);
      setCloneName("");
      setCloneDescription("");
      runtimes.reload();
    } catch (error) {
      setCloneError(error instanceof Error ? error.message : "克隆 Runtime 失败");
    } finally {
      setCloning(false);
    }
  };

  const importRuntime = async () => {
    const name = importName.trim();
    const source = importSource.trim();
    if (!name || !source) {
      setImportError("请输入 Runtime 名称和源路径。");
      return;
    }
    setImporting(true);
    setImportError(null);
    try {
      await postJSON("/admin/runtimes/import", {
        name,
        source_path: source,
        description: importDescription.trim()
      });
      setImportOpen(false);
      setImportName("");
      setImportSource("");
      setImportDescription("");
      runtimes.reload();
    } catch (error) {
      setImportError(error instanceof Error ? error.message : "导入 Runtime 失败");
    } finally {
      setImporting(false);
    }
  };

  const runtimeColumns: Array<Column<Runtime>> = [
    {
      id: "runtime",
      label: "Runtime",
      width: 240,
      render: (runtime) => (
        <Stack spacing={0.25}>
          <Typography variant="body2" className="mono" sx={{ fontWeight: 500 }}>
            {runtime.runtime_name}
          </Typography>
          <Typography variant="caption" color="text.secondary">
            {runtime.display_name && runtime.display_name !== runtime.runtime_name
              ? runtime.display_name
              : runtime.description || "Runtime workspace"}
          </Typography>
        </Stack>
      )
    },
    {
      id: "source",
      label: "来源 / 执行",
      width: 170,
      render: (runtime) => (
        <Stack direction="row" spacing={0.5} useFlexGap sx={{ flexWrap: "wrap" }}>
          <Chip size="small" label={runtimeSourceLabel(runtime)} />
          <Chip size="small" variant="outlined" label={runtimeExecutionLabel(runtime)} />
          {!runtime.editable ? <Chip size="small" color="warning" label="只读" /> : null}
        </Stack>
      )
    },
    {
      id: "workspace",
      label: "Workspace",
      width: 180,
      hideOnSmall: true,
      render: (runtime) => (
        <Stack spacing={0.25}>
          <Typography variant="body2" className="mono">
            {runtime.workspace_kind}
          </Typography>
          <Typography variant="caption" color="text.secondary">
            {runtime.active_revision_id ? `revision ${runtime.active_revision_id.slice(0, 12)}` : "还没有 revision"}
          </Typography>
        </Stack>
      )
    },
    {
      id: "updated",
      label: "更新时间",
      width: 150,
      hideOnSmall: true,
      render: (runtime) => (
        <Tooltip title={formatDate(runtime.updated_at)}>
          <span>{formatRelative(runtime.updated_at)}</span>
        </Tooltip>
      )
    },
    {
      id: "actions",
      label: "操作",
      width: 260,
      render: (runtime) => (
        <Stack direction="row" spacing={0.5} sx={{ alignItems: "center" }}>
          {runtime.editable ? (
            <Button
              component={Link}
              to={`/runtimes/${encodeURIComponent(runtime.runtime_name)}`}
              size="small"
              variant="text"
              startIcon={<EditOutlined />}
            >
              编辑
            </Button>
          ) : (
            <Button
              size="small"
              variant="text"
              startIcon={<LinkOutlined />}
              onClick={() => {
                setAdoptName(runtime.runtime_name);
                setAdoptDescription(runtime.description || "");
                setAdoptError(null);
                setAdoptOpen(true);
              }}
            >
              接入
            </Button>
          )}
          <Tooltip title="克隆到新的托管 Runtime">
            <span>
              <IconButton
                size="small"
                onClick={() => {
                  setCloneSource(runtime);
                  setCloneName(`${runtime.runtime_name}-copy`);
                  setCloneDescription(runtime.description || "");
                  setCloneError(null);
                }}
                aria-label={`克隆 ${runtime.runtime_name}`}
              >
                <ContentCopyOutlined fontSize="small" />
              </IconButton>
            </span>
          </Tooltip>
          <Tooltip title="编辑元数据">
            <span>
              <IconButton
                size="small"
                onClick={() => openMetadata(runtime)}
                aria-label={`编辑元数据 ${runtime.runtime_name}`}
              >
                <EditNoteOutlined fontSize="small" />
              </IconButton>
            </span>
          </Tooltip>
          {runtime.editable ? (
            <Tooltip title="删除 Runtime">
              <span>
                <IconButton
                  size="small"
                  color="error"
                  disabled={deletingName === runtime.runtime_name}
                  onClick={() => void deleteRuntime(runtime)}
                  aria-label={`删除 ${runtime.runtime_name}`}
                >
                  <DeleteOutlineOutlined fontSize="small" />
                </IconButton>
              </span>
            </Tooltip>
          ) : null}
        </Stack>
      )
    }
  ];

  const columns: Array<Column<AdminDaemonView>> = [
    {
      id: "runtime",
      label: "Runtime",
      width: 170,
      render: (daemon) => <Typography variant="body2" sx={{ fontWeight: 500 }}>{daemon.runtime_name}</Typography>
    },
    {
      id: "daemon",
      label: "Daemon ID",
      width: 190,
      render: (daemon) => <span className="mono">{daemon.daemon_id}</span>
    },
    {
      id: "type",
      label: "类型",
      width: 100,
      hideOnSmall: true,
      render: (daemon) => daemon.runtime_type
    },
    {
      id: "status",
      label: "状态",
      width: 110,
      render: (daemon) => <StatusBadge status={daemon.status} size="small" />
    },
    {
      id: "health",
      label: "健康",
      width: 100,
      hideOnSmall: true,
      render: (daemon) => (
        <StatusBadge status={daemon.healthy ? "healthy" : "unhealthy"} size="small" />
      )
    },
    {
      id: "capacity",
      label: "容量",
      width: 190,
      render: (daemon) => (
        <CapacityBar used={daemon.running} total={daemon.max_concurrent_runs} />
      )
    },
    {
      id: "running",
      label: "运行 / 保留 / 可用",
      width: 160,
      hideOnSmall: true,
      render: (daemon) => (
        <span className="mono">
          {daemon.running} / {daemon.reserved} / {daemon.available}
        </span>
      )
    },
    {
      id: "bound_apps",
      label: "绑定 App",
      width: 200,
      hideOnSmall: true,
      render: (daemon) => {
        const apps = appsByRuntime.get(daemon.runtime_name) ?? [];
        if (apps.length === 0) {
          return <Typography variant="caption" color="text.secondary">—</Typography>;
        }
        return (
          <Stack direction="row" spacing={0.5} useFlexGap sx={{ flexWrap: "wrap" }}>
            {apps.map((name) => (
              <Chip key={name} size="small" label={name} />
            ))}
          </Stack>
        );
      }
    },
    {
      id: "heartbeat",
      label: "最近心跳",
      width: 150,
      hideOnSmall: true,
      render: (daemon) => (
        <Tooltip title={formatDate(daemon.last_heartbeat)}>
          <span>{formatRelative(daemon.last_heartbeat)}</span>
        </Tooltip>
      )
    },
    {
      id: "probe",
      label: "检查",
      width: 120,
      render: (daemon) => (
        <Button
          size="small"
          variant="outlined"
          startIcon={<NetworkCheckOutlined />}
          sx={{ whiteSpace: "nowrap" }}
          disabled={probeLoading && probingRuntime === daemon.runtime_name}
          onClick={() => void checkRuntime(daemon.runtime_name)}
        >
          检查
        </Button>
      )
    }
  ];

  return (
    <Box>
      <PageHeader
        title="Runtimes"
        description="创建、编辑 Runtime workspace；下方是在线 Runtime 实例、容量与健康状态。"
        actions={
          <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: "wrap" }}>
            <Button
              variant="contained"
              size="small"
              startIcon={<AddOutlined />}
              onClick={() => {
                setCreateName("");
                setCreateDescription("");
                setCreateError(null);
                setCreateOpen(true);
              }}
            >
              创建 Runtime
            </Button>
            <Button
              variant="outlined"
              size="small"
              startIcon={<LinkOutlined />}
              onClick={() => {
                setAdoptName("");
                setAdoptDescription("");
                setAdoptError(null);
                setAdoptOpen(true);
              }}
            >
              接入 Runtime
            </Button>
            <Button
              variant="outlined"
              size="small"
              startIcon={<FileUploadOutlined />}
              onClick={() => {
                setImportName("");
                setImportSource("");
                setImportDescription("");
                setImportError(null);
                setImportOpen(true);
              }}
            >
              导入 Runtime
            </Button>
            <Button
              variant="outlined"
              size="small"
              startIcon={<RefreshIcon />}
              onClick={() => {
                daemons.reload();
                bindings.reload();
                runtimes.reload();
              }}
              disabled={daemons.loading}
            >
              刷新
            </Button>
          </Stack>
        }
      />

      {daemons.data ? <StaleNotice error={daemons.error} onRetry={daemons.reload} /> : null}

      <Panel
        title="Runtime 列表"
        subtitle={
          runtimes.data
            ? `${runtimes.data.runtimes.length} 个 Runtime · 创建即生成 runtime.py`
            : "控制面中的 Runtime 身份与 workspace"
        }
        action={
          <Button
            size="small"
            variant="outlined"
            startIcon={<AddOutlined />}
            onClick={() => {
              setCreateName("");
              setCreateDescription("");
              setCreateError(null);
              setCreateOpen(true);
            }}
          >
            新建
          </Button>
        }
        disablePadding
        sx={{ mb: 2 }}
      >
        {runtimes.error instanceof ApiError && runtimes.error.status === 501 ? (
          <EmptyState
            icon={<FolderOpenOutlined />}
            title="Runtime store 未配置"
            description="控制面没有启用 Runtime 身份存储。"
          />
        ) : runtimes.loading && !runtimes.data ? (
          <LoadingState />
        ) : runtimes.error && !runtimes.data ? (
          <Box sx={{ p: 2 }}>
            <ErrorState error={runtimes.error} onRetry={runtimes.reload} />
          </Box>
        ) : (runtimes.data?.runtimes.length ?? 0) === 0 ? (
          <EmptyState
            icon={<FolderOpenOutlined />}
            title="还没有 Runtime"
            description="创建一个 Runtime，控制台会生成与 levier runtime init 相同的 runtime.py 和初始 revision，然后可以直接编辑。"
            action={
              <Button
                variant="contained"
                startIcon={<AddOutlined />}
                onClick={() => setCreateOpen(true)}
              >
                创建 Runtime
              </Button>
            }
          />
        ) : (
          <DataTable
            columns={runtimeColumns}
            rows={runtimes.data?.runtimes ?? []}
            getRowKey={(runtime) => runtime.runtime_name}
            ariaLabel="Runtime 列表"
            minWidth={720}
          />
        )}
      </Panel>

      {unavailable ? (
        <EmptyState
          icon={<DnsOutlined />}
          title="当前部署没有 daemon hub"
          description="控制面以独立角色运行时不会持有 daemon 连接。把 Runtime Gateway 连上，或使用 roles: [all] 的单进程部署。"
        />
      ) : daemons.error && !daemons.data ? (
        <ErrorState error={daemons.error} onRetry={daemons.reload} />
      ) : daemons.loading && !daemons.data ? (
        <>
          <Box
            sx={{
              display: "grid",
              gridTemplateColumns: { xs: "1fr", sm: "repeat(2, minmax(0, 1fr))", lg: "repeat(4, minmax(0, 1fr))" },
              gap: 2
            }}
          >
            {[0, 1, 2, 3].map((key) => (
              <KpiCard key={key} label="加载中" value="—" loading />
            ))}
          </Box>
          <Panel title="Runtime 实例" sx={{ mt: 2 }}>
            <LoadingState />
          </Panel>
        </>
      ) : (
        <>
          <Box
            sx={{
              display: "grid",
              gridTemplateColumns: { xs: "1fr", sm: "repeat(2, minmax(0, 1fr))", lg: "repeat(4, minmax(0, 1fr))" },
              gap: 2
            }}
          >
            <KpiCard
              label="在线实例"
              value={rows.length}
              helper={`健康 ${summary.healthy}`}
              icon={<DnsOutlined />}
              tone="primary"
            />
            <KpiCard
              label="总容量"
              value={summary.capacity}
              helper={`运行中 ${summary.running}`}
              icon={<MemoryOutlined />}
              tone="info"
            />
            <KpiCard
              label="可用容量"
              value={summary.available}
              helper={summary.capacity > 0 ? `${summary.available} / ${summary.capacity}` : "—"}
              icon={<MemoryOutlined />}
              tone="success"
            />
            <KpiCard
              label="容量使用"
              value={
                summary.capacity > 0
                  ? `${Math.round((summary.running / summary.capacity) * 100)}%`
                  : "—"
              }
              helper={`${summary.running} 个 Run 正在执行`}
              icon={<MemoryOutlined />}
              tone="neutral"
            />
          </Box>

          <Panel title="Runtime 实例" subtitle={`${rows.length} 个在线 daemon`} sx={{ mt: 2 }} disablePadding>
            {rows.length === 0 ? (
              <EmptyState
                icon={<DnsOutlined />}
                title="还没有 Runtime 连接"
                description="启动 echo、react 或自定义 Runtime 后，它会出现在这里。离线历史记录需要 M5 的 Runner。"
              />
            ) : (
              <DataTable
                columns={columns}
                rows={rows}
                getRowKey={(daemon) => daemon.daemon_id}
                ariaLabel="Runtime 列表"
                minWidth={680}
              />
            )}
          </Panel>
          {offlineBindings.length > 0 ? (
            <Panel
              title="已绑定但未连接的 Runtime"
              subtitle="绑定仍然有效；对应 Run 会排队等待实例上线"
              sx={{ mt: 2 }}
            >
              <Stack spacing={1.5}>
                {offlineBindings.map(([runtimeName, apps]) => (
                  <Stack
                    key={runtimeName}
                    direction={{ xs: "column", sm: "row" }}
                    spacing={1.5}
                    sx={{ alignItems: { sm: "center" }, justifyContent: "space-between" }}
                  >
                    <Box sx={{ minWidth: 0 }}>
                      <Typography variant="body2" className="mono" sx={{ fontWeight: 500 }}>
                        {runtimeName}
                      </Typography>
                      <Typography variant="caption" color="text.secondary">
                        绑定的 App：{apps.join("、")}
                      </Typography>
                    </Box>
                    <Stack direction="row" spacing={0.75} useFlexGap sx={{ flexWrap: "wrap" }}>
                      <Button
                        size="small"
                        variant="outlined"
                        startIcon={<NetworkCheckOutlined />}
                        sx={{ whiteSpace: "nowrap" }}
                        disabled={probeLoading && probingRuntime === runtimeName}
                        onClick={() => void checkRuntime(runtimeName)}
                      >
                        检查
                      </Button>
                    </Stack>
                  </Stack>
                ))}
              </Stack>
            </Panel>
          ) : null}
          <Stack direction="row" spacing={1} sx={{ mt: 1 }}>
            <Typography variant="caption" color="text.secondary">
              只显示当前连接的 Runtime；daemon 断开后由控制面重新调度活跃 Run。
            </Typography>
          </Stack>
        </>
      )}

      <Dialog
        open={createOpen}
        onClose={() => setCreateOpen(false)}
        maxWidth="sm"
        fullWidth
      >
        <DialogTitle>创建 Runtime</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ mt: 1 }}>
            <TextField
              autoFocus
              fullWidth
              label="Runtime 名称"
              placeholder="my-runtime"
              value={createName}
              onChange={(event) => setCreateName(event.target.value)}
              helperText="Runtime 名称；会生成 workspace、runtime.py 和初始 revision。"
            />
            <TextField
              fullWidth
              label="说明（可选）"
              multiline
              minRows={2}
              value={createDescription}
              onChange={(event) => setCreateDescription(event.target.value)}
            />
            {createError ? <Alert severity="error">{createError}</Alert> : null}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setCreateOpen(false)}>取消</Button>
          <Button variant="contained" disabled={creating} onClick={() => void createRuntime()}>
            {creating ? "创建中…" : "创建"}
          </Button>
        </DialogActions>
      </Dialog>

      <Dialog open={importOpen} onClose={() => setImportOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>从宿主路径导入 Runtime</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ mt: 1 }}>
            <TextField
              autoFocus
              fullWidth
              label="Runtime 名称"
              placeholder="my-runtime"
              value={importName}
              onChange={(event) => setImportName(event.target.value)}
              helperText="名称会成为新的 managed Runtime。"
            />
            <TextField
              fullWidth
              label="源路径"
              placeholder="/data/imports/my-runtime"
              value={importSource}
              onChange={(event) => setImportSource(event.target.value)}
              helperText="必须位于管理员配置的 import_roots 下；Compose 默认挂载 /data/imports。"
            />
            <TextField
              fullWidth
              label="说明（可选）"
              multiline
              minRows={2}
              value={importDescription}
              onChange={(event) => setImportDescription(event.target.value)}
            />
            {importError ? <Alert severity="error">{importError}</Alert> : null}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setImportOpen(false)}>取消</Button>
          <Button variant="contained" disabled={importing} onClick={() => void importRuntime()}>
            {importing ? "导入中…" : "导入"}
          </Button>
        </DialogActions>
      </Dialog>

      <Dialog open={adoptOpen} onClose={() => setAdoptOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>接入现有 Runtime</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ mt: 1 }}>
            <TextField
              autoFocus
              fullWidth
              label="Runtime 名称"
              placeholder="echo1"
              value={adoptName}
              onChange={(event) => setAdoptName(event.target.value)}
              helperText="把已观察到的 Runtime 标记为可编辑，并绑定托管 workspace。"
            />
            <TextField
              fullWidth
              label="说明（可选）"
              multiline
              minRows={2}
              value={adoptDescription}
              onChange={(event) => setAdoptDescription(event.target.value)}
            />
            {adoptError ? <Alert severity="error">{adoptError}</Alert> : null}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setAdoptOpen(false)}>取消</Button>
          <Button variant="contained" disabled={adopting} onClick={() => void adoptRuntime()}>
            {adopting ? "接入中…" : "接入"}
          </Button>
        </DialogActions>
      </Dialog>

      <Dialog
        open={Boolean(cloneSource)}
        onClose={() => setCloneSource(null)}
        maxWidth="sm"
        fullWidth
      >
        <DialogTitle>克隆 Runtime · {cloneSource?.runtime_name}</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ mt: 1 }}>
            <TextField
              autoFocus
              fullWidth
              label="新 Runtime 名称"
              value={cloneName}
              onChange={(event) => setCloneName(event.target.value)}
              helperText="可编辑 Runtime 会复制 workspace 文件；内置/只读 Runtime 会生成模板。"
            />
            <TextField
              fullWidth
              label="说明（可选）"
              multiline
              minRows={2}
              value={cloneDescription}
              onChange={(event) => setCloneDescription(event.target.value)}
            />
            {cloneError ? <Alert severity="error">{cloneError}</Alert> : null}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setCloneSource(null)}>取消</Button>
          <Button variant="contained" disabled={cloning} onClick={() => void cloneRuntime()}>
            {cloning ? "克隆中…" : "克隆"}
          </Button>
        </DialogActions>
      </Dialog>

      <Dialog open={Boolean(metaRuntime)} onClose={() => setMetaRuntime(null)} maxWidth="sm" fullWidth>
        <DialogTitle>编辑 Runtime 元数据 · {metaRuntime?.runtime_name}</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ mt: 1 }}>
            <TextField
              autoFocus
              fullWidth
              label="显示名称"
              value={metaDisplayName}
              onChange={(event) => setMetaDisplayName(event.target.value)}
            />
            <TextField
              fullWidth
              label="说明"
              multiline
              minRows={2}
              value={metaDescription}
              onChange={(event) => setMetaDescription(event.target.value)}
            />
            <TextField
              fullWidth
              type="number"
              label="最大并发 Run"
              value={metaMaxRuns}
              onChange={(event) => setMetaMaxRuns(event.target.value)}
              helperText="0 表示使用 daemon 默认容量。"
              slotProps={{ htmlInput: { min: 0 } }}
            />
            <TextField
              fullWidth
              label="Labels"
              multiline
              minRows={2}
              value={metaLabels}
              onChange={(event) => setMetaLabels(event.target.value)}
              helperText="每行一个 key=value；留空表示没有 label。"
            />
            {metaError ? <Alert severity="error">{metaError}</Alert> : null}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setMetaRuntime(null)}>取消</Button>
          <Button variant="contained" disabled={metaSaving} onClick={() => void saveMetadata()}>
            {metaSaving ? "保存中…" : "保存"}
          </Button>
        </DialogActions>
      </Dialog>

      <ProbeDialog
        open={probeOpen}
        title={probingRuntime ? `Runtime 检查：${probingRuntime}` : "Runtime 检查"}
        loading={probeLoading}
        error={probeError}
        result={probeResult}
        onClose={() => setProbeOpen(false)}
      />
    </Box>
  );
}
