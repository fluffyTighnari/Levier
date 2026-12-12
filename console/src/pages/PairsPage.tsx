import { useEffect, useState } from "react";
import { Link as RouterLink } from "react-router-dom";
import {
  AddOutlined,
  DeleteOutlineOutlined,
  HubOutlined,
  NetworkCheckOutlined,
  PlayArrowOutlined,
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
  FormControl,
  IconButton,
  InputLabel,
  MenuItem,
  Select,
  Stack,
  TextField,
  Tooltip,
  Typography
} from "@mui/material";

import { ApiError, deleteJSON, getJSON, postJSON } from "../api/client";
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
import Panel from "../components/Panel";
import ProbeDialog from "../components/ProbeDialog";
import { useApi } from "../hooks/useApi";
import { formatRelative } from "../lib/format";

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
  const [runError, setRunError] = useState<string | null>(null);
  const [runBusy, setRunBusy] = useState(false);

  const appList = apps.data?.apps ?? [];
  const runtimeList = runtimes.data?.runtimes ?? [];
  const pairList = pairs.data?.pairs ?? [];
  const bindingByApp = new Map((bindings.data?.bindings ?? []).map((binding) => [binding.app_id, binding.runtime_name]));
  const pairByKey = new Map(pairList.map((pair) => [`${pair.app_id}|${pair.runtime_name}`, pair]));
  const healthyByRuntime = new Map<string, number>();
  for (const daemon of daemons.data?.daemons ?? []) {
    if (daemon.healthy) {
      healthyByRuntime.set(daemon.runtime_name, (healthyByRuntime.get(daemon.runtime_name) ?? 0) + 1);
    }
  }
  const notConfigured = pairs.error instanceof ApiError && pairs.error.status === 501;

  useEffect(() => {
    if (!runID) {
      return;
    }
    let cancelled = false;
    const terminal = new Set(["completed", "failed", "cancelled", "timeout"]);
    const poll = async () => {
      try {
        const detail = await getJSON<{ status: string }>(`/api/v1/runs/${encodeURIComponent(runID)}`);
        if (cancelled) {
          return;
        }
        setRunStatus(detail.status);
        if (terminal.has(detail.status)) {
          setRunBusy(false);
        }
      } catch (error) {
        if (!cancelled) {
          setRunError(error instanceof Error ? error.message : "读取 Run 状态失败");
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

  const startPairRun = async () => {
    if (!runPair) {
      return;
    }
    setRunBusy(true);
    setRunError(null);
    setRunStatus("queued");
    setRunID("");
    try {
      const created = await postJSON<{ run_id: string; status: string }>("/api/v1/runs", {
        app_id: runPair.app_id,
        runtime_name: runPair.runtime_name,
        input: [{ role: "user", content: runInput.trim() || "pair connectivity test" }],
        timeouts: { run_ms: 30000, tool_ms: 5000 }
      });
      setRunID(created.run_id);
      setRunStatus(created.status);
    } catch (error) {
      setRunError(error instanceof Error ? error.message : "提交测试 Run 失败");
      setRunBusy(false);
    }
  };

  const addPair = async () => {
    if (!addApp || !addRuntime) {
      setAddError("请选择 App 和 Runtime。");
      return;
    }
    setSaving(true);
    setAddError(null);
    try {
      await postJSON<AdminRuntimePair>("/admin/pairs", {
        app_id: addApp,
        runtime_name: addRuntime,
        weight: Math.max(1, Number(addWeight) || 1)
      });
      setAddOpen(false);
      pairs.reload();
    } catch (error) {
      setAddError(error instanceof Error ? error.message : "添加 pair 失败");
    } finally {
      setSaving(false);
    }
  };

  const togglePair = async (appID: string, runtimeName: string) => {
    const existing = pairByKey.get(`${appID}|${runtimeName}`);
    setBusyPair(`${appID}|${runtimeName}`);
    try {
      if (existing) {
        await deleteJSON(`/admin/pairs/${encodeURIComponent(existing.pair_id)}`);
      } else {
        await postJSON<AdminRuntimePair>("/admin/pairs", {
          app_id: appID,
          runtime_name: runtimeName,
          weight: 1
        });
      }
      pairs.reload();
    } catch (error) {
      window.alert(error instanceof Error ? error.message : "更新 pair 失败");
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
      setProbeError(error instanceof Error ? error.message : "Pair 检查失败");
    } finally {
      setProbeLoading(false);
    }
  };

  const pairColumns: Array<Column<AdminRuntimePair>> = [
    {
      id: "app",
      label: "App",
      width: 180,
      render: (pair) => (
        <Stack spacing={0.25}>
          <Typography variant="body2" sx={{ fontWeight: 500 }}>{pair.app_name}</Typography>
          <Typography variant="caption" className="mono" color="text.secondary">{pair.app_id}</Typography>
        </Stack>
      )
    },
    {
      id: "runtime",
      label: "Runtime",
      width: 180,
      render: (pair) => (
        <Stack spacing={0.25}>
          <Typography variant="body2" className="mono">{pair.runtime_name}</Typography>
          <Typography variant="caption" color="text.secondary">
            {bindingByApp.get(pair.app_id) === pair.runtime_name ? "默认绑定" : "候选路由"}
          </Typography>
        </Stack>
      )
    },
    {
      id: "weight",
      label: "权重",
      width: 80,
      render: (pair) => <span className="mono">{pair.weight}</span>
    },
    {
      id: "status",
      label: "在线",
      width: 100,
      render: (pair) =>
        healthyByRuntime.get(pair.runtime_name) ? (
          <Chip size="small" color="success" label={`${healthyByRuntime.get(pair.runtime_name)} 个实例`} />
        ) : (
          <Chip size="small" variant="outlined" label="离线" />
        )
    },
    {
      id: "updated",
      label: "更新时间",
      width: 130,
      hideOnSmall: true,
      render: (pair) => formatRelative(pair.updated_at)
    },
    {
      id: "actions",
      label: "操作",
      width: 260,
      render: (pair) => (
        <Stack direction="row" spacing={0.5} useFlexGap sx={{ flexWrap: "wrap" }}>
          <Button
            size="small"
            variant="outlined"
            startIcon={<NetworkCheckOutlined />}
            disabled={probeLoading && probePair?.pair_id === pair.pair_id}
            onClick={() => void probe(pair)}
          >
            检查
          </Button>
          <Button
            size="small"
            variant="text"
            startIcon={<PlayArrowOutlined />}
            onClick={() => {
              setRunPair(pair);
              setRunInput("pair connectivity test");
              setRunID("");
              setRunStatus("");
              setRunError(null);
              setRunBusy(false);
            }}
          >
            测试
          </Button>
          <Tooltip title="删除 pair">
            <span>
              <IconButton
                size="small"
                color="error"
                disabled={busyPair === `${pair.app_id}|${pair.runtime_name}`}
                onClick={() => void togglePair(pair.app_id, pair.runtime_name)}
                aria-label={`删除 pair ${pair.app_name} ${pair.runtime_name}`}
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
    <Box>
      <PageHeader
        title="Pairs"
        description="App ↔ Runtime 路由关系。默认绑定保留为 fallback；pair 用于候选路由、一对多和测试。"
        actions={
          <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: "wrap" }}>
            <Button
              variant="contained"
              size="small"
              startIcon={<AddOutlined />}
              onClick={() => {
                setAddApp(appList[0]?.app_id ?? "");
                setAddRuntime(runtimeList[0]?.runtime_name ?? "");
                setAddWeight("1");
                setAddError(null);
                setAddOpen(true);
              }}
              disabled={appList.length === 0 || runtimeList.length === 0}
            >
              添加 Pair
            </Button>
            <Button
              size="small"
              variant="outlined"
              startIcon={<RefreshIcon />}
              onClick={() => {
                apps.reload();
                runtimes.reload();
                pairs.reload();
                daemons.reload();
                bindings.reload();
              }}
            >
              刷新
            </Button>
          </Stack>
        }
      />

      {pairs.data ? <StaleNotice error={pairs.error} onRetry={pairs.reload} /> : null}

      <Panel
        title="连接矩阵"
        subtitle="点击格子添加/删除候选路由；默认绑定标记为“默认”。"
        sx={{ mb: 2 }}
      >
        {notConfigured ? (
          <EmptyState
            icon={<HubOutlined />}
            title="Pair 路由未配置"
            description="控制面没有启用 App/Runtime pair 存储。"
          />
        ) : pairs.loading && !pairs.data ? (
          <LoadingState />
        ) : pairs.error && !pairs.data ? (
          <ErrorState error={pairs.error} onRetry={pairs.reload} />
        ) : appList.length === 0 || runtimeList.length === 0 ? (
          <EmptyState
            icon={<HubOutlined />}
            title="还没有 App 或 Runtime"
            description="先注册 App 和 Runtime，再建立路由关系。"
          />
        ) : (
          <Box sx={{ overflowX: "auto" }}>
            <Box
              component="table"
              sx={{
                borderCollapse: "collapse",
                minWidth: 560,
                "& th, & td": { px: 1.25, py: 1, borderBottom: "1px solid", borderColor: "divider", whiteSpace: "nowrap" }
              }}
            >
              <thead>
                <tr>
                  <th align="left">
                    <Typography variant="caption" color="text.secondary">App / Runtime</Typography>
                  </th>
                  {runtimeList.map((runtime) => (
                    <th key={runtime.runtime_name} align="center">
                      <Stack spacing={0.25} sx={{ alignItems: "center" }}>
                        <Typography variant="caption" className="mono">{runtime.runtime_name}</Typography>
                        <Typography variant="caption" color={healthyByRuntime.get(runtime.runtime_name) ? "success.main" : "text.secondary"}>
                          {healthyByRuntime.get(runtime.runtime_name) ? "online" : "offline"}
                        </Typography>
                      </Stack>
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {appList.map((app) => (
                  <tr key={app.app_id}>
                    <td>
                      <Typography variant="body2" sx={{ fontWeight: 500 }}>{app.name}</Typography>
                    </td>
                    {runtimeList.map((runtime) => {
                      const key = `${app.app_id}|${runtime.runtime_name}`;
                      const pair = pairByKey.get(key);
                      const isDefault = bindingByApp.get(app.app_id) === runtime.runtime_name;
                      return (
                        <td key={key} align="center">
                          {pair ? (
                            <Chip
                              size="small"
                              color="primary"
                              variant={isDefault ? "filled" : "outlined"}
                              label={isDefault ? "默认 + 候选" : "候选"}
                              onClick={() => void togglePair(app.app_id, runtime.runtime_name)}
                              disabled={busyPair === key}
                            />
                          ) : isDefault ? (
                            <Chip size="small" color="success" label="默认" />
                          ) : (
                            <Button
                              size="small"
                              variant="text"
                              disabled={busyPair === key}
                              onClick={() => void togglePair(app.app_id, runtime.runtime_name)}
                            >
                              连接
                            </Button>
                          )}
                        </td>
                      );
                    })}
                  </tr>
                ))}
              </tbody>
            </Box>
          </Box>
        )}
      </Panel>

      <Panel title="候选路由" subtitle={`${pairList.length} 个 pair`} disablePadding>
        {pairs.loading && !pairs.data ? (
          <LoadingState />
        ) : pairList.length === 0 ? (
          <EmptyState
            icon={<HubOutlined />}
            title="还没有候选路由"
            description="在连接矩阵中点击格子，或使用“添加 Pair”。"
          />
        ) : (
          <DataTable
            columns={pairColumns}
            rows={pairList}
            getRowKey={(pair) => pair.pair_id}
            ariaLabel="Pair 列表"
            minWidth={780}
          />
        )}
      </Panel>

      <Dialog open={addOpen} onClose={() => setAddOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>添加 Pair</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ mt: 1 }}>
            <FormControl fullWidth>
              <InputLabel id="pair-app-label">App</InputLabel>
              <Select
                labelId="pair-app-label"
                label="App"
                value={addApp}
                onChange={(event) => setAddApp(event.target.value)}
              >
                {appList.map((app) => (
                  <MenuItem key={app.app_id} value={app.app_id}>{app.name}</MenuItem>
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
              label="权重"
              value={addWeight}
              onChange={(event) => setAddWeight(event.target.value)}
              slotProps={{ htmlInput: { min: 1 } }}
            />
            {addError ? <Alert severity="error">{addError}</Alert> : null}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setAddOpen(false)}>取消</Button>
          <Button variant="contained" disabled={saving} onClick={() => void addPair()}>
            {saving ? "保存中…" : "添加"}
          </Button>
        </DialogActions>
      </Dialog>

      <Dialog open={Boolean(runPair)} onClose={() => setRunPair(null)} maxWidth="sm" fullWidth>
        <DialogTitle>
          测试 Pair · {runPair?.app_name} → {runPair?.runtime_name}
        </DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ mt: 1 }}>
            <TextField
              autoFocus
              fullWidth
              label="测试输入"
              multiline
              minRows={3}
              value={runInput}
              onChange={(event) => setRunInput(event.target.value)}
              disabled={runBusy}
            />
            {runStatus ? (
              <Stack direction="row" spacing={1} sx={{ alignItems: "center" }}>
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
                {runID ? (
                  <Button component={RouterLink} to={`/runs/${encodeURIComponent(runID)}`} size="small">
                    查看 Run
                  </Button>
                ) : null}
              </Stack>
            ) : null}
            {runError ? <Alert severity="error">{runError}</Alert> : null}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setRunPair(null)}>关闭</Button>
          <Button variant="contained" disabled={runBusy} onClick={() => void startPairRun()}>
            {runBusy ? "运行中…" : "提交测试 Run"}
          </Button>
        </DialogActions>
      </Dialog>

      <ProbeDialog
        open={probeOpen}
        title={probePair ? `Pair 检查：${probePair.app_name} → ${probePair.runtime_name}` : "Pair 检查"}
        loading={probeLoading}
        error={probeError}
        result={probeResult}
        onClose={() => setProbeOpen(false)}
      />
    </Box>
  );
}
