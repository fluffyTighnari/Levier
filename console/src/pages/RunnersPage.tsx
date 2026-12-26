import { useEffect, useMemo, useState } from "react";
import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import {
  AddOutlined,
  ArticleOutlined,
  DeleteOutlineOutlined,
  DnsOutlined,
  DownloadOutlined,
  PlayArrow,
  Refresh as RefreshIcon,
  ScienceOutlined,
  Stop,
  TerminalOutlined
} from "@mui/icons-material";
import {
  Alert,
  Box,
  Button,
  Chip,
  Dialog,
  DialogContent,
  DialogTitle,
  Divider,
  IconButton,
  MenuItem,
  Paper,
  Snackbar,
  Stack,
  TextField,
  Tooltip,
  Typography
} from "@mui/material";

import { ApiError, getJSON, postJSON } from "../api/client";
import type {
  AdminManagedProcessListResponse,
  AdminRunnerListResponse,
  AppListResponse,
  AppView,
  ManagedProcessActionResponse,
  ManagedProcessView
} from "../api/types";
import { EmptyState, ErrorState, LoadingState, StaleNotice } from "../components/AsyncState";
import CopyButton from "../components/CopyButton";
import PageHeader from "../components/PageHeader";
import RunnerLogsDialog from "../components/RunnerLogsDialog";
import StatusBadge from "../components/StatusBadge";
import { useApi } from "../hooks/useApi";
import { usePersistedState } from "../hooks/usePersistedState";
import { formatDate, formatDuration, formatRelative, shortId } from "../lib/format";
import { colors } from "../theme";
import { t } from "../i18n";


const PROCESS_STATE: Record<
  string,
  { label: string; color: "default" | "success" | "warning" | "error" | "info" }
> = {
  unknown: { label: "未知", color: "default" },
  stopped: { label: "已停止", color: "default" },
  starting: { label: "启动中", color: "info" },
  running: { label: "运行中", color: "success" },
  stopping: { label: "停止中", color: "warning" },
  exited: { label: "已退出", color: "default" },
  failed: { label: "失败", color: "error" },
  blocked: { label: "待初始化", color: "warning" }
};

function processState(state?: string) {
  const value = PROCESS_STATE[state ?? ""];
  return value
    ? { ...value, label: t(value.label) }
    : { label: state ?? t("未知"), color: "default" as const };
}

function ProcessState({ state }: { state?: string }) {
  const value = processState(state);
  return <Chip size="small" color={value.color} variant="outlined" label={value.label} />;
}

function Stat({ label, value, helper }: { label: string; value: ReactNode; helper?: string }) {
  return (
    <Box>
      <Typography variant="overline" color="text.secondary" component="div" sx={{ fontSize: 9.5 }}>
        {label}
      </Typography>
      <Typography
        component="div"
        sx={{
          fontFamily: (theme) => theme.fonts.display,
          fontSize: 26,
          fontWeight: 500,
          lineHeight: 1.15,
          color: colors.ink,
          mt: 0.2
        }}
      >
        {value}
      </Typography>
      {helper ? (
        <Typography variant="caption" color="text.secondary" component="div" sx={{ mt: 0.2 }}>
          {helper}
        </Typography>
      ) : null}
    </Box>
  );
}

type HostSpecKind = "app" | "runtime" | "process";

interface HostSpecRow {
  id: string;
  kind: HostSpecKind;
  path: string;
}

const HOST_SPECS_KEY = "levier-runner-host-specs";
const RUNNER_SERVER = "http://127.0.0.1:3520";

type AppConnectionView = NonNullable<AppView["connections"]>[number];
type LinkedApp = { app: AppView; connection: AppConnectionView };

interface RunnerBootstrap {
  runnerToken?: string;
  runtimeToken?: string;
}

function newHostSpecRow(kind: HostSpecKind = "app"): HostSpecRow {
  return {
    id: `host-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
    kind,
    path: ""
  };
}

function loadHostSpecRows(): HostSpecRow[] {
  if (typeof window === "undefined") {
    return [newHostSpecRow()];
  }
  try {
    const raw = window.localStorage.getItem(HOST_SPECS_KEY);
    const parsed = raw ? (JSON.parse(raw) as unknown) : null;
    if (Array.isArray(parsed)) {
      const rows = parsed
        .filter(
          (row): row is { id?: unknown; kind?: unknown; path?: unknown } =>
            Boolean(row) && typeof row === "object"
        )
        .map((row) => ({
          id: typeof row.id === "string" && row.id ? row.id : newHostSpecRow().id,
          kind:
            row.kind === "runtime"
              ? ("runtime" as const)
              : row.kind === "process"
                ? ("process" as const)
                : ("app" as const),
          path: typeof row.path === "string" ? row.path : ""
        }));
      if (rows.length > 0) {
        return rows;
      }
    }
  } catch {
    // Ignore malformed local state and start with one empty row.
  }
  return [newHostSpecRow()];
}

function hostSpecName(path: string, used: Set<string>): string {
  const base =
    path
      .trim()
      .replace(/[\\/]+$/, "")
      .split(/[\\/]/)
      .pop() || "host";
  const slug = base
    .toLowerCase()
    .replace(/[^a-z0-9._-]+/g, "-")
    .replace(/^[._-]+|[._-]+$/g, "")
    .slice(0, 64) || "host";
  let name = slug;
  let suffix = 2;
  while (used.has(name)) {
    name = `${slug.slice(0, 56)}-${suffix}`;
    suffix += 1;
  }
  used.add(name);
  return name;
}

function buildRunnerYaml(rows: HostSpecRow[], bootstrap: RunnerBootstrap): string {
  const paths = rows.filter((row) => row.path.trim() !== "");
  const lines = [
    "# Generated by Levier Console. Secrets are embedded; keep this file private.",
    `server: ${JSON.stringify(RUNNER_SERVER)}`
  ];
  if (bootstrap.runnerToken) {
    lines.push(`token: ${JSON.stringify(bootstrap.runnerToken)}`);
  } else {
    lines.push('token_file: "./runner.token"');
  }
  lines.push("");
  if (paths.length === 0) {
    lines.push("# Add at least one host path in the Console.", "specs: []");
    return lines.join("\n");
  }
  const used = new Set<string>();
  lines.push("specs:");
  for (const row of paths) {
    const name = hostSpecName(row.path, used);
    const entrypoint = row.kind === "runtime" ? "runtime.py" : "app.py";
    lines.push(`  - name: ${JSON.stringify(name)}`);
    lines.push(`    kind: ${row.kind}`);
    if (row.kind === "runtime") {
      lines.push(`    runtime_name: ${JSON.stringify(name)}`);
    }
    if (row.kind === "process") {
      lines.push("    # Process: edit command if the entrypoint is not app.py.");
    }
    lines.push(`    command: ["python", ${JSON.stringify(entrypoint)}]`);
    lines.push(`    cwd: ${JSON.stringify(row.path.trim())}`);
    if (row.kind === "runtime") {
      lines.push("    env:");
      lines.push('      LEVIER_MIDDLEWARE_ADDRESS: "127.0.0.1:3522"');
      lines.push(`      LEVIER_RUNTIME_NAME: ${JSON.stringify(name)}`);
      lines.push(`      LEVIER_RUNTIME_INSTANCE_ID: ${JSON.stringify(`host-${name}-1`)}`);
      lines.push(
        `      LEVIER_RUNTIME_TOKEN: ${JSON.stringify(bootstrap.runtimeToken || "<runtime token>")}`
      );
    }
    lines.push("    restart: on-failure");
  }
  return lines.join("\n");
}

function RunnerSetupPanel() {
  const [rows, setRows] = useState<HostSpecRow[]>(loadHostSpecRows);
  const [bootstrap, setBootstrap] = useState<RunnerBootstrap>({});
  const [setupError, setSetupError] = useState<string | null>(null);
  const yaml = useMemo(() => buildRunnerYaml(rows, bootstrap), [rows, bootstrap]);
  const previewYaml = useMemo(() => {
    let preview = yaml;
    if (bootstrap.runnerToken) {
      preview = preview.split(bootstrap.runnerToken).join("••••••••");
    }
    if (bootstrap.runtimeToken) {
      preview = preview.split(bootstrap.runtimeToken).join("••••••••");
    }
    return preview;
  }, [bootstrap, yaml]);
  const hasPaths = rows.some((row) => row.path.trim() !== "");
  const hasEmbeddedTokens = Boolean(bootstrap.runnerToken);
  const command = hasEmbeddedTokens
    ? "levier runner --config runner.yaml"
    : "levier runner --config runner.yaml --token-file runner.token";

  useEffect(() => {
    let active = true;
    getJSON<{ runner_token?: string; runtime_token?: string }>("/admin/runner/setup")
      .then((data) => {
        if (!active) {
          return;
        }
        setBootstrap({
          runnerToken: data.runner_token || undefined,
          runtimeToken: data.runtime_token || undefined
        });
        setSetupError(null);
      })
      .catch((error) => {
        if (!active) {
          return;
        }
        setSetupError(error instanceof Error ? error.message : t("读取控制面 Runner 配置失败"));
      });
    return () => {
      active = false;
    };
  }, []);

  useEffect(() => {
    try {
      window.localStorage.setItem(HOST_SPECS_KEY, JSON.stringify(rows));
    } catch {
      // Local persistence is optional.
    }
  }, [rows]);

  const updateRow = (id: string, patch: Partial<HostSpecRow>) => {
    setRows((current) => current.map((row) => (row.id === id ? { ...row, ...patch } : row)));
  };

  const downloadYaml = () => {
    const blob = new Blob([yaml], { type: "application/yaml;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const anchor = document.createElement("a");
    anchor.href = url;
    anchor.download = "runner.yaml";
    anchor.click();
    URL.revokeObjectURL(url);
  };

  return (
    <Box>
      <Stack direction="row" spacing={1} sx={{ alignItems: "baseline", justifyContent: "space-between" }}>
        <Box>
          <Typography variant="h5" sx={{ color: colors.ink }}>
            {t("托管宿主路径")}
          </Typography>
          <Typography variant="caption" color="text.secondary" component="div">
            {t("添加要托管的 App / Runtime / Process 目录。生成 YAML 后保存到宿主机，再运行一条命令。")}
          </Typography>
        </Box>
        <Chip size="small" label="runner.yaml" />
      </Stack>

      <Stack spacing={1} sx={{ mt: 2 }}>
        {rows.map((row) => (
          <Stack key={row.id} direction={{ xs: "column", sm: "row" }} spacing={1}>
            <TextField
              select
              size="small"
              label={t("类型")}
              value={row.kind}
              onChange={(event) => updateRow(row.id, { kind: event.target.value as HostSpecKind })}
              sx={{ minWidth: { sm: 126 } }}
            >
              <MenuItem value="app">App</MenuItem>
              <MenuItem value="runtime">Runtime</MenuItem>
              <MenuItem value="process">Process</MenuItem>
            </TextField>
            <TextField
              size="small"
              fullWidth
              label={t("宿主路径")}
              placeholder="D:\\Workspace\\my-app 或 /home/me/my-app"
              value={row.path}
              onChange={(event) => updateRow(row.id, { path: event.target.value })}
            />
            <IconButton
              aria-label={t("删除路径")}
              onClick={() => setRows((current) => current.filter((candidate) => candidate.id !== row.id))}
              sx={{ alignSelf: { xs: "flex-end", sm: "center" } }}
            >
              <DeleteOutlineOutlined fontSize="small" />
            </IconButton>
          </Stack>
        ))}
      </Stack>

      <Button
        size="small"
        variant="outlined"
        startIcon={<AddOutlined />}
        onClick={() => setRows((current) => [...current, newHostSpecRow()])}
        sx={{ mt: 1.25 }}
      >
        {t("添加宿主路径")}
      </Button>

      <Alert
        severity={!hasPaths ? "warning" : hasEmbeddedTokens ? "info" : "warning"}
        sx={{ mt: 2 }}
      >
        {!hasPaths
          ? t("请至少添加一个宿主路径。")
          : hasEmbeddedTokens
            ? t("Runner token 会自动写入文件；Runtime spec 也会自动填入 Runtime token。文件包含密钥，请妥善保存。路径必须是已存在的目录。")
            : setupError
              ? t("读取控制面 Runner 配置失败；请手动创建 runner.token。")
              : t("正在准备 Runner token…")}
      </Alert>
      <Typography variant="caption" color="text.secondary" component="div" sx={{ mt: 1 }}>
        {t("App 路径必须先在宿主机执行 levier init；普通脚本请选择 Process。未初始化的 App 会显示为待初始化，不会启动。")}
      </Typography>

      <Box
        component="pre"
        sx={{
          m: 0,
          mt: 1.5,
          p: 1.5,
          border: `1px solid ${colors.line}`,
          borderRadius: 1.5,
          backgroundColor: colors.surfaceSunken,
          fontFamily: (theme) => theme.fonts.mono,
          fontSize: 11,
          lineHeight: 1.65,
          overflowX: "auto"
        }}
      >
        {previewYaml}
      </Box>

      <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: "center", flexWrap: "wrap", mt: 1.5 }}>
        {hasPaths ? <CopyButton value={yaml} label={t("复制 YAML")} /> : null}
        <Button
          size="small"
          variant="outlined"
          startIcon={<DownloadOutlined />}
          onClick={downloadYaml}
          disabled={!hasPaths}
        >
          {t("下载 runner.yaml")}
        </Button>
      </Stack>

      <Typography variant="caption" color="text.secondary" component="div" sx={{ mt: 2 }}>
        {t("保存后在宿主机运行：")}
      </Typography>
      <Stack direction="row" spacing={0.75} sx={{ alignItems: "center", mt: 0.5 }}>
        <Typography variant="caption" color="text.secondary" sx={{ flexGrow: 1, overflowWrap: "anywhere" }}>
          <span className="mono">{command}</span>
        </Typography>
        <CopyButton value={command} label={t("复制启动命令")} />
      </Stack>
      <Typography variant="caption" color="text.secondary" component="div" sx={{ mt: 1 }}>
        {t("请使用当前仓库构建的 levier；旧版本可能不认识新配置或自动初始化任务。")}
      </Typography>
    </Box>
  );
}

function RunnerOnboarding({ onRefresh }: { onRefresh: () => void }) {
  return (
    <Box
      sx={{
        display: "grid",
        gridTemplateColumns: { xs: "1fr", lg: "minmax(0, .9fr) minmax(0, 1.1fr)" },
        gap: 2,
        alignItems: "start"
      }}
    >
      <Paper variant="outlined" sx={{ p: 2.5, borderColor: colors.line, borderRadius: 2 }}>
        <Typography variant="h3" component="h2" sx={{ fontSize: 24, color: colors.ink }}>
          {t("还没有 Runner 在线")}</Typography>
        <Typography variant="body2" color="text.secondary" sx={{ mt: 0.5 }}>
          {t("Runner 是宿主机上的出站代理。它只执行")}{" "}<span className="mono">runner.yaml</span> {t("中已批准的 specs，不会接收控制面的任意命令。")}</Typography>
        <Stack spacing={1.5} sx={{ mt: 2 }}>
          {[
            [t("启动 / 停止本机 App 与 Runtime"), t("specs 是唯一可执行清单；命令、cwd、env 留在宿主机。")],
            [t("应用已批准的 Runtime revision"), t("停止进程 → checkout 快照 → 按 runtime_name 重启。")],
            [t("执行 revision 沙箱测试"), t("静态 Python 检查或离线 Docker 沙箱，结果回传控制面。")],
            [t("上传 stdout / stderr"), t("进程日志进入控制面的有界日志环，供 Console 查看。")],
            [t("初始化 App 项目"), t("在你选择的任意已存在目录写 .levier.json 与 credentials，不写 app.py。")],
            [t("初始化宿主本地 Runtime"), t("在你选择的任意已存在目录写 runtime.py，可选建 .venv；不修改 runner.yaml。")]
          ].map(([title, detail]) => (
            <Stack key={title} direction="row" spacing={1.25} sx={{ alignItems: "flex-start" }}>
              <Box
                sx={{
                  width: 6,
                  height: 6,
                  borderRadius: "50%",
                  backgroundColor: colors.primary,
                  mt: 0.8,
                  flexShrink: 0
                }}
              />
              <Box>
                <Typography variant="body2" sx={{ color: colors.ink, fontWeight: 600 }}>
                  {title}
                </Typography>
                <Typography variant="caption" color="text.secondary">
                  {detail}
                </Typography>
              </Box>
            </Stack>
          ))}
        </Stack>
        <Stack direction="row" spacing={1} sx={{ mt: 2.5 }}>
          <Button variant="outlined" size="small" startIcon={<RefreshIcon />} onClick={onRefresh}>
            {t("检查是否已启动")}</Button>
          <Button
            component={Link}
            to="/runtimes"
            size="small"
            variant="text"
            startIcon={<TerminalOutlined />}
          >
            {t("查看 Runtime workspace")}</Button>
        </Stack>
      </Paper>

      <Paper variant="outlined" sx={{ p: 2.5, borderColor: colors.line, borderRadius: 2 }}>
        <RunnerSetupPanel />
      </Paper>
    </Box>
  );
}

export default function RunnersPage() {
  const runners = useApi<AdminRunnerListResponse>((signal) => getJSON("/admin/runners", signal), [], {
    intervalMs: 5000
  });
  const processes = useApi<AdminManagedProcessListResponse>(
    (signal) => getJSON("/admin/managed-processes", signal),
    [],
    { intervalMs: 3000 }
  );
  const apps = useApi<AppListResponse>((signal) => getJSON("/admin/apps", signal), [], {
    intervalMs: 5000
  });
  const [selectedRunnerID, setSelectedRunnerID] = usePersistedState("runners.selectedRunnerID", "");
  const [busy, setBusy] = useState("");
  const [toast, setToast] = useState<{ severity: "success" | "warning" | "error"; message: string } | null>(null);
  const [logTarget, setLogTarget] = useState<ManagedProcessView | null>(null);
  const [setupOpen, setSetupOpen] = useState(false);

  const unavailable = runners.error instanceof ApiError && runners.error.status === 501;
  const runnerRows = runners.data?.runners ?? [];
  const processRows = processes.data?.processes ?? [];
  const selectedRunner =
    runnerRows.find((runner) => runner.runner_id === selectedRunnerID) ?? runnerRows[0] ?? null;
  const selectedProcesses = selectedRunner
    ? processRows.filter((process) => process.runner_id === selectedRunner.runner_id)
    : [];
  const running = selectedProcesses.filter((process) => process.actual_state === "running").length;
  const online = runnerRows.filter((runner) => runner.online).length;
  const appRows = apps.data?.apps ?? [];
  const appByID = useMemo(() => {
    const map = new Map<string, AppView>();
    for (const app of appRows) {
      map.set(app.app_id, app);
    }
    return map;
  }, [appRows]);
  const linkedByProcess = useMemo(() => {
    const map = new Map<string, LinkedApp>();
    for (const app of appRows) {
      for (const connection of app.connections ?? []) {
        if (!connection.runner_id || !connection.spec_name) {
          continue;
        }
        map.set(`${connection.runner_id}:${connection.spec_name}`, { app, connection });
      }
    }
    return map;
  }, [appRows]);

  useEffect(() => {
    if (runnerRows.length === 0) {
      return;
    }
    if (!selectedRunnerID || !runnerRows.some((runner) => runner.runner_id === selectedRunnerID)) {
      setSelectedRunnerID(runnerRows[0].runner_id);
    }
  }, [runnerRows, selectedRunnerID, setSelectedRunnerID]);

  const action = async (process: ManagedProcessView, verb: "start" | "stop") => {
    setBusy(`${process.runner_id}:${process.name}:${verb}`);
    try {
      const result = await postJSON<ManagedProcessActionResponse>(
        `/admin/managed-processes/${encodeURIComponent(process.name)}/${verb}`,
        { runner_id: process.runner_id }
      );
      setToast(
        result.warning
          ? { severity: "warning", message: result.warning }
          : { severity: "success", message: t("{0} 已设置为 {1}", [process.name, verb === "start" ? "运行" : "停止"]) }
      );
      runners.reload();
      processes.reload();
    } catch (error) {
      setToast({
        severity: "error",
        message: error instanceof Error ? error.message : t("更新进程状态失败")
      });
    } finally {
      setBusy("");
    }
  };

  return (
    <Box>
      <PageHeader
        eyebrow="Host agents"
        title="Runners"
        description={t("Runner 是宿主机上的出站代理：只执行 runner.yaml 中已批准的 specs，上报进程状态、日志和沙箱任务，并可在任意已存在的宿主目录初始化项目。")}
        meta={
          <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: "center", flexWrap: "wrap" }}>
            <Typography variant="caption" color="text.secondary">
              {t("宿主机交互仍在验证中；已验证：本机预检、App 来源关联、单实例锁、心跳/重启策略。")}
            </Typography>
          </Stack>
        }
        actions={
          <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: "wrap" }}>
            <Button
              variant="outlined"
              size="small"
              startIcon={<TerminalOutlined />}
              onClick={() => setSetupOpen(true)}
            >
              {t("生成 runner.yaml")}
            </Button>
            <Button
              variant="outlined"
              size="small"
              startIcon={<RefreshIcon />}
              onClick={() => {
                runners.reload();
                processes.reload();
              }}
              disabled={runners.loading || processes.loading}
            >
              {t("刷新")}</Button>
          </Stack>
        }
      />

      {runners.data ? <StaleNotice error={runners.error} onRetry={runners.reload} /> : null}
      {processes.data ? <StaleNotice error={processes.error} onRetry={processes.reload} /> : null}

      <Alert severity="warning" icon={<ScienceOutlined />} sx={{ mb: 2 }}>
        {t("Runner 当前为 Beta：宿主机交互、孤儿进程回收、spec 生命周期与凭据轮换联动仍在验证中。当前已验证的边界见 Runner 行为矩阵。")}
      </Alert>

      {unavailable ? (
        <EmptyState
          icon={<DnsOutlined />}
          title={t("Runner API 未配置")}
          description={t("控制面需要 runner.token（或 LEVIER_RUNNER_TOKEN），并在宿主机启动 levier runner --config runner.yaml。")}
        />
      ) : runners.error && !runners.data ? (
        <ErrorState
          error={runners.error}
          onRetry={() => {
            runners.reload();
            processes.reload();
          }}
        />
      ) : runners.loading && !runners.data ? (
        <Paper variant="outlined" sx={{ p: 3, borderColor: colors.line }}>
          <LoadingState />
        </Paper>
      ) : runnerRows.length === 0 ? (
        <RunnerOnboarding
          onRefresh={() => {
            runners.reload();
            processes.reload();
          }}
        />
      ) : (
        <>
          <Paper
            variant="outlined"
            sx={{ p: 2.5, mb: 2, borderColor: colors.line, borderRadius: 2 }}
          >
            <Box
              sx={{
                display: "grid",
                gridTemplateColumns: { xs: "repeat(2, minmax(0, 1fr))", md: "repeat(4, minmax(0, 1fr))" },
                gap: 2
              }}
            >
              <Stat label="Online" value={`${online}/${runnerRows.length}`} helper="host agents" />
              <Stat label="Specs" value={selectedProcesses.length} helper={t("本机已批准清单")} />
              <Stat label="Running" value={running} helper={t("当前选中 Runner")} />
              <Stat
                label="Last heartbeat"
                value={
                  selectedRunner?.last_seen_at
                    ? formatRelative(selectedRunner.last_seen_at)
                    : "—"
                }
                helper={selectedRunner?.online ? "lease active" : "offline"}
              />
            </Box>
          </Paper>

          <Box
            sx={{
              display: "grid",
              gridTemplateColumns: { xs: "1fr", lg: "320px minmax(0, 1fr)" },
              gap: 2,
              alignItems: "start"
            }}
          >
            <Paper
              variant="outlined"
              sx={{ borderColor: colors.line, borderRadius: 2, overflow: "hidden" }}
            >
              <Stack direction="row" spacing={1} sx={{ px: 2, py: 1.75, alignItems: "baseline", justifyContent: "space-between" }}>
                <Typography variant="h5" sx={{ color: colors.ink }}>
                  Host agents
                </Typography>
                <Typography variant="caption" color="text.secondary" className="mono">
                  {runnerRows.length}
                </Typography>
              </Stack>
              <Divider />
              {runnerRows.map((runner) => {
                const selected = selectedRunner?.runner_id === runner.runner_id;
                const ownProcesses = processRows.filter((process) => process.runner_id === runner.runner_id);
                const ownRunning = ownProcesses.filter((process) => process.actual_state === "running").length;
                return (
                  <Box
                    key={runner.runner_id}
                    role="button"
                    tabIndex={0}
                    onClick={() => setSelectedRunnerID(runner.runner_id)}
                    onKeyDown={(event) => {
                      if (event.key === "Enter" || event.key === " ") {
                        event.preventDefault();
                        setSelectedRunnerID(runner.runner_id);
                      }
                    }}
                    aria-pressed={selected}
                    sx={{
                      display: "block",
                      width: "100%",
                      border: 0,
                      borderBottom: `1px solid ${colors.lineSoft}`,
                      borderLeft: `2px solid ${selected ? colors.primary : "transparent"}`,
                      backgroundColor: selected ? colors.primarySoft : "transparent",
                      px: 2,
                      py: 1.5,
                      cursor: "pointer",
                      "&:hover": { backgroundColor: selected ? colors.primarySoft : colors.surfaceHover },
                      "&:focus-visible": { outline: `2px solid ${colors.primary}`, outlineOffset: -2 }
                    }}
                  >
                    <Stack direction="row" spacing={1} sx={{ alignItems: "center", justifyContent: "space-between" }}>
                      <Box sx={{ minWidth: 0 }}>
                        <Typography variant="body2" sx={{ fontWeight: 600, color: colors.ink }} noWrap>
                          {runner.hostname || runner.runner_id}
                        </Typography>
                        <Typography variant="caption" className="mono" color="text.secondary" noWrap>
                          {runner.runner_id}
                        </Typography>
                      </Box>
                      <StatusBadge status={runner.online ? "online" : "offline"} size="small" />
                    </Stack>
                    <Stack direction="row" spacing={1.5} sx={{ mt: 0.75, alignItems: "center" }}>
                      <Typography variant="caption" color="text.secondary">
                        {ownRunning}/{ownProcesses.length} running
                      </Typography>
                      <Typography variant="caption" color="text.secondary">
                        {runner.version || "—"}
                      </Typography>
                      <Typography variant="caption" color="text.secondary">
                        {runner.last_seen_at ? formatRelative(runner.last_seen_at) : "—"}
                      </Typography>
                    </Stack>
                  </Box>
                );
              })}
            </Paper>

            {selectedRunner ? (
              <Stack spacing={2}>
                <Paper variant="outlined" sx={{ p: 2.5, borderColor: colors.line, borderRadius: 2 }}>
                  <Stack
                    direction={{ xs: "column", sm: "row" }}
                    spacing={2}
                    sx={{ alignItems: { xs: "flex-start", sm: "center" }, justifyContent: "space-between" }}
                  >
                    <Box sx={{ minWidth: 0 }}>
                      <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: "center", flexWrap: "wrap" }}>
                        <Typography variant="h3" component="h2" sx={{ fontSize: 24, color: colors.ink }}>
                          {selectedRunner.hostname || selectedRunner.runner_id}
                        </Typography>
                        <StatusBadge status={selectedRunner.online ? "online" : "offline"} />
                      </Stack>
                      <Typography variant="caption" className="mono" color="text.secondary" component="div" sx={{ mt: 0.5 }}>
                        {selectedRunner.runner_id}
                      </Typography>
                    </Box>
                    <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: "wrap" }}>
                      <Chip size="small" label={`v${selectedRunner.version || "?"}`} />
                      {selectedRunner.capabilities
                        ? Object.entries(selectedRunner.capabilities).map(([key, value]) => (
                            <Chip key={key} size="small" variant="outlined" label={`${key}=${value}`} />
                          ))
                        : null}
                      <Chip
                        size="small"
                        variant="outlined"
                        label={selectedRunner.online ? "heartbeat active" : "offline"}
                      />
                    </Stack>
                  </Stack>
                  <Divider sx={{ my: 2 }} />
                  <Box
                    sx={{
                      display: "grid",
                      gridTemplateColumns: { xs: "1fr 1fr", md: "repeat(4, minmax(0, 1fr))" },
                      gap: 2
                    }}
                  >
                    <Stat label="Running" value={running} helper={`${selectedProcesses.length} specs`} />
                    <Stat
                      label="Last seen"
                      value={selectedRunner.last_seen_at ? formatRelative(selectedRunner.last_seen_at) : "—"}
                      helper={selectedRunner.last_seen_at ? formatDate(selectedRunner.last_seen_at) : undefined}
                    />
                    <Stat
                      label="Lease"
                      value={selectedRunner.lease_expires_at ? formatRelative(selectedRunner.lease_expires_at) : "—"}
                      helper="runner heartbeat lease"
                    />
                    <Stat
                      label="Registered"
                      value={selectedRunner.registered_at ? formatRelative(selectedRunner.registered_at) : "—"}
                      helper="host agent"
                    />
                  </Box>
                </Paper>

                <Paper variant="outlined" sx={{ borderColor: colors.line, borderRadius: 2, overflow: "hidden" }}>
                  <Stack
                    direction="row"
                    spacing={1}
                    sx={{ px: 2.5, py: 1.75, alignItems: "baseline", justifyContent: "space-between" }}
                  >
                    <Box>
                      <Typography variant="h5" sx={{ color: colors.ink }}>
                        Workload
                      </Typography>
                      <Typography variant="caption" color="text.secondary">
                        {t("本机已批准 specs；命令与 cwd 不离开宿主机。")}</Typography>
                    </Box>
                    <Chip size="small" label={`${selectedProcesses.length} specs`} />
                  </Stack>
                  <Divider />
                  {processes.error && !processes.data ? (
                    <Box sx={{ p: 2 }}>
                      <ErrorState error={processes.error} onRetry={processes.reload} />
                    </Box>
                  ) : processes.loading && !processes.data ? (
                    <LoadingState />
                  ) : selectedProcesses.length === 0 ? (
                    <EmptyState
                      icon={<ArticleOutlined />}
                      title={t("没有已批准 specs")}
                      description={t("在宿主机 runner.yaml 中声明 specs，Runner 注册后这里会出现对应的 App / Runtime / Process。")}
                    />
                  ) : (
                    <Stack divider={<Divider />} spacing={0}>
                      {selectedProcesses.map((process) => {
                        const isRunning =
                          process.actual_state === "running" || process.actual_state === "starting";
                        const actionName = isRunning ? "stop" : "start";
                        const key = `${process.runner_id}:${process.name}:${actionName}`;
                        const linked =
                          process.kind === "app"
                            ? linkedByProcess.get(`${process.runner_id}:${process.name}`)
                            : undefined;
                        const linkedApp =
                          linked?.app ??
                          (process.kind === "app" && process.app_id
                            ? appByID.get(process.app_id)
                            : undefined);
                        const appConnected = Boolean(linked);
                        const connectionCount = linkedApp?.websocket_connections ?? 0;
                        return (
                          <Box key={`${process.runner_id}:${process.name}`} sx={{ px: 2.5, py: 1.75 }}>
                            <Stack
                              direction={{ xs: "column", md: "row" }}
                              spacing={1.5}
                              sx={{ alignItems: { md: "center" }, justifyContent: "space-between" }}
                            >
                              <Box sx={{ minWidth: 0 }}>
                                <Stack direction="row" spacing={0.75} useFlexGap sx={{ alignItems: "center", flexWrap: "wrap" }}>
                                  <Typography variant="body2" className="mono" sx={{ color: colors.ink, fontWeight: 600 }}>
                                    {process.name}
                                  </Typography>
                                  <Chip
                                    size="small"
                                    variant="outlined"
                                    label={
                                      process.kind === "app"
                                        ? "App"
                                        : process.kind === "runtime"
                                          ? "Runtime"
                                          : "Process"
                                    }
                                  />
                                  {linkedApp ? (
                                    <>
                                      <Chip size="small" variant="outlined" label={`app ${linkedApp.name}`} />
                                      <Chip
                                        size="small"
                                        variant="outlined"
                                        color={appConnected ? "success" : "warning"}
                                        label={appConnected ? t("App 已连接") : t("App 未连接")}
                                      />
                                    </>
                                  ) : process.kind === "app" ? (
                                    <Chip
                                      size="small"
                                      variant="outlined"
                                      color="warning"
                                      label={t("未绑定 App")}
                                    />
                                  ) : null}
                                  {connectionCount > 1 ? (
                                    <Chip
                                      size="small"
                                      variant="outlined"
                                      color="warning"
                                      label={t("{0} 个连接", [connectionCount])}
                                    />
                                  ) : null}
                                  {process.runtime_name ? (
                                    <Chip
                                      size="small"
                                      component={Link}
                                      to={`/runtimes/${encodeURIComponent(process.runtime_name)}`}
                                      clickable
                                      label={`runtime ${process.runtime_name}`}
                                    />
                                  ) : null}
                                  <ProcessState state={process.actual_state} />
                                </Stack>
                                <Stack direction="row" spacing={1.5} useFlexGap sx={{ mt: 0.5, alignItems: "center", flexWrap: "wrap" }}>
                                  <Typography variant="caption" color="text.secondary">
                                    {t("期望")}{" "}{process.desired_state === "running" ? t("运行") : t("停止")}
                                  </Typography>
                                  <Typography variant="caption" className="mono" color="text.secondary">
                                    PID {process.pid || "—"}
                                  </Typography>
                                  <Typography variant="caption" color="text.secondary">
                                    {process.started_at
                                      ? t("已运行 {0}", [formatDuration(process.started_at, process.stopped_at)])
                                      : t("未启动")}
                                  </Typography>
                                  <Tooltip title={process.spec_hash || "no spec hash"}>
                                    <Typography variant="caption" className="mono" color="text.secondary">
                                      spec {process.spec_hash ? shortId(process.spec_hash, 8) : "—"}
                                    </Typography>
                                  </Tooltip>
                                </Stack>
                                {process.kind === "app" && !linkedApp ? (
                                  <Typography variant="caption" color="warning.main" component="div" sx={{ mt: 0.5 }}>
                                    {t("未检测到 .levier.json；请先初始化 App，或将该 spec 改为 kind: process。")}
                                  </Typography>
                                ) : null}
                                {process.last_error ? (
                                  <Typography
                                    variant="caption"
                                    color={process.actual_state === "blocked" ? "warning.main" : "error"}
                                    component="div"
                                    sx={{ mt: 0.5 }}
                                  >
                                    {process.last_error}
                                  </Typography>
                                ) : null}
                              </Box>
                              <Stack direction="row" spacing={0.75} sx={{ alignItems: "center" }}>
                                <Button
                                  size="small"
                                  variant="outlined"
                                  color={isRunning ? "error" : "primary"}
                                  startIcon={isRunning ? <Stop /> : <PlayArrow />}
                                  disabled={busy === key}
                                  sx={{ whiteSpace: "nowrap" }}
                                  onClick={() => void action(process, actionName)}
                                >
                                  {busy === key ? t("处理中…") : isRunning ? t("停止") : t("启动")}
                                </Button>
                                <Tooltip title={t("查看 stdout/stderr")}>
                                  <IconButton
                                    size="small"
                                    aria-label={t("查看日志：{0}", [process.name])}
                                    onClick={() => setLogTarget(process)}
                                  >
                                    <ArticleOutlined fontSize="small" />
                                  </IconButton>
                                </Tooltip>
                              </Stack>
                            </Stack>
                          </Box>
                        );
                      })}
                    </Stack>
                  )}
                </Paper>

                <Box
                  sx={{
                    display: "grid",
                    gridTemplateColumns: { xs: "1fr", md: "repeat(2, minmax(0, 1fr))" },
                    gap: 2
                  }}
                >
                  <Paper variant="outlined" sx={{ p: 2.5, borderColor: colors.line, borderRadius: 2 }}>
                    <Typography variant="h5" sx={{ color: colors.ink }}>
                      Local approval
                    </Typography>
                    <Typography variant="caption" color="text.secondary" component="div">
                      {t("Runtime 的“应用并重启”必须在本机批准；Console 不能直接让 Runner 执行新代码。")}</Typography>
                    <Box
                      component="pre"
                      sx={{
                        m: 0,
                        mt: 1.5,
                        p: 1.25,
                        border: `1px solid ${colors.line}`,
                        borderRadius: 1.5,
                        backgroundColor: colors.surfaceSunken,
                        fontFamily: (theme) => theme.fonts.mono,
                        fontSize: 11,
                        lineHeight: 1.6,
                        overflowX: "auto"
                      }}
                    >
                      levier runner approve &lt;revision_id&gt; --config runner.yaml
                    </Box>
                    <Button
                      component={Link}
                      to="/runtimes"
                      size="small"
                      variant="text"
                      sx={{ mt: 1, px: 0 }}
                    >
                      {t("打开 Runtime workspace")}</Button>
                  </Paper>

                  <Paper variant="outlined" sx={{ p: 2.5, borderColor: colors.line, borderRadius: 2 }}>
                    <Typography variant="h5" sx={{ color: colors.ink }}>
                      Sandbox
                    </Typography>
                    <Typography variant="caption" color="text.secondary" component="div">
                      {t("Runtime revision 的“测试”会作为一次性任务派发给 Runner：静态 Python 检查或离线\n                      Docker 沙箱；不会执行任意宿主路径。")}</Typography>
                    <Stack direction="row" spacing={0.75} useFlexGap sx={{ mt: 1.5, flexWrap: "wrap" }}>
                      <Chip size="small" label="static check" />
                      <Chip size="small" variant="outlined" label="docker sandbox" />
                      <Chip size="small" variant="outlined" label="offline / read-only" />
                    </Stack>
                    <Typography variant="caption" color="text.secondary" component="div" sx={{ mt: 1.25 }}>
                      {t("从 Runtime workspace 的版本列表打开“测试”即可提交任务。")}</Typography>
                  </Paper>
                </Box>
              </Stack>
            ) : null}
          </Box>
        </>
      )}

      <RunnerLogsDialog
        open={Boolean(logTarget)}
        runnerID={logTarget?.runner_id ?? ""}
        name={logTarget?.name ?? ""}
        onClose={() => setLogTarget(null)}
      />

      <Snackbar
        open={Boolean(toast)}
        autoHideDuration={5000}
        onClose={() => setToast(null)}
        anchorOrigin={{ vertical: "bottom", horizontal: "center" }}
      >
        <Alert severity={toast?.severity ?? "info"} variant="filled" onClose={() => setToast(null)}>
          {toast?.message}
        </Alert>
      </Snackbar>

      <Dialog open={setupOpen} onClose={() => setSetupOpen(false)} maxWidth="md" fullWidth>
        <DialogTitle>{t("生成 runner.yaml")}</DialogTitle>
        <DialogContent dividers>
          <RunnerSetupPanel />
        </DialogContent>
      </Dialog>
    </Box>
  );
}
