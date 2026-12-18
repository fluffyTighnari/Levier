import { useEffect, useMemo, useRef, useState } from "react";
import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import {
  AddOutlined,
  ContentCopyOutlined,
  DeleteOutlineOutlined,
  DnsOutlined,
  EditNoteOutlined,
  FolderOpenOutlined,
  FileUploadOutlined,
  NetworkCheckOutlined,
  Refresh as RefreshIcon,
  TerminalOutlined
} from "@mui/icons-material";
import {
  Alert,
  Box,
  Button,
  ButtonBase,
  Checkbox,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Divider,
  FormControl,
  FormControlLabel,
  IconButton,
  MenuItem,
  Paper,
  Select,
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
  AdminRunnerListResponse,
  AdminRuntimeListResponse,
  ProbeResponse,
  RunnerView,
  Runtime,
  RuntimeContainerStatus,
  RuntimeInitTask
} from "../api/types";
import { EmptyState, ErrorState, LoadingState, StaleNotice } from "../components/AsyncState";
import CapacityBar from "../components/CapacityBar";
import DataTable, { type Column } from "../components/DataTable";
import PageHeader from "../components/PageHeader";
import Panel from "../components/Panel";
import ProbeDialog from "../components/ProbeDialog";
import RuntimeVenvDialog from "../components/RuntimeVenvDialog";
import StatusBadge from "../components/StatusBadge";
import { useApi } from "../hooks/useApi";
import { formatDate, formatRelative, shortId } from "../lib/format";
import { colors } from "../theme";
import { t } from "../i18n";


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

function sourceLabel(runtime: Runtime) {
  switch (runtime.source_kind) {
    case "builtin":
      return t("内置");
    case "managed":
      return t("托管");
    default:
      return "Daemon";
  }
}

function executionLabel(runtime: Runtime) {
  switch (runtime.execution_kind) {
    case "container":
      return "Container";
    case "builtin":
      return "Builtin";
    default:
      return "Runner";
  }
}

function executionHint(runtime: Runtime) {
  if (!runtime.editable) {
    return t("Daemon 上报的宿主实例，只读");
  }
  if (runtime.execution_kind === "container") {
    return t("托管容器执行 · 启动后等待 daemon 注册");
  }
  return t("宿主机 Runner 执行 · 需要已批准的规格");
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <Box sx={{ minWidth: 0 }}>
      <Typography variant="overline" color="text.secondary" component="div" sx={{ fontSize: 9.5 }}>
        {label}
      </Typography>
      <Typography variant="body2" component="div" sx={{ mt: 0.3, wordBreak: "break-word" }}>
        {children}
      </Typography>
    </Box>
  );
}

function ContainerBadge({ runtimeName }: { runtimeName: string }) {
  const status = useApi<RuntimeContainerStatus>(
    (signal) => getJSON(`/admin/runtimes/${encodeURIComponent(runtimeName)}/container`, signal),
    [runtimeName],
    { intervalMs: 15000 }
  );
  if (status.loading && !status.data) {
    return (
      <Typography variant="caption" color="text.secondary">
        Container …
      </Typography>
    );
  }
  if (status.error) {
    return (
      <Typography variant="caption" color="text.secondary">
        Container unavailable
      </Typography>
    );
  }
  const running = Boolean(status.data?.running);
  return (
    <StatusBadge
      status={running ? "online" : "offline"}
      size="small"
      label={running ? "Container running" : status.data?.state || "Container stopped"}
    />
  );
}

function SummaryStat({ label, value, helper }: { label: string; value: ReactNode; helper: string }) {
  return (
    <Box>
      <Typography variant="overline" color="text.secondary" component="div" sx={{ fontSize: 9.5 }}>
        {label}
      </Typography>
      <Typography
        component="div"
        sx={{
          fontFamily: (theme) => theme.fonts.display,
          fontSize: 27,
          fontWeight: 500,
          lineHeight: 1.15,
          color: colors.ink,
          mt: 0.2
        }}
      >
        {value}
      </Typography>
      <Typography variant="caption" color="text.secondary" component="div" sx={{ mt: 0.2 }}>
        {helper}
      </Typography>
    </Box>
  );
}

function RuntimeInitLauncher({
  onCreate,
  onImport,
  onHost
}: {
  onCreate: () => void;
  onImport: () => void;
  onHost: () => void;
}) {
  const options = [
    {
      key: "create",
      title: t("新建托管 Runtime"),
      description: t("控制面持有 workspace、revision 和初始 runtime.py，适合容器执行与快速迭代。"),
      meta: "Container · Managed",
      icon: <AddOutlined />,
      accent: colors.primary,
      onClick: onCreate
    },
    {
      key: "import",
      title: t("从宿主目录导入"),
      description: t("把 allowlist 宿主目录一次性快照为托管 Runtime，不复制 .venv，也不持续同步。"),
      meta: "Import · Snapshot",
      icon: <FileUploadOutlined />,
      accent: colors.navy,
      onClick: onImport
    },
    {
      key: "host",
      title: t("宿主本地 Runtime"),
      description: t("Runner 在你选择的已存在目录写 runtime.py 和可选 .venv；本机批准 spec 后启动进程。"),
      meta: "Host · Runner",
      icon: <TerminalOutlined />,
      accent: colors.success,
      onClick: onHost
    }
  ];

  return (
    <Box sx={{ mb: 2 }}>
      <Stack direction="row" spacing={1} sx={{ alignItems: "baseline", justifyContent: "space-between", mb: 1 }}>
        <Box>
          <Typography variant="overline" sx={{ color: colors.inkMuted, fontSize: 9, letterSpacing: "0.12em" }}>
            {t("初始化方式")}</Typography>
          <Typography variant="body2" color="text.secondary" sx={{ mt: 0.2 }}>
            {t("先选执行位置，再决定由控制面托管还是留在宿主机。")}</Typography>
        </Box>
        <Typography variant="caption" color="text.secondary" sx={{ display: { xs: "none", md: "block" } }}>
          {t("3 种入口 · 都在当前页面完成")}</Typography>
      </Stack>
      <Box
        sx={{
          display: "grid",
          gridTemplateColumns: { xs: "1fr", md: "repeat(3, minmax(0, 1fr))" },
          gap: 1.25
        }}
      >
        {options.map((option) => (
          <ButtonBase
            key={option.key}
            onClick={option.onClick}
            aria-label={option.title}
            sx={{
              display: "block",
              textAlign: "left",
              p: 1.75,
              border: `1px solid ${colors.line}`,
              borderRadius: 2,
              backgroundColor: colors.surface,
              transition: "border-color 160ms ease, transform 160ms ease, box-shadow 160ms ease",
              "&:hover": {
                borderColor: option.accent,
                transform: "translateY(-1px)",
                boxShadow: "0 8px 20px rgba(29, 27, 23, 0.07)"
              },
              "&:focus-visible": { outline: `2px solid ${option.accent}`, outlineOffset: 2 }
            }}
          >
            <Stack direction="row" spacing={1.25} sx={{ alignItems: "flex-start" }}>
              <Box
                aria-hidden="true"
                sx={{
                  width: 34,
                  height: 34,
                  borderRadius: 1.2,
                  display: "grid",
                  placeItems: "center",
                  flexShrink: 0,
                  backgroundColor: `${option.accent}14`,
                  color: option.accent,
                  "& svg": { fontSize: 18 }
                }}
              >
                {option.icon}
              </Box>
              <Box sx={{ minWidth: 0 }}>
                <Typography
                  variant="caption"
                  sx={{ color: option.accent, fontSize: 8.5, letterSpacing: "0.12em", textTransform: "uppercase" }}
                >
                  {option.meta}
                </Typography>
                <Stack direction="row" spacing={0} sx={{ alignItems: "center", mt: 0.15 }}>
                  <Typography variant="body2" sx={{ color: colors.ink, fontWeight: 600 }}>
                    {option.title}
                  </Typography>
                </Stack>
                <Typography variant="caption" color="text.secondary" component="div" sx={{ mt: 0.4, lineHeight: 1.55 }}>
                  {option.description}
                </Typography>
              </Box>
            </Stack>
          </ButtonBase>
        ))}
      </Box>
    </Box>
  );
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
  const bindings = useApi<AdminAppBindingListResponse>(
    (signal) => getJSON("/admin/app-bindings", signal),
    [],
    { intervalMs: 15000 }
  );
  const runners = useApi<AdminRunnerListResponse>(
    (signal) => getJSON("/admin/runners", signal),
    [],
    { intervalMs: 5000 }
  );

  const [probeOpen, setProbeOpen] = useState(false);
  const [probingRuntime, setProbingRuntime] = useState("");
  const [probeLoading, setProbeLoading] = useState(false);
  const [probeError, setProbeError] = useState<string | null>(null);
  const [probeResult, setProbeResult] = useState<ProbeResponse | null>(null);
  const [createOpen, setCreateOpen] = useState(false);
  const [createName, setCreateName] = useState("");
  const [createDescription, setCreateDescription] = useState("");
  const [createVenv, setCreateVenv] = useState(false);
  const [createError, setCreateError] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);
  const [deletingName, setDeletingName] = useState("");
  const [cloneSource, setCloneSource] = useState<Runtime | null>(null);
  const [cloneName, setCloneName] = useState("");
  const [cloneDescription, setCloneDescription] = useState("");
  const [cloneError, setCloneError] = useState<string | null>(null);
  const [cloning, setCloning] = useState(false);
  const [importOpen, setImportOpen] = useState(false);
  const [importName, setImportName] = useState("");
  const [importSource, setImportSource] = useState("");
  const [importDescription, setImportDescription] = useState("");
  const [importVenv, setImportVenv] = useState(false);
  const [importError, setImportError] = useState<string | null>(null);
  const [importing, setImporting] = useState(false);
  const [venvOpen, setVenvOpen] = useState(false);
  const [venvRuntime, setVenvRuntime] = useState("");
  const [hostOpen, setHostOpen] = useState(false);
  const [hostRunnerID, setHostRunnerID] = useState("");
  const [hostRuntimeName, setHostRuntimeName] = useState("");
  const [hostProjectDir, setHostProjectDir] = useState("");
  const [hostEntrypoint, setHostEntrypoint] = useState("runtime.py");
  const [hostRequirements, setHostRequirements] = useState("requirements.txt");
  const [hostCreateVenv, setHostCreateVenv] = useState(true);
  const [hostRecreateVenv, setHostRecreateVenv] = useState(false);
  const [hostTask, setHostTask] = useState<RuntimeInitTask | null>(null);
  const [hostError, setHostError] = useState<string | null>(null);
  const [hostStarting, setHostStarting] = useState(false);
  const [hostCopied, setHostCopied] = useState(false);
  const hostTimerRef = useRef<number | undefined>(undefined);
  const [metaRuntime, setMetaRuntime] = useState<Runtime | null>(null);
  const [metaDisplayName, setMetaDisplayName] = useState("");
  const [metaDescription, setMetaDescription] = useState("");
  const [metaMaxRuns, setMetaMaxRuns] = useState("0");
  const [metaLabels, setMetaLabels] = useState("");
  const [metaError, setMetaError] = useState<string | null>(null);
  const [metaSaving, setMetaSaving] = useState(false);

  const unavailable = daemons.error instanceof ApiError && daemons.error.status === 501;
  const rows = runtimes.data?.runtimes ?? [];
  const managed = rows.filter((runtime) => runtime.source_kind === "managed");
  const observed = rows.filter((runtime) => runtime.source_kind !== "managed");
  const daemonRows = daemons.data?.daemons ?? [];
  const appsByRuntime = new Map<string, string[]>();
  for (const binding of bindings.data?.bindings ?? []) {
    const apps = appsByRuntime.get(binding.runtime_name) ?? [];
    apps.push(binding.app_name);
    appsByRuntime.set(binding.runtime_name, apps);
  }
  const daemonByRuntime = new Map<string, AdminDaemonView[]>();
  for (const daemon of daemonRows) {
    const list = daemonByRuntime.get(daemon.runtime_name) ?? [];
    list.push(daemon);
    daemonByRuntime.set(daemon.runtime_name, list);
  }
  const liveRuntimeNames = new Set(daemonRows.map((daemon) => daemon.runtime_name));
  const offlineBindings = Array.from(appsByRuntime.entries())
    .filter(([runtimeName]) => !liveRuntimeNames.has(runtimeName))
    .sort(([left], [right]) => left.localeCompare(right));
  const summary = daemonRows.reduce(
    (current, daemon) => ({
      capacity: current.capacity + daemon.max_concurrent_runs,
      running: current.running + daemon.running,
      available: current.available + daemon.available
    }),
    { capacity: 0, running: 0, available: 0 }
  );
  const onlineRunners = (runners.data?.runners ?? []).filter((runner) => runner.online);
  const hostRunning = hostTask?.status === "queued" || hostTask?.status === "running";
  const hostSpec = useMemo(() => {
    if (!hostTask || hostTask.status !== "completed") {
      return "";
    }
    const python = hostTask.python_path || "python";
    const entrypoint = hostTask.entrypoint_path || `${hostTask.project_dir}/${hostTask.entrypoint}`;
    return `specs:
  - name: ${hostTask.runtime_name}
    kind: runtime
    runtime_name: ${hostTask.runtime_name}
    command: ["${python}", "${entrypoint}"]
    cwd: "${hostTask.project_dir}"
    env:
      LEVIER_MIDDLEWARE_ADDRESS: "127.0.0.1:3522"
      LEVIER_RUNTIME_NAME: "${hostTask.runtime_name}"
      LEVIER_RUNTIME_INSTANCE_ID: "${hostTask.runtime_name}-host-1"
      LEVIER_RUNTIME_TOKEN: "<runtime token>"
`;
  }, [hostTask]);
  const runnerLabel = (runner: RunnerView) =>
    runner.hostname && runner.hostname !== runner.runner_id
      ? `${runner.hostname} · ${runner.runner_id}`
      : runner.runner_id;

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
      setProbeError(error instanceof Error ? error.message : t("Runtime 检查失败"));
    } finally {
      setProbeLoading(false);
    }
  };

  const createRuntime = async () => {
    const name = createName.trim();
    if (!name) {
      setCreateError(t("请输入 Runtime 名称。"));
      return;
    }
    setCreating(true);
    setCreateError(null);
    try {
      const created = await postJSON<Runtime>("/admin/runtimes", {
        name,
        description: createDescription.trim()
      });
      setCreateOpen(false);
      setCreateName("");
      setCreateDescription("");
      setCreateVenv(false);
      runtimes.reload();
      if (createVenv) {
        setVenvRuntime(created.runtime_name);
        setVenvOpen(true);
      }
    } catch (error) {
      setCreateError(error instanceof Error ? error.message : t("创建 Runtime 失败"));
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
      setMetaError(t("Labels 必须是每行 key=value。"));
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
      setMetaError(error instanceof Error ? error.message : t("保存 Runtime 元数据失败"));
    } finally {
      setMetaSaving(false);
    }
  };

  const deleteRuntime = async (runtime: Runtime) => {
    if (!window.confirm(t("删除 Runtime {0}？workspace 和 revision 元数据都会删除。", [runtime.runtime_name]))) {
      return;
    }
    setDeletingName(runtime.runtime_name);
    try {
      await deleteJSON(`/admin/runtimes/${encodeURIComponent(runtime.runtime_name)}`);
      runtimes.reload();
    } catch (error) {
      window.alert(error instanceof Error ? error.message : t("删除 Runtime 失败"));
    } finally {
      setDeletingName("");
    }
  };

  const cloneRuntime = async () => {
    if (!cloneSource) {
      return;
    }
    const newName = cloneName.trim();
    if (!newName) {
      setCloneError(t("请输入新 Runtime 名称。"));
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
      setCloneError(error instanceof Error ? error.message : t("克隆 Runtime 失败"));
    } finally {
      setCloning(false);
    }
  };

  const importRuntime = async () => {
    const name = importName.trim();
    const source = importSource.trim();
    if (!name || !source) {
      setImportError(t("请输入 Runtime 名称和源路径。"));
      return;
    }
    setImporting(true);
    setImportError(null);
    try {
      const created = await postJSON<Runtime>("/admin/runtimes/import", {
        name,
        source_path: source,
        description: importDescription.trim()
      });
      setImportOpen(false);
      setImportName("");
      setImportSource("");
      setImportDescription("");
      setImportVenv(false);
      runtimes.reload();
      if (importVenv) {
        setVenvRuntime(created.runtime_name);
        setVenvOpen(true);
      }
    } catch (error) {
      setImportError(error instanceof Error ? error.message : t("导入 Runtime 失败"));
    } finally {
      setImporting(false);
    }
  };

  const stopHostPolling = () => {
    if (hostTimerRef.current !== undefined) {
      window.clearInterval(hostTimerRef.current);
      hostTimerRef.current = undefined;
    }
  };

  const loadHostTask = async (taskID: string) => {
    try {
      const task = await getJSON<RuntimeInitTask>(
        `/admin/runtime-init-tasks/${encodeURIComponent(taskID)}`
      );
      setHostTask(task);
      if (task.status === "completed" || task.status === "failed") {
        stopHostPolling();
      }
    } catch (error) {
      stopHostPolling();
      setHostError(error instanceof Error ? error.message : t("读取宿主初始化任务失败"));
    }
  };

  const startHostInit = async () => {
    if (!hostRunnerID || !hostRuntimeName.trim() || !hostProjectDir.trim()) {
      setHostError(t("请选择 Runner，并填写 Runtime 名称和已存在的项目目录。"));
      return;
    }
    stopHostPolling();
    setHostStarting(true);
    setHostError(null);
    setHostTask(null);
    setHostCopied(false);
    try {
      const task = await postJSON<RuntimeInitTask>("/admin/runtime-init-tasks", {
        runner_id: hostRunnerID,
        runtime_name: hostRuntimeName.trim(),
        project_dir: hostProjectDir.trim(),
        entrypoint: hostEntrypoint.trim(),
        requirements_path: hostRequirements.trim(),
        create_venv: hostCreateVenv,
        recreate_venv: hostCreateVenv && hostRecreateVenv
      });
      setHostTask(task);
      void loadHostTask(task.task_id);
      hostTimerRef.current = window.setInterval(() => void loadHostTask(task.task_id), 1000);
    } catch (error) {
      setHostError(error instanceof Error ? error.message : t("创建宿主初始化任务失败"));
    } finally {
      setHostStarting(false);
    }
  };

  useEffect(() => () => stopHostPolling(), []);

  useEffect(() => {
    if (hostOpen && !hostRunnerID && onlineRunners.length > 0) {
      setHostRunnerID(onlineRunners[0].runner_id);
    }
  }, [hostOpen, hostRunnerID, onlineRunners]);

  const openHostDialog = () => {
    setHostRunnerID(onlineRunners[0]?.runner_id ?? "");
    setHostRuntimeName("");
    setHostProjectDir("");
    setHostEntrypoint("runtime.py");
    setHostRequirements("requirements.txt");
    setHostCreateVenv(true);
    setHostRecreateVenv(false);
    setHostTask(null);
    setHostError(null);
    setHostCopied(false);
    stopHostPolling();
    setHostOpen(true);
  };

  const daemonColumns: Array<Column<AdminDaemonView>> = [
    {
      id: "runtime",
      label: "Runtime",
      width: 160,
      render: (daemon) => (
        <Typography variant="body2" className="mono" sx={{ color: colors.ink }}>
          {daemon.runtime_name}
        </Typography>
      )
    },
    {
      id: "daemon",
      label: "Daemon",
      width: 170,
      render: (daemon) => <span className="mono">{daemon.daemon_id}</span>
    },
    {
      id: "status",
      label: t("状态"),
      width: 96,
      render: (daemon) => <StatusBadge status={daemon.status} size="small" />
    },
    {
      id: "health",
      label: t("健康"),
      width: 96,
      render: (daemon) => (
        <StatusBadge status={daemon.healthy ? "healthy" : "unhealthy"} size="small" />
      )
    },
    {
      id: "capacity",
      label: t("容量"),
      width: 190,
      render: (daemon) => <CapacityBar used={daemon.running} total={daemon.max_concurrent_runs} />
    },
    {
      id: "running",
      label: t("运行 / 保留 / 可用"),
      width: 150,
      hideOnSmall: true,
      render: (daemon) => (
        <span className="mono">
          {daemon.running} / {daemon.reserved} / {daemon.available}
        </span>
      )
    },
    {
      id: "apps",
      label: t("绑定 App"),
      width: 180,
      hideOnSmall: true,
      render: (daemon) => {
        const apps = appsByRuntime.get(daemon.runtime_name) ?? [];
        return apps.length === 0 ? (
          <Typography variant="caption" color="text.secondary">
            —
          </Typography>
        ) : (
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
      label: t("最近心跳"),
      width: 130,
      hideOnSmall: true,
      render: (daemon) => (
        <Tooltip title={formatDate(daemon.last_heartbeat)}>
          <span>{formatRelative(daemon.last_heartbeat)}</span>
        </Tooltip>
      )
    },
    {
      id: "probe",
      label: "",
      width: 86,
      render: (daemon) => (
        <Button
          size="small"
          variant="outlined"
          startIcon={<NetworkCheckOutlined />}
          sx={{ whiteSpace: "nowrap" }}
          disabled={probeLoading && probingRuntime === daemon.runtime_name}
          onClick={() => void checkRuntime(daemon.runtime_name)}
        >
          {t("检查")}</Button>
      )
    }
  ];

  return (
    <Box>
      <PageHeader
        eyebrow="Runtime inventory"
        title="Runtimes"
        description={t("托管 Runtime 拥有可编辑 workspace 和 revision；观察到的宿主 Runtime 默认只读。创建 / 导入会生成托管工作区，观察实例不会被自动接管。")}
        actions={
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
            {t("刷新")}</Button>
        }
      />

      {daemons.data ? <StaleNotice error={daemons.error} onRetry={daemons.reload} /> : null}
      {runtimes.data ? <StaleNotice error={runtimes.error} onRetry={runtimes.reload} /> : null}

      <RuntimeInitLauncher
        onCreate={() => {
          setCreateName("");
          setCreateDescription("");
          setCreateVenv(false);
          setCreateError(null);
          setCreateOpen(true);
        }}
        onImport={() => {
          setImportName("");
          setImportSource("");
          setImportDescription("");
          setImportVenv(false);
          setImportError(null);
          setImportOpen(true);
        }}
        onHost={openHostDialog}
      />

      <Paper
        variant="outlined"
        sx={{
          p: 2.5,
          mb: 2,
          borderColor: colors.line,
          borderRadius: 2,
          backgroundColor: colors.surface
        }}
      >
        <Box
          sx={{
            display: "grid",
            gridTemplateColumns: { xs: "repeat(2, minmax(0, 1fr))", md: "repeat(4, minmax(0, 1fr))" },
            gap: 2
          }}
        >
          <SummaryStat label="Managed" value={managed.length} helper={t("可编辑 workspace")} />
          <SummaryStat label="Registered" value={observed.length} helper={t("宿主 / 内置实例")} />
          <SummaryStat label="Live daemons" value={daemonRows.length} helper={t("可用容量 {0}", [summary.available])} />
          <SummaryStat
            label="Capacity"
            value={summary.capacity}
            helper={`${summary.running} running / ${summary.available} available`}
          />
        </Box>
        <Box sx={{ mt: 2, pt: 1.75, borderTop: `1px solid ${colors.line}` }}>
          <CapacityBar used={summary.running} total={summary.capacity} label={t("总容量使用")} />
        </Box>
      </Paper>

      <Stack direction="row" spacing={1.5} sx={{ alignItems: "baseline", justifyContent: "space-between", mb: 1.25 }}>
        <Box>
          <Typography variant="h3" component="h2" sx={{ fontSize: 24, color: colors.ink }}>
            Managed runtimes
          </Typography>
          <Typography variant="caption" color="text.secondary">
            {t("代码、revision 和 workspace 由控制面持有。")}</Typography>
        </Box>
        <Chip size="small" label={t("{0} 个", [managed.length])} />
      </Stack>

      {runtimes.error && !runtimes.data ? (
        <ErrorState error={runtimes.error} onRetry={runtimes.reload} />
      ) : runtimes.loading && !runtimes.data ? (
        <Paper variant="outlined" sx={{ p: 3, borderColor: colors.line }}>
          <LoadingState />
        </Paper>
      ) : managed.length === 0 ? (
        <Panel title={t("还没有托管 Runtime")} subtitle={t("创建后会生成 runtime.py、初始 revision 和托管 workspace")}>
          <EmptyState
            icon={<FolderOpenOutlined />}
            title={t("还没有托管 Runtime")}
            description={t("新建一个托管 Runtime，或从 allowlist 宿主目录导入现有项目。")}
            action={
              <Button
                variant="contained"
                startIcon={<AddOutlined />}
                onClick={() => setCreateOpen(true)}
              >
                {t("创建第一个 Runtime")}</Button>
            }
          />
        </Panel>
      ) : (
        <Box
          sx={{
            display: "grid",
            gridTemplateColumns: { xs: "1fr", lg: "repeat(2, minmax(0, 1fr))" },
            gap: 2
          }}
        >
          {managed.map((runtime) => {
            const daemonList = daemonByRuntime.get(runtime.runtime_name) ?? [];
            const healthy = daemonList.filter((daemon) => daemon.healthy).length;
            const apps = appsByRuntime.get(runtime.runtime_name) ?? [];
            return (
              <Paper
                key={runtime.runtime_name}
                variant="outlined"
                sx={{ p: 2.5, borderColor: colors.line, borderRadius: 2 }}
              >
                <Stack
                  direction={{ xs: "column", sm: "row" }}
                  spacing={1.5}
                  sx={{ alignItems: { xs: "flex-start", sm: "center" }, justifyContent: "space-between" }}
                >
                  <Box sx={{ minWidth: 0 }}>
                    <Stack direction="row" spacing={0.75} useFlexGap sx={{ flexWrap: "wrap", alignItems: "center" }}>
                      <Typography
                        variant="h4"
                        component="h3"
                        className="mono"
                        sx={{ fontSize: 16, color: colors.ink, fontWeight: 600 }}
                      >
                        {runtime.runtime_name}
                      </Typography>
                      <Chip size="small" label={sourceLabel(runtime)} />
                      <Chip size="small" variant="outlined" label={executionLabel(runtime)} />
                      {!runtime.editable ? <Chip size="small" color="warning" label={t("只读")} /> : null}
                    </Stack>
                    <Typography variant="body2" color="text.secondary" sx={{ mt: 0.35 }}>
                      {runtime.display_name && runtime.display_name !== runtime.runtime_name
                        ? runtime.display_name
                        : runtime.description || "Runtime workspace"}
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      {executionHint(runtime)}
                    </Typography>
                  </Box>
                  <Stack direction="row" spacing={0.5} sx={{ alignItems: "center" }}>
                    <Tooltip title={t("克隆到新的托管 Runtime")}>
                      <IconButton
                        size="small"
                        onClick={() => {
                          setCloneSource(runtime);
                          setCloneName(`${runtime.runtime_name}-copy`);
                          setCloneDescription(runtime.description || "");
                          setCloneError(null);
                        }}
                        aria-label={t("克隆 {0}", [runtime.runtime_name])}
                      >
                        <ContentCopyOutlined fontSize="small" />
                      </IconButton>
                    </Tooltip>
                    <Tooltip title={t("编辑元数据")}>
                      <IconButton
                        size="small"
                        onClick={() => openMetadata(runtime)}
                        aria-label={t("编辑元数据 {0}", [runtime.runtime_name])}
                      >
                        <EditNoteOutlined fontSize="small" />
                      </IconButton>
                    </Tooltip>
                    <Tooltip title={t("删除 Runtime")}>
                      <span>
                        <IconButton
                          size="small"
                          color="error"
                          disabled={deletingName === runtime.runtime_name}
                          onClick={() => void deleteRuntime(runtime)}
                          aria-label={t("删除 {0}", [runtime.runtime_name])}
                        >
                          <DeleteOutlineOutlined fontSize="small" />
                        </IconButton>
                      </span>
                    </Tooltip>
                  </Stack>
                </Stack>

                <Divider sx={{ my: 1.75 }} />

                <Box
                  sx={{
                    display: "grid",
                    gridTemplateColumns: { xs: "1fr 1fr", sm: "repeat(4, minmax(0, 1fr))" },
                    gap: 1.75
                  }}
                >
                  <Fact label="Workspace">
                    <span className="mono">{runtime.workspace_kind}</span>
                    <Typography variant="caption" color="text.secondary" component="div">
                      {runtime.workspace_status}
                    </Typography>
                  </Fact>
                  <Fact label="Active revision">
                    <span className="mono">
                      {runtime.active_revision_id ? shortId(runtime.active_revision_id, 14) : "—"}
                    </span>
                  </Fact>
                  <Fact label="Health">
                    <Stack spacing={0.5} sx={{ alignItems: "flex-start" }}>
                      {runtime.execution_kind === "container" ? (
                        <ContainerBadge runtimeName={runtime.runtime_name} />
                      ) : null}
                      {daemonList.length === 0 ? (
                        <Tooltip title={t("daemon 尚未注册；打开工作区查看容器 / 进程的实际状态。")}>
                          <span>
                            <StatusBadge status="offline" size="small" label={t("Daemon 未连接")} />
                          </span>
                        </Tooltip>
                      ) : (
                        <StatusBadge
                          status={healthy > 0 ? "online" : "unhealthy"}
                          size="small"
                          label={`Daemon ${healthy}/${daemonList.length}`}
                        />
                      )}
                    </Stack>
                  </Fact>
                  <Fact label="Updated">
                    <Tooltip title={formatDate(runtime.updated_at)}>
                      <span>{formatRelative(runtime.updated_at)}</span>
                    </Tooltip>
                  </Fact>
                </Box>

                <Stack direction="row" spacing={1} sx={{ mt: 2, alignItems: "center", flexWrap: "wrap" }}>
                  <Button
                    component={Link}
                    to={`/runtimes/${encodeURIComponent(runtime.runtime_name)}`}
                    size="small"
                    variant="contained"
                    startIcon={<FolderOpenOutlined />}
                  >
                    {t("打开工作区")}</Button>
                  <Button
                    size="small"
                    variant="outlined"
                    startIcon={<NetworkCheckOutlined />}
                    disabled={probeLoading && probingRuntime === runtime.runtime_name}
                    onClick={() => void checkRuntime(runtime.runtime_name)}
                  >
                    {t("检查")}</Button>
                  {apps.length > 0 ? (
                    <Stack direction="row" spacing={0.5} useFlexGap sx={{ flexWrap: "wrap", ml: { sm: "auto" } }}>
                      {apps.map((name) => (
                        <Chip key={name} size="small" label={name} />
                      ))}
                    </Stack>
                  ) : null}
                </Stack>
              </Paper>
            );
          })}
        </Box>
      )}

      <Stack direction="row" spacing={1.5} sx={{ alignItems: "baseline", justifyContent: "space-between", mt: 3, mb: 1.25 }}>
        <Box>
          <Typography variant="h3" component="h2" sx={{ fontSize: 24, color: colors.ink }}>
            Host runtimes / built-in services
          </Typography>
          <Typography variant="caption" color="text.secondary">
            {t("已注册的宿主或 Compose 内置 Runtime；离线时保留身份，启动或连接后显示在线。源码只读，需要编辑时请导入或克隆。")}</Typography>
        </Box>
        <Chip size="small" label={t("{0} 个", [observed.length])} />
      </Stack>

      <Paper variant="outlined" sx={{ borderColor: colors.line, borderRadius: 2, overflow: "hidden" }}>
        {observed.length === 0 ? (
          <EmptyState
            icon={<DnsOutlined />}
            title={t("还没有注册的 Runtime")}
            description={t("运行 levier runtime init 或 levier runtime start 后，会根据 runtime_name 出现在这里。")}
          />
        ) : (
          observed.map((runtime, index) => {
            const daemonList = daemonByRuntime.get(runtime.runtime_name) ?? [];
            const healthy = daemonList.filter((daemon) => daemon.healthy).length;
            return (
              <Box key={runtime.runtime_name}>
                {index > 0 ? <Divider /> : null}
                <Stack
                  direction={{ xs: "column", md: "row" }}
                  spacing={1.5}
                  sx={{ px: 2.5, py: 1.75, alignItems: { md: "center" }, justifyContent: "space-between" }}
                >
                  <Box sx={{ minWidth: 0 }}>
                    <Stack direction="row" spacing={0.75} useFlexGap sx={{ alignItems: "center", flexWrap: "wrap" }}>
                      <Typography variant="body2" className="mono" sx={{ color: colors.ink, fontWeight: 600 }}>
                        {runtime.runtime_name}
                      </Typography>
                      <Chip size="small" label={sourceLabel(runtime)} />
                      <Chip size="small" variant="outlined" label={executionLabel(runtime)} />
                      <Chip size="small" variant="outlined" label={t("只读")} />
                    </Stack>
                    <Typography variant="caption" color="text.secondary">
                      {runtime.workspace_kind} · {runtime.workspace_status} {t("· 不复制宿主源码")}</Typography>
                  </Box>
                  <Stack direction="row" spacing={1} sx={{ alignItems: "center", flexWrap: "wrap" }}>
                    {daemonList.length === 0 ? (
                      <StatusBadge status="offline" size="small" label={t("未连接")} />
                    ) : (
                      <StatusBadge
                        status={healthy > 0 ? "online" : "unhealthy"}
                        size="small"
                        label={t("{0}/{1} 健康", [healthy, daemonList.length])}
                      />
                    )}
                    <Button
                      size="small"
                      variant="outlined"
                      startIcon={<NetworkCheckOutlined />}
                      disabled={probeLoading && probingRuntime === runtime.runtime_name}
                      onClick={() => void checkRuntime(runtime.runtime_name)}
                    >
                      {t("检查")}</Button>
                    <Button
                      size="small"
                      variant="outlined"
                      startIcon={<ContentCopyOutlined />}
                      aria-label={t("克隆 {0}", [runtime.runtime_name])}
                      onClick={() => {
                        setCloneSource(runtime);
                        setCloneName(`${runtime.runtime_name}-copy`);
                        setCloneDescription(runtime.description || "");
                        setCloneError(null);
                      }}
                    >
                      {t("克隆")}</Button>
                  </Stack>
                </Stack>
              </Box>
            );
          })
        )}
      </Paper>

      <Stack direction="row" spacing={1.5} sx={{ alignItems: "baseline", justifyContent: "space-between", mt: 3, mb: 1.25 }}>
        <Box>
          <Typography variant="h3" component="h2" sx={{ fontSize: 24, color: colors.ink }}>
            Live daemons
          </Typography>
          <Typography variant="caption" color="text.secondary">
            {t("已连接的 Runtime 实例；容量和心跳来自 daemon。")}</Typography>
        </Box>
        <Chip size="small" label={t("{0} 个", [daemonRows.length])} />
      </Stack>

      {unavailable ? (
        <EmptyState
          icon={<DnsOutlined />}
          title={t("当前部署没有 daemon hub")}
          description={t("控制面以独立角色运行时不会持有 daemon 连接。把 Runtime Gateway 连上，或使用 roles: [all] 的单进程部署。")}
        />
      ) : daemons.error && !daemons.data ? (
        <ErrorState error={daemons.error} onRetry={daemons.reload} />
      ) : daemons.loading && !daemons.data ? (
        <Paper variant="outlined" sx={{ p: 3, borderColor: colors.line }}>
          <LoadingState />
        </Paper>
      ) : daemonRows.length === 0 ? (
        <Panel title="Live daemons" subtitle={t("没有在线实例")}>
          <EmptyState
            icon={<DnsOutlined />}
            title={t("还没有 Runtime 连接")}
            description={t("启动 echo、react 或自定义 Runtime 后，它会出现在这里。")}
          />
        </Panel>
      ) : (
        <Panel title="Live daemons" subtitle={t("{0} 个在线实例", [daemonRows.length])} disablePadding>
          <DataTable
            columns={daemonColumns}
            rows={daemonRows}
            getRowKey={(daemon) => daemon.daemon_id}
            ariaLabel={t("Runtime 实例")}
            minWidth={860}
          />
        </Panel>
      )}

      {offlineBindings.length > 0 ? (
        <Panel
          title={t("已绑定但未连接的 Runtime")}
          subtitle={t("绑定仍然有效；对应 Run 会排队等待实例上线")}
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
                  <Typography variant="body2" className="mono" sx={{ fontWeight: 600 }}>
                    {runtimeName}
                  </Typography>
                  <Typography variant="caption" color="text.secondary">
                    {t("绑定的 App：")}{apps.join("、")}
                  </Typography>
                </Box>
                <Button
                  size="small"
                  variant="outlined"
                  startIcon={<NetworkCheckOutlined />}
                  disabled={probeLoading && probingRuntime === runtimeName}
                  onClick={() => void checkRuntime(runtimeName)}
                >
                  {t("检查")}</Button>
              </Stack>
            ))}
          </Stack>
        </Panel>
      ) : null}

      <Dialog open={createOpen} onClose={() => setCreateOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>{t("新建托管 Runtime")}</DialogTitle>
        <DialogContent dividers>
          <Stack spacing={2}>
            <Alert severity="info">
              {t("会创建托管 workspace、`runtime.py` 模板和初始 revision。容器执行启用时自动启动容器；Runner\n              执行模式下还需要宿主机上已批准的 runner 规格。")}</Alert>
            <TextField
              autoFocus
              fullWidth
              label={t("Runtime 名称")}
              placeholder="my-runtime"
              value={createName}
              onChange={(event) => setCreateName(event.target.value)}
              helperText={t("名称会成为 Runtime 身份、workspace 和 daemon 的 runtime_name。")}
            />
            <TextField
              fullWidth
              label={t("说明（可选）")}
              multiline
              minRows={2}
              value={createDescription}
              onChange={(event) => setCreateDescription(event.target.value)}
            />
            <FormControlLabel
              control={
                <Checkbox
                  checked={createVenv}
                  onChange={(event) => setCreateVenv(event.target.checked)}
                />
              }
              label={t("创建后初始化 workspace .venv（仅容器执行，根据 requirements.txt）")}
            />
            {createError ? <Alert severity="error">{createError}</Alert> : null}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setCreateOpen(false)}>{t("取消")}</Button>
          <Button variant="contained" disabled={creating} onClick={() => void createRuntime()}>
            {creating ? t("创建中…") : t("创建")}
          </Button>
        </DialogActions>
      </Dialog>

      <Dialog open={importOpen} onClose={() => setImportOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>{t("从宿主目录导入 Runtime")}</DialogTitle>
        <DialogContent dividers>
          <Stack spacing={2}>
            <Alert severity="warning">
              {t("导入是一次性快照复制：只复制 allowlist 根目录下的 UTF-8 文本文件，跳过 `.venv`、`.git`、二进制和符号链接；\n              不会持续同步。可选在导入后根据 workspace 内的 `requirements.txt` 创建 `.venv`。")}</Alert>
            <TextField
              autoFocus
              fullWidth
              label={t("Runtime 名称")}
              placeholder="my-runtime"
              value={importName}
              onChange={(event) => setImportName(event.target.value)}
              helperText={t("名称会成为新的 managed Runtime。")}
            />
            <TextField
              fullWidth
              label={t("源路径")}
              placeholder="/data/imports/my-runtime"
              value={importSource}
              onChange={(event) => setImportSource(event.target.value)}
              helperText={t("必须位于管理员配置的 import_roots 下；Compose 默认挂载 /data/imports。")}
            />
            <TextField
              fullWidth
              label={t("说明（可选）")}
              multiline
              minRows={2}
              value={importDescription}
              onChange={(event) => setImportDescription(event.target.value)}
            />
            <FormControlLabel
              control={
                <Checkbox
                  checked={importVenv}
                  onChange={(event) => setImportVenv(event.target.checked)}
                />
              }
              label={t("导入后根据 requirements.txt 初始化 workspace .venv（仅容器执行）")}
            />
            {importError ? <Alert severity="error">{importError}</Alert> : null}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setImportOpen(false)}>{t("取消")}</Button>
          <Button variant="contained" disabled={importing} onClick={() => void importRuntime()}>
            {importing ? t("导入中…") : t("导入")}
          </Button>
        </DialogActions>
      </Dialog>

      <Dialog open={hostOpen} onClose={() => setHostOpen(false)} maxWidth="md" fullWidth>
        <DialogTitle>
          {t("宿主本地 Runtime")}
        </DialogTitle>
        <DialogContent dividers>
          <Stack spacing={2}>
            <Alert severity="warning">
              {t("Runner 会写入所选目录：")}{" "}
              <span className="mono">runtime.py</span>,{" "}
              <span className="mono">.levier-runtime.json</span>{t("，可选创建")}{" "}
              <span className="mono">.venv</span> {t("并安装 requirements。它不会修改")}{" "}
              <span className="mono">runner.yaml</span>{t("；完成后需要本机批准 spec 并启动进程。")}</Alert>
            {onlineRunners.length === 0 ? (
              <Alert severity="warning">
                {t("没有在线 Runner。请先在 Runners 页启动 Runner。")}
              </Alert>
            ) : null}
            <FormControl fullWidth size="small">
              <Typography variant="overline" color="text.secondary" component="div" sx={{ fontSize: 9.5, mb: 0.5 }}>
                Runner
              </Typography>
              <Select
                value={hostRunnerID}
                onChange={(event) => setHostRunnerID(String(event.target.value))}
                disabled={hostRunning}
                displayEmpty
                aria-label={t("宿主 Runtime Runner")}
                renderValue={(value) => {
                  const runner = onlineRunners.find((candidate) => candidate.runner_id === value);
                  return runner ? (
                    <span className="mono">{runnerLabel(runner)}</span>
                  ) : (
                    <Typography variant="body2" color="text.secondary">
                      {t("选择 Runner")}</Typography>
                  );
                }}
              >
                {onlineRunners.map((runner) => (
                  <MenuItem key={runner.runner_id} value={runner.runner_id}>
                    {runnerLabel(runner)}
                  </MenuItem>
                ))}
              </Select>
            </FormControl>
            <Stack direction={{ xs: "column", sm: "row" }} spacing={2}>
              <TextField
                fullWidth
                label={t("Runtime 名称")}
                placeholder="my-runtime"
                value={hostRuntimeName}
                onChange={(event) => setHostRuntimeName(event.target.value)}
                disabled={hostRunning}
              />
              <TextField
                fullWidth
                label={t("项目目录")}
                placeholder={t("D:\\\\runtimes\\\\my-runtime 或 /home/me/runtimes/my-runtime")}
                value={hostProjectDir}
                onChange={(event) => setHostProjectDir(event.target.value)}
                disabled={hostRunning}
                helperText={t("必须是已存在的宿主目录；Runner 会直接在该目录初始化。")}
              />
            </Stack>
            <Stack direction={{ xs: "column", sm: "row" }} spacing={2}>
              <TextField
                fullWidth
                label={t("入口文件")}
                value={hostEntrypoint}
                onChange={(event) => setHostEntrypoint(event.target.value)}
                disabled={hostRunning}
                helperText={t("相对于项目目录，默认 runtime.py。")}
              />
              <TextField
                fullWidth
                label={t("requirements 路径")}
                value={hostRequirements}
                onChange={(event) => setHostRequirements(event.target.value)}
                disabled={hostRunning}
                helperText={t("相对于项目目录；文件不存在时跳过安装。")}
              />
            </Stack>
            <Stack direction="row" spacing={2} useFlexGap sx={{ flexWrap: "wrap" }}>
              <FormControlLabel
                control={
                  <Checkbox
                    checked={hostCreateVenv}
                    onChange={(event) => setHostCreateVenv(event.target.checked)}
                    disabled={hostRunning}
                  />
                }
                label={t("创建宿主 .venv")}
              />
              <FormControlLabel
                control={
                  <Checkbox
                    checked={hostRecreateVenv}
                    onChange={(event) => setHostRecreateVenv(event.target.checked)}
                    disabled={hostRunning || !hostCreateVenv}
                  />
                }
                label={t("重建现有 .venv（--clear）")}
              />
            </Stack>
            {hostError ? <Alert severity="error">{hostError}</Alert> : null}
            {hostTask ? (
              <Alert
                severity={
                  hostTask.status === "completed"
                    ? "success"
                    : hostTask.status === "failed"
                      ? "error"
                      : "info"
                }
              >
                <Typography variant="body2" component="div">
                  {t("状态：")}{hostTask.status}
                  {hostTask.error ? ` · ${hostTask.error}` : ""}
                </Typography>
                {hostTask.output ? (
                  <Box
                    component="pre"
                    sx={{
                      mt: 1,
                      mb: 0,
                      p: 1.25,
                      maxHeight: 220,
                      overflow: "auto",
                      borderRadius: 1,
                      backgroundColor: colors.surfaceSunken,
                      fontFamily: (theme) => theme.fonts.mono,
                      fontSize: 11.5,
                      lineHeight: 1.6,
                      whiteSpace: "pre-wrap"
                    }}
                  >
                    {hostTask.output}
                  </Box>
                ) : null}
              </Alert>
            ) : null}
            {hostSpec ? (
              <Box>
                <Stack direction="row" spacing={1} sx={{ alignItems: "center", mb: 1 }}>
                  <Typography variant="subtitle2" sx={{ flexGrow: 1 }}>
                    {t("runner.yaml spec 建议")}</Typography>
                  <Button
                    size="small"
                    variant="outlined"
                    onClick={() => {
                      void navigator.clipboard.writeText(hostSpec);
                      setHostCopied(true);
                    }}
                  >
                    {hostCopied ? t("已复制") : t("复制 spec")}
                  </Button>
                </Stack>
                <Box
                  component="pre"
                  sx={{
                    m: 0,
                    p: 1.5,
                    maxHeight: 320,
                    overflow: "auto",
                    borderRadius: 1,
                    backgroundColor: colors.surfaceSunken,
                    fontFamily: (theme) => theme.fonts.mono,
                    fontSize: 11.5,
                    lineHeight: 1.7,
                    whiteSpace: "pre"
                  }}
                >
                  {hostSpec}
                </Box>
                <Typography variant="caption" color="text.secondary" sx={{ display: "block", mt: 1 }}>
                  {t("初始化完成后会注册 Runtime 身份；把 spec 加入宿主机 runner.yaml 并由本机批准启动后，它会显示在线。")}</Typography>
              </Box>
            ) : null}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setHostOpen(false)}>{t("关闭")}</Button>
          <Button
            variant="contained"
            disabled={
              hostStarting ||
              hostRunning ||
              !hostRunnerID ||
              !hostRuntimeName.trim() ||
              !hostProjectDir.trim()
            }
            onClick={() => void startHostInit()}
          >
            {hostRunning ? t("初始化中…") : t("在 Runner 上初始化")}
          </Button>
        </DialogActions>
      </Dialog>

      <Dialog
        open={Boolean(cloneSource)}
        onClose={() => setCloneSource(null)}
        maxWidth="sm"
        fullWidth
      >
        <DialogTitle>{t("克隆 Runtime ·")}{" "}{cloneSource?.runtime_name}</DialogTitle>
        <DialogContent dividers>
          <Stack spacing={2}>
            <Alert severity="info">
              {t("克隆会创建新的 managed Runtime。可编辑源会复制 workspace 文件；只读 / 内置源会生成模板。")}</Alert>
            <TextField
              autoFocus
              fullWidth
              label={t("新 Runtime 名称")}
              value={cloneName}
              onChange={(event) => setCloneName(event.target.value)}
            />
            <TextField
              fullWidth
              label={t("说明（可选）")}
              multiline
              minRows={2}
              value={cloneDescription}
              onChange={(event) => setCloneDescription(event.target.value)}
            />
            {cloneError ? <Alert severity="error">{cloneError}</Alert> : null}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setCloneSource(null)}>{t("取消")}</Button>
          <Button variant="contained" disabled={cloning} onClick={() => void cloneRuntime()}>
            {cloning ? t("克隆中…") : t("克隆")}
          </Button>
        </DialogActions>
      </Dialog>

      <Dialog open={Boolean(metaRuntime)} onClose={() => setMetaRuntime(null)} maxWidth="sm" fullWidth>
        <DialogTitle>{t("编辑 Runtime 元数据 ·")}{" "}{metaRuntime?.runtime_name}</DialogTitle>
        <DialogContent dividers>
          <Stack spacing={2}>
            <TextField
              autoFocus
              fullWidth
              label={t("显示名称")}
              value={metaDisplayName}
              onChange={(event) => setMetaDisplayName(event.target.value)}
            />
            <TextField
              fullWidth
              label={t("说明")}
              multiline
              minRows={2}
              value={metaDescription}
              onChange={(event) => setMetaDescription(event.target.value)}
            />
            <TextField
              fullWidth
              type="number"
              label={t("最大并发 Run")}
              value={metaMaxRuns}
              onChange={(event) => setMetaMaxRuns(event.target.value)}
              helperText={t("0 表示使用 daemon 默认容量。")}
              slotProps={{ htmlInput: { min: 0 } }}
            />
            <TextField
              fullWidth
              label="Labels"
              multiline
              minRows={2}
              value={metaLabels}
              onChange={(event) => setMetaLabels(event.target.value)}
              helperText={t("每行一个 key=value；留空表示没有 label。")}
            />
            {metaError ? <Alert severity="error">{metaError}</Alert> : null}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setMetaRuntime(null)}>{t("取消")}</Button>
          <Button variant="contained" disabled={metaSaving} onClick={() => void saveMetadata()}>
            {metaSaving ? t("保存中…") : t("保存")}
          </Button>
        </DialogActions>
      </Dialog>

      <RuntimeVenvDialog
        open={venvOpen}
        runtimeName={venvRuntime}
        autoStart
        onClose={() => {
          setVenvOpen(false);
          setVenvRuntime("");
        }}
        onCompleted={() => runtimes.reload()}
      />

      <ProbeDialog
        open={probeOpen}
        title={probingRuntime ? t("Runtime 检查：{0}", [probingRuntime]) : t("Runtime 检查")}
        loading={probeLoading}
        error={probeError}
        result={probeResult}
        onClose={() => setProbeOpen(false)}
      />
    </Box>
  );
}
