import { useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import {
  DnsOutlined,
  EditOutlined,
  FolderOpenOutlined,
  MemoryOutlined,
  NetworkCheckOutlined,
  Refresh as RefreshIcon
} from "@mui/icons-material";
import {
  Box,
  Button,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Stack,
  TextField,
  Tooltip,
  Typography
} from "@mui/material";

import { ApiError, getJSON, postJSON } from "../api/client";
import type {
  AdminAppBindingListResponse,
  AdminDaemonListResponse,
  AdminDaemonView,
  ProbeResponse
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

export default function RuntimesPage() {
  const navigate = useNavigate();
  const daemons = useApi<AdminDaemonListResponse>((signal) => getJSON("/admin/daemons", signal), [], {
    intervalMs: 10000
  });
  const [probeOpen, setProbeOpen] = useState(false);
  const [probingRuntime, setProbingRuntime] = useState("");
  const [probeLoading, setProbeLoading] = useState(false);
  const [probeError, setProbeError] = useState<string | null>(null);
  const [probeResult, setProbeResult] = useState<ProbeResponse | null>(null);
  const [workspaceOpen, setWorkspaceOpen] = useState(false);
  const [workspaceName, setWorkspaceName] = useState("");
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
    },
    {
      id: "workspace",
      label: "工作区",
      width: 110,
      render: (daemon) => (
        <Button
          component={Link}
          to={`/runtimes/${encodeURIComponent(daemon.runtime_name)}/workspace`}
          size="small"
          variant="text"
          startIcon={<EditOutlined />}
          sx={{ whiteSpace: "nowrap" }}
        >
          编辑
        </Button>
      )
    }
  ];

  return (
    <Box>
      <PageHeader
        title="Runtimes"
        description="当前连接控制面的 Runtime 实例、容量与健康状态。每 10 秒自动刷新。"
        actions={
          <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: "wrap" }}>
            <Button
              variant="outlined"
              size="small"
              startIcon={<FolderOpenOutlined />}
              onClick={() => {
                setWorkspaceName(rows[0]?.runtime_name ?? offlineBindings[0]?.[0] ?? "");
                setWorkspaceOpen(true);
              }}
            >
              打开工作区
            </Button>
            <Button
              variant="outlined"
              size="small"
              startIcon={<RefreshIcon />}
              onClick={() => {
                daemons.reload();
                bindings.reload();
              }}
              disabled={daemons.loading}
            >
              刷新
            </Button>
          </Stack>
        }
      />

      {daemons.data ? <StaleNotice error={daemons.error} onRetry={daemons.reload} /> : null}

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
                        component={Link}
                        to={`/runtimes/${encodeURIComponent(runtimeName)}/workspace`}
                        size="small"
                        variant="text"
                        startIcon={<EditOutlined />}
                        sx={{ whiteSpace: "nowrap" }}
                      >
                        编辑
                      </Button>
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

      <Dialog open={workspaceOpen} onClose={() => setWorkspaceOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>打开 Runtime 工作区</DialogTitle>
        <DialogContent>
          <TextField
            autoFocus
            fullWidth
            label="Runtime 名称"
            placeholder="echo1"
            value={workspaceName}
            onChange={(event) => setWorkspaceName(event.target.value)}
            helperText="可以是没有在线 daemon 的 Runtime；工作区目录名必须是安全名称。"
            sx={{ mt: 1 }}
            onKeyDown={(event) => {
              if (event.key === "Enter" && workspaceName.trim()) {
                setWorkspaceOpen(false);
                navigate(`/runtimes/${encodeURIComponent(workspaceName.trim())}/workspace`);
              }
            }}
          />
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setWorkspaceOpen(false)}>取消</Button>
          <Button
            variant="contained"
            disabled={!workspaceName.trim()}
            onClick={() => {
              setWorkspaceOpen(false);
              navigate(`/runtimes/${encodeURIComponent(workspaceName.trim())}/workspace`);
            }}
          >
            打开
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
