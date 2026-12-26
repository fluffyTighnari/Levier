import { useEffect, useMemo, useState } from "react";
import { Link as RouterLink } from "react-router-dom";
import {
  AddOutlined,
  DeleteOutlineOutlined,
  EditOutlined,
  HubOutlined,
  LinkRounded,
  NetworkCheckOutlined,
  PlayArrowOutlined,
  Refresh as RefreshIcon,
  RocketLaunchOutlined
} from "@mui/icons-material";
import {
  Alert,
  Box,
  Button,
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
  InputLabel,
  MenuItem,
  Paper,
  Select,
  Snackbar,
  Stack,
  Switch,
  TextField,
  Tooltip,
  Typography
} from "@mui/material";

import { ApiError, deleteJSON, getJSON, postJSON, putJSON } from "../api/client";
import type {
  AdminAppBindingListResponse,
  AdminDaemonListResponse,
  AdminRuntimeListResponse,
  AdminRuntimePair,
  AdminRuntimePairListResponse,
  AppListResponse,
  ProbeResponse
} from "../api/types";
import { EmptyState, ErrorState, LoadingState, StaleNotice } from "../components/AsyncState";
import DataTable, { type Column } from "../components/DataTable";
import PageHeader from "../components/PageHeader";
import PairGraph, { type RuntimeGraphNode } from "../components/PairGraph";
import PairLaunchDialog from "../components/PairLaunchDialog";
import Panel from "../components/Panel";
import ProbeDialog from "../components/ProbeDialog";
import { useApi } from "../hooks/useApi";
import { usePersistedState } from "../hooks/usePersistedState";
import { formatRelative } from "../lib/format";
import { colors } from "../theme";
import { t } from "../i18n";


type Toast = { severity: "success" | "warning" | "error"; message: string };

function LegendLine({ color, dashed, width = 2 }: { color: string; dashed?: boolean; width?: number }) {
  return (
    <Box
      aria-hidden="true"
      sx={{
        width: 24,
        borderTop: `${width}px ${dashed ? "dashed" : "solid"} ${color}`,
        borderRadius: 1
      }}
    />
  );
}

function RouteInspector({
  pair,
  runtime,
  isDefault,
  appName,
  runtimeCount,
  routeCount,
  defaultCount,
  enabledBusy,
  onToggle,
  onEdit,
  onDelete,
  onProbe,
  onLaunch,
  onTest
}: {
  pair: AdminRuntimePair | null;
  runtime: RuntimeGraphNode | null;
  isDefault: boolean;
  appName: string;
  runtimeCount: number;
  routeCount: number;
  defaultCount: number;
  enabledBusy: boolean;
  onToggle: (enabled: boolean) => void;
  onEdit: () => void;
  onDelete: () => void;
  onProbe: () => void;
  onLaunch: () => void;
  onTest: () => void;
}) {
  return (
    <Paper
      variant="outlined"
      sx={{
        borderColor: colors.line,
        borderRadius: 2,
        overflow: "hidden",
        position: { lg: "sticky" },
        top: { lg: 112 }
      }}
    >
      <Box sx={{ px: 2.25, py: 1.7, borderBottom: `1px solid ${colors.line}`, backgroundColor: colors.surface }}>
        <Typography variant="overline" sx={{ color: colors.primary, fontSize: 9, letterSpacing: "0.12em" }}>
          Connection inspector
        </Typography>
        <Typography variant="h5" sx={{ color: colors.ink, fontSize: 13.5, mt: 0.2 }}>
          {pair ? t("路由详情") : t("绘制连接")}
        </Typography>
      </Box>

      {pair ? (
        <Stack spacing={2} sx={{ p: 2.25 }}>
          <Box>
            <Stack direction="row" spacing={0.75} useFlexGap sx={{ alignItems: "center", flexWrap: "wrap" }}>
              <Typography variant="body2" sx={{ fontWeight: 600, color: colors.ink }}>
                {pair.app_name}
              </Typography>
              <LinkRounded sx={{ fontSize: 14, color: colors.disabled }} />
              <Typography variant="body2" className="mono" sx={{ fontWeight: 600, color: colors.ink }}>
                {pair.runtime_name}
              </Typography>
            </Stack>
            <Stack direction="row" spacing={0.5} useFlexGap sx={{ mt: 0.75, flexWrap: "wrap" }}>
              <Chip size="small" label={t("权重 {0}", [pair.weight])} />
              {isDefault ? <Chip size="small" color="primary" label={t("默认绑定")} /> : null}
              <Chip
                size="small"
                color={pair.enabled ? "success" : "default"}
                variant={pair.enabled ? "filled" : "outlined"}
                label={pair.enabled ? t("启用中") : t("已停用")}
              />
            </Stack>
          </Box>

          <Box sx={{ p: 1.25, borderRadius: 1.5, backgroundColor: colors.surfaceSunken }}>
            <Stack direction="row" spacing={1} sx={{ alignItems: "center", justifyContent: "space-between" }}>
              <Box>
                <Typography variant="caption" color="text.secondary">
                  {t("Runtime 健康")}</Typography>
                <Typography variant="body2" sx={{ color: colors.ink, fontWeight: 600 }}>
                  {runtime?.healthy ? t("{0} 个实例在线", [runtime.healthy]) : t("离线 / 无可用实例")}
                </Typography>
              </Box>
              <Box
                aria-hidden="true"
                sx={{
                  width: 7,
                  height: 7,
                  borderRadius: "50%",
                  backgroundColor: runtime?.healthy ? colors.success : colors.disabled
                }}
              />
            </Stack>
          </Box>

          <FormControlLabel
            control={
              <Switch
                size="small"
                checked={pair.enabled}
                disabled={enabledBusy}
                onChange={(event) => onToggle(event.target.checked)}
                slotProps={{ input: { "aria-label": t("启用该候选路由") } }}
              />
            }
            label={<Typography variant="body2">{t("启用该候选路由")}</Typography>}
          />

          <Divider />

          <Box sx={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 1 }}>
            <Button size="small" variant="contained" startIcon={<RocketLaunchOutlined />} onClick={onLaunch}>
              {t("启动")}</Button>
            <Button size="small" variant="outlined" startIcon={<NetworkCheckOutlined />} onClick={onProbe}>
              {t("检查")}</Button>
            <Button size="small" variant="outlined" startIcon={<PlayArrowOutlined />} onClick={onTest}>
              {t("测试")}</Button>
            <Button size="small" variant="outlined" startIcon={<EditOutlined />} onClick={onEdit}>
              {t("编辑权重")}</Button>
          </Box>
          <Button size="small" color="error" variant="text" startIcon={<DeleteOutlineOutlined />} onClick={onDelete}>
            {t("删除这条路由")}</Button>
          <Typography variant="caption" color="text.secondary">
            {t("更新时间")}{" "}{formatRelative(pair.updated_at)}
          </Typography>
        </Stack>
      ) : (
        <Stack spacing={1.75} sx={{ p: 2.25 }}>
          <Typography variant="body2" color="text.secondary">
            {t("点击目标 Runtime 即可建立候选路由；也可以拖动 App 右侧的圆点。")}</Typography>

          <Box sx={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 1 }}>
            {([
              ["App", appName],
              ["Runtimes", runtimeCount],
              ["Routes", routeCount],
              ["Defaults", defaultCount]
            ] as Array<[string, string | number]>).map(([label, value]) => (
              <Box
                key={String(label)}
                sx={{ px: 1.1, py: 0.85, border: `1px solid ${colors.line}`, borderRadius: 1.25, minWidth: 0 }}
              >
                <Typography variant="caption" color="text.secondary">
                  {label}
                </Typography>
                <Typography
                  component="div"
                  noWrap
                  sx={{
                    fontFamily: (theme) => theme.fonts.display,
                    fontSize: typeof value === "number" ? 22 : 15,
                    fontWeight: 500,
                    lineHeight: 1.3,
                    color: colors.ink
                  }}
                >
                  {value}
                </Typography>
              </Box>
            ))}
          </Box>

          <Divider />

          <Stack spacing={0.75}>
            {[
              ["01", t("选择 App"), t("顶部选择要编辑的 App")],
              ["02", t("选择 Runtime"), t("点击右侧目标 Runtime")],
              ["03", t("自动保存"), t("形成候选权重为 1 的路由")]
            ].map(([index, title, detail]) => (
              <Stack key={index} direction="row" spacing={1} sx={{ alignItems: "baseline" }}>
                <Typography
                  className="mono"
                  sx={{ fontSize: 9.5, color: colors.primary, fontWeight: 600, width: 16 }}
                >
                  {index}
                </Typography>
                <Typography variant="caption" sx={{ color: colors.ink, fontWeight: 600 }}>
                  {title}
                </Typography>
                <Typography variant="caption" color="text.secondary" noWrap>
                  {detail}
                </Typography>
              </Stack>
            ))}
          </Stack>

          <Box sx={{ px: 1.1, py: 0.75, borderRadius: 1.25, backgroundColor: colors.primarySoft }}>
            <Typography variant="caption" sx={{ color: colors.primaryDark }}>
              {t("默认绑定在 Apps 页面维护；图例见连接图底部。")}</Typography>
          </Box>
        </Stack>
      )}
    </Paper>
  );
}

export default function PairsPage() {
  const apps = useApi<AppListResponse>((signal) => getJSON("/admin/apps", signal), [], {
    intervalMs: 15000
  });
  const runtimes = useApi<AdminRuntimeListResponse>(
    (signal) => getJSON("/admin/runtimes", signal),
    [],
    { intervalMs: 15000 }
  );
  const pairs = useApi<AdminRuntimePairListResponse>(
    (signal) => getJSON("/admin/pairs", signal),
    [],
    { intervalMs: 10000 }
  );
  const daemons = useApi<AdminDaemonListResponse>((signal) => getJSON("/admin/daemons", signal), [], {
    intervalMs: 10000
  });
  const bindings = useApi<AdminAppBindingListResponse>(
    (signal) => getJSON("/admin/app-bindings", signal),
    [],
    { intervalMs: 15000 }
  );

  const [addOpen, setAddOpen] = useState(false);
  const [addApp, setAddApp] = useState("");
  const [addRuntime, setAddRuntime] = useState("");
  const [addWeight, setAddWeight] = useState("1");
  const [addError, setAddError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [busyPair, setBusyPair] = useState("");
  const [probeOpen, setProbeOpen] = useState(false);
  const [probePair, setProbePair] = useState<AdminRuntimePair | null>(null);
  const [probeLoading, setProbeLoading] = useState(false);
  const [probeError, setProbeError] = useState<string | null>(null);
  const [probeResult, setProbeResult] = useState<ProbeResponse | null>(null);
  const [runPair, setRunPair] = useState<AdminRuntimePair | null>(null);
  const [runInput, setRunInput] = useState("pair connectivity test");
  const [runID, setRunID] = useState("");
  const [runStatus, setRunStatus] = useState("");
  const [runRuntime, setRunRuntime] = useState("");
  const [runViaRoute, setRunViaRoute] = useState(false);
  const [runError, setRunError] = useState<string | null>(null);
  const [runBusy, setRunBusy] = useState(false);
  const [editPair, setEditPair] = useState<AdminRuntimePair | null>(null);
  const [editWeight, setEditWeight] = useState("1");
  const [editEnabled, setEditEnabled] = useState(true);
  const [editError, setEditError] = useState<string | null>(null);
  const [editSaving, setEditSaving] = useState(false);
  const [launchPair, setLaunchPair] = useState<AdminRuntimePair | null>(null);
  const [selectedAppID, setSelectedAppID] = usePersistedState("pairs.selectedAppID", "");
  const [selectedPairID, setSelectedPairID] = usePersistedState<string | null>(
    "pairs.selectedPairID",
    null,
    (value): value is string | null => value === null || typeof value === "string"
  );
  const [toast, setToast] = useState<Toast | null>(null);

  const appList = apps.data?.apps ?? [];
  const runtimeList = runtimes.data?.runtimes ?? [];
  const pairList = pairs.data?.pairs ?? [];
  const bindingRows = bindings.data?.bindings ?? [];
  const daemonRows = daemons.data?.daemons ?? [];
  const bindingByApp = useMemo(
    () => new Map(bindingRows.map((binding) => [binding.app_id, binding.runtime_name])),
    [bindingRows]
  );
  const pairCountByApp = useMemo(() => {
    const counts = new Map<string, number>();
    for (const pair of pairList) {
      counts.set(pair.app_id, (counts.get(pair.app_id) ?? 0) + 1);
    }
    return counts;
  }, [pairList]);
  const effectiveAppID = appList.some((app) => app.app_id === selectedAppID)
    ? selectedAppID
    : appList[0]?.app_id ?? "";
  const selectedApp = appList.find((app) => app.app_id === effectiveAppID) ?? null;
  const appPairs = selectedApp ? pairList.filter((pair) => pair.app_id === selectedApp.app_id) : [];
  const appDefaultRuntime = selectedApp ? bindingByApp.get(selectedApp.app_id) : undefined;
  const pairByKey = new Map(pairList.map((pair) => [`${pair.app_id}|${pair.runtime_name}`, pair]));
  const healthyByRuntime = new Map<string, number>();
  for (const daemon of daemonRows) {
    if (daemon.healthy) {
      healthyByRuntime.set(daemon.runtime_name, (healthyByRuntime.get(daemon.runtime_name) ?? 0) + 1);
    }
  }
  const runtimeNodes = useMemo<RuntimeGraphNode[]>(() => {
    const nodes = new Map<string, RuntimeGraphNode>();
    const ensure = (name: string) => {
      if (!nodes.has(name)) {
        nodes.set(name, {
          runtime_name: name,
          healthy: 0,
          connected: 0,
          capacity: 0,
          used: 0
        });
      }
      return nodes.get(name)!;
    };
    for (const runtime of runtimeList) {
      ensure(runtime.runtime_name).runtime = runtime;
    }
    for (const pair of pairList) {
      ensure(pair.runtime_name);
    }
    for (const binding of bindingRows) {
      ensure(binding.runtime_name);
    }
    for (const daemon of daemonRows) {
      const node = ensure(daemon.runtime_name);
      node.connected += 1;
      if (daemon.healthy) {
        node.healthy += 1;
      }
      node.capacity += daemon.max_concurrent_runs;
      node.used += daemon.running;
    }
    return Array.from(nodes.values()).sort((left, right) => {
      if (left.runtime && !right.runtime) return -1;
      if (!left.runtime && right.runtime) return 1;
      return left.runtime_name.localeCompare(right.runtime_name);
    });
  }, [bindingRows, daemonRows, pairList, runtimeList]);
  const selectedPair = appPairs.find((pair) => pair.pair_id === selectedPairID) ?? null;
  const runPairApp = runPair
    ? appList.find((app) => app.app_id === runPair.app_id) ?? null
    : null;
  const runAppOnline = Boolean(runPairApp && (runPairApp.websocket_connections ?? 0) > 0);
  const selectedRuntime = selectedPair
    ? runtimeNodes.find((node) => node.runtime_name === selectedPair.runtime_name) ?? null
    : null;
  const notConfigured = pairs.error instanceof ApiError && pairs.error.status === 501;

  useEffect(() => {
    if (!runID) {
      return;
    }
    let cancelled = false;
    const terminal = new Set(["completed", "failed", "cancelled", "timeout"]);
    const poll = async () => {
      try {
        const detail = await getJSON<{ status: string; runtime_name?: string }>(
          `/api/v1/runs/${encodeURIComponent(runID)}`
        );
        if (cancelled) {
          return;
        }
        setRunStatus(detail.status);
        if (detail.runtime_name) {
          setRunRuntime(detail.runtime_name);
        }
        if (terminal.has(detail.status)) {
          setRunBusy(false);
        }
      } catch (error) {
        if (!cancelled) {
          setRunError(error instanceof Error ? error.message : t("读取 Run 状态失败"));
          setRunBusy(false);
        }
      }
    };
    void poll();
    const timer = window.setInterval(() => void poll(), 1000);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
    };
  }, [runID]);

  const refreshAll = () => {
    apps.reload();
    runtimes.reload();
    pairs.reload();
    daemons.reload();
    bindings.reload();
  };

  const startPairRun = async () => {
    if (!runPair) {
      return;
    }
    setRunBusy(true);
    setRunError(null);
    setRunStatus("");
    setRunID("");
    setRunRuntime("");
    try {
      if (!runAppOnline) {
        throw new Error(t("App 当前没有在线连接；请先启动 App 再测试，否则本地工具无法调用。"));
      }
      const preflight = await postJSON<ProbeResponse>(
        `/admin/pairs/${encodeURIComponent(runPair.pair_id)}/probe`
      );
      if (!preflight.ok) {
        const failed = preflight.checks
          .filter((check) => !check.ok)
          .map((check) => `${check.name}${check.detail ? `: ${check.detail}` : ""}`)
          .join("; ");
        throw new Error(`${t("Pair 连接检查未通过")}${failed ? `: ${failed}` : ""}`);
      }
      const payload: Record<string, unknown> = {
        app_id: runPair.app_id,
        input: [{ role: "user", content: runInput.trim() || "pair connectivity test" }],
        timeouts: { run_ms: 30000, tool_ms: 5000 }
      };
      if (!runViaRoute) {
        payload.runtime_name = runPair.runtime_name;
      }
      const created = await postJSON<{ run_id: string; status: string }>("/api/v1/runs", payload);
      setRunID(created.run_id);
      setRunStatus(created.status);
    } catch (error) {
      setRunError(error instanceof Error ? error.message : t("提交测试 Run 失败"));
      setRunBusy(false);
    }
  };

  const openTestRun = (pair: AdminRuntimePair) => {
    setRunPair(pair);
    setRunInput("pair connectivity test");
    setRunID("");
    setRunStatus("");
    setRunRuntime("");
    setRunViaRoute(false);
    setRunError(null);
    setRunBusy(false);
  };

  const openEdit = (pair: AdminRuntimePair) => {
    setEditPair(pair);
    setEditWeight(String(pair.weight));
    setEditEnabled(pair.enabled);
    setEditError(null);
  };

  const saveEdit = async () => {
    if (!editPair) {
      return;
    }
    setEditSaving(true);
    setEditError(null);
    try {
      await putJSON<AdminRuntimePair>(`/admin/pairs/${encodeURIComponent(editPair.pair_id)}`, {
        weight: Math.max(1, Number(editWeight) || 1),
        enabled: editEnabled
      });
      setEditPair(null);
      pairs.reload();
      setToast({ severity: "success", message: t("路由权重已更新") });
    } catch (error) {
      setEditError(error instanceof Error ? error.message : t("保存 pair 失败"));
    } finally {
      setEditSaving(false);
    }
  };

  const setPairEnabled = async (pair: AdminRuntimePair, enabled: boolean) => {
    setBusyPair(pair.pair_id);
    try {
      await putJSON<AdminRuntimePair>(`/admin/pairs/${encodeURIComponent(pair.pair_id)}`, { enabled });
      pairs.reload();
    } catch (error) {
      setToast({ severity: "error", message: error instanceof Error ? error.message : t("更新 pair 状态失败") });
    } finally {
      setBusyPair("");
    }
  };

  const addPair = async () => {
    if (!addApp || !addRuntime) {
      setAddError(t("请选择 App 和 Runtime。"));
      return;
    }
    setSaving(true);
    setAddError(null);
    try {
      const created = await postJSON<AdminRuntimePair>("/admin/pairs", {
        app_id: addApp,
        runtime_name: addRuntime,
        weight: Math.max(1, Number(addWeight) || 1)
      });
      setAddOpen(false);
      setSelectedAppID(created.app_id);
      setSelectedPairID(created.pair_id);
      pairs.reload();
      setToast({ severity: "success", message: t("已添加候选路由") });
    } catch (error) {
      setAddError(error instanceof Error ? error.message : t("添加 pair 失败"));
    } finally {
      setSaving(false);
    }
  };

  const connectPair = async (appID: string, runtimeName: string) => {
    const key = `${appID}|${runtimeName}`;
    const existing = pairByKey.get(key);
    if (existing) {
      setSelectedPairID(existing.pair_id);
      setToast({
        severity: existing.enabled ? "success" : "warning",
        message: existing.enabled ? t("这条路由已存在，已在检查器中选中") : t("这条路由已存在但处于停用状态")
      });
      return;
    }
    setBusyPair(key);
    try {
      const created = await postJSON<AdminRuntimePair>("/admin/pairs", {
        app_id: appID,
        runtime_name: runtimeName,
        weight: 1
      });
      setSelectedPairID(created.pair_id);
      pairs.reload();
      setToast({ severity: "success", message: t("已连接 {0} → {1}", [created.app_name, runtimeName]) });
    } catch (error) {
      setToast({ severity: "error", message: error instanceof Error ? error.message : t("创建 pair 失败") });
    } finally {
      setBusyPair("");
    }
  };

  const removePair = async (pair: AdminRuntimePair) => {
    if (!window.confirm(t("删除 {0} → {1} 的候选路由？", [pair.app_name, pair.runtime_name]))) {
      return;
    }
    setBusyPair(pair.pair_id);
    try {
      await deleteJSON(`/admin/pairs/${encodeURIComponent(pair.pair_id)}`);
      if (selectedPairID === pair.pair_id) {
        setSelectedPairID(null);
      }
      pairs.reload();
      setToast({ severity: "success", message: t("候选路由已删除") });
    } catch (error) {
      setToast({ severity: "error", message: error instanceof Error ? error.message : t("删除 pair 失败") });
    } finally {
      setBusyPair("");
    }
  };

  const probe = async (pair: AdminRuntimePair) => {
    setProbePair(pair);
    setProbeOpen(true);
    setProbeLoading(true);
    setProbeError(null);
    setProbeResult(null);
    try {
      const result = await postJSON<ProbeResponse>(
        `/admin/pairs/${encodeURIComponent(pair.pair_id)}/probe`
      );
      setProbeResult(result);
    } catch (error) {
      setProbeError(error instanceof Error ? error.message : t("Pair 检查失败"));
    } finally {
      setProbeLoading(false);
    }
  };

  const pairColumns: Array<Column<AdminRuntimePair>> = [
    {
      id: "runtime",
      label: "Runtime",
      width: 170,
      render: (pair) => (
        <Stack spacing={0.25}>
          <Typography variant="body2" className="mono">
            {pair.runtime_name}
          </Typography>
          <Typography variant="caption" color="text.secondary">
            {bindingByApp.get(pair.app_id) === pair.runtime_name ? t("默认绑定") : t("候选路由")}
          </Typography>
        </Stack>
      )
    },
    {
      id: "enabled",
      label: t("启用"),
      width: 68,
      render: (pair) => (
        <Switch
          size="small"
          checked={pair.enabled}
          disabled={busyPair === pair.pair_id}
          onChange={(event) => void setPairEnabled(pair, event.target.checked)}
          slotProps={{ input: { "aria-label": t("启用 pair {0} {1}", [pair.app_name, pair.runtime_name]) } }}
        />
      )
    },
    {
      id: "weight",
      label: t("权重"),
      width: 64,
      render: (pair) => <span className="mono">{pair.weight}</span>
    },
    {
      id: "status",
      label: t("在线"),
      width: 96,
      render: (pair) =>
        healthyByRuntime.get(pair.runtime_name) ? (
          <Chip size="small" color="success" label={t("{0} 个实例", [healthyByRuntime.get(pair.runtime_name) ?? 0])} />
        ) : (
          <Chip size="small" variant="outlined" label={t("离线")} />
        )
    },
    {
      id: "updated",
      label: t("更新时间"),
      width: 120,
      hideOnSmall: true,
      render: (pair) => formatRelative(pair.updated_at)
    },
    {
      id: "actions",
      label: t("操作"),
      width: 300,
      render: (pair) => (
        <Stack direction="row" spacing={0.5} useFlexGap sx={{ flexWrap: "wrap" }}>
          <Button size="small" variant="outlined" startIcon={<RocketLaunchOutlined />} onClick={() => setLaunchPair(pair)}>
            {t("启动")}</Button>
          <Button
            size="small"
            variant="text"
            startIcon={<NetworkCheckOutlined />}
            disabled={probeLoading && probePair?.pair_id === pair.pair_id}
            onClick={() => void probe(pair)}
          >
            {t("检查")}</Button>
          <Button size="small" variant="text" startIcon={<PlayArrowOutlined />} onClick={() => openTestRun(pair)}>
            {t("测试")}</Button>
          <Tooltip title={t("编辑权重和启用状态")}>
            <IconButton
              size="small"
              onClick={() => openEdit(pair)}
              aria-label={t("编辑 pair {0} {1}", [pair.app_name, pair.runtime_name])}
            >
              <EditOutlined fontSize="small" />
            </IconButton>
          </Tooltip>
          <Tooltip title={t("删除 pair")}>
            <span>
              <IconButton
                size="small"
                color="error"
                disabled={busyPair === pair.pair_id}
                onClick={() => void removePair(pair)}
                aria-label={t("删除 pair {0} {1}", [pair.app_name, pair.runtime_name])}
              >
                <DeleteOutlineOutlined fontSize="small" />
              </IconButton>
            </span>
          </Tooltip>
        </Stack>
      )
    }
  ];

  return (
    <Box className="page-reveal">
      <PageHeader
        eyebrow="Routing graph"
        title="Pairs"
        description={t("先选择一个 App，再点击目标 Runtime 建立候选路由。实线是默认绑定（fallback），虚线是候选路由；连线上的标签显示权重和状态。")}
        actions={
          <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: "wrap" }}>
            <Button
              variant="contained"
              size="small"
              startIcon={<AddOutlined />}
              onClick={() => {
                setAddApp(effectiveAppID || appList[0]?.app_id || "");
                setAddRuntime(runtimeList[0]?.runtime_name || "");
                setAddWeight("1");
                setAddError(null);
                setAddOpen(true);
              }}
              disabled={appList.length === 0 || runtimeList.length === 0}
            >
              {t("添加 Pair")}</Button>
            <Button size="small" variant="outlined" startIcon={<RefreshIcon />} onClick={refreshAll}>
              {t("刷新")}</Button>
          </Stack>
        }
      />

      {pairs.data ? <StaleNotice error={pairs.error} onRetry={pairs.reload} /> : null}

      <Box
        sx={{
          display: "grid",
          gridTemplateColumns: { xs: "1fr", lg: "minmax(0, 1fr) 300px" },
          gap: 2,
          alignItems: "start",
          mb: 2
        }}
      >
        <Panel
          title={t("连接图")}
          subtitle={t("单个 App 的目标 Runtime 与权重")}
          icon={<HubOutlined />}
          disablePadding
        >
          {notConfigured ? (
            <EmptyState
              icon={<HubOutlined />}
              title={t("Pair 路由未配置")}
              description={t("控制面没有启用 App/Runtime pair 存储。")}
            />
          ) : pairs.loading && !pairs.data ? (
            <LoadingState />
          ) : pairs.error && !pairs.data ? (
            <Box sx={{ p: 2 }}>
              <ErrorState error={pairs.error} onRetry={pairs.reload} />
            </Box>
          ) : appList.length === 0 || runtimeNodes.length === 0 ? (
            <EmptyState
              icon={<HubOutlined />}
              title={t("还没有 App 或 Runtime")}
              description={t("先注册 App 和 Runtime，再在连接图上绘制路由。")}
            />
          ) : (
            <>
              <Box
                sx={{
                  display: "flex",
                  flexWrap: "wrap",
                  gap: 1.25,
                  alignItems: "center",
                  px: 2,
                  py: 1.25,
                  borderBottom: `1px solid ${colors.line}`,
                  backgroundColor: colors.surface
                }}
              >
                <TextField
                  select
                  size="small"
                  label={t("选择 App")}
                  value={effectiveAppID}
                  onChange={(event) => {
                    setSelectedAppID(event.target.value);
                    setSelectedPairID(null);
                  }}
                  sx={{ minWidth: 230, maxWidth: 340 }}
                >
                  {appList.map((app) => (
                    <MenuItem key={app.app_id} value={app.app_id}>
                      {app.name} · {pairCountByApp.get(app.app_id) ?? 0}
                    </MenuItem>
                  ))}
                </TextField>
                {selectedApp ? (
                  <Chip
                    size="small"
                    color={selectedApp.status === "active" ? "success" : "default"}
                    variant="outlined"
                    label={selectedApp.status === "active" ? t("活跃") : t("已禁用")}
                  />
                ) : null}
                <Chip
                  size="small"
                  label={appDefaultRuntime ? t("默认绑定") : t("无默认绑定")}
                  sx={{ backgroundColor: colors.navySoft, color: colors.navy }}
                />
              </Box>
              <Box sx={{ overflowX: "auto" }}>
                {selectedApp ? (
                  <PairGraph
                    app={selectedApp}
                    runtimes={runtimeNodes}
                    pairs={appPairs}
                    defaultRuntime={appDefaultRuntime}
                    selectedPairID={selectedPairID}
                    busyKey={busyPair}
                    onSelectPair={(pair) => setSelectedPairID(pair.pair_id)}
                    onConnect={(runtimeName) => void connectPair(selectedApp.app_id, runtimeName)}
                  />
                ) : null}
              </Box>
              <Stack
                direction="row"
                spacing={2}
                useFlexGap
                sx={{ px: 2, py: 1.1, alignItems: "center", flexWrap: "wrap", backgroundColor: colors.surface }}
              >
                <Stack direction="row" spacing={0.6} sx={{ alignItems: "center" }}>
                  <LegendLine color={colors.navy} />
                  <Typography variant="caption" color="text.secondary">{t("默认绑定")}</Typography>
                </Stack>
                <Stack direction="row" spacing={0.6} sx={{ alignItems: "center" }}>
                  <LegendLine color={colors.primary} dashed />
                  <Typography variant="caption" color="text.secondary">{t("候选路由")}</Typography>
                </Stack>
                <Typography variant="caption" color="text.secondary" sx={{ ml: "auto" }}>
                  {t("拖拽 App 右侧圆点，或点击右侧 Runtime")}</Typography>
              </Stack>
            </>
          )}
        </Panel>

        <RouteInspector
          pair={selectedPair}
          runtime={selectedRuntime}
          isDefault={Boolean(selectedPair && bindingByApp.get(selectedPair.app_id) === selectedPair.runtime_name)}
          appName={selectedApp?.name ?? "—"}
          runtimeCount={runtimeNodes.length}
          routeCount={appPairs.length}
          defaultCount={appDefaultRuntime ? 1 : 0}
          enabledBusy={Boolean(selectedPair && busyPair === selectedPair.pair_id)}
          onToggle={(enabled) => {
            if (selectedPair) {
              void setPairEnabled(selectedPair, enabled);
            }
          }}
          onEdit={() => {
            if (selectedPair) {
              openEdit(selectedPair);
            }
          }}
          onDelete={() => {
            if (selectedPair) {
              void removePair(selectedPair);
            }
          }}
          onProbe={() => {
            if (selectedPair) {
              void probe(selectedPair);
            }
          }}
          onLaunch={() => {
            if (selectedPair) {
              setLaunchPair(selectedPair);
            }
          }}
          onTest={() => {
            if (selectedPair) {
              openTestRun(selectedPair);
            }
          }}
        />
      </Box>

      <Panel
        title={t("候选路由")}
        subtitle={selectedApp ? t("{0} · {1} 个 pair", [selectedApp.name, appPairs.length]) : t("{0} 个 pair", [appPairs.length])}
        icon={<LinkRounded />}
        disablePadding
      >
        {notConfigured ? (
          <EmptyState
            icon={<HubOutlined />}
            title={t("Pair 路由未配置")}
            description={t("控制面没有启用 App/Runtime pair 存储。")}
          />
        ) : pairs.loading && !pairs.data ? (
          <LoadingState />
        ) : pairs.error && !pairs.data ? (
          <Box sx={{ p: 2 }}>
            <ErrorState error={pairs.error} onRetry={pairs.reload} />
          </Box>
        ) : appPairs.length === 0 ? (
          <EmptyState
            icon={<HubOutlined />}
            title={t("还没有候选路由")}
            description={t("在上方连接图中点击目标 Runtime，或使用“添加 Pair”。")}
          />
        ) : (
          <DataTable
            columns={pairColumns}
            rows={appPairs}
            getRowKey={(pair) => pair.pair_id}
            onRowClick={(pair) => setSelectedPairID(pair.pair_id)}
            ariaLabel={t("Pair 列表")}
            minWidth={880}
          />
        )}
      </Panel>

      <Dialog open={addOpen} onClose={() => setAddOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>{t("添加 Pair")}</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ mt: 1 }}>
            <FormControl fullWidth>
              <InputLabel id="pair-app-label">App</InputLabel>
              <Select labelId="pair-app-label" label="App" value={addApp} onChange={(event) => setAddApp(event.target.value)}>
                {appList.map((app) => (
                  <MenuItem key={app.app_id} value={app.app_id}>
                    {app.name}
                  </MenuItem>
                ))}
              </Select>
            </FormControl>
            <FormControl fullWidth>
              <InputLabel id="pair-runtime-label">Runtime</InputLabel>
              <Select
                labelId="pair-runtime-label"
                label="Runtime"
                value={addRuntime}
                onChange={(event) => setAddRuntime(event.target.value)}
              >
                {runtimeList.map((runtime) => (
                  <MenuItem key={runtime.runtime_name} value={runtime.runtime_name}>
                    {runtime.runtime_name}
                  </MenuItem>
                ))}
              </Select>
            </FormControl>
            <TextField
              fullWidth
              type="number"
              label={t("权重")}
              value={addWeight}
              onChange={(event) => setAddWeight(event.target.value)}
              slotProps={{ htmlInput: { min: 1 } }}
            />
            {addError ? <Alert severity="error">{addError}</Alert> : null}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setAddOpen(false)}>{t("取消")}</Button>
          <Button variant="contained" disabled={saving} onClick={() => void addPair()}>
            {saving ? t("保存中…") : t("添加")}
          </Button>
        </DialogActions>
      </Dialog>

      <Dialog open={Boolean(runPair)} onClose={() => setRunPair(null)} maxWidth="sm" fullWidth>
        <DialogTitle>
          {t("测试 Pair ·")}{" "}{runPair?.app_name} → {runPair?.runtime_name}
        </DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ mt: 1 }}>
            <TextField
              autoFocus
              fullWidth
              label={t("测试输入")}
              multiline
              minRows={3}
              value={runInput}
              onChange={(event) => setRunInput(event.target.value)}
              disabled={runBusy}
            />
            <FormControlLabel
              control={
                <Checkbox
                  checked={runViaRoute}
                  onChange={(event) => setRunViaRoute(event.target.checked)}
                  disabled={runBusy}
                />
              }
              label={t("按 Pair 路由选择 Runtime（不指定 runtime_name）")}
            />
            {runViaRoute ? (
              <Alert severity="info">
                {t("控制面会按健康实例、权重和可用容量选择 Runtime，实际目标可能不是当前 Pair。")}</Alert>
            ) : null}
            {runPair && !runAppOnline ? (
              <Alert severity="warning">
                {t("App 当前没有在线连接；请先启动 App 再测试，否则本地工具无法调用。")}
              </Alert>
            ) : null}
            {runStatus ? (
              <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: "center", flexWrap: "wrap" }}>
                <Chip
                  size="small"
                  color={
                    runStatus === "completed"
                      ? "success"
                      : runStatus === "failed" || runStatus === "timeout"
                        ? "error"
                        : "default"
                  }
                  label={runStatus}
                />
                {runRuntime ? <Chip size="small" variant="outlined" label={`Runtime: ${runRuntime}`} /> : null}
                {runID ? (
                  <Button component={RouterLink} to={`/runs/${encodeURIComponent(runID)}`} size="small">
                    {t("查看 Run")}</Button>
                ) : null}
              </Stack>
            ) : null}
            {runViaRoute && runRuntime && runRuntime !== runPair?.runtime_name ? (
              <Alert severity="warning">
                {t("本次路由到了")}{" "}{runRuntime}{t("，不是当前 Pair 的")}{" "}{runPair?.runtime_name}.
              </Alert>
            ) : null}
            {runError ? <Alert severity="error">{runError}</Alert> : null}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setRunPair(null)}>{t("关闭")}</Button>
          <Button
            variant="contained"
            disabled={runBusy || !runAppOnline}
            onClick={() => void startPairRun()}
          >
            {runBusy ? t("运行中…") : t("提交测试 Run")}
          </Button>
        </DialogActions>
      </Dialog>

      <Dialog open={Boolean(editPair)} onClose={() => setEditPair(null)} maxWidth="sm" fullWidth>
        <DialogTitle>
          {t("编辑 Pair ·")}{" "}{editPair?.app_name} → {editPair?.runtime_name}
        </DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ mt: 1 }}>
            <TextField
              autoFocus
              fullWidth
              type="number"
              label={t("权重")}
              value={editWeight}
              onChange={(event) => setEditWeight(event.target.value)}
              slotProps={{ htmlInput: { min: 1 } }}
              helperText={t("权重越高越优先；只有高权重 Runtime 没有容量时才使用低权重。")}
            />
            <FormControlLabel
              control={
                <Switch checked={editEnabled} onChange={(event) => setEditEnabled(event.target.checked)} />
              }
              label={t("启用该候选路由")}
            />
            {editError ? <Alert severity="error">{editError}</Alert> : null}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setEditPair(null)}>{t("取消")}</Button>
          <Button variant="contained" disabled={editSaving} onClick={() => void saveEdit()}>
            {editSaving ? t("保存中…") : t("保存")}
          </Button>
        </DialogActions>
      </Dialog>

      <PairLaunchDialog
        open={Boolean(launchPair)}
        pair={launchPair}
        runtime={
          launchPair
            ? runtimeList.find((runtime) => runtime.runtime_name === launchPair.runtime_name) ?? null
            : null
        }
        onClose={() => {
          setLaunchPair(null);
          daemons.reload();
          pairs.reload();
        }}
        onTestRun={(pair) => {
          setLaunchPair(null);
          openTestRun(pair);
        }}
      />

      <ProbeDialog
        open={probeOpen}
        title={probePair ? t("Pair 检查：{0} → {1}", [probePair.app_name, probePair.runtime_name]) : t("Pair 检查")}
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
