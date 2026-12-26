import { useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import {
  AppsOutlined,
  AutorenewOutlined,
  BlockOutlined,
  CheckCircleOutlined,
  DeleteOutlineOutlined,
  KeyOutlined,
  LinkOutlined,
  NetworkCheckOutlined,
  Refresh as RefreshIcon,
  Search as SearchIcon,
  TerminalOutlined
} from "@mui/icons-material";
import {
  Alert,
  Avatar,
  Box,
  Button,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Divider,
  FormControl,
  InputAdornment,
  MenuItem,
  Paper,
  Select,
  Snackbar,
  Stack,
  Tab,
  Tabs,
  TextField,
  Typography
} from "@mui/material";

import { deleteJSON, getJSON, postJSON, putJSON } from "../api/client";
import type {
  AdminAppBindingListResponse,
  AdminDaemonListResponse,
  AdminRunnerListResponse,
  AppInitTask,
  AppListResponse,
  AppView,
  ProbeResponse,
  RunnerView
} from "../api/types";
import { EmptyState, ErrorState, LoadingState, StaleNotice } from "../components/AsyncState";
import CopyButton from "../components/CopyButton";
import PageHeader from "../components/PageHeader";
import ProbeDialog from "../components/ProbeDialog";
import StatusBadge from "../components/StatusBadge";
import { useApi } from "../hooks/useApi";
import { usePersistedState } from "../hooks/usePersistedState";
import { formatDate, shortId } from "../lib/format";
import { colors } from "../theme";
import { t } from "../i18n";


type Toast = { severity: "success" | "error" | "warning"; message: string };

function AppAvatar({ name, size = 34 }: { name: string; size?: number }) {
  return (
    <Avatar
      sx={{
        width: size,
        height: size,
        fontSize: size * 0.36,
        fontWeight: 600,
        backgroundColor: colors.primarySoft,
        color: colors.primary,
        flexShrink: 0
      }}
    >
      {name.slice(0, 1).toUpperCase()}
    </Avatar>
  );
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <Box sx={{ minWidth: 0 }}>
      <Typography variant="overline" color="text.secondary" component="div" sx={{ fontSize: 9.5 }}>
        {label}
      </Typography>
      <Typography variant="body2" component="div" sx={{ mt: 0.35, wordBreak: "break-word" }}>
        {children}
      </Typography>
    </Box>
  );
}

function CredentialsDialog({
  open,
  credentials,
  onClose
}: {
  open: boolean;
  credentials: { app: AppView; apiKey: string } | null;
  onClose: () => void;
}) {
  const [revealed, setRevealed] = useState(false);

  useEffect(() => {
    if (!open) {
      setRevealed(false);
    }
  }, [open]);

  const download = () => {
    if (!credentials) {
      return;
    }
    const payload = JSON.stringify(
      {
        credential_version: 1,
        app_id: credentials.app.app_id,
        app_name: credentials.app.name,
        api_key: credentials.apiKey
      },
      null,
      2
    );
    const blob = new Blob([payload], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    const link = document.createElement("a");
    link.href = url;
    link.download = `${credentials.app.name}.credentials.json`;
    link.click();
    URL.revokeObjectURL(url);
  };

  return (
    <Dialog open={open} onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>{t("App credentials · 只显示一次")}</DialogTitle>
      <DialogContent dividers>
        {credentials ? (
          <Stack spacing={2}>
            <Alert severity="warning">
              {t("API key 只保存哈希，关闭后无法再次查看。请写入 App 项目的 credentials 文件或 secret 管理。")}</Alert>
            <Box>
              <Typography variant="overline" color="text.secondary" sx={{ fontSize: 9.5 }}>
                App ID
              </Typography>
              <Stack direction="row" spacing={0.75} sx={{ alignItems: "center", mt: 0.35 }}>
                <Typography variant="body2" className="mono" sx={{ wordBreak: "break-all" }}>
                  {credentials.app.app_id}
                </Typography>
                <CopyButton value={credentials.app.app_id} label={t("复制 App ID")} />
              </Stack>
            </Box>
            <Box>
              <Typography variant="overline" color="text.secondary" sx={{ fontSize: 9.5 }}>
                API key
              </Typography>
              <Paper
                variant="outlined"
                sx={{
                  mt: 0.5,
                  p: 1.25,
                  borderColor: colors.line,
                  backgroundColor: colors.surfaceSunken
                }}
              >
                <Stack direction="row" spacing={1} sx={{ alignItems: "center" }}>
                  <Typography
                    variant="body2"
                    className="mono"
                    sx={{ flexGrow: 1, wordBreak: "break-all", fontSize: 12 }}
                  >
                    {revealed ? credentials.apiKey : "•".repeat(Math.min(36, credentials.apiKey.length))}
                  </Typography>
                  <Button size="small" variant="text" onClick={() => setRevealed((value) => !value)}>
                    {revealed ? t("隐藏") : t("显示")}
                  </Button>
                  <CopyButton value={credentials.apiKey} label={t("复制 API key")} />
                </Stack>
              </Paper>
            </Box>
            <Typography variant="caption" color="text.secondary">
              {t("把 credentials 文件放到 App 项目根目录，或在 `app.py` 里显式传入凭据。控制面不会再次返回明文 key。")}</Typography>
          </Stack>
        ) : null}
      </DialogContent>
      <DialogActions>
        <Button onClick={download} startIcon={<KeyOutlined />}>
          {t("下载 credentials")}</Button>
        <Button variant="contained" onClick={onClose}>
          {t("我已保存")}</Button>
      </DialogActions>
    </Dialog>
  );
}

type ConnectState = "idle" | "waiting" | "found" | "connected" | "error";
type ConnectMode = "cli" | "runner";

function ConnectAppDialog({
  open,
  onClose,
  onConnected,
  runners
}: {
  open: boolean;
  onClose: () => void;
  onConnected: (app: AppView) => void;
  runners: RunnerView[];
}) {
  const [mode, setMode] = useState<ConnectMode>("cli");
  const [name, setName] = useState("");
  const [runtime, setRuntime] = useState("");
  const [mcpRefs, setMcpRefs] = useState("");
  const [runnerID, setRunnerID] = useState("");
  const [projectDir, setProjectDir] = useState("");
  const [state, setState] = useState<ConnectState>("idle");
  const [message, setMessage] = useState<string | null>(null);
  const [task, setTask] = useState<AppInitTask | null>(null);
  const [taskError, setTaskError] = useState<string | null>(null);
  const [taskBusy, setTaskBusy] = useState(false);
  const timerRef = useRef<number | undefined>(undefined);
  const taskTimerRef = useRef<number | undefined>(undefined);
  const openRef = useRef(open);
  const trimmedName = name.trim();
  const waiting = state === "waiting" || state === "found";
  const onlineRunners = runners.filter((runner) => runner.online);
  const taskRunning = task?.status === "queued" || task?.status === "running";
  const runnerLabel = (runner: RunnerView) =>
    runner.hostname && runner.hostname !== runner.runner_id
      ? `${runner.hostname} · ${runner.runner_id}`
      : runner.runner_id;

  const command = [
    "levier init",
    `--name ${trimmedName || "my-app"}`,
    runtime.trim() ? `--runtime ${runtime.trim()}` : "",
    mcpRefs.trim() ? `--mcp-ref ${mcpRefs.trim()}` : ""
  ]
    .filter(Boolean)
    .join(" ");

  const stop = () => {
    if (timerRef.current !== undefined) {
      window.clearInterval(timerRef.current);
      timerRef.current = undefined;
    }
    if (taskTimerRef.current !== undefined) {
      window.clearInterval(taskTimerRef.current);
      taskTimerRef.current = undefined;
    }
  };

  const check = async () => {
    if (!trimmedName) {
      return;
    }
    try {
      const result = await getJSON<AppListResponse>("/admin/apps");
      if (!openRef.current) {
        return;
      }
      const app = result.apps.find((candidate) => candidate.name === trimmedName);
      if (!app) {
        setState("waiting");
        setMessage(t("还没有找到这个 App；请确认项目已经启动。"));
        return;
      }
      if (app.status !== "active") {
        stop();
        setState("error");
        setMessage(t("App 已存在但处于禁用状态；请先在注册表中启用。"));
        return;
      }
      if ((app.websocket_connections ?? 0) > 0) {
        stop();
        setState("connected");
        setMessage(t("App 已连接。"));
        onConnected(app);
        return;
      }
      setState("found");
      setMessage(t("身份已创建，等待 App 进程连接…"));
    } catch (error) {
      setState("error");
      setMessage(error instanceof Error ? error.message : t("读取 App 列表失败"));
    }
  };

  const startWaiting = () => {
    if (!trimmedName) {
      setState("error");
      setMessage(t("请输入 App 名称。"));
      return;
    }
    stop();
    setState("waiting");
    setMessage(t("正在等待 App 出现并连接…"));
    void check();
    timerRef.current = window.setInterval(() => void check(), 2000);
  };

  const loadTask = async (taskID: string) => {
    try {
      const next = await getJSON<AppInitTask>(
        `/admin/app-init-tasks/${encodeURIComponent(taskID)}`
      );
      if (!openRef.current) {
        return;
      }
      setTask(next);
      if (next.status === "completed" || next.status === "failed") {
        if (taskTimerRef.current !== undefined) {
          window.clearInterval(taskTimerRef.current);
          taskTimerRef.current = undefined;
        }
      }
    } catch (error) {
      setTaskError(error instanceof Error ? error.message : t("读取初始化任务失败"));
    }
  };

  const initOnRunner = async () => {
    if (!trimmedName || !runnerID || !projectDir.trim()) {
      setTaskError(t("请填写 App 名称、Runner 和项目目录。"));
      return;
    }
    stop();
    setTaskBusy(true);
    setTaskError(null);
    setTask(null);
    setState("idle");
    setMessage(null);
    try {
      const created = await postJSON<AppInitTask>("/admin/app-init-tasks", {
        runner_id: runnerID,
        app_name: trimmedName,
        project_dir: projectDir.trim(),
        runtime_name: runtime.trim(),
        mcp_refs: mcpRefs.trim()
      });
      setTask(created);
      if (taskTimerRef.current !== undefined) {
        window.clearInterval(taskTimerRef.current);
      }
      void loadTask(created.task_id);
      taskTimerRef.current = window.setInterval(() => void loadTask(created.task_id), 1200);
    } catch (error) {
      setTaskError(error instanceof Error ? error.message : t("创建初始化任务失败"));
    } finally {
      setTaskBusy(false);
    }
  };

  useEffect(() => {
    openRef.current = open;
    if (!open) {
      stop();
      setMode("cli");
      setState("idle");
      setMessage(null);
      setName("");
      setRuntime("");
      setMcpRefs("");
      setRunnerID("");
      setProjectDir("");
      setTask(null);
      setTaskError(null);
      setTaskBusy(false);
    }
    return () => stop();
  }, [open]);

  useEffect(() => {
    if (open && !runnerID && onlineRunners.length > 0) {
      setRunnerID(onlineRunners[0].runner_id);
    }
  }, [open, runnerID, onlineRunners]);

  return (
    <Dialog open={open} onClose={onClose} maxWidth="md" fullWidth>
      <DialogTitle>{t("接入 App")}</DialogTitle>
      <DialogContent dividers>
        <Stack spacing={2}>
          <Tabs
            value={mode}
            onChange={(_, value: ConnectMode) => {
              if (waiting || taskRunning) {
                return;
              }
              setMode(value);
              setTask(null);
              setTaskError(null);
              setState("idle");
              setMessage(null);
            }}
            aria-label={t("App 接入方式")}
            sx={{ borderBottom: 1, borderColor: "divider" }}
          >
            <Tab value="cli" label={t("CLI 交接")} />
            <Tab
              value="runner"
              label={t("Runner 初始化")}
            />
          </Tabs>

          {mode === "cli" ? (
            <>
              <Alert severity="info">
                {t("在 App 项目根目录执行下面的命令。它会创建/复用控制面身份、写 credentials 和")}{" "}
                <span className="mono">.levier.json</span>{t("，但不会生成")}{" "}
                <span className="mono">app.py</span> {t("或 venv。Console 会等待 App 建立 WebSocket 后完成接入。")}{" "}
                {t("本机栈执行过 levier up 后，CLI 会从 0600 profile 读取 Admin token，无需手动查找。")}</Alert>
              <TextField
                autoFocus
                fullWidth
                label={t("App 名称")}
                value={name}
                onChange={(event) => setName(event.target.value)}
                disabled={waiting}
                helperText={t("与 levier init --name 一致；用于在 registry 中匹配。")}
              />
              <Stack direction={{ xs: "column", sm: "row" }} spacing={2}>
                <TextField
                  fullWidth
                  label={t("默认 Runtime（可选）")}
                  placeholder="echo1"
                  value={runtime}
                  onChange={(event) => setRuntime(event.target.value)}
                  disabled={waiting}
                  helperText={t("写入 .levier.json；不是服务端 binding。")}
                />
                <TextField
                  fullWidth
                  label={t("MCP refs（可选）")}
                  placeholder="github,filesystem"
                  value={mcpRefs}
                  onChange={(event) => setMcpRefs(event.target.value)}
                  disabled={waiting}
                  helperText={t("逗号分隔。")}
                />
              </Stack>
              <Box
                component="pre"
                sx={{
                  m: 0,
                  p: 1.5,
                  border: `1px solid ${colors.line}`,
                  borderRadius: 1.5,
                  backgroundColor: colors.surfaceSunken,
                  fontFamily: (theme) => theme.fonts.mono,
                  fontSize: 11.5,
                  lineHeight: 1.7,
                  overflowX: "auto"
                }}
              >
                {command}
              </Box>
              {message ? (
                <Alert severity={state === "connected" ? "success" : state === "error" ? "error" : "info"}>
                  {message}
                </Alert>
              ) : null}
            </>
          ) : (
            <>
              <Alert severity="info">
                {t("Runner 只会在项目目录写")}{" "}<span className="mono">.levier.json</span>,{" "}
                <span className="mono">.levier/credentials.json</span> {t("和")}{" "}
                <span className="mono">.levier/.gitignore</span>{t("。它不会写")}{" "}
                <span className="mono">app.py</span>{t("、requirements 或 venv；项目目录必须已存在，且 Runner 可访问。")}</Alert>
              {onlineRunners.length === 0 ? (
                <Alert severity="warning">
                  {t("没有在线的 Runner。请先在 Runners 页启动一个 Runner，再使用这种方式。")}</Alert>
              ) : null}
              <FormControl fullWidth size="small">
                <Typography variant="overline" color="text.secondary" component="div" sx={{ fontSize: 9.5, mb: 0.5 }}>
                  Runner
                </Typography>
                <Select
                  value={runnerID}
                  onChange={(event) => setRunnerID(String(event.target.value))}
                  disabled={taskRunning}
                  displayEmpty
                  aria-label="Runner"
                  renderValue={(value) => {
                    const runner = runners.find((candidate) => candidate.runner_id === value);
                    return runner ? (
                      <span className="mono">
                        {runnerLabel(runner)} · {runner.online ? "online" : "offline"}
                      </span>
                    ) : (
                      <Typography variant="body2" color="text.secondary">
                        {t("选择 Runner")}</Typography>
                    );
                  }}
                >
                  {runners.map((runner) => (
                    <MenuItem key={runner.runner_id} value={runner.runner_id}>
                      {runnerLabel(runner)} · {runner.online ? "online" : "offline"}
                    </MenuItem>
                  ))}
                </Select>
              </FormControl>
              <TextField
                autoFocus
                fullWidth
                label={t("项目目录")}
                placeholder={t("D:\\\\Workspace\\\\my-app 或 /home/me/my-app")}
                value={projectDir}
                onChange={(event) => setProjectDir(event.target.value)}
                disabled={taskRunning}
                helperText={t("必须是已存在的宿主目录；Runner 会直接在该目录初始化。")}
              />
              <TextField
                fullWidth
                label={t("App 名称")}
                value={name}
                onChange={(event) => setName(event.target.value)}
                disabled={taskRunning}
                helperText={t("必须是新的 App 名称；已有 App 不会静默覆盖。")}
              />
              <Stack direction={{ xs: "column", sm: "row" }} spacing={2}>
                <TextField
                  fullWidth
                  label={t("默认 Runtime（可选）")}
                  placeholder="echo1"
                  value={runtime}
                  onChange={(event) => setRuntime(event.target.value)}
                  disabled={taskRunning}
                />
                <TextField
                  fullWidth
                  label={t("MCP refs（可选）")}
                  placeholder="github,filesystem"
                  value={mcpRefs}
                  onChange={(event) => setMcpRefs(event.target.value)}
                  disabled={taskRunning}
                />
              </Stack>
              {taskError ? <Alert severity="error">{taskError}</Alert> : null}
              {task ? (
                <Alert
                  severity={
                    task.status === "completed"
                      ? "success"
                      : task.status === "failed"
                        ? "error"
                        : "info"
                  }
                >
                  <Typography variant="body2" component="div">
                    {task.status === "queued"
                      ? t("任务已排队，等待 Runner 领取…")
                      : task.status === "running"
                        ? t("Runner 已领取任务，正在写 credentials 和 .levier.json…")
                        : task.status === "completed"
                          ? t("Runner 已完成初始化。")
                          : t("Runner 初始化失败。")}
                  </Typography>
                  {task.status === "completed" ? (
                    <Stack spacing={0.5} sx={{ mt: 1 }}>
                      <Typography variant="caption" className="mono">
                        credentials: {task.credentials_path}
                      </Typography>
                      <Typography variant="caption" className="mono">
                        project config: {task.project_config_path}
                      </Typography>
                      <Typography variant="caption">
                        {t("Runner 没有写 app.py；请在项目目录中放入 app.py，然后运行 levier dev。")}</Typography>
                    </Stack>
                  ) : null}
                  {task.error ? (
                    <Typography variant="caption" component="div" sx={{ mt: 0.5 }}>
                      {task.error}
                    </Typography>
                  ) : null}
                </Alert>
              ) : null}
              {message ? (
                <Alert severity={state === "connected" ? "success" : state === "error" ? "error" : "info"}>
                  {message}
                </Alert>
              ) : null}
            </>
          )}
        </Stack>
      </DialogContent>
      <DialogActions>
        {mode === "cli" ? (
          <Button
            size="small"
            variant="outlined"
            startIcon={<TerminalOutlined />}
            disabled={!trimmedName}
            onClick={() => void navigator.clipboard.writeText(command)}
          >
            {t("复制命令")}</Button>
        ) : null}
        <Button size="small" variant="outlined" onClick={onClose}>
          {t("关闭")}</Button>
        {mode === "cli" ? (
          <Button
            size="small"
            variant="contained"
            disabled={!trimmedName || waiting}
            onClick={startWaiting}
          >
            {waiting ? t("等待连接…") : t("我已运行，开始等待")}
          </Button>
        ) : (
          <>
            {task?.status === "completed" ? (
              <Button
                size="small"
                variant="contained"
                disabled={!trimmedName || waiting}
                onClick={startWaiting}
              >
                {waiting ? t("等待连接…") : t("等待 App 连接")}
              </Button>
            ) : (
              <Button
                size="small"
                variant="contained"
                disabled={!trimmedName || !runnerID || !projectDir.trim() || taskBusy || taskRunning}
                onClick={() => void initOnRunner()}
              >
                {taskRunning ? t("初始化中…") : t("在 Runner 上初始化")}
              </Button>
            )}
          </>
        )}
      </DialogActions>
    </Dialog>
  );
}

export default function AppsPage() {
  const [search, setSearch] = usePersistedState("apps.search", "");
  const [selectedAppID, setSelectedAppID] = usePersistedState("apps.selectedAppID", "");
  const [savingApp, setSavingApp] = useState("");
  const [actingApp, setActingApp] = useState("");
  const [toast, setToast] = useState<Toast | null>(null);
  const [probeOpen, setProbeOpen] = useState(false);
  const [probingApp, setProbingApp] = useState<AppView | null>(null);
  const [probeLoading, setProbeLoading] = useState(false);
  const [probeError, setProbeError] = useState<string | null>(null);
  const [probeResult, setProbeResult] = useState<ProbeResponse | null>(null);
  const [connectOpen, setConnectOpen] = useState(false);
  const [credentials, setCredentials] = useState<{ app: AppView; apiKey: string } | null>(null);

  const apps = useApi<AppListResponse>((signal) => getJSON("/admin/apps", signal), [], {
    intervalMs: 15000
  });
  const bindings = useApi<AdminAppBindingListResponse>(
    (signal) => getJSON("/admin/app-bindings", signal),
    [],
    { intervalMs: 15000 }
  );
  const daemons = useApi<AdminDaemonListResponse>((signal) => getJSON("/admin/daemons", signal), [], {
    intervalMs: 15000
  });
  const runners = useApi<AdminRunnerListResponse>(
    (signal) => getJSON("/admin/runners", signal),
    [],
    { intervalMs: 5000 }
  );

  const allApps = apps.data?.apps ?? [];
  const bindingRows = bindings.data?.bindings ?? [];
  const bindingByApp = new Map(bindingRows.map((binding) => [binding.app_id, binding]));
  const runtimeOptions = Array.from(
    new Set([
      ...(daemons.data?.daemons ?? []).map((daemon) => daemon.runtime_name).filter(Boolean),
      ...bindingRows.map((binding) => binding.runtime_name)
    ])
  ).sort();

  const needle = search.trim().toLowerCase();
  const filtered = needle
    ? allApps.filter((app) =>
        [app.name, app.app_id, app.tenant_id].some((value) => value.toLowerCase().includes(needle))
      )
    : allApps;
  const selectedApp =
    filtered.find((app) => app.app_id === selectedAppID) ?? filtered[0] ?? allApps[0] ?? null;

  useEffect(() => {
    if (allApps.length === 0) {
      return;
    }
    if (!selectedAppID || !allApps.some((app) => app.app_id === selectedAppID)) {
      setSelectedAppID(allApps[0].app_id);
    }
  }, [allApps, selectedAppID, setSelectedAppID]);

  const saveBinding = async (appID: string, runtimeName: string) => {
    setSavingApp(appID);
    try {
      if (runtimeName === "") {
        await deleteJSON(`/admin/apps/${encodeURIComponent(appID)}/binding`);
        setToast({ severity: "success", message: t("已清除默认 Runtime") });
      } else {
        const saved = await putJSON<{ warning?: string }>(
          `/admin/apps/${encodeURIComponent(appID)}/binding`,
          { runtime_name: runtimeName }
        );
        setToast({
          severity: saved.warning ? "warning" : "success",
          message: saved.warning ?? t("已绑定默认 Runtime：{0}", [runtimeName])
        });
      }
      bindings.reload();
    } catch (error) {
      setToast({
        severity: "error",
        message: error instanceof Error ? error.message : t("保存默认 Runtime 失败")
      });
    } finally {
      setSavingApp("");
    }
  };

  const rotateKey = async (app: AppView) => {
    if (!window.confirm(t("轮换 {0} 的 API key？旧 key 会立即失效。", [app.name]))) {
      return;
    }
    setActingApp(app.app_id);
    try {
      const rotated = await postJSON<{ api_key: string }>(
        `/admin/apps/${encodeURIComponent(app.app_id)}/rotate-key`
      );
      setCredentials({ app, apiKey: rotated.api_key });
      apps.reload();
    } catch (error) {
      setToast({
        severity: "error",
        message: error instanceof Error ? error.message : t("轮换 API key 失败")
      });
    } finally {
      setActingApp("");
    }
  };

  const toggleStatus = async (app: AppView) => {
    const next = app.status === "active" ? "disabled" : "active";
    setActingApp(app.app_id);
    try {
      await putJSON(`/admin/apps/${encodeURIComponent(app.app_id)}/status`, { status: next });
      apps.reload();
      setToast({
        severity: "success",
        message: next === "disabled" ? t("已禁用 {0}", [app.name]) : t("已启用 {0}", [app.name])
      });
    } catch (error) {
      setToast({
        severity: "error",
        message: error instanceof Error ? error.message : t("更新 App 状态失败")
      });
    } finally {
      setActingApp("");
    }
  };

  const deleteApp = async (app: AppView) => {
    if (!window.confirm(t("删除 App {0}？没有 Run 历史的 App 可以直接删除。", [app.name]))) {
      return;
    }
    setActingApp(app.app_id);
    try {
      await deleteJSON(`/admin/apps/${encodeURIComponent(app.app_id)}`);
      apps.reload();
      bindings.reload();
      setSelectedAppID("");
      setToast({ severity: "success", message: t("已删除 {0}", [app.name]) });
    } catch (error) {
      setToast({
        severity: "error",
        message: error instanceof Error ? error.message : t("删除 App 失败")
      });
    } finally {
      setActingApp("");
    }
  };

  const checkConnection = async (app: AppView) => {
    setProbingApp(app);
    setProbeOpen(true);
    setProbeLoading(true);
    setProbeError(null);
    setProbeResult(null);
    try {
      const result = await postJSON<ProbeResponse>("/admin/probes", { app_id: app.app_id });
      setProbeResult(result);
    } catch (error) {
      setProbeError(error instanceof Error ? error.message : t("检查连接失败"));
    } finally {
      setProbeLoading(false);
    }
  };

  const refresh = () => {
    apps.reload();
    bindings.reload();
    daemons.reload();
    runners.reload();
  };

  return (
    <Box>
      <PageHeader
        eyebrow="Registry"
        title="Apps"
        description={t("App 是宿主机上的工具服务。这里管理已接入 App 的凭据、默认 Runtime 和生命周期；新 App 通过 levier init 或 Runner 初始化接入。")}
        actions={
          <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: "wrap" }}>
            <Button
              variant="contained"
              size="small"
              startIcon={<LinkOutlined />}
              onClick={() => setConnectOpen(true)}
            >
              {t("接入 App")}</Button>
            <Button variant="outlined" size="small" startIcon={<RefreshIcon />} onClick={refresh}>
              {t("刷新")}</Button>
          </Stack>
        }
      />

      {apps.data ? <StaleNotice error={apps.error} onRetry={apps.reload} /> : null}
      {bindings.data ? <StaleNotice error={bindings.error} onRetry={bindings.reload} /> : null}

      {apps.error && !apps.data ? (
        <ErrorState error={apps.error} onRetry={apps.reload} />
      ) : apps.loading && !apps.data ? (
        <Paper variant="outlined" sx={{ p: 3, borderColor: colors.line }}>
          <LoadingState />
        </Paper>
      ) : allApps.length === 0 ? (
        <EmptyState
          icon={<AppsOutlined />}
          title={t("还没有 App")}
          description={t("在 App 项目目录执行 levier init 后，App 会出现在这里；Console 负责等待连接、Probe 和路由管理。")}
          action={
            <Button
              variant="contained"
              size="small"
              startIcon={<LinkOutlined />}
              onClick={() => setConnectOpen(true)}
            >
              {t("接入 App")}</Button>
          }
        />
      ) : (
        <Box
          sx={{
            display: "grid",
            gridTemplateColumns: { xs: "1fr", lg: "340px minmax(0, 1fr)" },
            gap: 2,
            alignItems: "start"
          }}
        >
          <Paper
            variant="outlined"
            sx={{ borderColor: colors.line, borderRadius: 2, overflow: "hidden" }}
          >
            <Stack spacing={1.5} sx={{ p: 2 }}>
              <Stack direction="row" spacing={1} sx={{ alignItems: "baseline", justifyContent: "space-between" }}>
                <Typography variant="h5" sx={{ color: colors.ink }}>
                  App registry
                </Typography>
                <Typography variant="caption" color="text.secondary" className="mono">
                  {filtered.length} / {allApps.length}
                </Typography>
              </Stack>
              <TextField
                value={search}
                onChange={(event) => setSearch(event.target.value)}
                placeholder={t("搜索名称、ID 或租户")}
                fullWidth
                slotProps={{
                  input: {
                    startAdornment: (
                      <InputAdornment position="start">
                        <SearchIcon fontSize="small" />
                      </InputAdornment>
                    )
                  }
                }}
              />
            </Stack>
            <Divider />
            <Box sx={{ maxHeight: { xs: 320, lg: 620 }, overflowY: "auto" }}>
              {filtered.length === 0 ? (
                <EmptyState
                  icon={<SearchIcon />}
                  title={t("没有匹配的 App")}
                  description={t("换一个名称、App ID 或租户关键字。")}
                  action={
                    <Button variant="outlined" size="small" onClick={() => setSearch("")}>
                      {t("清除搜索")}</Button>
                  }
                />
              ) : (
                filtered.map((app) => {
                  const selected = selectedApp?.app_id === app.app_id;
                  const binding = bindingByApp.get(app.app_id);
                  return (
                    <Box
                      key={app.app_id}
                      role="button"
                      tabIndex={0}
                      onClick={() => setSelectedAppID(app.app_id)}
                      onKeyDown={(event) => {
                        if (event.key === "Enter" || event.key === " ") {
                          event.preventDefault();
                          setSelectedAppID(app.app_id);
                        }
                      }}
                      aria-pressed={selected}
                      sx={{
                        display: "block",
                        width: "100%",
                        textAlign: "left",
                        border: 0,
                        borderBottom: `1px solid ${colors.lineSoft}`,
                        borderLeft: `2px solid ${selected ? colors.primary : "transparent"}`,
                        backgroundColor: selected ? colors.primarySoft : "transparent",
                        px: 2,
                        py: 1.25,
                        cursor: "pointer",
                        font: "inherit",
                        color: "inherit",
                        transition: "background-color 160ms ease",
                        "&:hover": { backgroundColor: selected ? colors.primarySoft : colors.surfaceHover },
                        "&:focus-visible": { outline: `2px solid ${colors.primary}`, outlineOffset: -2 }
                      }}
                    >
                      <Stack direction="row" spacing={1.25} sx={{ alignItems: "center" }}>
                        <AppAvatar name={app.name} size={30} />
                        <Box sx={{ flexGrow: 1, minWidth: 0 }}>
                          <Typography
                            variant="body2"
                            component="div"
                            noWrap
                            sx={{ fontWeight: 600, color: colors.ink }}
                          >
                            {app.name}
                          </Typography>
                          <Typography variant="caption" component="div" className="mono" color="text.secondary" noWrap>
                            {shortId(app.app_id, 20)}
                          </Typography>
                        </Box>
                        <StatusBadge status={app.status} size="small" />
                      </Stack>
                      <Stack direction="row" spacing={1.5} sx={{ mt: 0.75, pl: 5.25, alignItems: "center" }}>
                        <Typography variant="caption" color="text.secondary">
                          {binding ? t("默认 {0}", [binding.runtime_name]) : t("未绑定 Runtime")}
                        </Typography>
                        <Typography variant="caption" color="text.secondary">
                          {app.websocket_connections ? t("在线 {0}", [app.websocket_connections]) : t("未连接")}
                        </Typography>
                      </Stack>
                    </Box>
                  );
                })
              )}
            </Box>
          </Paper>

          {selectedApp ? (
            <Stack spacing={2}>
              <Paper
                variant="outlined"
                sx={{ p: 2.5, borderColor: colors.line, borderRadius: 2 }}
              >
                <Stack
                  direction={{ xs: "column", sm: "row" }}
                  spacing={2}
                  sx={{ alignItems: { xs: "flex-start", sm: "center" }, justifyContent: "space-between" }}
                >
                  <Stack direction="row" spacing={1.5} sx={{ alignItems: "center", minWidth: 0 }}>
                    <AppAvatar name={selectedApp.name} size={42} />
                    <Box sx={{ minWidth: 0 }}>
                      <Stack direction="row" spacing={1} sx={{ alignItems: "center", flexWrap: "wrap" }}>
                        <Typography variant="h3" component="h2" sx={{ fontSize: 24, color: colors.ink }}>
                          {selectedApp.name}
                        </Typography>
                        <StatusBadge status={selectedApp.status} />
                      </Stack>
                      <Stack direction="row" spacing={0.5} sx={{ alignItems: "center", mt: 0.5 }}>
                        <Typography variant="caption" className="mono" color="text.secondary">
                          {selectedApp.app_id}
                        </Typography>
                        <CopyButton value={selectedApp.app_id} label={t("复制 App ID")} />
                      </Stack>
                    </Box>
                  </Stack>
                  <Stack direction="row" spacing={0.75} useFlexGap sx={{ flexWrap: "wrap" }}>
                    <Button
                      size="small"
                      variant="outlined"
                      startIcon={<NetworkCheckOutlined />}
                      aria-label={t("检查连接：{0}", [selectedApp.name])}
                      disabled={probeLoading && probingApp?.app_id === selectedApp.app_id}
                      onClick={() => void checkConnection(selectedApp)}
                    >
                      {t("检查连接")}</Button>
                    <Button
                      size="small"
                      variant="outlined"
                      startIcon={<AutorenewOutlined />}
                      aria-label={t("轮换 {0} 的 API key", [selectedApp.name])}
                      disabled={actingApp === selectedApp.app_id}
                      onClick={() => void rotateKey(selectedApp)}
                    >
                      {t("轮换 key")}</Button>
                  </Stack>
                </Stack>

                <Divider sx={{ my: 2 }} />

                <Box
                  sx={{
                    display: "grid",
                    gridTemplateColumns: { xs: "1fr 1fr", md: "repeat(3, minmax(0, 1fr))" },
                    gap: 2
                  }}
                >
                  <Fact label="Tenant">{selectedApp.tenant_id}</Fact>
                  <Fact label="Created">{formatDate(selectedApp.created_at)}</Fact>
                  <Fact label="WebSocket">
                    {selectedApp.websocket_connections ? t("在线 {0}", [selectedApp.websocket_connections]) : t("未连接")}
                  </Fact>
                  {(selectedApp.websocket_connections ?? 0) > 1 ? (
                    <Chip
                      size="small"
                      variant="outlined"
                      color="warning"
                      label={t("重复连接：{0}", [selectedApp.websocket_connections ?? 0])}
                    />
                  ) : null}
                  {selectedApp.connections?.length ? (
                    <Stack
                      direction="row"
                      spacing={0.5}
                      sx={{ gridColumn: "1 / -1", alignItems: "center", flexWrap: "wrap" }}
                    >
                      <Typography variant="caption" color="text.secondary">
                        {t("连接来源：{0}", [
                          selectedApp.connections
                            .map((connection) =>
                              connection.runner_id && connection.spec_name
                                ? `${connection.runner_id}/${connection.spec_name}`
                                : t("手工启动")
                            )
                            .join(" · ")
                        ])}
                      </Typography>
                    </Stack>
                  ) : null}
                </Box>
              </Paper>

              <Paper
                variant="outlined"
                sx={{ p: 2.5, borderColor: colors.line, borderRadius: 2 }}
              >
                <Stack direction="row" spacing={1} sx={{ alignItems: "baseline", justifyContent: "space-between" }}>
                  <Box>
                    <Typography variant="h5" sx={{ color: colors.ink }}>
                      Default runtime
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      {t("未显式指定 runtime_name 时，Run 会使用这个绑定；候选路由在 Pairs 中管理。")}</Typography>
                  </Box>
                  <Chip size="small" label="fallback" />
                </Stack>
                <Stack direction={{ xs: "column", sm: "row" }} spacing={1.5} sx={{ mt: 1.5, alignItems: { sm: "center" } }}>
                  <FormControl size="small" sx={{ minWidth: 260, maxWidth: 360 }}>
                    <Select
                      value={bindingByApp.get(selectedApp.app_id)?.runtime_name ?? ""}
                      displayEmpty
                      disabled={!bindings.data || savingApp === selectedApp.app_id}
                      onChange={(event) => void saveBinding(selectedApp.app_id, String(event.target.value))}
                      renderValue={(value) =>
                        savingApp === selectedApp.app_id ? (
                          <Typography variant="body2" color="text.secondary">
                            {t("保存中…")}</Typography>
                        ) : value ? (
                          <span className="mono">{String(value)}</span>
                        ) : (
                          <Typography variant="body2" color="text.secondary">
                            {t("未绑定")}</Typography>
                        )
                      }
                      aria-label={t("{0} 默认 Runtime", [selectedApp.name])}
                    >
                      <MenuItem value="">
                        <em>{t("未绑定")}</em>
                      </MenuItem>
                      {runtimeOptions.map((runtime) => (
                        <MenuItem key={runtime} value={runtime}>
                          {runtime}
                        </MenuItem>
                      ))}
                    </Select>
                  </FormControl>
                  {bindings.error ? (
                    <Typography variant="caption" color="error">
                      {t("默认 Runtime 绑定不可用；请确认控制面已升级。")}</Typography>
                  ) : null}
                </Stack>
              </Paper>

              <Paper
                variant="outlined"
                sx={{ p: 2.5, borderColor: colors.line, borderRadius: 2 }}
              >
                <Stack direction="row" spacing={1} sx={{ alignItems: "baseline", justifyContent: "space-between" }}>
                  <Box>
                    <Typography variant="h5" sx={{ color: colors.ink }}>
                      Credentials
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      {t("API key 只在创建或轮换时返回一次；控制面只保存哈希。")}</Typography>
                  </Box>
                  <Chip size="small" label="write-only" />
                </Stack>
                <TextRow label="App ID" value={selectedApp.app_id} copyLabel={t("复制 App ID")} />
                <Typography variant="caption" color="text.secondary" sx={{ display: "block", mt: 1.5 }}>
                  {t("App 进程使用 credentials 文件里的")}{" "}<span className="mono">app_id</span> {t("和")}{" "}
                  <span className="mono">api_key</span> {t("连接控制面。已有项目请保留现有 credentials 文件；\n                  如果 key 丢失，用")}{" "}
                  <span className="mono">levier app init --name {selectedApp.name} --rotate --yes</span>{" "}
                  {t("重新签发。")}</Typography>
              </Paper>

              <Paper
                variant="outlined"
                sx={{ p: 2.5, borderColor: colors.line, borderRadius: 2 }}
              >
                <Stack direction="row" spacing={1} sx={{ alignItems: "baseline", justifyContent: "space-between" }}>
                  <Box>
                    <Typography variant="h5" sx={{ color: colors.ink }}>
                      Lifecycle
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      {t("禁用后 App 不能再认证；删除仅适用于没有 Run 历史的 App。")}</Typography>
                  </Box>
                </Stack>
                <Stack direction="row" spacing={1} useFlexGap sx={{ mt: 1.5, flexWrap: "wrap" }}>
                  <Button
                    size="small"
                    variant="outlined"
                    startIcon={
                      selectedApp.status === "active" ? <BlockOutlined /> : <CheckCircleOutlined />
                    }
                    disabled={actingApp === selectedApp.app_id}
                    onClick={() => void toggleStatus(selectedApp)}
                  >
                    {selectedApp.status === "active" ? t("禁用") : t("启用")}
                  </Button>
                  <Button
                    size="small"
                    variant="text"
                    color="error"
                    startIcon={<DeleteOutlineOutlined />}
                    disabled={actingApp === selectedApp.app_id}
                    onClick={() => void deleteApp(selectedApp)}
                    aria-label={t("删除 App {0}", [selectedApp.name])}
                  >
                    {t("删除 App")}</Button>
                </Stack>
              </Paper>
            </Stack>
          ) : null}
        </Box>
      )}

      <ConnectAppDialog
        open={connectOpen}
        onClose={() => setConnectOpen(false)}
        runners={runners.data?.runners ?? []}
        onConnected={(app) => {
          setConnectOpen(false);
          setSelectedAppID(app.app_id);
          apps.reload();
          bindings.reload();
          setToast({ severity: "success", message: t("已接入 {0}", [app.name]) });
        }}
      />

      <CredentialsDialog
        open={Boolean(credentials)}
        credentials={credentials}
        onClose={() => setCredentials(null)}
      />

      <ProbeDialog
        open={probeOpen}
        title={probingApp ? t("连接检查：{0}", [probingApp.name]) : t("连接检查")}
        loading={probeLoading}
        error={probeError}
        result={probeResult}
        onClose={() => setProbeOpen(false)}
      />

      <Snackbar
        open={Boolean(toast)}
        autoHideDuration={4000}
        onClose={() => setToast(null)}
        anchorOrigin={{ vertical: "bottom", horizontal: "center" }}
      >
        <Alert severity={toast?.severity ?? "info"} variant="filled" onClose={() => setToast(null)}>
          {toast?.message}
        </Alert>
      </Snackbar>
    </Box>
  );
}

function TextRow({ label, value, copyLabel }: { label: string; value: string; copyLabel: string }) {
  return (
    <Stack direction="row" spacing={0.75} sx={{ alignItems: "center", mt: 1.25 }}>
      <Typography variant="caption" color="text.secondary" sx={{ minWidth: 56 }}>
        {label}
      </Typography>
      <Typography variant="body2" className="mono" sx={{ wordBreak: "break-all", fontSize: 12 }}>
        {value}
      </Typography>
      <CopyButton value={value} label={copyLabel} />
    </Stack>
  );
}
